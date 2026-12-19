package kcapi

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi/internal"
)

// ResourceIdentity describes how a resource type is identified in manifests and URLs.
type ResourceIdentity struct {
	Type             string
	IDParam          string
	PrimaryKey       string
	IdentifierFields []string
	DisplayField     string
}

// defaultIdentifierFields gives the identifier fields of a resource type. The
// key is the type that the identifier placeholder addresses, not its name.
var defaultIdentifierFields = map[string][]string{
	"realm":                   {"realm"},
	"user":                    {"id", "username"},
	"client":                  {"id", "clientId"},
	"group":                   {"id", "name", "path"},
	"role":                    {"name"},
	"identityprovider":        {"alias"},
	"organization":            {"id", "alias"},
	"clientscope":             {"id", "name"},
	"authenticationflow":      {"id", "alias"},
	"authenticationexecution": {"id", "alias"},
}

var defaultDisplayFields = map[string]string{
	"realm":                   "realm",
	"user":                    "username",
	"client":                  "clientId",
	"role":                    "name",
	"group":                   "name",
	"identityprovider":        "alias",
	"organization":            "alias",
	"clientscope":             "name",
	"authenticationflow":      "alias",
	"authenticationexecution": "id",
	"protocolmapper":          "name",
}

var defaultVolatileFields = map[string][]string{
	"realm":                   {"id"},
	"user":                    {"id", "createdTimestamp", "access", "origin"},
	"client":                  {"id", "containerId", "access"},
	"role":                    {"id", "containerId"},
	"group":                   {"id", "access"},
	"identityprovider":        {"id", "types"},
	"organization":            {"id"},
	"clientscope":             {"id"},
	"authenticationflow":      {"id"},
	"authenticationexecution": {"id"},
	"protocolmapper":          {"id"},
}

var defaultWriteOnlyFields = map[string][]string{
	"user":             {"credentials"},
	"client":           {"clientSecret"},
	"identityprovider": {"clientSecret"},
}

// nameFields are the fields that can name an object of a type that has no
// entry in the tables above, in the order of use. The nameFields list of
// field-overrides.yaml replaces them.
var nameFields = []string{"name", "alias", "clientId", "username", "realm"}

// listSortKeys are the fields that give the order of a list of objects: the
// first one that an object has is its sort key. The sortKeys list of
// field-overrides.yaml replaces them.
var listSortKeys = []string{"name", "username", "clientId", "alias", "realm", "provider", "identityProvider", "path", "type"}

// The built-in values of the field tables. An override replaces an entry of
// a table and never changes a list in place, so a shallow copy is enough.
var (
	builtinIdentifierFields = maps.Clone(defaultIdentifierFields)
	builtinDisplayFields    = maps.Clone(defaultDisplayFields)
	builtinVolatileFields   = maps.Clone(defaultVolatileFields)
	builtinWriteOnlyFields  = maps.Clone(defaultWriteOnlyFields)
	builtinListSortKeys     = listSortKeys
	builtinNameFields       = nameFields
)

// FieldOverride describes per-resource-type additions or removals to the
// volatile and write-only field sets used for normalization and apply.
// Identifiers and Display replace the identifier fields and the display
// field of the type.
type FieldOverride struct {
	Type            string   `yaml:"type"`
	AddVolatile     []string `yaml:"addVolatile,omitempty"`
	RemoveVolatile  []string `yaml:"removeVolatile,omitempty"`
	AddWriteOnly    []string `yaml:"addWriteOnly,omitempty"`
	RemoveWriteOnly []string `yaml:"removeWriteOnly,omitempty"`
	Identifiers     []string `yaml:"identifiers,omitempty"`
	Display         string   `yaml:"display,omitempty"`
}

// FieldOverridesFile is the top-level shape of a field overrides YAML file.
type FieldOverridesFile struct {
	Overrides []FieldOverride `yaml:"overrides"`
	// SortKeys replaces the fields that give the order of a list of objects.
	SortKeys []string `yaml:"sortKeys,omitempty"`
	// NameFields replaces the fields that can name an object.
	NameFields []string `yaml:"nameFields,omitempty"`
}

