package kcapi

import (
	"maps"
	"sort"
	"strings"
	"sync"
)

// knowledge is the Keycloak knowledge of the registry for one spec: the
// relationship kinds, the field rules and the field tables, with the
// override files of the directory of the spec. A Spec that is loaded from a
// path has its own knowledge, and no later load changes it. A Spec with no
// path (bytes, URL) and the package-level functions use the knowledge of the
// last load.
type knowledge struct {
	registry     *Registry
	paramTypes   func(kind string) map[string]string
	identifiers  map[string][]string
	display      map[string]string
	volatile     map[string][]string
	writeOnly    map[string][]string
	nameFields   []string
	sortKeys     []string
	volatileSet  map[string]struct{}
	writeOnlySet map[string]map[string]struct{}
	builtIns     map[string][]string
	doNotCreate  map[string][]string
	// builtInsInstalled is false before the first install of the built-in table.
	builtInsInstalled bool
}

// installMu makes a load of the override files and the copy for its Spec one step.
var installMu sync.Mutex

// knowledgeMu guards the package variables of the knowledge of the last load.
// An install builds its tables aside and publishes them under the lock; it
// never changes a published table in place. A reader takes the tables with
// currentKnowledge and reads them with no lock.
var knowledgeMu sync.RWMutex

// publish runs assign, which sets package variables of the knowledge, under the lock.
func publish(assign func()) {
	knowledgeMu.Lock()
	defer knowledgeMu.Unlock()
	assign()
}

// lastSpec is the spec of the last load from a path.
var lastSpec *Spec

// builtInSpec is a spec with no path: the DefaultSpec before a load.
var builtInSpec = sync.OnceValue(func() *Spec {
	spec, err := NewSpecFromBytes([]byte(`{"openapi":"3.0.3","info":{"title":"none","version":"0"},"paths":{}}`))
	if err != nil {
		panic(err) // the document is a constant
	}
	return spec
})

// DefaultSpec returns the spec of the last load from a path (NewRuntimeClient
// with a spec path, New with SpecSource.Path). It is for a function that has
// no Spec of its own. Before a load it returns a spec with no path, with the
// built-in tables of the registry.
func DefaultSpec() *Spec {
	knowledgeMu.RLock()
	defer knowledgeMu.RUnlock()
	if lastSpec == nil {
		return builtInSpec()
	}
	return lastSpec
}

// currentKnowledge returns the knowledge of the last load. It shares the
// tables with the package variables.
func currentKnowledge() *knowledge {
	knowledgeMu.RLock()
	defer knowledgeMu.RUnlock()
	return &knowledge{
		registry:     defaultRelationshipRegistry,
		paramTypes:   relationshipParamTypes,
		identifiers:  defaultIdentifierFields,
		display:      defaultDisplayFields,
		volatile:     defaultVolatileFields,
		writeOnly:    defaultWriteOnlyFields,
		nameFields:   nameFields,
		sortKeys:     listSortKeys,
		volatileSet:  volatileRoundTripFields,
		writeOnlySet: writeOnlyResourceFields,
		builtIns:     defaultBuiltInResourceNames,
		doNotCreate:  defaultDoNotCreateNames,

		builtInsInstalled: builtInsInstalled,
	}
}

// ownCopy returns the knowledge with its own tables. An install makes a new
// registry and new sets, so only the tables that an install can change in
// place are copied.
func (k *knowledge) ownCopy() *knowledge {
	own := *k
	own.identifiers = maps.Clone(k.identifiers)
	own.display = maps.Clone(k.display)
	own.volatile = maps.Clone(k.volatile)
	own.writeOnly = maps.Clone(k.writeOnly)
	own.builtIns = maps.Clone(k.builtIns)
	own.doNotCreate = maps.Clone(k.doNotCreate)
	return &own
}

// k returns the knowledge of the spec.
func (s *Spec) k() *knowledge {
	if s != nil && s.knowledge != nil {
		return s.knowledge
	}
	return currentKnowledge()
}

// Registry returns the relationship registry of the spec.
func (s *Spec) Registry() *Registry { return s.k().registry }

// RelationshipParamTypes returns the resource type of each path parameter of
// a relationship kind, under the parameter names of the spec.
func (s *Spec) RelationshipParamTypes(kind string) map[string]string {
	return s.k().paramTypesOf(kind)
}

