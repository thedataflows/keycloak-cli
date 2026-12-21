package kcapi

import (
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
)

// knowledge is the Keycloak knowledge of the registry for one spec: the
// relationship kinds, the field rules and the field tables. A Spec that is
// loaded from a path has the override files of its directory in it; a Spec
// with no path (bytes, URL) has the built-in values. Each Spec has its own
// knowledge. Nothing changes it after the Spec is made, so reads need no lock.
type knowledge struct {
	registry    *Registry
	deferred    func() []FieldRule
	paramTypes  func(kind string) map[string]string
	identifiers map[string][]string
	display     map[string]string
	volatile    map[string][]string
	writeOnly   map[string][]string
	nameFields  []string
	sortKeys    []string
	volatileFields
	volatileByType map[string]volatileFields
	writeOnlySet   map[string]map[string]struct{}
	builtIns       map[string][]string
	doNotCreate    map[string][]string
}

// noKnowledge is the panic value of a Spec that was not made by a constructor.
const noKnowledge = "kcapi: this Spec has no registry: make a Spec with NewSpec or NewSpecFromBytes"

// k returns the knowledge of the spec. A Spec with no knowledge is a
// programming error: it must not use the tables of an other spec.
func (s *Spec) k() *knowledge {
	if s == nil || s.knowledge == nil {
		panic(noKnowledge)
	}
	return s.knowledge
}

// newKnowledge returns the built-in values of the registry and of the tables.
func newKnowledge() *knowledge {
	k := &knowledge{
		registry:    newDefaultRegistry(),
		identifiers: maps.Clone(defaultIdentifierFields),
		display:     maps.Clone(defaultDisplayFields),
		volatile:    maps.Clone(defaultVolatileFields),
		writeOnly:   maps.Clone(defaultWriteOnlyFields),
		nameFields:  defaultNameFields,
		sortKeys:    defaultListSortKeys,
		builtIns:    maps.Clone(defaultBuiltInResourceNames),
		doNotCreate: maps.Clone(defaultDoNotCreateNames),
	}
	k.seal()
	return k
}

// seal makes the field sets from the field tables.
func (k *knowledge) seal() {
	// Only the untyped JSON helpers need the union of all field names.
	k.volatileFields = volatileFieldSet(nil)
	k.volatileByType = make(map[string]volatileFields, len(k.volatile))
	for kind, fields := range k.volatile {
		k.volatileByType[kind] = volatileFieldSet(fields)
		maps.Copy(k.volatileFields, k.volatileByType[kind])
	}
	k.volatileByType[""] = volatileFieldSet([]string{"id"})
	k.writeOnlySet = fieldSets(k.writeOnly)
}

// loadKnowledge returns the built-in values with the override files of the
// directory of the spec file. A file that is not there changes nothing.
func loadKnowledge(specPath string) (*knowledge, error) {
	dir := filepath.Dir(specPath)
	k := newKnowledge()
	if err := k.registry.loadOverrides(filepath.Join(dir, "relationship-overrides.yaml")); err != nil {
		return nil, fmt.Errorf("load relationship overrides: %w", err)
	}
	if err := k.loadFieldOverrides(filepath.Join(dir, "field-overrides.yaml")); err != nil {
		return nil, fmt.Errorf("load field overrides: %w", err)
	}
	if err := k.loadBuiltInResources(filepath.Join(dir, "built-in-resources.yaml")); err != nil {
		return nil, fmt.Errorf("load built-in resources: %w", err)
	}
	k.seal()
	return k, nil
}

// bind gives the spec its knowledge, and gives the registry the values that
// come from the spec.
func (s *Spec) bind(k *knowledge) {
	s.knowledge = k
	// The lines below read the spec with the registry that is now in place.
	k.registry.pathPrefix = s.RealmCollectionPath() + "/"
	k.registry.rootType = s.RootType()
	k.paramTypes = k.registry.bindRelationships(s)
	k.deferred = sync.OnceValue(func() []FieldRule { return s.fieldRules(FieldRuleDeferred) })
}

