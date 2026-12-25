package kcapi

import (
	"sync"

	"github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi/internal"
)

type Spec struct {
	internal *internal.Spec

	resolverCache resolverCache
	cache         specCache
	// knowledge is the registry and the field tables of the spec, with the
	// override files of its directory. It is nil for a spec with no path.
	knowledge *knowledge
}

// specCache holds values that are derived from the spec one time, on first use.
type specCache struct {
	pathKeysOnce sync.Once
	pathKeys     map[string]string

	realmPathOnce sync.Once
	realmPath     string

	queryParamsOnce sync.Once
	queryParams     map[string]struct{}

	placeholdersOnce  sync.Once
	placeholderByName map[string]string
	placeholderByPath map[string]map[int]string
	placeholdersErr   error

	identitiesOnce sync.Once
	identities     map[string]ResourceIdentity
	identitiesErr  error
}

// NewSpec loads the spec of the file. The spec gets its own registry and
// field tables, with the override files of the directory of the file
// (relationship-overrides.yaml, field-overrides.yaml, built-in-resources.yaml).
func NewSpec(path string) (*Spec, error) {
	loaded, err := internal.NewSpec(path)
	if err != nil {
		return nil, err
	}
	spec := &Spec{internal: loaded}
	k, err := loadKnowledge(path)
	if err != nil {
		return nil, err
	}
	spec.bind(k)
	return spec, nil
}

// NewSpecFromBytes loads a spec that has no file. The spec gets its own
// registry and field tables with the built-in values.
func NewSpecFromBytes(data []byte) (*Spec, error) {
	loaded, err := internal.NewSpecFromBytes(data)
	if err != nil {
		return nil, err
	}
	spec := &Spec{internal: loaded}
	spec.bind(newKnowledge())
	return spec, nil
}

func (s *Spec) GetSchemas() (map[string]*base.SchemaProxy, error) {
	if s == nil {
		return map[string]*base.SchemaProxy{}, nil
	}
	return s.internal.GetSchemas()
}

func (s *Spec) ForEachOperation(visitor func(path, method string, operation *v3.Operation, item *v3.PathItem)) {
	if s == nil {
		return
	}
	s.internal.ForEachOperation(visitor)
}

func (s *Spec) Operation(path, method string) (*v3.Operation, *v3.PathItem, error) {
	if s == nil {
		return nil, nil, internal.ErrSpecNotInitialized
	}
	return s.internal.Operation(path, method)
}

func (s *Spec) PathParameters(path, method string) ([]string, error) {
	if s == nil {
		return nil, internal.ErrSpecNotInitialized
	}
	return s.internal.PathParameters(path, method)
}

// WrapSpec exposes an already-loaded internal spec for tests that embed a fixture.
func WrapSpec(loaded *internal.Spec) *Spec {
	spec := &Spec{internal: loaded}
	spec.bind(newKnowledge())
	return spec
}
