package kcapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
)

// The roles of a field rule.
const (
	// FieldRuleReference: Field of Type holds the name of an object of type
	// Target, or its id when ByID is set.
	FieldRuleReference = "reference"
	// FieldRuleDeferred: Field of Type names an object of type Target that does
	// not exist when the Type object is created; the field is sent later.
	FieldRuleDeferred = "deferred"
	// FieldRuleOwnedParent: an object of Type that has When set to true owns one
	// object of type Target. The collection of Target does not list it; a GET
	// on Path reads it.
	FieldRuleOwnedParent = "owned-parent"
	// FieldRuleOwner: an object of Type that has When set to true is owned by
	// an object of type Target. Field holds the id of the owner. A manifest
	// writes the name of the owner in NameField.
	FieldRuleOwner = "owner"
	// FieldRuleParentAddress: Path and the paths below it address the parent of
	// type Type, at the last placeholder of Path, by its Field.
	FieldRuleParentAddress = "parent-address"
	// FieldRuleIDAlias: Type writes its id in Field.
	FieldRuleIDAlias = "id-alias"
	// FieldRuleUnordered: Field of Type is a set. Keycloak does not keep the
	// order of its items, so the order is not a difference in an apply.
	FieldRuleUnordered = "unordered"
	// FieldRuleNotPortable: the value under Key in the map Field of Type is
	// correct only in the realm that it came from. An apply does not send it.
	FieldRuleNotPortable = "not-portable"
	// FieldRuleFullRepresentation: the list of Type leaves out data in its
	// brief form. A fetch always asks for the full form.
	FieldRuleFullRepresentation = "full-representation"
	// FieldRuleOmitOnCreate: the server gives Field of Type. A create request
	// does not send it.
	FieldRuleOmitOnCreate = "omit-on-create"
	// FieldRuleMerged: Field of Type is a map that the server merges with its
	// own keys. A key that only the server has is not a difference.
	FieldRuleMerged = "merged"
	// FieldRuleServerDefault: the server adds Key, with its zero value, to
	// each object in Field of Type. A Key that only the server has, with a
	// zero value, is not a difference.
	FieldRuleServerDefault = "server-default"
)

var fieldRuleRoles = []string{FieldRuleReference, FieldRuleDeferred, FieldRuleOwnedParent, FieldRuleOwner, FieldRuleParentAddress, FieldRuleIDAlias, FieldRuleUnordered, FieldRuleNotPortable, FieldRuleFullRepresentation, FieldRuleOmitOnCreate, FieldRuleMerged, FieldRuleServerDefault}

// The roles of a query parameter rule. A rule gives the name of the query
// parameter that has the role in Keycloak; the spec does not say which
// parameter pages or filters (ADR 0005). The queryParams map of
// relationship-overrides.yaml changes a name; an empty name disables the rule.
const (
	QueryParamPageOffset         = "page-offset"
	QueryParamPageSize           = "page-size"
	QueryParamSearch             = "search"
	QueryParamExactMatch         = "exact-match"
	QueryParamFullRepresentation = "full-representation"
)

func defaultQueryParams() map[string]string {
	return map[string]string{
		QueryParamPageOffset:         "first",
		QueryParamPageSize:           "max",
		QueryParamSearch:             "search",
		QueryParamExactMatch:         "exact",
		QueryParamFullRepresentation: "briefRepresentation",
	}
}

// ApplyQueryParamOverrides changes the query parameter names of the registry.
// The key is the role, the value is the name; an empty name disables the rule.
func ApplyQueryParamOverrides(r *Registry, overrides map[string]string) error {
	for role, name := range overrides {
		if _, ok := defaultQueryParams()[role]; !ok {
			return fmt.Errorf("query parameter override has unknown role %q", role)
		}
		if r.queryParams == nil {
			r.queryParams = make(map[string]string)
		}
		r.queryParams[role] = name
	}
	return nil
}

// QueryParamName returns the name of the query parameter that has the given
// role (QueryParamPageSize and the others). It returns "" when the registry
// has no rule for the role or no operation of the spec declares the
// parameter. An operation gets the parameter only when it declares it.
func (s *Spec) QueryParamName(role string) string {
	if s == nil {
		return ""
	}
	s.cache.queryParamsOnce.Do(func() {
		s.cache.queryParams = make(map[string]struct{})
		s.ForEachOperation(func(_, _ string, operation *v3.Operation, item *v3.PathItem) {
			for _, parameter := range slices.Concat(item.Parameters, operation.Parameters) {
				if parameter != nil && parameter.In == "query" {
					s.cache.queryParams[parameter.Name] = struct{}{}
				}
			}
		})
	})
	name := s.k().registry.queryParams[role]
	if _, ok := s.cache.queryParams[name]; !ok {
		return ""
	}
	return name
}