func loadFieldOverridesFile(path string) (FieldOverridesFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return FieldOverridesFile{}, fmt.Errorf("read field overrides: %w", err)
	}

	var file FieldOverridesFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return FieldOverridesFile{}, fmt.Errorf("parse field overrides: %w", err)
	}
	return file, nil
}

// fieldTables are the field tables of the registry that field-overrides.yaml changes.
type fieldTables struct {
	identifiers map[string][]string
	display     map[string]string
	volatile    map[string][]string
	writeOnly   map[string][]string
	sortKeys    []string
	nameFields  []string
}

// publish makes the tables the tables in use, in one step.
func (t fieldTables) publish() {
	volatileSet, writeOnlySet := mergedVolatileFields(fieldSets(t.volatile)), fieldSets(t.writeOnly)
	publish(func() {
		defaultIdentifierFields, defaultDisplayFields = t.identifiers, t.display
		defaultVolatileFields, defaultWriteOnlyFields = t.volatile, t.writeOnly
		listSortKeys, nameFields = t.sortKeys, t.nameFields
		volatileRoundTripFields, writeOnlyResourceFields = volatileSet, writeOnlySet
	})
}

// apply merges the override entries into the tables.
func (t fieldTables) apply(overrides []FieldOverride) error {
	for _, override := range overrides {
		if override.Type == "" {
			return fmt.Errorf("field override missing required field 'type'")
		}
		t.volatile[override.Type] = patchFieldList(t.volatile[override.Type], override.AddVolatile, override.RemoveVolatile)
		t.writeOnly[override.Type] = patchFieldList(t.writeOnly[override.Type], override.AddWriteOnly, override.RemoveWriteOnly)
		if len(override.Identifiers) > 0 {
			t.identifiers[override.Type] = override.Identifiers
		}
		if override.Display != "" {
			t.display[override.Type] = override.Display
		}
	}
	return nil
}

// ApplyFieldOverrides merges the override entries into the field tables in
// use. The tables change in one step, and only when all entries are valid.
func ApplyFieldOverrides(overrides []FieldOverride) error {
	current := currentKnowledge().ownCopy()
	tables := fieldTables{current.identifiers, current.display, current.volatile, current.writeOnly, current.sortKeys, current.nameFields}
	if err := tables.apply(overrides); err != nil {
		return err
	}
	tables.publish()
	return nil
}

func patchFieldList(current, add, remove []string) []string {
	seen := make(map[string]struct{})
	for _, f := range current {
		seen[f] = struct{}{}
	}
	for _, f := range add {
		seen[f] = struct{}{}
	}
	for _, f := range remove {
		delete(seen, f)
	}
	result := make([]string, 0, len(seen))
	for f := range seen {
		result = append(result, f)
	}
	sort.Strings(result)
	return result
}

// InstallDefaultFieldOverrides loads field overrides from the directory
// containing the spec. It is safe to call when no override file exists.
// Each install starts from the built-in values: the overrides of an earlier
// install do not stay. The tables in use change in one step at the end.
func InstallDefaultFieldOverrides(specPath string) error {
	specDir := filepath.Dir(specPath)
	overridePath := filepath.Join(specDir, "field-overrides.yaml")

	tables := fieldTables{
		identifiers: maps.Clone(builtinIdentifierFields),
		display:     maps.Clone(builtinDisplayFields),
		volatile:    maps.Clone(builtinVolatileFields),
		writeOnly:   maps.Clone(builtinWriteOnlyFields),
		sortKeys:    builtinListSortKeys,
		nameFields:  builtinNameFields,
	}

	file, err := loadFieldOverridesFile(overridePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			tables.publish()
			return nil
		}
		return err
	}

	if err := tables.apply(file.Overrides); err != nil {
		return err
	}
	if len(file.SortKeys) > 0 {
		tables.sortKeys = file.SortKeys
	}
	if len(file.NameFields) > 0 {
		tables.nameFields = file.NameFields
	}
	tables.publish()
	return nil
}

