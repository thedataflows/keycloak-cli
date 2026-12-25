package manifest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// Issue 0077: parent ordering, compare depth and membership names must keep
// their results when the full scans are replaced by an index. These cases
// pin the behavior that the index must keep. The work per item is measured
// by the benchmarks below; no hook can count the scanned entries today.

func newAudit0077Service(t testing.TB) *service {
	t.Helper()
	created, err := NewService(Config{BaseURL: "http://localhost", SpecPath: testutil.KeycloakSpecPath(t)})
	require.NoError(t, err)
	return created.(*service)
}

func audit0077Group(name, parent string) Resource {
	data := map[string]interface{}{"name": name}
	if parent == "" {
		return Resource{Type: "group", Realm: "demo", Data: data}
	}
	data["groupId"] = parent
	return Resource{Type: "group", Realm: "demo", ParentType: "group", Data: data}
}

// audit0077Siblings gives one parent group and n child groups that name it.
func audit0077Siblings(n int) []Resource {
	resources := []Resource{audit0077Group("root", "")}
	for i := range n {
		resources = append(resources, audit0077Group(fmt.Sprintf("child-%04d", i), "root"))
	}
	return resources
}

func audit0077ServerUsers(n int) ([]Resource, []string) {
	server := make([]Resource, 0, n)
	names := make([]string, 0, n)
	for i := range n {
		name := fmt.Sprintf("user-%04d", i)
		names = append(names, name)
		server = append(server, Resource{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": name, "id": fmt.Sprintf("00000000-0000-0000-0000-%012d", i)}})
	}
	return server, names
}

// audit0077Members gives n users with unique names, in the manifest and on the server.
func audit0077Members(s *service, n int) (resourceIdentityIndex, []string) {
	server, names := audit0077ServerUsers(n)
	manifest := make([]Resource, 0, n)
	for _, name := range names {
		manifest = append(manifest, Resource{Type: "user", Realm: "demo", Data: map[string]interface{}{"username": name}})
	}
	index := buildResourceIdentityIndex(s.Spec(), manifest)
	index.collections[index.cacheKey("user", "demo", "")] = collectionResult{items: server}
	return index, names
}

func audit0077Position(t *testing.T, ordered []Resource, name, parent string) int {
	t.Helper()
	at := slices.IndexFunc(ordered, func(r Resource) bool {
		return r.Data["name"] == name && stringID(r.Data, "groupId") == parent
	})
	require.GreaterOrEqual(t, at, 0, "%s below %q is missing", name, parent)
	return at
}

func TestAudit0077ParentAndMembershipNameWork(t *testing.T) {
	s := newAudit0077Service(t)
	ctx := context.Background()

	t.Run("parent ordering", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			resources []Resource
			before    [][4]string // name, parent of the first; name, parent of the second
		}{
			{"child listed before its parent", []Resource{audit0077Group("backend", "devs"), audit0077Group("devs", "")},
				[][4]string{{"devs", "", "backend", "devs"}}},
			{"chain listed in reverse", []Resource{audit0077Group("go", "backend"), audit0077Group("backend", "devs"), audit0077Group("devs", "")},
				[][4]string{{"devs", "", "backend", "devs"}, {"backend", "devs", "go", "backend"}}},
			{"same-name children of different parents", []Resource{
				audit0077Group("go", "backend"), audit0077Group("backend", "devs"), audit0077Group("backend", "ops"),
				audit0077Group("devs", ""), audit0077Group("ops", "")},
				[][4]string{{"devs", "", "backend", "devs"}, {"ops", "", "backend", "ops"}, {"backend", "devs", "go", "backend"}, {"backend", "ops", "go", "backend"}}},
			{"unrelated groups keep their order", []Resource{audit0077Group("b", ""), audit0077Group("a", "")},
				[][4]string{{"b", "", "a", ""}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ordered := orderParentsFirst(s.Spec(), tc.resources, s.sameTypeParentValues)
				require.Len(t, ordered, len(tc.resources), "each resource once")
				for _, pair := range tc.before {
					assert.Less(t, audit0077Position(t, ordered, pair[0], pair[1]), audit0077Position(t, ordered, pair[2], pair[3]),
						"%s/%s goes before %s/%s", pair[1], pair[0], pair[3], pair[2])
				}
			})
		}
	})

	t.Run("parent cycle", func(t *testing.T) {
		cycle := []Resource{audit0077Group("a", "b"), audit0077Group("b", "a")}
		ordered := orderParentsFirst(s.Spec(), cycle, s.sameTypeParentValues)
		assert.ElementsMatch(t, cycle, ordered, "a cycle keeps each resource once")
		depth := s.compareFetchDepth(cycle)
		assert.Positive(t, depth)
		assert.LessOrEqual(t, depth, len(cycle), "a cycle adds no unbounded level")
	})

	t.Run("compare depth", func(t *testing.T) {
		for _, n := range []int{1, 8, 64} {
			siblings := audit0077Siblings(n)
			assert.Equal(t, 1, s.compareFetchDepth(siblings), "%d siblings add no level", n)
			reversed := slices.Clone(siblings)
			slices.Reverse(reversed)
			assert.Equal(t, 1, s.compareFetchDepth(reversed), "%d siblings in reverse order add no level", n)
		}
		chain := []Resource{audit0077Group("l0", "")}
		for i := 1; i <= 5; i++ {
			chain = append(chain, audit0077Group(fmt.Sprintf("l%d", i), fmt.Sprintf("l%d", i-1)))
		}
		assert.Equal(t, 5, s.compareFetchDepth(chain))
		slices.Reverse(chain)
		assert.Equal(t, 5, s.compareFetchDepth(chain), "the order of the input does not change the depth")
		sameName := []Resource{audit0077Group("devs", ""), audit0077Group("ops", ""),
			audit0077Group("backend", "devs"), audit0077Group("backend", "ops"), audit0077Group("go", "backend")}
		assert.Equal(t, 2, s.compareFetchDepth(sameName), "same-name children of different parents")
	})

	t.Run("membership names", func(t *testing.T) {
		for _, n := range []int{1, 8, 64} {
			index, names := audit0077Members(s, n)
			for i, name := range names {
				id, ambiguous := s.relationshipNameID(ctx, "user", "demo", name, index)
				assert.False(t, ambiguous, "%s of %d", name, n)
				assert.Equal(t, fmt.Sprintf("00000000-0000-0000-0000-%012d", i), id, "%s of %d", name, n)
			}
		}

		user := func(name, id string) Resource {
			data := map[string]interface{}{"username": name}
			if id != "" {
				data["id"] = id
			}
			return Resource{Type: "user", Realm: "demo", Data: data}
		}
		for _, tc := range []struct {
			name             string
			manifest, server []Resource
			resourceType     string
			wantAmbiguous    bool
		}{
			{"twice in the manifest", []Resource{user("alice", ""), user("alice", "")}, []Resource{user("alice", "00000000-0000-0000-0000-000000000001")}, "user", true},
			{"twice on the server", []Resource{user("alice", "")}, []Resource{user("alice", "00000000-0000-0000-0000-000000000001"), user("alice", "00000000-0000-0000-0000-000000000002")}, "user", true},
			{"other names do not count", []Resource{user("alice", ""), user("bob", "")}, []Resource{user("alice", "00000000-0000-0000-0000-000000000001"), user("bob", "00000000-0000-0000-0000-000000000002")}, "user", false},
			{"a client role is not a realm role of the same name", []Resource{
				{Type: "role", Realm: "demo", Data: map[string]interface{}{"name": "alice"}},
				{Type: "role", Realm: "demo", ParentType: "client", Data: map[string]interface{}{"name": "alice", "clientUuid": "app"}}},
				[]Resource{{Type: "role", Realm: "demo", Data: map[string]interface{}{"name": "alice", "id": "00000000-0000-0000-0000-000000000001"}}}, "role", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				index := buildResourceIdentityIndex(s.Spec(), tc.manifest)
				index.collections[index.cacheKey(tc.resourceType, "demo", "")] = collectionResult{items: tc.server}
				id, ambiguous := s.relationshipNameID(ctx, tc.resourceType, "demo", "alice", index)
				assert.Equal(t, tc.wantAmbiguous, ambiguous)
				if !tc.wantAmbiguous {
					assert.Equal(t, "00000000-0000-0000-0000-000000000001", id)
				}
			})
		}
	})
}