// FieldRule is Keycloak knowledge about a field that the spec does not model
// (ADR 0005, docs/keycloak-admin.md). The rules are in the relationship
// registry. A rule is in use only when the supplied spec agrees with it: the
// schema of Type has Field and When, the spec has the type Target, and the
// spec has Path. The fieldRules list of relationship-overrides.yaml adds,
// changes and disables rules.
type FieldRule struct {
	Role   string `yaml:"role"`
	Type   string `yaml:"type"`
	Field  string `yaml:"field,omitempty"`
	Key    string `yaml:"key,omitempty"`
	Target string `yaml:"target,omitempty"`
	ByID   bool   `yaml:"byId,omitempty"`
	// MapValues: Field is a map, and each value of the map is the reference.
	MapValues bool   `yaml:"mapValues,omitempty"`
	When      string `yaml:"when,omitempty"`
	NameField string `yaml:"nameField,omitempty"`
	Path      string `yaml:"path,omitempty"`
	Disabled  bool   `yaml:"disabled,omitempty"`
}

// sameRule reports whether two rules are the same entry of the registry.
func (rule FieldRule) sameRule(other FieldRule) bool {
	return rule.Role == other.Role && rule.Type == other.Type && rule.Field == other.Field && rule.Key == other.Key &&
		readPathKey(rule.Path) == readPathKey(other.Path)
}

func defaultFieldRules() []FieldRule {
	rules := []FieldRule{
		{Role: FieldRuleReference, Type: "identityprovider", Field: "firstBrokerLoginFlowAlias", Target: "authenticationflow"},
		{Role: FieldRuleReference, Type: "identityprovider", Field: "postBrokerLoginFlowAlias", Target: "authenticationflow"},
		{Role: FieldRuleReference, Type: "user", Field: "serviceAccountClientId", Target: "client"},
		{Role: FieldRuleReference, Type: "component", Field: "parentId", Target: "component", ByID: true},
		{Role: FieldRuleReference, Type: "group", Field: "parentId", Target: "group", ByID: true},
		{Role: FieldRuleReference, Type: "authenticationexecution", Field: "parentFlow", Target: "authenticationflow", ByID: true},
		{Role: FieldRuleReference, Type: "authenticationexecutioninfo", Field: "authenticationConfig", Target: "authenticatorconfig", ByID: true},
		// The user of a user federation names the provider component.
		{Role: FieldRuleReference, Type: "user", Field: "federationLink", Target: "component", ByID: true},
		// Each value of the binding overrides of a client is the id of a flow.
		{Role: FieldRuleReference, Type: "client", Field: "authenticationFlowBindingOverrides", Target: "authenticationflow", ByID: true, MapValues: true},
		// The session timeouts of a client must be in the limits of its realm.
		{Role: FieldRuleNotPortable, Type: "client", Field: "attributes", Key: "client.session.idle.timeout"},
		{Role: FieldRuleNotPortable, Type: "client", Field: "attributes", Key: "client.session.max.lifespan"},
		// The brief form of an organization has no attributes.
		{Role: FieldRuleFullRepresentation, Type: "organization"},
		// The server adds its own keys to the attributes of a realm.
		{Role: FieldRuleMerged, Type: "realm", Field: "attributes"},
		// The server keeps its own keys in the attributes of a client
		// (backchannel.logout.*, client.secret.creation.time, realm_client).
		{Role: FieldRuleMerged, Type: "client", Field: "attributes"},
		// The server adds verified=false to each domain of an organization.
		{Role: FieldRuleServerDefault, Type: "organization", Field: "domains", Key: "verified"},
		// The server adds consentRequired=false to each protocol mapper.
		{Role: FieldRuleServerDefault, Type: "client", Field: "protocolMappers", Key: "consentRequired"},
		{Role: FieldRuleServerDefault, Type: "clientscope", Field: "protocolMappers", Key: "consentRequired"},
		{Role: FieldRuleDeferred, Type: "realm", Field: "defaultRole", Target: "role"},
		// The service account user of a client is not in the user list.
		{Role: FieldRuleOwnedParent, Type: "client", When: "serviceAccountsEnabled", Target: "user", Path: "/clients/{client-uuid}/service-account-user"},
		// A client role in a role list payload names its client.
		{Role: FieldRuleOwner, Type: "role", Field: "containerId", When: "clientRole", Target: "client", ByID: true, NameField: "client"},
		// The item GET of the flows addresses a flow by id at the same position.
		{Role: FieldRuleParentAddress, Type: "authenticationflow", Field: "alias", Path: "/authentication/flows/{flowAlias}/executions"},
		{Role: FieldRuleIDAlias, Type: "resource", Field: "_id"},
	}
	for _, field := range []string{"browserFlow", "registrationFlow", "directGrantFlow", "resetCredentialsFlow", "clientAuthenticationFlow", "dockerAuthenticationFlow", "firstBrokerLoginFlow"} {
		rules = append(rules, FieldRule{Role: FieldRuleDeferred, Type: "realm", Field: field, Target: "authenticationflow"})
	}
	for _, resourceType := range []string{"authenticationflow", "client", "group", "realm", "protocolmapper"} {
		rules = append(rules, FieldRule{Role: FieldRuleOmitOnCreate, Type: resourceType, Field: "id"})
	}
	// The fields that Keycloak keeps as a set.
	for _, set := range [][]string{
		{"client", "redirectUris", "webOrigins", "defaultClientScopes", "optionalClientScopes", "protocolMappers"},
		{"clientscope", "protocolMappers"},
		// The values of a component are lists with no order.
		{"component", "config"},
		{"realm", "enabledEventTypes", "eventsListeners", "supportedLocales", "requiredCredentials"},
		{"user", "requiredActions"},
		{"organization", "domains"},
	} {
		for _, field := range set[1:] {
			rules = append(rules, FieldRule{Role: FieldRuleUnordered, Type: set[0], Field: field})
		}
	}
	return rules
}

