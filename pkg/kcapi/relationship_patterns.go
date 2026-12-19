package kcapi

import (
	"net/http"
)

// classifyRelationshipEndpoint matches a spec path against the relationship
// registry and returns the corresponding pattern metadata. It returns nil for
// unrecognized paths.
func (s *Spec) classifyRelationshipEndpoint(path string) *RelationshipOperationPattern {
	kind, ok := DefaultRegistry().ByPath(s.NormalizeRelationshipPath(path))
	if !ok {
		return nil
	}
	pattern := kind.Pattern()
	pattern.Path = path
	pattern.Method = http.MethodGet
	return &pattern
}
