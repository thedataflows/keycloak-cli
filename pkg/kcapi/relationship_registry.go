package kcapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
)

// RelationshipKind describes a family of Keycloak relationships discovered from
// the OpenAPI spec or supplied through an override file.
type RelationshipKind struct {
	Name               string
	ResourceA          string
	ResourceB          string
	Direction          string
	ReadMethod         string
	ReadPath           string
	WriteMethod        string
	WriteTemplate      string
	DeleteMethod       string
	DeleteTemplate     string
	DeleteItemParam    string
	DeletePayloadField string
	ItemParamName      string
	// ItemParamAliases are other fields of an item that can hold the value of
	// ItemParamName.
	ItemParamAliases     []string
	PayloadField         string
	BulkPayload          bool
	ParamTypes           map[string]string
	relationshipTemplate string
}

// Pattern returns the read-side pattern used by the relationship fetcher.
func (k RelationshipKind) Pattern() RelationshipOperationPattern {
	return RelationshipOperationPattern{
		Kind:                 k.Name,
		Method:               k.ReadMethod,
		Path:                 k.ReadPath,
		PathParams:           extractPathParams(k.ReadPath),
		ResourceA:            k.ResourceA,
		ResourceB:            k.ResourceB,
		Direction:            k.Direction,
		RelationshipTemplate: k.WriteTemplate,
		RelationshipMethod:   k.WriteMethod,
		ItemParamName:        k.ItemParamName,
		ItemParamAliases:     k.ItemParamAliases,
		PayloadField:         k.PayloadField,
		BulkPayload:          k.BulkPayload,
	}
}

// TakesObject reports whether the write expects an object in addition to its path parameters.
func (p RelationshipOperationPattern) TakesObject(spec *Spec) bool {
	contract, err := spec.OperationContract(spec.RealmCollectionPath()+"/"+p.RelationshipTemplate, p.RelationshipMethod)
	return err == nil && schemaHasType(contract.RequestBodySchema, "object")
}

// ParamTypesFor returns the resource types corresponding to path parameters for
// this relationship kind.
func (k RelationshipKind) ParamTypesFor(param string) string {
	if k.ParamTypes != nil {
		if t, ok := k.ParamTypes[param]; ok {
			return t
		}
	}
	return fallbackPlaceholderToResourceType[param]
}

// Registry holds known relationship kinds indexed by name, read path, and write
// template, and the field rules (see FieldRule).
type Registry struct {
	kinds           map[string]RelationshipKind
	byPath          map[string]RelationshipKind
	byWriteTemplate map[string]RelationshipKind
	fieldRules      []FieldRule
	queryParams     map[string]string
	// pathPrefix is the admin prefix of the spec that the registry was
	// installed for. It is empty before an install.
	pathPrefix string
	// rootType is the root type of that spec.
	rootType string
	// edgeNames are the curated names of the structural edges.
	edgeNames map[string]string
	// pathPreferences change the score of an operation as the main operation
	// of its type.
	pathPreferences []PathPreference
}

// PathPreference is Keycloak knowledge about which of several operations of
// the spec is the main operation of a resource type (ADR 0005). An operation
// whose path holds one of the Contains parts gets Score added: the operation
// with the highest score is the main one. The parts are in the form of a spec
// path with "{}" for each placeholder. The pathPreferences list of
// relationship-overrides.yaml replaces the default list.
type PathPreference struct {
	Contains []string `yaml:"contains"`
	Score    int      `yaml:"score"`
}

func defaultPathPreferences() []PathPreference {
	return []PathPreference{
		// An operation below a client, a role or a scope mapping is not the main
		// operation of an other type.
		{Contains: []string{"/clients/", "/roles/", "/scope-mappings/"}, Score: -30},
		// A role is addressed by its name, and not by its id.
		{Contains: []string{"/roles/{}"}, Score: 40},
		{Contains: []string{"/roles-by-id/"}, Score: -20},
		// The composites of a role are not the role.
		{Contains: []string{"/composites"}, Score: -10},
	}
}

