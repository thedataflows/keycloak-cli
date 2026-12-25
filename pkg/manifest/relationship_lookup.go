package manifest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// A name under an owner must never resolve to a realm-level object with
// the same name. Use the same scoped tree that fetch enumerates.
func (l *parentLister) scopedParentID(ctx context.Context, parent kcapi.PathParent, scope map[string]string, name string) (string, error) {
	if looksLikeUUID(name) {
		return name, nil
	}
	resolver := l.s.Spec().Resolver()
	owners := resolver.PathParents(parent.CollectionPath)
	items, err := l.list(ctx, parent, parentBinding{scope: scope, parentType: owners[len(owners)-1].Type})
	if err != nil {
		return "", err
	}
	id := ""
	for _, item := range items {
		value := resolver.ParentPathValue(parent, item)
		if value == name || l.s.Spec().NameOf(item) == name {
			if id != "" && id != value {
				return "", fmt.Errorf("%w: more than one %s named %q under this parent", errAmbiguous, parent.Type, name)
			}
			id = value
		}
	}
	if id == "" {
		return "", fmt.Errorf("no %s named %q under this parent", parent.Type, name)
	}
	return id, nil
}

// A scoped child keeps its outer owner and a same-type parent. Both
// parameters are needed to list its siblings and create it on another server.
func (s *service) scopedChildRoute(resource Resource) (string, map[string]string, string, bool) {
	if isScopedParent(s.Spec(), resource) {
		for _, field := range s.sameTypeParentFieldReferences(resource.Type) {
			id := stringID(resource.Data, field)
			if id == "" {
				continue
			}
			route, _, ok := s.Spec().ScopedChildCollection(resource.Type, resource.ParentType, resource.Type)
			if !ok {
				break
			}
			resolver := s.Spec().Resolver()
			parents := resolver.PathParents(route)
			params, _ := resolver.PathParams(resource, kcapi.OperationContract{Path: route, Method: http.MethodGet})
			params[parents[len(parents)-1].Placeholder] = id
			return route, params, field, true
		}
	}
	return "", nil, "", false
}

func (s *service) createResource(ctx context.Context, resource Resource) (int, string, error) {
	route, params, field, scoped := s.scopedChildRoute(resource)
	if !scoped {
		return s.specClient.CreateResource(ctx, s.withDeclaredFields(resource, http.MethodPost))
	}
	body, _, _ := s.writeFields(resource, http.MethodPost)
	delete(body, field)
	link, err := NewRelationshipOperation(s.Spec().NormalizeRelationshipPath(route), http.MethodPost, params, body)
	if err != nil {
		return 0, "", err
	}
	status, err := s.specClient.ExecuteRelationship(ctx, link)
	return status, "", err
}