// fieldSets returns the field lists of a table as sets.
func fieldSets(table map[string][]string) map[string]map[string]struct{} {
	result := make(map[string]map[string]struct{})
	for resourceType, fields := range table {
		set := make(map[string]struct{}, len(fields))
		for _, f := range fields {
			set[f] = struct{}{}
		}
		result[resourceType] = set
	}
	return result
}

// RealmParam returns the name that the spec gives the realm placeholder: the
// placeholder of RealmPath.
func (s *Spec) RealmParam() string {
	segment := s.RealmPath()[strings.LastIndex(s.RealmPath(), "/")+1:]
	if !isPathPlaceholderSegment(segment) {
		return "realm"
	}
	return segment[1 : len(segment)-1]
}

// RealmPath returns the item path of a realm: the leading part, up to and
// including the first placeholder, that most operations of the spec share. It
// is the prefix of all realm-scoped paths. The path is derived one time for
// each Spec. It is empty when the spec has no path with a placeholder.
func (s *Spec) RealmPath() string {
	if s == nil {
		return ""
	}
	s.cache.realmPathOnce.Do(func() {
		counts := make(map[string]int)
		s.ForEachOperation(func(path, _ string, _ *v3.Operation, _ *v3.PathItem) {
			parts := strings.Split(path, "/")
			if i := slices.IndexFunc(parts, isPathPlaceholderSegment); i >= 0 {
				counts[strings.Join(parts[:i+1], "/")]++
			}
		})
		for prefix, count := range counts {
			best := s.cache.realmPath
			if count > counts[best] || (count == counts[best] && prefix < best) {
				s.cache.realmPath = prefix
			}
		}
	})
	return s.cache.realmPath
}

// RealmCollectionPath returns the path of the realm collection: RealmPath
// without the realm placeholder.
func (s *Spec) RealmCollectionPath() string {
	return s.RealmPath()[:max(strings.LastIndex(s.RealmPath(), "/"), 0)]
}

// RootType returns the type that the realm placeholder of the spec addresses:
// the type that all realm-scoped types are below.
func (s *Spec) RootType() string {
	placeholders, _ := s.PlaceholderToResourceType()
	return placeholders[s.RealmParam()]
}

// RootResource returns the resource of the root type with the given name.
func (s *Spec) RootResource(name string) Resource {
	return Resource{Type: s.RootType(), Realm: name, Data: map[string]interface{}{s.rootNameField(): name}}
}

// rootNameField returns the field that holds the name of a root object, and
// the name of its root in the data of an other object.
func (s *Spec) rootNameField() string {
	if fields := s.k().identifiers[s.RootType()]; len(fields) > 0 {
		return fields[0]
	}
	return s.RealmParam()
}

// PlaceholderToResourceType maps path-parameter placeholders to their resource
// types. The type comes from the position of the placeholder in the path, not
// from its name: the item GET at the placeholder, then the collection GET
// right before it, then the type that the same collection segment has at other
// positions, then the singular of the segment. A name that the spec uses at
// positions of different types gets the type of more than half of them, or
// no type. The map is shared by all calls: do not change it.
func (s *Spec) PlaceholderToResourceType() (map[string]string, error) {
	byName, _, err := s.placeholderTypes()
	return byName, err
}

// placeholderTypes returns the type of each placeholder name, and for each
// path the type of the placeholder at each segment index. The maps are derived
// one time for each Spec and shared by all calls: do not change them.
func (s *Spec) placeholderTypes() (map[string]string, map[string]map[int]string, error) {
	if s == nil {
		return nil, nil, internal.ErrSpecNotInitialized
	}
	c := &s.cache
	c.placeholdersOnce.Do(func() { c.placeholderByName, c.placeholderByPath, c.placeholdersErr = s.derivePlaceholderTypes() })
	return c.placeholderByName, c.placeholderByPath, c.placeholdersErr
}