// NewRegistry creates an empty relationship registry.
func NewRegistry() *Registry {
	return &Registry{
		kinds:           make(map[string]RelationshipKind),
		byPath:          make(map[string]RelationshipKind),
		byWriteTemplate: make(map[string]RelationshipKind),
	}
}

// removeKind drops only the indexes that still belong to this kind.
func (r *Registry) removeKind(name string) {
	kind, ok := r.kinds[name]
	if !ok {
		return
	}
	delete(r.kinds, name)
	if key := readPathKey(kind.ReadPath); r.byPath[key].Name == name {
		delete(r.byPath, key)
	}
	for _, template := range []string{kind.WriteTemplate, kind.DeleteTemplate} {
		if key := writeTemplateKey(template); r.byWriteTemplate[key].Name == name {
			delete(r.byWriteTemplate, key)
		}
	}
}

// Register adds or replaces a relationship kind and its routes.
func (r *Registry) Register(kind RelationshipKind) {
	r.removeKind(kind.Name)
	if r.kinds == nil {
		r.kinds = make(map[string]RelationshipKind)
	}
	if r.byPath == nil {
		r.byPath = make(map[string]RelationshipKind)
	}
	if r.byWriteTemplate == nil {
		r.byWriteTemplate = make(map[string]RelationshipKind)
	}
	readPath := readPathKey(kind.ReadPath)
	if readPath != "" {
		r.byPath[readPath] = kind
	}
	// Some relationships POST to a collection but DELETE an individual item.
	for _, template := range []string{kind.WriteTemplate, kind.DeleteTemplate} {
		if key := writeTemplateKey(template); key != "" {
			r.byWriteTemplate[key] = kind
		}
	}
	r.kinds[kind.Name] = kind
}

// ByName returns a kind by its canonical name.
func (r *Registry) ByName(name string) (RelationshipKind, bool) {
	kind, ok := r.kinds[name]
	return kind, ok
}

// ByPath looks up a relationship kind by its read path, with no admin prefix
// (Spec.NormalizeRelationshipPath). Only the literal segments must match: a
// {placeholder} matches any parameter name.
func (r *Registry) ByPath(path string) (RelationshipKind, bool) {
	kind, ok := r.byPath[readPathKey(path)]
	return kind, ok
}

// readPathKey is the registry key of a read path that has no admin prefix:
// no realm segment and no parameter names.
func readPathKey(path string) string {
	return strings.TrimPrefix(wildcardPath(normalizeRelationshipPath(path)), "{}/")
}

// writeTemplateKey is the registry key of a write template.
func writeTemplateKey(template string) string {
	return wildcardPath(normalizeRelationshipPath(template))
}

// ByWriteTemplate looks up a kind by its write or delete template. A
// {placeholder} matches any parameter name.
func (r *Registry) ByWriteTemplate(template string) (RelationshipKind, bool) {
	kind, ok := r.byWriteTemplate[writeTemplateKey(template)]
	return kind, ok
}

// Kinds returns all registered relationship kinds sorted by name.
func (r *Registry) Kinds() []RelationshipKind {
	names := make([]string, 0, len(r.kinds))
	for name := range r.kinds {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]RelationshipKind, 0, len(names))
	for _, name := range names {
		result = append(result, r.kinds[name])
	}
	return result
}

// ParamTypes returns the path-parameter to resource-type mapping for a kind.
func (r *Registry) ParamTypes(kindName string) map[string]string {
	kind, ok := r.kinds[kindName]
	if !ok {
		return nil
	}
	return kind.ParamTypes
}

func newDefaultRegistry() *Registry {
	r := NewRegistry()
	for _, kind := range defaultRelationshipKinds() {
		r.Register(kind)
	}
	r.fieldRules = defaultFieldRules()
	r.queryParams = defaultQueryParams()
	r.edgeNames = maps.Clone(displayOverrides)
	r.pathPreferences = defaultPathPreferences()
	return r
}