// FieldRules returns the field rules of the registry. The spec accessors
// (Spec.FieldReferences and the others) return only the rules that agree
// with a spec.
func (r *Registry) FieldRules() []FieldRule {
	return slices.Clone(r.fieldRules)
}

// ApplyFieldRuleOverrides merges override entries into the field rules of the
// registry. An entry with Disabled=true removes the rule with the same role,
// type, field and path; other entries replace that rule or add a new one.
func ApplyFieldRuleOverrides(r *Registry, overrides []FieldRule) error {
	for _, override := range overrides {
		if override.Role == "" {
			return fmt.Errorf("field rule override missing required field 'role'")
		}
		if !slices.Contains(fieldRuleRoles, override.Role) {
			return fmt.Errorf("field rule override has unknown role %q", override.Role)
		}
		if override.Type == "" {
			return fmt.Errorf("field rule override missing required field 'type'")
		}
		r.fieldRules = slices.DeleteFunc(r.fieldRules, override.sameRule)
		if !override.Disabled {
			r.fieldRules = append(r.fieldRules, override)
		}
	}
	return nil
}

// fieldRules returns the rules of the default registry with the given role
// that agree with the spec. Path is the path of the spec, with its parameter
// names.
func (s *Spec) fieldRules(role string) []FieldRule {
	if s == nil {
		return nil
	}
	contracts := s.Resolver().contracts
	var matched []FieldRule
	for _, rule := range s.k().registry.fieldRules {
		source, ok := contracts[rule.Type]
		if rule.Role != role || !ok || source.Schema == nil {
			continue
		}
		schema := source.Schema.Schema()
		if rule.Field != "" && !schemaPropertyExists(schema, rule.Field) {
			continue
		}
		if rule.When != "" && !schemaPropertyExists(schema, rule.When) {
			continue
		}
		if _, ok := contracts[rule.Target]; rule.Target != "" && !ok {
			continue
		}
		if rule.Path != "" {
			if rule.Path, ok = s.pathsByKey()[readPathKey(rule.Path)]; !ok {
				continue
			}
		}
		matched = append(matched, rule)
	}
	return matched
}

// pathsByKey returns the paths of the spec by their literal segments.
func (s *Spec) pathsByKey() map[string]string {
	s.cache.pathKeysOnce.Do(func() {
		s.cache.pathKeys = make(map[string]string)
		s.ForEachOperation(func(path, _ string, _ *v3.Operation, _ *v3.PathItem) {
			s.cache.pathKeys[readPathKey(s.NormalizeRelationshipPath(path))] = path
		})
	})
	return s.cache.pathKeys
}

// FieldReferences returns the fields that hold the name or the id of an
// object of an other type (the flow alias of an identity provider).
func (s *Spec) FieldReferences() []FieldRule {
	return s.fieldRules(FieldRuleReference)
}

// DeferredFields returns the fields of resourceType that name an object that
// does not exist when the resource is created (the flows of a realm).
func (s *Spec) DeferredFields(resourceType string) []string {
	var fields []string
	for _, rule := range s.fieldRules(FieldRuleDeferred) {
		if rule.Type == resourceType {
			fields = append(fields, rule.Field)
		}
	}
	return fields
}

// OwnedParentRules returns the rules for the objects of resourceType that the
// collection of the type does not list: the owner type is Type, the owner has
// the object when its field When is true, and a GET on Path reads the object.
func (s *Spec) OwnedParentRules(resourceType string) []FieldRule {
	var rules []FieldRule
	for _, rule := range s.fieldRules(FieldRuleOwnedParent) {
		if rule.Target == resourceType {
			rules = append(rules, rule)
		}
	}
	return rules
}

