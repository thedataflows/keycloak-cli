package manifest_test

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/pb33f/libopenapi/datamodel/high/base"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

// specShapedServer answers each GET with a small body of the shape that the
// spec declares for the matching path, and records the requests.
type specShapedServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
}

func (s *specShapedServer) paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.requests))
	for i, r := range s.requests {
		out[i] = r.URL.Path
	}
	return out
}

func newSpecShapedServer(t *testing.T, spec *kcapi.Spec) *specShapedServer {
	t.Helper()
	contracts, err := spec.ResourceContracts()
	if err != nil {
		t.Fatal(err)
	}
	bodies := map[string]interface{}{}
	for _, contract := range contracts {
		for _, op := range contract.AllOperations[http.MethodGet] {
			bodies[op.Path] = sampleValue(op.ResponseSchema, 0)
		}
	}
	templates := make([]string, 0, len(bodies))
	for path := range bodies {
		templates = append(templates, path)
	}
	// A template with more literal segments wins.
	sort.Slice(templates, func(i, j int) bool {
		ci, cj := strings.Count(templates[i], "{"), strings.Count(templates[j], "{")
		if ci != cj {
			return ci < cj
		}
		return templates[i] < templates[j]
	})

	server := &specShapedServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.mu.Lock()
		server.requests = append(server.requests, r)
		server.mu.Unlock()
		if r.Method != http.MethodGet {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		for _, template := range templates {
			if matchesTemplate(template, r.URL.Path) {
				writeJSON(t, w, bodies[template])
				return
			}
		}
		http.Error(w, "no spec path for "+r.URL.Path, http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	return server
}

func matchesTemplate(template, path string) bool {
	want := strings.Split(template, "/")
	got := strings.Split(path, "/")
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if strings.HasPrefix(want[i], "{") {
			continue
		}
		if want[i] != got[i] {
			return false
		}
	}
	return true
}

// sampleValue builds a small value that agrees with the schema: one item for
// an array, the identity-like and the required properties for an object.
func sampleValue(proxy *base.SchemaProxy, depth int) interface{} {
	if proxy == nil || depth > 4 {
		return map[string]interface{}{}
	}
	schema := proxy.Schema()
	if schema == nil {
		return map[string]interface{}{}
	}
	if len(schema.Enum) > 0 {
		return schema.Enum[0].Value
	}
	typeName := ""
	if len(schema.Type) > 0 {
		typeName = schema.Type[0]
	}
	switch typeName {
	case "array":
		if schema.Items != nil && schema.Items.IsA() {
			return []interface{}{sampleValue(schema.Items.A, depth+1)}
		}
		return []interface{}{}
	case "string":
		return "sample-1"
	case "integer", "number":
		return 1
	case "boolean":
		return true
	}
	object := map[string]interface{}{}
	if schema.Properties == nil {
		return object
	}
	required := map[string]bool{}
	for _, key := range schema.Required {
		required[key] = true
	}
	for pair := schema.Properties.First(); pair != nil; pair = pair.Next() {
		key := pair.Key()
		switch key {
		case "realm":
			object[key] = "demo"
			continue
		case "id", "_id", "name", "alias", "clientId", "username":
			if s := pair.Value().Schema(); s != nil && len(s.Type) > 0 && s.Type[0] == "string" {
				object[key] = key + "-1"
				continue
			}
		}
		if required[key] {
			object[key] = sampleValue(pair.Value(), depth+1)
		}
	}
	return object
}