// SameVersion reports whether both specs loaded the same OpenAPI bytes
// and have the same effective override tables, regardless of source path.
func (s *Spec) SameVersion(other *Spec) bool {
	if s == nil || other == nil || s.internal == nil || other.internal == nil {
		return false
	}
	if s == other {
		return true
	}
	if s.internal.Digest != other.internal.Digest {
		return false
	}
	a, b := s.knowledge, other.knowledge
	if !reflect.DeepEqual(a.registry, b.registry) {
		return false
	}
	// An empty spec retains hints for enabled kinds outside the bound registry.
	if len(a.registry.kinds) == 0 {
		for _, kind := range defaultRelationshipKinds() {
			if !maps.Equal(a.paramTypes(kind.Name), b.paramTypes(kind.Name)) {
				return false
			}
		}
	}
	return reflect.DeepEqual(a.identifiers, b.identifiers) && maps.Equal(a.display, b.display) &&
		reflect.DeepEqual(a.volatile, b.volatile) && reflect.DeepEqual(a.writeOnly, b.writeOnly) &&
		slices.Equal(a.nameFields, b.nameFields) && slices.Equal(a.sortKeys, b.sortKeys) &&
		reflect.DeepEqual(a.builtIns, b.builtIns) && reflect.DeepEqual(a.doNotCreate, b.doNotCreate)
}

// Registry returns the relationship registry of the spec.
func (s *Spec) Registry() *Registry { return s.k().registry }

// RelationshipParamTypes returns the resource type of each path parameter of
// a relationship kind, under the parameter names of the spec.
func (s *Spec) RelationshipParamTypes(kind string) map[string]string {
	return s.k().paramTypes(kind)
}

// IsBuiltIn reports whether Keycloak makes the resource in each realm (the
// built-in table of the registry).
func (s *Spec) IsBuiltIn(resource Resource) bool {
	k := s.k()
	return k.matchesName(k.builtIns[resource.Type], resource)
}

// CloneResource removes volatile and write-only fields from a copy, not
// user attributes or client IDs. Configuration can contain write-only
// fields. Each list keeps its order. A resource whose id is in
// preserveIDs keeps its id, so that apply can map the references to it.
func (s *Spec) CloneResource(resource Resource, preserveIDs map[string]struct{}) Resource {
	return s.k().cloneResource(resource, preserveIDs, s.rootNameField())
}

// StripVolatileFields is CloneResource with no id to keep.
func (s *Spec) StripVolatileFields(resource Resource) Resource {
	return s.k().cloneResource(resource, nil, s.rootNameField())
}

// NormalizeValueForRoundTrip returns a copy of a parsed JSON value for a
// compare: each list of named objects is sorted by its sort key, and the
// volatile fields are removed when stripVolatile is set.
func (s *Spec) NormalizeValueForRoundTrip(value interface{}, stripVolatile bool) interface{} {
	var fields volatileFields
	if stripVolatile {
		fields = s.k().volatileFields
	}
	return s.k().normalizeValue(value, fields, true)
}

// WithoutVolatileFields returns a copy of a parsed JSON value with no
// volatile field. Each list keeps its order: an update writes the order.
func (s *Spec) WithoutVolatileFields(value interface{}) interface{} {
	return s.k().normalizeValue(value, s.k().volatileFields, false)
}

// WithoutVolatileFieldsFor applies the volatile rules for this type but keeps
// explicit write-only values, which may require an update.
func (s *Spec) WithoutVolatileFieldsFor(resourceType string, data map[string]interface{}) map[string]interface{} {
	return s.k().normalizeMap(data, s.k().volatileFor(resourceType), false, resourceType)
}

// IdentifierOf returns the route key or the first identifier field from the
// identity table. A type with no entry uses "id".
func (s *Spec) IdentifierOf(resource Resource) string { return s.k().identifierOf(resource) }

// NameOf returns the route key, the display field of the type or the first
// available name field.
func (s *Spec) NameOf(resource Resource) string { return s.k().nameOf(resource) }

// DisplayNameOf returns the route key, the first available name field or the ID.
func (s *Spec) DisplayNameOf(resource Resource) string { return s.k().displayNameOf(resource) }