// OwnerRule returns the rule that says which object owns an object of
// resourceType (the client of a client role): the owner type is Target, Field
// holds its id, When is the field that is true for an owned object, and
// NameField is the field with the name of the owner in a manifest.
func (s *Spec) OwnerRule(resourceType string) (FieldRule, bool) {
	for _, rule := range s.fieldRules(FieldRuleOwner) {
		if rule.Type == resourceType {
			return rule, true
		}
	}
	return FieldRule{}, false
}

// NotPortableKeys returns, for each map field of resourceType, the keys whose
// values an apply does not send (the session timeouts of a client).
func (s *Spec) NotPortableKeys(resourceType string) map[string][]string {
	keys := make(map[string][]string)
	for _, rule := range s.fieldRules(FieldRuleNotPortable) {
		if rule.Type == resourceType {
			keys[rule.Field] = append(keys[rule.Field], rule.Key)
		}
	}
	return keys
}

// NeedsFullRepresentation reports whether a fetch of the list of resourceType
// must always ask for the full representation.
func (s *Spec) NeedsFullRepresentation(resourceType string) bool {
	return slices.ContainsFunc(s.fieldRules(FieldRuleFullRepresentation), func(rule FieldRule) bool { return rule.Type == resourceType })
}

// OmitOnCreateFields returns the fields of resourceType that a create request
// does not send.
func (s *Spec) OmitOnCreateFields(resourceType string) []string {
	var fields []string
	for _, rule := range s.fieldRules(FieldRuleOmitOnCreate) {
		if rule.Type == resourceType {
			fields = append(fields, rule.Field)
		}
	}
	return fields
}

// ServerDefaultKeys returns, for each field of resourceType, the keys that
// the server adds with a zero value to the objects in the field.
func (s *Spec) ServerDefaultKeys(resourceType string) map[string][]string {
	keys := make(map[string][]string)
	for _, rule := range s.fieldRules(FieldRuleServerDefault) {
		if rule.Type == resourceType {
			keys[rule.Field] = append(keys[rule.Field], rule.Key)
		}
	}
	return keys
}

// MergedFields returns the map fields of resourceType that the server merges
// with its own keys.
func (s *Spec) MergedFields(resourceType string) []string {
	var fields []string
	for _, rule := range s.fieldRules(FieldRuleMerged) {
		if rule.Type == resourceType {
			fields = append(fields, rule.Field)
		}
	}
	return fields
}

// IsRelationshipView reports whether resourceType is a view of a relationship
// and not an object: its collection GET is the read path of a relationship
// kind of the registry (the members of an organization).
func (s *Spec) IsRelationshipView(resourceType string) bool {
	contracts, _ := s.ResourceContracts()
	get, ok := contracts[resourceType].Operations[http.MethodGet]
	if !ok {
		return false
	}
	_, isKind := s.k().registry.ByPath(s.NormalizeRelationshipPath(get.Path))
	return isKind
}

// IDFields returns the fields that can hold the id of an object of
// resourceType: "id", and the other names that the registry gives.
func (s *Spec) IDFields(resourceType string) []string {
	fields := []string{"id"}
	for _, rule := range s.fieldRules(FieldRuleIDAlias) {
		if rule.Type == resourceType {
			fields = append(fields, rule.Field)
		}
	}
	return fields
}

// UnorderedFields returns the fields of resourceType that are a set: the
// order of their items is not a difference.
func (s *Spec) UnorderedFields(resourceType string) []string {
	var fields []string
	for _, rule := range s.fieldRules(FieldRuleUnordered) {
		if rule.Type == resourceType {
			fields = append(fields, rule.Field)
		}
	}
	return fields
}

// ParentAddressField returns the field of the parent that fills the
// placeholder at segment index segment of the spec path (the index in
// strings.Split(path, "/")), when the registry has a rule for it. It returns
// "" when no rule matches. Only the literal segments are compared, so a spec
// with other parameter names gives the same answer.
func (s *Spec) ParentAddressField(path string, segment int) string {
	key := readPathKey(s.NormalizeRelationshipPath(path))
	offset := len(strings.Split(path, "/")) - len(strings.Split(key, "/"))
	for _, rule := range s.fieldRules(FieldRuleParentAddress) {
		ruleKey := readPathKey(s.NormalizeRelationshipPath(rule.Path))
		if key != ruleKey && !strings.HasPrefix(key, ruleKey+"/") {
			continue
		}
		ruleParts := strings.Split(ruleKey, "/")
		for i := len(ruleParts) - 1; i >= 0; i-- {
			if ruleParts[i] == "{}" {
				if offset+i == segment {
					return rule.Field
				}
				break
			}
		}
	}
	return ""
}