const audit0077GroupID = "10000000-0000-0000-0000-000000000001"

func audit0077MembershipPaths(s *service, users []Resource, names []string) (resourceIdentityIndex, []RelationshipOperation) {
	index := buildResourceIdentityIndex(s.Spec(), nil)
	index.collections[index.cacheKey("user", "demo", "")] = collectionResult{items: users}
	group := audit0077Group("devs", "")
	group.Data["id"] = audit0077GroupID
	index.collections[index.cacheKey("group", "demo", "")] = collectionResult{items: []Resource{group}}
	rels := make([]RelationshipOperation, len(names))
	for i, name := range names {
		rels[i] = RelationshipOperation{
			Kind:       "user-group-membership",
			Method:     http.MethodPut,
			Template:   "{realm}/users/{user-id}/groups/{groupId}",
			Path:       "demo/users/" + name + "/groups/devs",
			PathParams: map[string]string{"realm": "demo", "user-id": name, "groupId": "devs"},
		}
	}
	return index, rels
}

func TestAudit0077MembershipPaths(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request with cached collections: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	s := newServiceForReferencesTest(t, server.URL)
	users, names := audit0077ServerUsers(5)
	const firstID = "00000000-0000-0000-0000-000000000000"
	users[2].Data["username"] = firstID
	users[4].Data["username"] = names[3]
	index, rels := audit0077MembershipPaths(s, users, []string{names[0], names[1], firstID, names[3]})
	s.resolveRelationshipReferences(t.Context(), rels, index)

	for i, tc := range []struct {
		name, wantUser string
	}{
		{"first name", firstID},
		{"second name", "00000000-0000-0000-0000-000000000001"},
		{"ID takes precedence over another username", firstID},
		{"ambiguous name stays unresolved", names[3]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, "demo/users/"+tc.wantUser+"/groups/"+audit0077GroupID, rels[i].Path)
		})
	}
	require.Len(t, index.ambiguous, 1)
	assert.Contains(t, index.ambiguous["PUT "+rels[3].Path], "ambiguous")
}

