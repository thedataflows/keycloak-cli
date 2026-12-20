package kcapi

import "net/http"

// IsGlobalCollection reports whether the collection GET needs neither a
// realm nor a parent. The root collection supplies the realms themselves.
func (s *Spec) IsGlobalCollection(resourceType string) bool {
	if resourceType == s.RootType() {
		return false
	}
	op, err := s.Resolver().ResolveResourceOperation(resourceType, "", http.MethodGet, OperationCollection)
	return err == nil && len(extractPathParams(op.Path)) == 0
}