func (s *Spec) derivePlaceholderTypes() (map[string]string, map[string]map[int]string, error) {
	contracts, err := s.ResourceContracts()
	if err != nil {
		return nil, nil, err
	}

	type getResponse struct {
		resourceType string
		array        bool
	}
	gets := make(map[string]getResponse)
	pathSet := make(map[string]struct{})
	s.ForEachOperation(func(path, method string, op *v3.Operation, _ *v3.PathItem) {
		pathSet[path] = struct{}{}
		if method == http.MethodGet {
			resourceType, array := responseResourceType(op)
			gets[path] = getResponse{resourceType, array}
		}
	})

	direct := func(parts []string, i int) string {
		if item, ok := gets[strings.Join(parts[:i+1], "/")]; ok && !item.array && item.resourceType != "" {
			return item.resourceType
		}
		if collection, ok := gets[strings.Join(parts[:i], "/")]; ok && collection.array {
			return collection.resourceType
		}
		return ""
	}
	vote := func(votes map[string]map[string]int, key, resourceType string) {
		if votes[key] == nil {
			votes[key] = make(map[string]int)
		}
		votes[key][resourceType]++
	}
	winner := func(votes map[string]int) string {
		best := ""
		for resourceType, count := range votes {
			if count > votes[best] || (count == votes[best] && resourceType < best) {
				best = resourceType
			}
		}
		return best
	}

	segmentVotes := make(map[string]map[string]int)
	for path := range pathSet {
		parts := strings.Split(path, "/")
		for i, part := range parts {
			if i == 0 || !isPathPlaceholderSegment(part) {
				continue
			}
			if resourceType := direct(parts, i); resourceType != "" {
				vote(segmentVotes, parts[i-1], resourceType)
			}
		}
	}
	nameVotes := make(map[string]map[string]int)
	byPath := make(map[string]map[int]string, len(pathSet))
	for path := range pathSet {
		byPath[path] = make(map[int]string)
		parts := strings.Split(path, "/")
		for i, part := range parts {
			if i == 0 || !isPathPlaceholderSegment(part) {
				continue
			}
			resourceType := direct(parts, i)
			if resourceType == "" {
				resourceType = winner(segmentVotes[parts[i-1]])
			}
			if resourceType == "" {
				if _, ok := contracts[singularOf(parts[i-1])]; ok {
					resourceType = singularOf(parts[i-1])
				}
			}
			if resourceType != "" {
				byPath[path][i] = resourceType
				vote(nameVotes, part[1:len(part)-1], resourceType)
			}
		}
	}

	byName := make(map[string]string, len(nameVotes))
	for name, votes := range nameVotes {
		total := 0
		for _, count := range votes {
			total += count
		}
		// A name with no majority type (for example {id}) stays untyped: a
		// guess would give a wrong parent type to most of its paths.
		if resourceType := winner(votes); votes[resourceType]*2 > total {
			byName[name] = resourceType
		}
	}
	return byName, byPath, nil
}

// responseResourceType returns the resource type of the named schema that an
// operation answers with, and whether the answer is an array of that schema.
func responseResourceType(operation *v3.Operation) (string, bool) {
	if operation == nil || operation.Responses == nil {
		return "", false
	}
	for pair := operation.Responses.Codes.First(); pair != nil; pair = pair.Next() {
		response := pair.Value()
		if response == nil || response.Content == nil {
			continue
		}
		media := firstJSONMedia(response.Content)
		if media == nil || media.Schema == nil {
			continue
		}
		if name := schemaNameFromProxy(media.Schema); name != "" {
			return normalizeSchemaResourceType(name), false
		}
		schema, err := media.Schema.BuildSchema()
		if err == nil && schema != nil && schema.Items != nil && schema.Items.IsA() && schema.Items.A != nil {
			return normalizeSchemaResourceType(schemaNameFromProxy(schema.Items.A)), true
		}
	}
	return "", false
}

// ResourceIdentities derives identity metadata for every discovered resource
// type. The map is derived one time for each Spec and shared by all calls: do
// not change it.
func (s *Spec) ResourceIdentities() (map[string]ResourceIdentity, error) {
	if s == nil {
		return nil, internal.ErrSpecNotInitialized
	}
	s.cache.identitiesOnce.Do(func() { s.cache.identities, s.cache.identitiesErr = s.deriveResourceIdentities() })
	return s.cache.identities, s.cache.identitiesErr
}