func (k *knowledge) identifierOf(r Resource) string {
	if r.Key != "" {
		return r.Key
	}
	if fields, ok := k.identifiers[r.Type]; ok {
		return rawFirstStringField(r.Data, fields)
	}
	return rawStringField(r.Data, "id")
}

func (k *knowledge) nameOf(r Resource) string {
	if r.Key != "" {
		return r.Key
	}
	if name := rawStringField(r.Data, k.display[r.Type]); name != "" {
		return name
	}
	return rawFirstStringField(r.Data, k.nameFields)
}

func (k *knowledge) displayNameOf(r Resource) string {
	if r.Key != "" {
		return r.Key
	}
	if name := rawFirstStringField(r.Data, k.nameFields); name != "" {
		return name
	}
	return rawStringField(r.Data, "id")
}

func (k *knowledge) matchesName(names []string, resource Resource) bool {
	name := strings.TrimSpace(k.nameOf(resource))
	if name == "" {
		name = firstStringField(resource.Data, k.nameFields)
	}
	for _, candidate := range names {
		if matchSimplePattern(name, candidate) {
			return true
		}
	}
	return false
}

// cloneResource makes the clone. realmField is the data field that holds the
// name of the realm of a resource (Spec.rootNameField).
func (k *knowledge) cloneResource(resource Resource, preserveIDs map[string]struct{}, realmField string) Resource {
	clone := resource
	clone.Realm = strings.TrimSpace(resource.Realm)
	if resource.Key != "" {
		// The path identifies this map. All entries, including id, are user data.
		clone.Data = maps.Clone(resource.Data)
		return clone
	}
	clone.Data = k.normalizeMap(resource.Data, k.volatileFor(resource.Type), false, resource.Type)
	if clone.Realm == "" {
		clone.Realm = rawStringField(clone.Data, realmField)
	}
	if clone.Data != nil {
		if fields, ok := k.writeOnlySet[clone.Type]; ok {
			deleteWriteOnlyFields(clone.Data, fields)
		}
		if preserveIDs != nil {
			if id := rawStringField(resource.Data, "id"); id != "" {
				if _, ok := preserveIDs[id]; ok {
					clone.Data["id"] = id
				}
			}
		}
	}
	return clone
}

func (k *knowledge) normalizeMap(values map[string]interface{}, fields volatileFields, sortLists bool, resourceType string) map[string]interface{} {
	if len(values) == 0 {
		return nil
	}

	result := make(map[string]interface{}, len(values))
	for key, value := range values {
		if fields != nil && fields.isVolatile(key) {
			continue
		}
		nested := fields
		if isUserDataMap(key) {
			nested = nil
		} else if _, object := value.(map[string]interface{}); object && resourceType != "" {
			// An embedded deferred object has its own server-managed fields.
			for _, rule := range k.deferred() {
				if rule.Type == resourceType && rule.Field == key {
					nested = k.volatileFor(rule.Target)
					break
				}
			}
		}
		result[key] = k.normalizeValue(value, nested, sortLists)
	}
	return result
}

func (k *knowledge) normalizeValue(value interface{}, fields volatileFields, sortLists bool) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		return k.normalizeMap(typed, fields, sortLists, "")
	case []interface{}:
		normalized := make([]interface{}, len(typed))
		canSort := sortLists
		for idx, item := range typed {
			normalized[idx] = k.normalizeValue(item, fields, sortLists)
			if _, ok := k.sortIdentity(normalized[idx]); !ok {
				canSort = false
			}
		}
		if canSort {
			// The key is read from the element: the sort moves the elements.
			sort.SliceStable(normalized, func(left, right int) bool {
				leftKey, _ := k.sortIdentity(normalized[left])
				rightKey, _ := k.sortIdentity(normalized[right])
				return leftKey < rightKey
			})
		}
		return normalized
	default:
		return value
	}
}

func (k *knowledge) sortIdentity(value interface{}) (string, bool) {
	mapped, ok := value.(map[string]interface{})
	if !ok {
		return "", false
	}
	for _, key := range k.sortKeys {
		if s, ok := mapped[key].(string); ok && strings.TrimSpace(s) != "" {
			return key + ":" + strings.TrimSpace(s), true
		}
	}
	return "", false
}