// loadOverrides merges the relationship override file into the registry. A
// file that is not there changes nothing.
func (registry *Registry) loadOverrides(path string) error {
	file, err := loadRelationshipOverridesFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := ApplyRelationshipOverrides(registry, file.Overrides); err != nil {
		return err
	}
	if err := ApplyFieldRuleOverrides(registry, file.FieldRules); err != nil {
		return err
	}
	if err := ApplyQueryParamOverrides(registry, file.QueryParams); err != nil {
		return err
	}
	for edge, name := range file.EdgeNames {
		registry.edgeNames[edge] = name
	}
	if len(file.PathPreferences) > 0 {
		registry.pathPreferences = file.PathPreferences
	}
	return nil
}

// NormalizeRelationshipPath returns a relationship path in the form of a
// manifest: no admin prefix and no leading slash. The admin prefix is the
// prefix of the spec of the registry.
func (r *Registry) NormalizeRelationshipPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if r.pathPrefix != "" {
		trimmed = strings.TrimPrefix(trimmed, r.pathPrefix)
	}
	return normalizeRelationshipPath(trimmed)
}

// RootType returns Spec.RootType of the spec of the registry.
func (r *Registry) RootType() string {
	return r.rootType
}

// bindRelationships keeps only operations declared by the loaded spec. The
// spec supplies parameter names; the registry supplies their types by position.
func (r *Registry) bindRelationships(spec *Spec) func(string) map[string]string {
	if spec.internal == nil {
		return r.ParamTypes
	}
	specTemplates := make(map[string]string)
	spec.ForEachOperation(func(path, method string, _ *v3.Operation, _ *v3.PathItem) {
		template := spec.NormalizeRelationshipPath(path)
		specTemplates[method+" "+writeTemplateKey(template)] = template
	})
	byKind := make(map[string]map[string]string, len(r.kinds))
	if len(specTemplates) == 0 {
		// An empty spec supplies no parameter names. Keep the built-in
		// type hints, but let the normal checks remove every operation.
		for _, kind := range defaultRelationshipKinds() {
			if _, enabled := r.ByName(kind.Name); enabled {
				byKind[kind.Name] = kind.ParamTypes
			}
		}
	}
	for _, kind := range r.Kinds() {
		_, canRead := specTemplates[kind.ReadMethod+" {}/"+readPathKey(kind.ReadPath)]
		specTemplate, canWrite := specTemplates[kind.WriteMethod+" "+writeTemplateKey(kind.WriteTemplate)]
		if !canRead || !canWrite {
			r.removeKind(kind.Name)
			continue
		}
		labels := extractPathParams(normalizeRelationshipPath(kind.WriteTemplate))
		names := extractPathParams(specTemplate)
		renamed := make(map[string]string, len(kind.ParamTypes))
		for i, label := range labels {
			if resourceType, typed := kind.ParamTypes[label]; typed && i < len(names) {
				renamed[names[i]] = resourceType
			}
		}
		byKind[kind.Name] = renamed
		kind.WriteTemplate, kind.ParamTypes = specTemplate, renamed

		// A collection POST has no item placeholder. Bind that name from
		// the DELETE itself, without adding an item to the POST parameters.
		deleteTemplate, canDelete := specTemplates[kind.DeleteMethod+" "+writeTemplateKey(kind.DeleteTemplate)]
		if !canDelete {
			kind.DeleteMethod, kind.DeleteItemParam = "", ""
		} else if kind.DeleteItemParam != "" {
			params := extractPathParams(deleteTemplate)
			kind.DeleteItemParam = params[len(params)-1]
			kind.ParamTypes = maps.Clone(renamed)
			kind.ParamTypes[kind.DeleteItemParam] = kind.ResourceB
		}
		kind.DeleteTemplate = deleteTemplate
		r.Register(kind)
	}
	return func(kindName string) map[string]string {
		return byKind[kindName]
	}
}