func (s *Spec) deriveResourceIdentities() (map[string]ResourceIdentity, error) {
	contracts, err := s.ResourceContracts()
	if err != nil {
		return nil, err
	}
	placeholders, err := s.PlaceholderToResourceType()
	if err != nil {
		return nil, err
	}
	identities := make(map[string]ResourceIdentity)
	for resourceType, contract := range contracts {
		idParam, primaryKey, fields := s.inferIdentity(resourceType, contract, placeholders)
		display := s.k().display[resourceType]
		if display == "" {
			display = primaryKey
		}
		identities[resourceType] = ResourceIdentity{
			Type:             resourceType,
			IDParam:          idParam,
			PrimaryKey:       primaryKey,
			IdentifierFields: fields,
			DisplayField:     display,
		}
	}
	return identities, nil
}

func (s *Spec) inferIdentity(resourceType string, contract ResourceContract, placeholders map[string]string) (idParam, primaryKey string, fields []string) {
	idParam = ""
	primaryKey = "id"
	fields = []string{"id"}

	// Use the single GET that the resolver selects, so the identifier is the
	// value that a fetch of this type sends.
	resolver := &Resolver{spec: s, contracts: map[string]ResourceContract{resourceType: contract}}
	if single, err := resolver.ResolveResourceOperation(resourceType, "", http.MethodGet, OperationSingle); err == nil && !isCollectionEndpoint(single.Path) {
		idParam = primaryIdentifierParam(single.Path, s.RealmParam())
		if last := lastPlaceholderName(strings.Split(single.Path, "/")); idParam == "" && last == s.RealmParam() {
			// GET /admin/realms/{realm}: {realm} addresses the realm itself,
			// where primaryIdentifierParam skips it as every other type's anchor.
			idParam = last
		}
	}
	if idParam == "" {
		if op, ok := contract.Operations[http.MethodGet]; ok && !isCollectionEndpoint(op.Path) {
			idParam = primaryIdentifierParam(op.Path, s.RealmParam())
		}
	}
	if idParam == "" {
		if op, ok := contract.Operations[http.MethodPost]; ok {
			idParam = primaryIdentifierParam(op.Path, s.RealmParam())
		}
	}

	if resourceType != placeholders[s.RealmParam()] && idParam == s.RealmParam() {
		idParam = "" // the realm placeholder is the anchor of the type, not its identifier
	}

	// The identifier table applies only when the placeholder addresses the type
	// itself: a type below a client must not get the fields of the client.
	if candidateFields, ok := s.k().identifiers[resourceType]; ok && placeholders[idParam] == resourceType {
		fields = candidateFields
		primaryKey = candidateFields[0]
	} else if idParam != "" {
		// The type has no hint: the schema properties that can name an object
		// are identifier candidates too, so a lookup by name finds it.
		fields = []string{idParam, "id"}
		primaryKey = idParam
		for _, candidate := range inferIdentifierFieldsFromSchema(contract.Schema, s.k().nameFields) {
			if !slices.Contains(fields, candidate) {
				fields = append(fields, candidate)
			}
		}
	} else {
		fields = inferIdentifierFieldsFromSchema(contract.Schema, s.k().nameFields)
		if len(fields) > 0 {
			primaryKey = fields[0]
		}
	}

	if preferredDisplay := s.k().display[resourceType]; preferredDisplay != "" {
		primaryKey = preferredDisplay
	}

	return idParam, primaryKey, fields
}

func inferIdentifierFieldsFromSchema(proxy *base.SchemaProxy, nameFields []string) []string {
	if proxy == nil {
		return []string{"id"}
	}
	schema, err := proxy.BuildSchema()
	if err != nil {
		return []string{"id"}
	}
	required := schema.Required
	var candidates []string
	for _, key := range slices.Concat([]string{"id"}, nameFields) {
		if slices.Contains(required, key) || schemaPropertyExists(schema, key) {
			candidates = append(candidates, key)
		}
	}
	if len(candidates) == 0 {
		return []string{"id"}
	}
	return candidates
}