// The benchmarks show the work for growing sibling and membership counts.
// A full scan per item makes ns/op grow with the square of n.
var audit0077Sizes = []int{100, 400, 1600}

func BenchmarkAudit0077OrderParentsFirst(b *testing.B) {
	s := newAudit0077Service(b)
	for _, n := range audit0077Sizes {
		resources := audit0077Siblings(n)
		slices.Reverse(resources)
		b.Run(fmt.Sprintf("siblings=%d", n), func(b *testing.B) {
			for b.Loop() {
				orderParentsFirst(s.Spec(), resources, s.sameTypeParentValues)
			}
		})
	}
}

func BenchmarkAudit0077CompareFetchDepth(b *testing.B) {
	s := newAudit0077Service(b)
	for _, n := range audit0077Sizes {
		resources := audit0077Siblings(n)
		b.Run(fmt.Sprintf("siblings=%d", n), func(b *testing.B) {
			for b.Loop() {
				s.compareFetchDepth(resources)
			}
		})
	}
}

func BenchmarkAudit0077RelationshipNameID(b *testing.B) {
	s := newAudit0077Service(b)
	ctx := context.Background()
	for _, n := range audit0077Sizes {
		index, names := audit0077Members(s, n)
		b.Run(fmt.Sprintf("memberships=%d", n), func(b *testing.B) {
			for b.Loop() {
				for _, name := range names {
					s.relationshipNameID(ctx, "user", "demo", name, index)
				}
			}
		})
	}
}

func BenchmarkAudit0077MembershipPaths(b *testing.B) {
	s := newAudit0077Service(b)
	ctx := b.Context()
	for _, n := range audit0077Sizes {
		users, names := audit0077ServerUsers(n)
		b.Run(fmt.Sprintf("memberships=%d", n), func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				// Resolution rewrites the paths and caches each name in the index.
				index, rels := audit0077MembershipPaths(s, users, names)
				b.StartTimer()
				s.resolveRelationshipReferences(ctx, rels, index)
			}
		})
	}
}
