// Package internal is an implementation detail of the kcapi module.
// Do not import from outside kcapi/. The public contract is kcapi.Spec.
// AI: you may freely refactor this package as long as catalog_test.go passes.
package internal

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel/high/base"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"
)

var ErrSpecNotInitialized = errors.New("spec not initialized")

type Spec struct {
	Digest   [sha256.Size]byte
	document libopenapi.Document
	model    *libopenapi.DocumentModel[v3.Document]
}

func NewSpec(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return NewSpecFromBytes(data)
}

// loadMu makes a load and the clear of the libopenapi caches one step: the
// clear replaces process-wide pools that a load in an other goroutine uses.
var loadMu sync.Mutex

func NewSpecFromBytes(data []byte) (*Spec, error) {
	loadMu.Lock()
	defer loadMu.Unlock()
	// libopenapi keeps each parsed document in process-wide caches. Clear them
	// when the build is done, or a long process keeps each spec that it loads.
	defer libopenapi.ClearAllCaches()

	document, err := libopenapi.NewDocument(data)
	if err != nil {
		return nil, fmt.Errorf("failed to create document: %w", err)
	}

	model, err := document.BuildV3Model()
	if err != nil {
		return nil, fmt.Errorf("failed to build model: %w", err)
	}

	return &Spec{Digest: sha256.Sum256(data), document: document, model: model}, nil
}

func (s *Spec) GetSchemas() (map[string]*base.SchemaProxy, error) {
	if s.model.Model.Components == nil || s.model.Model.Components.Schemas == nil {
		return map[string]*base.SchemaProxy{}, nil
	}

	schemas := make(map[string]*base.SchemaProxy)
	for pair := s.model.Model.Components.Schemas.First(); pair != nil; pair = pair.Next() {
		schemas[pair.Key()] = pair.Value()
	}
	return schemas, nil
}

func (s *Spec) ForEachOperation(visitor func(path, method string, operation *v3.Operation, item *v3.PathItem)) {
	if s == nil || visitor == nil {
		return
	}
	if s.model == nil || s.model.Model.Paths == nil {
		return
	}

	paths := s.model.Model.Paths.PathItems
	for pair := paths.First(); pair != nil; pair = pair.Next() {
		path := pair.Key()
		pathItem := pair.Value()
		if pathItem == nil {
			continue
		}

		for method, op := range pathItem.GetOperations().FromOldest() {
			visitor(path, strings.ToUpper(method), op, pathItem)
		}
	}
}

func (s *Spec) Operation(path, method string) (*v3.Operation, *v3.PathItem, error) {
	if s == nil || s.model == nil || s.model.Model.Paths == nil {
		return nil, nil, ErrSpecNotInitialized
	}

	item := s.model.Model.Paths.PathItems.GetOrZero(path)
	if item == nil {
		return nil, nil, fmt.Errorf("path %s not found", path)
	}

	for verb, op := range item.GetOperations().FromOldest() {
		if strings.EqualFold(verb, method) {
			return op, item, nil
		}
	}
	return nil, item, fmt.Errorf("operation %s %s not found", strings.ToUpper(method), path)
}

func (s *Spec) PathParameters(path, method string) ([]string, error) {
	operation, item, err := s.Operation(path, method)
	if err != nil {
		return nil, err
	}

	names := make(map[string]struct{})
	add := func(params []*v3.Parameter) {
		for _, parameter := range params {
			if parameter == nil || parameter.In != "path" || parameter.Name == "" {
				continue
			}
			names[parameter.Name] = struct{}{}
		}
	}

	if item != nil {
		add(item.Parameters)
	}
	if operation != nil {
		add(operation.Parameters)
	}

	result := make([]string, 0, len(names))
	for name := range names {
		result = append(result, name)
	}
	sort.Strings(result)
	return result, nil
}