// VolatileFields returns server-managed fields that should be stripped before applying or comparing.
func (s *Spec) VolatileFields(resourceType string) ([]string, error) {
	if s == nil {
		return nil, internal.ErrSpecNotInitialized
	}
	fields := map[string]struct{}{}
	for _, f := range s.k().volatile[resourceType] {
		fields[f] = struct{}{}
	}
	contracts, err := s.ResourceContracts()
	if err != nil {
		return nil, err
	}
	contract, ok := contracts[resourceType]
	if !ok {
		return sortedStringSet(fields), nil
	}
	for _, f := range schemaReadOnlyFields(contract.Schema) {
		fields[f] = struct{}{}
	}
	return sortedStringSet(fields), nil
}

// WriteOnlyFields returns fields that should never be exposed in fetched output.
func (s *Spec) WriteOnlyFields(resourceType string) ([]string, error) {
	if s == nil {
		return nil, internal.ErrSpecNotInitialized
	}
	fields := map[string]struct{}{}
	for _, f := range s.k().writeOnly[resourceType] {
		fields[f] = struct{}{}
	}
	contracts, err := s.ResourceContracts()
	if err != nil {
		return nil, err
	}
	contract, ok := contracts[resourceType]
	if !ok {
		return sortedStringSet(fields), nil
	}
	for _, f := range schemaWriteOnlyFields(contract.Schema) {
		fields[f] = struct{}{}
	}
	return sortedStringSet(fields), nil
}

// IdentifierOf returns the best identifier value for a resource using its identity model.
func IdentifierOf(resource Resource, identity ResourceIdentity) string {
	return firstStringField(resource.Data, identity.IdentifierFields)
}

// NameOf returns the human-readable name for a resource.
func NameOf(resource Resource, identity ResourceIdentity) string {
	if identity.DisplayField != "" {
		if v := stringField(resource.Data, identity.DisplayField); v != "" {
			return v
		}
	}
	return firstStringField(resource.Data, slices.Concat(currentKnowledge().nameFields, []string{"id"}))
}

// DisplayNameOf returns a display name, falling back to the identifier.
func DisplayNameOf(resource Resource, identity ResourceIdentity) string {
	if name := NameOf(resource, identity); name != "" {
		return name
	}
	return IdentifierOf(resource, identity)
}

func singularOf(s string) string {
	if strings.HasSuffix(s, "ies") && len(s) > 3 {
		return s[:len(s)-3] + "y"
	}
	s = strings.TrimSuffix(s, "s")
	return s
}

func schemaPropertyExists(schema *base.Schema, key string) bool {
	if schema == nil || schema.Properties == nil {
		return false
	}
	for pair := schema.Properties.First(); pair != nil; pair = pair.Next() {
		if pair.Key() == key {
			return true
		}
	}
	return false
}

func schemaReadOnlyFields(proxy *base.SchemaProxy) []string {
	schema, err := proxy.BuildSchema()
	if err != nil || schema == nil { // a type without a schema has a nil proxy
		return nil
	}
	var fields []string
	if schema.Properties != nil {
		for pair := schema.Properties.First(); pair != nil; pair = pair.Next() {
			prop, err := pair.Value().BuildSchema()
			if err != nil {
				continue
			}
			if prop.ReadOnly != nil && *prop.ReadOnly {
				fields = append(fields, pair.Key())
			}
		}
	}
	return fields
}

func schemaWriteOnlyFields(proxy *base.SchemaProxy) []string {
	schema, err := proxy.BuildSchema()
	if err != nil || schema == nil { // a type without a schema has a nil proxy
		return nil
	}
	var fields []string
	if schema.Properties != nil {
		for pair := schema.Properties.First(); pair != nil; pair = pair.Next() {
			prop, err := pair.Value().BuildSchema()
			if err != nil {
				continue
			}
			if prop.WriteOnly != nil && *prop.WriteOnly {
				fields = append(fields, pair.Key())
			}
		}
	}
	return fields
}

func sortedStringSet(set map[string]struct{}) []string {
	result := make([]string, 0, len(set))
	for k := range set {
		result = append(result, k)
	}
	sort.Strings(result)
	return result
}

func stringField(data map[string]interface{}, key string) string {
	if data == nil {
		return ""
	}
	if s, ok := data[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func firstStringField(data map[string]interface{}, keys []string) string {
	for _, key := range keys {
		if v := stringField(data, key); v != "" {
			return v
		}
	}
	return ""
}