// displayOverrides carries the registry's curated relationship names onto the
// structural edges inferred by Edges(), keyed "parent->child" in the plural
// path-segment vocabulary those edges speak (the operationResource vocabulary,
// which Call{Resource}/Ref{Type} resolve by). Each entry names the relationship
// family whose spec paths span both edge placeholders. Pairs spanned by several
// families (organizations->groups is claimed by both organization-group-member
// and organization-group-child) stay unnamed rather than arbitrating. The
// edgeNames map of relationship-overrides.yaml changes a name; an empty name
// disables the entry.
var displayOverrides = map[string]string{
	"realms->default-groups":                 "default-group-membership",
	"realms->default-default-client-scopes":  "realm-default-client-scope",
	"realms->default-optional-client-scopes": "realm-optional-client-scope",
	"users->groups":                          "user-group-membership",
	"users->federated-identity":              "user-federated-identity",
	"groups->members":                        "organization-group-member",
	"organizations->identity-providers":      "organization-identity-provider",
	"clients->default-client-scopes":         "client-default-scope",
	"clients->optional-client-scopes":        "client-optional-scope",
}

// displayOverride returns the curated display name for an edge pair, if the
// registry curates one.
func displayOverride(registry *Registry, parent, child string) (string, bool) {
	name := registry.edgeNames[parent+"->"+child]
	return name, name != ""
}

// fallbackPlaceholderToResourceType types the placeholder labels that the
// kinds of the registry use in their own templates. The paramTypes map of a
// kind in relationship-overrides.yaml replaces them for that kind. The
// placeholders of a spec get their type from Spec.PlaceholderToResourceType.
var fallbackPlaceholderToResourceType = map[string]string{
	"realm":           "realm",
	"client-uuid":     "client",
	"client":          "client",
	"client-id":       "client",
	"client-scope-id": "clientscope",
	"clientScopeId":   "clientscope",
	"group-id":        "group",
	"groupId":         "group",
	"user-id":         "user",
	"userId":          "user",
	"alias":           "identityprovider",
	"provider":        "identityprovider",
	"role-name":       "role",
	"role-id":         "role",
	"org-id":          "organization",
	"flowAlias":       "authenticationflow",
	"executionId":     "authenticationexecution",
}

// RelationshipOverride describes a single override entry in a relationship
// overrides YAML file.
type RelationshipOverride struct {
	Name             string            `yaml:"name"`
	ResourceA        string            `yaml:"resourceA"`
	ResourceB        string            `yaml:"resourceB"`
	Direction        string            `yaml:"direction"`
	ReadPath         string            `yaml:"readPath"`
	WriteTemplate    string            `yaml:"writeTemplate"`
	WriteMethod      string            `yaml:"writeMethod"`
	DeleteTemplate   string            `yaml:"deleteTemplate,omitempty"`
	DeleteMethod     string            `yaml:"deleteMethod,omitempty"`
	ItemParamName    string            `yaml:"itemParamName,omitempty"`
	ItemParamAliases []string          `yaml:"itemParamAliases,omitempty"`
	PayloadField     string            `yaml:"payloadField,omitempty"`
	BulkPayload      bool              `yaml:"bulkPayload,omitempty"`
	ParamTypes       map[string]string `yaml:"paramTypes,omitempty"`
	Disabled         bool              `yaml:"disabled,omitempty"`
}

// RelationshipOverridesFile is the top-level shape of an override file.
type RelationshipOverridesFile struct {
	Overrides  []RelationshipOverride `yaml:"overrides"`
	FieldRules []FieldRule            `yaml:"fieldRules,omitempty"`
	// QueryParams gives the name of a query parameter by its role.
	QueryParams map[string]string `yaml:"queryParams,omitempty"`
	// EdgeNames gives the name of a structural edge by "parent->child".
	EdgeNames map[string]string `yaml:"edgeNames,omitempty"`
	// PathPreferences replaces the path preferences of the registry.
	PathPreferences []PathPreference `yaml:"pathPreferences,omitempty"`
}