// paramTypesOf gives the parameter types of a kind: under the parameter names
// of the spec after an install, under the labels of the kind before it.
func (k *knowledge) paramTypesOf(kind string) map[string]string {
	if k.paramTypes == nil {
		return k.registry.ParamTypes(kind)
	}
	return k.paramTypes(kind)
}

// IsBuiltIn reports whether Keycloak makes the resource in each realm (the
// built-in table of the registry). It is false before the first install.
func (s *Spec) IsBuiltIn(resource Resource) bool {
	k := s.k()
	return k.builtInsInstalled && k.matchesName(k.builtIns[resource.Type], resource)
}

// CloneResource returns a copy of the resource with no volatile and no
// write-only field, at each depth of the data, but not in the user-data maps
// attributes and config. Each list keeps its order. A resource whose id is in
// preserveIDs keeps its id, so that apply can map the references to it.
func (s *Spec) CloneResource(resource Resource, preserveIDs map[string]struct{}) Resource {
	return s.k().cloneResource(resource, preserveIDs)
}

// StripVolatileFields is CloneResource with no id to keep.
func (s *Spec) StripVolatileFields(resource Resource) Resource {
	return s.k().cloneResource(resource, nil)
}

// NormalizeValueForRoundTrip is NormalizeValueForRoundTrip with the field tables of the spec.
func (s *Spec) NormalizeValueForRoundTrip(value interface{}, stripVolatile bool) interface{} {
	return s.k().normalizeValue(value, stripVolatile, true)
}

// WithoutVolatileFields is WithoutVolatileFields with the field tables of the spec.
func (s *Spec) WithoutVolatileFields(value interface{}) interface{} {
	return s.k().normalizeValue(value, true, false)
}

// IdentifierOf is Resource.Identifier with the identity table of the spec.
func (s *Spec) IdentifierOf(resource Resource) string { return s.k().identifierOf(resource) }

// NameOf is Resource.Name with the identity table of the spec.
func (s *Spec) NameOf(resource Resource) string { return s.k().nameOf(resource) }

// DisplayNameOf is Resource.DisplayName with the name fields of the spec.
func (s *Spec) DisplayNameOf(resource Resource) string { return s.k().displayNameOf(resource) }

func (k *knowledge) identifierOf(r Resource) string {
	if fields, ok := k.identifiers[r.Type]; ok {
		return rawFirstStringField(r.Data, fields)
	}
	return rawStringField(r.Data, "id")
}

func (k *knowledge) nameOf(r Resource) string {
	if name := rawStringField(r.Data, k.display[r.Type]); name != "" {
		return name
	}
	return rawFirstStringField(r.Data, k.nameFields)
}

func (k *knowledge) displayNameOf(r Resource) string {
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

func (k *knowledge) isVolatile(name string) bool {
	_, ok := k.volatileSet[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

func (k *knowledge) cloneResource(resource Resource, preserveIDs map[string]struct{}) Resource {
	clone := Resource{
		Type:       resource.Type,
		Realm:      strings.TrimSpace(resource.Realm),
		Delete:     resource.Delete,
		ParentType: resource.ParentType,
	}
	if len(resource.Data) > 0 {
		clone.Data = k.normalizeMap(resource.Data, true, false)
	}
	if clone.Realm == "" {
		clone.Realm = rawStringField(clone.Data, "realm")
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

func (k *knowledge) normalizeMap(values map[string]interface{}, stripVolatile, sortLists bool) map[string]interface{} {
	if len(values) == 0 {
		return nil
	}

	result := make(map[string]interface{}, len(values))
	for key, value := range values {
		if stripVolatile && k.isVolatile(key) {
			continue
		}
		// attributes and config hold user data: a volatile name in them stays.
		result[key] = k.normalizeValue(value, stripVolatile && key != "attributes" && key != "config", sortLists)
	}
	return result
}

func (k *knowledge) normalizeValue(value interface{}, stripVolatile, sortLists bool) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		return k.normalizeMap(typed, stripVolatile, sortLists)
	case []interface{}:
		normalized := make([]interface{}, len(typed))
		canSort := sortLists
		for idx, item := range typed {
			normalized[idx] = k.normalizeValue(item, stripVolatile, sortLists)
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