// LoadRelationshipOverrides reads relationship overrides from a YAML file.
func LoadRelationshipOverrides(path string) ([]RelationshipOverride, error) {
	file, err := loadRelationshipOverridesFile(path)
	return file.Overrides, err
}

func loadRelationshipOverridesFile(path string) (RelationshipOverridesFile, error) {
	var file RelationshipOverridesFile
	data, err := os.ReadFile(path)
	if err != nil {
		return file, fmt.Errorf("read relationship overrides: %w", err)
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return RelationshipOverridesFile{}, fmt.Errorf("parse relationship overrides: %w", err)
	}
	return file, nil
}

// ApplyRelationshipOverrides merges override entries into the registry. Entries
// with Disabled=true are removed; otherwise the entry is registered or updated.
func ApplyRelationshipOverrides(r *Registry, overrides []RelationshipOverride) error {
	for _, override := range overrides {
		if override.Name == "" {
			return fmt.Errorf("relationship override missing required field 'name'")
		}
		if override.Disabled {
			r.removeKind(override.Name)
			continue
		}

		if override.ReadPath == "" {
			return fmt.Errorf("relationship override %q missing required field 'readPath'", override.Name)
		}
		if override.WriteTemplate == "" {
			return fmt.Errorf("relationship override %q missing required field 'writeTemplate'", override.Name)
		}
		if override.WriteMethod == "" {
			override.WriteMethod = http.MethodPut
		}

		kind := RelationshipKind{
			Name:             override.Name,
			ResourceA:        override.ResourceA,
			ResourceB:        override.ResourceB,
			Direction:        override.Direction,
			ReadMethod:       http.MethodGet,
			ReadPath:         override.ReadPath,
			WriteMethod:      override.WriteMethod,
			WriteTemplate:    override.WriteTemplate,
			DeleteMethod:     override.DeleteMethod,
			DeleteTemplate:   override.DeleteTemplate,
			ItemParamName:    override.ItemParamName,
			ItemParamAliases: override.ItemParamAliases,
			PayloadField:     override.PayloadField,
			BulkPayload:      override.BulkPayload,
			ParamTypes:       override.ParamTypes,
		}
		if kind.Direction == "" {
			kind.Direction = "one-way"
		}
		if kind.DeleteMethod == "" {
			kind.DeleteMethod = http.MethodDelete
		}
		if kind.DeleteTemplate == "" {
			kind.DeleteTemplate = kind.WriteTemplate
		}
		if kind.ParamTypes == nil {
			kind.ParamTypes = inferParamTypesForTemplate(kind.WriteTemplate)
		}
		r.Register(kind)
	}
	return nil
}

func inferParamTypesForTemplate(template string) map[string]string {
	params := extractPathParams(template)
	result := make(map[string]string, len(params))
	for _, param := range params {
		if param == "realm" {
			continue
		}
		if resourceType, ok := fallbackPlaceholderToResourceType[param]; ok {
			result[param] = resourceType
		}
	}
	return result
}

func defaultRelationshipKinds() []RelationshipKind {
	patterns := []struct {
		match                string
		name                 string
		resourceA            string
		resourceB            string
		relationshipTemplate string
		relationshipMethod   string
		itemParamName        string
		payloadField         string
		bulkPayload          bool
		deleteTemplate       string
		deleteItemParam      string
	}{
		{"/users/{user-id}/groups", "user-group-membership", "user", "group", "{realm}/users/{user-id}/groups/{groupId}", "PUT", "id", "", false, "", ""},
		{"/users/{user-id}/role-mappings/realm", "user-realm-role-mapping", "user", "role", "{realm}/users/{user-id}/role-mappings/realm", "POST", "", "", true, "", ""},
		{"/users/{user-id}/role-mappings/clients/{client-id}", "user-client-role-mapping", "user", "role", "{realm}/users/{user-id}/role-mappings/clients/{client-id}", "POST", "", "", true, "", ""},
		{"/users/{user-id}/federated-identity", "user-federated-identity", "user", "identityprovider", "{realm}/users/{user-id}/federated-identity/{provider}", "POST", "identityProvider", "", false, "", ""},
		{"/groups/{group-id}/role-mappings/realm", "group-realm-role-mapping", "group", "role", "{realm}/groups/{group-id}/role-mappings/realm", "POST", "", "", true, "", ""},
		{"/groups/{group-id}/role-mappings/clients/{client-id}", "group-client-role-mapping", "group", "role", "{realm}/groups/{group-id}/role-mappings/clients/{client-id}", "POST", "", "", true, "", ""},
		{"/roles-by-id/{role-id}/composites", "role-composite-mapping", "role", "role", "{realm}/roles-by-id/{role-id}/composites", "POST", "", "", true, "", ""},
		{"/clients/{client-uuid}/roles/{role-name}/composites", "client-role-composite", "role", "role", "{realm}/clients/{client-uuid}/roles/{role-name}/composites", "POST", "", "", true, "", ""},
		{"/client-scopes/{client-scope-id}/scope-mappings/realm", "client-scope-realm-role-mapping", "clientscope", "role", "{realm}/client-scopes/{client-scope-id}/scope-mappings/realm", "POST", "", "", true, "", ""},
		{"/client-scopes/{client-scope-id}/scope-mappings/clients/{client}", "client-scope-client-role-mapping", "clientscope", "role", "{realm}/client-scopes/{client-scope-id}/scope-mappings/clients/{client}", "POST", "", "", true, "", ""},
		{"/clients/{client-uuid}/scope-mappings/realm", "client-realm-scope-mapping", "client", "role", "{realm}/clients/{client-uuid}/scope-mappings/realm", "POST", "", "", true, "", ""},
		{"/clients/{client-uuid}/scope-mappings/clients/{client}", "client-client-scope-mapping", "client", "role", "{realm}/clients/{client-uuid}/scope-mappings/clients/{client}", "POST", "", "", true, "", ""},
		{"/organizations/{org-id}/members", "organization-member", "organization", "user", "{realm}/organizations/{org-id}/members", "POST", "", "id", false, "{realm}/organizations/{org-id}/members/{member-id}", "member-id"},
		// Organization group membership (group<->user). {org-id} is a path scope,
		// not an edge endpoint; the edge legs are group and user. The write/delete
		// address the single member path /.../members/{userId} (PUT/DELETE);
		// the collection GET is read-only (ISSUE 0007/0008).
		{"/organizations/{org-id}/groups/{group-id}/members", "organization-group-member", "group", "user", "{realm}/organizations/{org-id}/groups/{group-id}/members/{userId}", "PUT", "id", "", false, "", ""},
		// Organization group containment (group<->group). No item param / payload
		// field, so the fetched child item is handed back whole (a child group is an
		// entity, not a bare edge) — ISSUE 0006/0008.
		{"/organizations/{org-id}/groups/{group-id}/children", "organization-group-child", "group", "group", "{realm}/organizations/{org-id}/groups/{group-id}/children", "POST", "", "", false, "", ""},
		// Organization group role mappings (group<->role), same shape as the realm
		// group role mappings. {org-id} is a path scope.
		{"/organizations/{org-id}/groups/{group-id}/role-mappings/realm", "organization-group-realm-role-mapping", "group", "role", "{realm}/organizations/{org-id}/groups/{group-id}/role-mappings/realm", "POST", "", "", true, "", ""},
		{"/organizations/{org-id}/groups/{group-id}/role-mappings/clients/{client-id}", "organization-group-client-role-mapping", "group", "role", "{realm}/organizations/{org-id}/groups/{group-id}/role-mappings/clients/{client-id}", "POST", "", "", true, "", ""},
		{"/organizations/{org-id}/identity-providers", "organization-identity-provider", "organization", "identityprovider", "{realm}/organizations/{org-id}/identity-providers", "POST", "", "alias", false, "{realm}/organizations/{org-id}/identity-providers/{alias}", "alias"},
		{"/default-groups", "default-group-membership", "realm", "group", "{realm}/default-groups/{groupId}", "PUT", "id", "", false, "", ""},
		{"/default-default-client-scopes", "realm-default-client-scope", "realm", "clientscope", "{realm}/default-default-client-scopes/{clientScopeId}", "PUT", "id", "", false, "", ""},
		{"/default-optional-client-scopes", "realm-optional-client-scope", "realm", "clientscope", "{realm}/default-optional-client-scopes/{clientScopeId}", "PUT", "id", "", false, "", ""},
		{"/clients/{client-uuid}/default-client-scopes", "client-default-scope", "client", "clientscope", "{realm}/clients/{client-uuid}/default-client-scopes/{clientScopeId}", "PUT", "id", "", false, "", ""},
		{"/clients/{client-uuid}/optional-client-scopes", "client-optional-scope", "client", "clientscope", "{realm}/clients/{client-uuid}/optional-client-scopes/{clientScopeId}", "PUT", "id", "", false, "", ""},
	}

	kinds := make([]RelationshipKind, 0, len(patterns))
	for _, p := range patterns {
		deleteTemplate := p.deleteTemplate
		if deleteTemplate == "" {
			deleteTemplate = p.relationshipTemplate
		}
		kind := RelationshipKind{
			Name:               p.name,
			ResourceA:          p.resourceA,
			ResourceB:          p.resourceB,
			Direction:          "one-way",
			ReadMethod:         http.MethodGet,
			ReadPath:           p.match,
			WriteMethod:        p.relationshipMethod,
			WriteTemplate:      p.relationshipTemplate,
			DeleteMethod:       http.MethodDelete,
			DeleteTemplate:     deleteTemplate,
			DeleteItemParam:    p.deleteItemParam,
			DeletePayloadField: p.payloadField,
			ItemParamName:      p.itemParamName,
			PayloadField:       p.payloadField,
			BulkPayload:        p.bulkPayload,
			ParamTypes:         inferParamTypesForTemplate(p.relationshipTemplate),
		}
		if kind.Name == "user-federated-identity" {
			// A federated identity names its provider in one of two fields.
			kind.ItemParamAliases = []string{"provider"}
		}
		kinds = append(kinds, kind)
	}
	return kinds
}

// extractStringValue returns a string value from an interface{} when the payload
// is a string or a map with the given key.
func extractStringValue(payload interface{}, key string) string {
	if payload == nil {
		return ""
	}
	if s, ok := payload.(string); ok {
		return strings.TrimSpace(s)
	}
	if m, ok := payload.(map[string]interface{}); ok {
		if s, ok := m[key].(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// BuildDeleteOperation creates a delete operation for an existing relationship.
func BuildDeleteOperation(actual RelationshipOperation, kind RelationshipKind) (RelationshipOperation, error) {
	if kind.DeleteTemplate == "" || kind.DeleteMethod == "" {
		return RelationshipOperation{}, fmt.Errorf("no delete operation for relationship %s", kind.Name)
	}
	params := make(map[string]string, len(actual.PathParams))
	for k, v := range actual.PathParams {
		params[k] = v
	}

	var parsedPayload interface{}
	if len(actual.Data) > 0 {
		_ = json.Unmarshal(actual.Data, &parsedPayload)
	}

	deletePayload := actual.Data
	if kind.DeleteItemParam != "" {
		value := extractStringValue(parsedPayload, kind.DeletePayloadField)
		if value == "" {
			return RelationshipOperation{}, fmt.Errorf("cannot build delete for %s: missing %s in payload", kind.Name, kind.DeleteItemParam)
		}
		params[kind.DeleteItemParam] = value
		deletePayload = nil
	} else if !kind.BulkPayload {
		deletePayload = nil
	}

	// actual has the parameter names of the loaded spec; the kind can have others.
	deleteTemplate := renameTemplateParams(normalizeRelationshipPath(kind.DeleteTemplate), actual.Template)
	return NewRelationshipOperation(deleteTemplate, kind.DeleteMethod, params, deletePayload)
}
