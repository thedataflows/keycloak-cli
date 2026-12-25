package manifest_test

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
)

// fakeKeycloak is a stateful in-memory Keycloak admin API for tests. It reads
// the path templates from the bundled spec and serves them with generic rules:
//
//   - POST with a JSON object on a collection creates an object (generated id,
//     Location header, 409 on a duplicate natural name).
//   - GET, PUT, DELETE on a collection item, by id or by the natural key that
//     Keycloak uses in that path (realm, role name, identity provider alias).
//   - GET on a collection, with first and max.
//   - Membership: PUT or DELETE of an item under a path that is not a
//     collection, POST of a JSON string (one member), POST or DELETE of a JSON
//     array of objects with an id (bulk role lists).
//   - POST of a JSON object on an item path under a list that is not a
//     collection (…/federated-identity/{provider}) stores the object in that list.
//   - POST or PUT of a JSON object with a top-level field that the request
//     schema of the operation does not declare gives 400, as Keycloak does
//     (not when the schema has additionalProperties).
//   - The list of groups, users and organizations is the brief representation
//     (no attributes, no role lists) unless briefRepresentation=false.
//
// A path value that is not the id (or the natural key) of an existing object
// gives 404, as on a real server. All requests go to the request log.
type fakeKeycloak struct {
	t      testing.TB
	server *httptest.Server

	mu          sync.Mutex
	templates   []fakeTemplate
	creatable   map[string]bool // templates that are collections: POST plus an item template
	collections map[string][]map[string]interface{}
	links       map[string][]string
	byID        map[string]map[string]interface{}
	home        map[string]string // object id -> collection path
	nextID      int
	requests    []fakeRequest

	// idPrefix is the first block of each id that the fake makes. Two fakes
	// with different prefixes are two servers with different ids.
	idPrefix string
	// serverDefaults makes the fake add to each new realm what Keycloak adds by
	// itself: realm attributes and the built-in client "realm-management",
	// which refuses an update and a delete with 403.
	serverDefaults bool
	// reorderLists makes the fake show the fields of fakeSetFields in reverse
	// order: Keycloak keeps them as a set and does not keep their order.
	reorderLists bool
	// dropZeroFields are top-level fields that the fake does not store when
	// their value is the zero value ("" or false), as Keycloak does for some
	// fields: a GET then does not show the field.
	dropZeroFields []string
	// embeddedDefaults makes the fake add what Keycloak 26.7.1 adds by itself
	// and keeps after an update: an id and consentRequired=false in each
	// protocol mapper that an object has, and the attributes of
	// fakeClientAttributes in a client.
	embeddedDefaults bool
}

// fakeRequest is one entry of the request log.
type fakeRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
}

type fakeTemplate struct {
	path     string
	segments []string
	methods  map[string]bool
	getArray bool
	// bodyFields holds, by method, the top-level fields of the request schema.
	bodyFields map[string]map[string]bool
}

const fakeSecretMask = "**********"

// fakeNaturalKeys gives the field that addresses an item in the path, for the
// collections where Keycloak does not use the id (key: last path segment).
var fakeNaturalKeys = map[string]string{"realms": "realm", "roles": "name", "instances": "alias"}

// fakeUniqueNames gives the field that Keycloak keeps unique in a collection.
var fakeUniqueNames = map[string]string{
	"realms": "realm", "clients": "clientId", "users": "username", "groups": "name", "children": "name",
	"roles": "name", "client-scopes": "name", "organizations": "name", "flows": "alias", "instances": "alias", "models": "name",
}

// fakeBriefLists gives the collections whose list is a brief representation,
// and fakeBriefOmits the fields that the brief representation does not have.
var (
	fakeBriefLists = []string{"groups", "users", "organizations"}
	fakeBriefOmits = []string{"attributes", "realmRoles", "clientRoles"}
)

// newFakeKeycloak starts the fake on the bundled spec. The server stops with the test.
func newFakeKeycloak(t testing.TB) *fakeKeycloak {
	t.Helper()
	return newFakeKeycloakWithSpec(t, testutil.KeycloakSpecPath(t))
}

// fakeShapes holds the path templates of a spec file, read one time for the
// test binary: the fakes of one spec share them and do not change them.
var fakeShapes struct {
	mu     sync.Mutex
	byPath map[string]*fakeShape
}

type fakeShape struct {
	templates []fakeTemplate
	creatable map[string]bool
}

// newFakeKeycloakWithSpec starts the fake on the spec of the file.
func newFakeKeycloakWithSpec(t testing.TB, specPath string) *fakeKeycloak {
	t.Helper()
	fk := &fakeKeycloak{
		t:           t,
		collections: map[string][]map[string]interface{}{},
		links:       map[string][]string{},
		byID:        map[string]map[string]interface{}{},
		home:        map[string]string{},
		idPrefix:    "00000000",
	}
	fakeShapes.mu.Lock()
	defer fakeShapes.mu.Unlock()
	if shape, ok := fakeShapes.byPath[specPath]; ok {
		fk.templates, fk.creatable = shape.templates, shape.creatable
		fk.server = httptest.NewServer(http.HandlerFunc(fk.serve))
		t.Cleanup(fk.server.Close)
		return fk
	}
	raw, err := os.ReadFile(specPath)
	require.NoError(t, err)
	var spec struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Properties           map[string]json.RawMessage `json:"properties"`
				AdditionalProperties json.RawMessage            `json:"additionalProperties"`
				AllOf                json.RawMessage            `json:"allOf"`
			} `json:"schemas"`
		} `json:"components"`
	}
	require.NoError(t, json.Unmarshal(raw, &spec))

	fk.creatable = map[string]bool{}
	for path, item := range spec.Paths {
		tmpl := fakeTemplate{path: path, segments: strings.Split(strings.Trim(path, "/"), "/"), methods: map[string]bool{}, bodyFields: map[string]map[string]bool{}}
		for method, op := range item {
			tmpl.methods[strings.ToUpper(method)] = true
			var request struct {
				RequestBody struct {
					Content map[string]struct {
						Schema struct {
							Ref string `json:"$ref"`
						} `json:"schema"`
					} `json:"content"`
				} `json:"requestBody"`
			}
			_ = json.Unmarshal(op, &request)
			ref := request.RequestBody.Content["application/json"].Schema.Ref
			schema := spec.Components.Schemas[ref[strings.LastIndex(ref, "/")+1:]]
			if properties := schema.Properties; len(properties) > 0 && schema.AdditionalProperties == nil && schema.AllOf == nil {
				fields := map[string]bool{}
				for field := range properties {
					fields[field] = true
				}
				tmpl.bodyFields[strings.ToUpper(method)] = fields
			}
			if method == "get" {
				var parsed struct {
					Responses map[string]struct {
						Content map[string]struct {
							Schema struct {
								Type string `json:"type"`
							} `json:"schema"`
						} `json:"content"`
					} `json:"responses"`
				}
				_ = json.Unmarshal(op, &parsed)
				tmpl.getArray = parsed.Responses["200"].Content["application/json"].Schema.Type == "array"
			}
		}
		fk.templates = append(fk.templates, tmpl)
	}
	for _, tmpl := range fk.templates {
		last := tmpl.segments[len(tmpl.segments)-1]
		if !strings.HasPrefix(last, "{") {
			continue
		}
		parent := strings.Join(tmpl.segments[:len(tmpl.segments)-1], "/")
		if spec.Paths["/"+parent]["post"] != nil {
			fk.creatable[parent] = true
		}
	}
	if fakeShapes.byPath == nil {
		fakeShapes.byPath = map[string]*fakeShape{}
	}
	fakeShapes.byPath[specPath] = &fakeShape{templates: fk.templates, creatable: fk.creatable}
	fk.server = httptest.NewServer(http.HandlerFunc(fk.serve))
	t.Cleanup(fk.server.Close)
	return fk
}

// URL returns the base URL of the fake.
func (fk *fakeKeycloak) URL() string { return fk.server.URL }

// Requests returns a copy of the request log.
func (fk *fakeKeycloak) Requests() []fakeRequest {
	fk.mu.Lock()
	defer fk.mu.Unlock()
	return slices.Clone(fk.requests)
}

// ResetRequests empties the request log.
func (fk *fakeKeycloak) ResetRequests() {
	fk.mu.Lock()
	defer fk.mu.Unlock()
	fk.requests = nil
}

// Writes returns the "METHOD path" of each logged request that is not a GET.
func (fk *fakeKeycloak) Writes() []string {
	var writes []string
	for _, r := range fk.Requests() {
		if r.Method != http.MethodGet {
			writes = append(writes, r.Method+" "+r.Path)
		}
	}
	return writes
}

// Snapshot returns the full store (objects and memberships) as JSON text.
// Two equal snapshots mean an equal server state.
func (fk *fakeKeycloak) Snapshot() string {
	fk.mu.Lock()
	defer fk.mu.Unlock()
	data, err := json.MarshalIndent(map[string]interface{}{"collections": fk.collections, "links": fk.links}, "", " ")
	require.NoError(fk.t, err)
	return string(data)
}

// Objects returns the objects of one collection path, for example
// "/admin/realms/demo/clients". A nested path uses the id of the parent, or
// its natural key for realms, roles, identity providers and flows.
func (fk *fakeKeycloak) Objects(collectionPath string) []map[string]interface{} {
	fk.mu.Lock()
	defer fk.mu.Unlock()
	return slices.Clone(fk.collections[strings.Trim(collectionPath, "/")])
}

// Seed sends one request to the fake without a log entry and returns the
// status and the id from the Location header (empty when there is none).
func (fk *fakeKeycloak) Seed(method, path string, body interface{}) (int, string) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(fk.t, err)
		reader = strings.NewReader(string(data))
	}
	recorder := httptest.NewRecorder()
	fk.handle(recorder, httptest.NewRequest(method, path, reader), false)
	location := recorder.Header().Get("Location")
	return recorder.Code, location[strings.LastIndex(location, "/")+1:]
}

func (fk *fakeKeycloak) serve(w http.ResponseWriter, r *http.Request) { fk.handle(w, r, true) }

func (fk *fakeKeycloak) handle(w http.ResponseWriter, r *http.Request, logged bool) {
	fk.mu.Lock()
	defer fk.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	if logged {
		fk.requests = append(fk.requests, fakeRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(body)})
	}
	segments := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	tmpl, ok := fk.match(segments, r.Method)
	if !ok {
		http.Error(w, "no such operation in the spec", http.StatusNotFound)
		return
	}
	if declared := tmpl.bodyFields[r.Method]; declared != nil {
		var object map[string]interface{}
		if json.Unmarshal(body, &object) == nil {
			for field := range object {
				if !declared[field] {
					http.Error(w, fmt.Sprintf("Unrecognized field %q", field), http.StatusBadRequest)
					return
				}
			}
		}
	}

	// Walk the path: each value must be an existing object. canon is the path
	// with the canonical key of each object, which is the key of the store.
	canon := ""
	var item map[string]interface{} // the object that the last segment addresses
	last := len(segments) - 1
	for i, segment := range segments {
		if !strings.HasPrefix(tmpl.segments[i], "{") {
			canon = strings.TrimPrefix(canon+"/"+segment, "/")
			continue
		}
		parent := canon
		switch {
		case tmpl.segments[i-1] == "roles-by-id":
			role := fk.byID[segment]
			if role == nil || !strings.HasSuffix(fk.home[segment], "/roles") {
				http.Error(w, "role not found", http.StatusNotFound)
				return
			}
			parent = fk.home[segment]
			canon = parent + "/" + fakeKey(parent, role)
			item = role
		case fk.creatable[strings.Join(tmpl.segments[:i], "/")]:
			item = fk.find(parent, segment)
			switch {
			case item != nil:
				canon = parent + "/" + fakeKey(parent, item)
			case i == last && slices.Contains(fk.links[parent], segment):
				fk.member(w, r.Method, parent, segment)
				return
			default:
				http.Error(w, "not found: "+segment, http.StatusNotFound)
				return
			}
		default:
			if !fk.exists(segment) {
				http.Error(w, "not found: "+segment, http.StatusNotFound)
				return
			}
			// A last value is a membership item, or the owner of a bulk list
			// (…/role-mappings/clients/{client-id}).
			bulk := r.Method == http.MethodPost || (r.Method == http.MethodDelete && len(body) > 0) || (r.Method == http.MethodGet && tmpl.getArray)
			var link map[string]interface{}
			if i == last && r.Method == http.MethodPost && json.Unmarshal(body, &link) == nil && link != nil {
				fk.collections[parent] = append(fk.collections[parent], link)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if i == last && !bulk {
				fk.member(w, r.Method, parent, segment)
				return
			}
			canon = parent + "/" + segment
			item = nil
		}
		if i != last {
			item = nil
		}
	}

	if item != nil {
		fk.item(w, r.Method, item, body)
		return
	}
	fk.collection(w, r, tmpl, canon, body)
}

// match finds the template with the most literal segments that has the method.
func (fk *fakeKeycloak) match(segments []string, method string) (fakeTemplate, bool) {
	var best fakeTemplate
	bestScore := -1
	for _, tmpl := range fk.templates {
		if len(tmpl.segments) != len(segments) || !tmpl.methods[method] {
			continue
		}
		score := 0
		for i, segment := range tmpl.segments {
			if strings.HasPrefix(segment, "{") {
				continue
			}
			if segment != segments[i] {
				score = -1
				break
			}
			score++
		}
		if score > bestScore {
			best, bestScore = tmpl, score
		}
	}
	return best, bestScore >= 0
}

// fakeKey returns the value that addresses the object in a path under its collection.
func fakeKey(collection string, object map[string]interface{}) string {
	name := collection[strings.LastIndex(collection, "/")+1:]
	if field, ok := fakeNaturalKeys[name]; ok && name != "flows" {
		key, _ := object[field].(string)
		return key
	}
	key, _ := object["id"].(string)
	return key
}

// find returns the object of the collection that the path value addresses.
func (fk *fakeKeycloak) find(collection, value string) map[string]interface{} {
	name := collection[strings.LastIndex(collection, "/")+1:]
	field, natural := fakeNaturalKeys[name]
	for _, object := range fk.collections[collection] {
		if natural && object[field] == value {
			return object
		}
		if (!natural || name == "flows") && object["id"] == value {
			return object
		}
	}
	// A child group is addressed through the collection of the top-level groups.
	if home := fk.home[value]; strings.HasPrefix(home, collection+"/") && strings.HasSuffix(home, "/children") {
		return fk.byID[value]
	}
	return nil
}

// exists reports whether the value is the id of an object or a natural key.
func (fk *fakeKeycloak) exists(value string) bool {
	if fk.byID[value] != nil {
		return true
	}
	for collection, objects := range fk.collections {
		field, natural := fakeNaturalKeys[collection[strings.LastIndex(collection, "/")+1:]]
		if !natural {
			continue
		}
		for _, object := range objects {
			if object[field] == value {
				return true
			}
		}
	}
	return false
}

// object returns the stored object that the value addresses: by its id, or by
// its natural key (the alias of an identity provider).
func (fk *fakeKeycloak) object(value string) map[string]interface{} {
	if object := fk.byID[value]; object != nil {
		return object
	}
	for collection, objects := range fk.collections {
		field, natural := fakeNaturalKeys[collection[strings.LastIndex(collection, "/")+1:]]
		for _, object := range objects {
			if natural && object[field] == value {
				return object
			}
		}
	}
	return nil
}

// member serves one membership item: parent is the membership path.
func (fk *fakeKeycloak) member(w http.ResponseWriter, method, parent, value string) {
	index := slices.Index(fk.links[parent], value)
	switch method {
	case http.MethodPut, http.MethodPost:
		if index < 0 {
			fk.links[parent] = append(fk.links[parent], value)
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		if index < 0 {
			http.Error(w, "not a member", http.StatusNotFound)
			return
		}
		fk.links[parent] = slices.Delete(fk.links[parent], index, index+1)
		w.WriteHeader(http.StatusNoContent)
	default:
		if index < 0 || fk.byID[value] == nil {
			http.Error(w, "not a member", http.StatusNotFound)
			return
		}
		fakeWrite(w, http.StatusOK, fakeView(fk.byID[value]))
	}
}

// item serves GET, PUT and DELETE of one stored object.
func (fk *fakeKeycloak) item(w http.ResponseWriter, method string, object map[string]interface{}, body []byte) {
	if method != http.MethodGet && fk.serverDefaults && object["clientId"] == fakeBuiltInClient {
		http.Error(w, "the built-in client is read-only", http.StatusForbidden)
		return
	}
	switch method {
	case http.MethodGet:
		fakeWrite(w, http.StatusOK, fk.view(object))
	case http.MethodPut:
		var update map[string]interface{}
		if err := json.Unmarshal(body, &update); err != nil {
			http.Error(w, "body must be a JSON object", http.StatusBadRequest)
			return
		}
		// As Keycloak: the mask means "keep the secret that is stored".
		if config, ok := update["config"].(map[string]interface{}); ok && config["clientSecret"] == fakeSecretMask {
			stored, _ := object["config"].(map[string]interface{})
			config["clientSecret"] = stored["clientSecret"]
		}
		for key, value := range update {
			if key != "id" {
				object[key] = value
			}
		}
		fk.dropZero(object)
		fk.addEmbeddedDefaults(object)
		// As Keycloak: a realm keeps the attributes that the server made.
		if attributes, ok := object["attributes"].(map[string]interface{}); ok && fk.serverDefaults && object["realm"] != nil {
			attributes["cibaBackchannelTokenDeliveryMode"] = "poll"
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		fk.remove(object)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// remove deletes the object, all that is stored below it, and its memberships.
func (fk *fakeKeycloak) remove(object map[string]interface{}) {
	var collection string
	for path, objects := range fk.collections {
		for i := range objects {
			if fmt.Sprintf("%p", objects[i]) == fmt.Sprintf("%p", object) {
				collection = path
				fk.collections[path] = slices.Delete(objects, i, i+1)
				break
			}
		}
	}
	id, _ := object["id"].(string)
	delete(fk.byID, id)
	delete(fk.home, id)
	// As Keycloak: the objects that have this object as parentId go with it (sub-components).
	for _, sibling := range slices.Clone(fk.collections[collection]) {
		if id != "" && sibling["parentId"] == id {
			fk.remove(sibling)
		}
	}
	below := collection + "/" + fakeKey(collection, object) + "/"
	for path, objects := range fk.collections {
		if strings.HasPrefix(path, below) {
			for _, child := range slices.Clone(objects) {
				fk.remove(child)
			}
			delete(fk.collections, path)
		}
	}
	for path, members := range fk.links {
		members = slices.DeleteFunc(members, func(member string) bool { return member == id && id != "" })
		if strings.HasPrefix(path, below) || len(members) == 0 {
			delete(fk.links, path)
			continue
		}
		fk.links[path] = members
	}
}

// collection serves a path that ends with a literal segment.
func (fk *fakeKeycloak) collection(w http.ResponseWriter, r *http.Request, tmpl fakeTemplate, canon string, body []byte) {
	name := canon[strings.LastIndex(canon, "/")+1:]
	creatable := fk.creatable[strings.Join(tmpl.segments, "/")] || name == "children"
	var payload interface{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(w, "body is not JSON", http.StatusBadRequest)
			return
		}
	}
	switch r.Method {
	case http.MethodGet:
		view := fk.view
		if slices.Contains(fakeBriefLists, name) && r.URL.Query().Get("briefRepresentation") != "false" {
			view = func(object map[string]interface{}) map[string]interface{} {
				brief := maps.Clone(fk.view(object))
				for _, field := range fakeBriefOmits {
					delete(brief, field)
				}
				return brief
			}
		}
		var list []interface{}
		for _, object := range fk.collections[canon] {
			list = append(list, view(object))
		}
		for _, id := range fk.links[canon] {
			if object := fk.object(id); object != nil {
				list = append(list, view(object))
			}
		}
		if !tmpl.getArray && !creatable && list == nil {
			fakeWrite(w, http.StatusOK, fk.mappings(canon))
			return
		}
		first, _ := strconv.Atoi(r.URL.Query().Get("first"))
		first = min(max(first, 0), len(list))
		list = list[first:]
		if limit, err := strconv.Atoi(r.URL.Query().Get("max")); err == nil && limit >= 0 && limit < len(list) {
			list = list[:limit]
		}
		if list == nil {
			list = []interface{}{}
		}
		fakeWrite(w, http.StatusOK, list)
	case http.MethodPost, http.MethodDelete:
		switch typed := payload.(type) {
		case map[string]interface{}:
			if r.Method == http.MethodPost && creatable {
				fk.create(w, canon, typed)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case string:
			if fk.object(typed) == nil {
				http.Error(w, "not found: "+typed, http.StatusNotFound)
				return
			}
			if slices.Contains(fk.links[canon], typed) {
				http.Error(w, "already a member", http.StatusConflict)
				return
			}
			fk.links[canon] = append(fk.links[canon], typed)
			w.WriteHeader(http.StatusCreated)
		case []interface{}:
			ids := make([]string, 0, len(typed))
			for _, entry := range typed {
				object, _ := entry.(map[string]interface{})
				id, _ := object["id"].(string)
				if fk.byID[id] == nil {
					http.Error(w, fmt.Sprintf("list item not found by id: %v", entry), http.StatusNotFound)
					return
				}
				ids = append(ids, id)
			}
			for _, id := range ids {
				index := slices.Index(fk.links[canon], id)
				switch {
				case r.Method == http.MethodPost && index < 0:
					fk.links[canon] = append(fk.links[canon], id)
				case r.Method == http.MethodDelete && index >= 0:
					fk.links[canon] = slices.Delete(fk.links[canon], index, index+1)
				}
			}
			if len(fk.links[canon]) == 0 {
				delete(fk.links, canon)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// mappings is the answer of a mappings listing (…/role-mappings,
// …/scope-mappings) as Keycloak gives it: the realm roles and, by clientId,
// the client roles that are linked below the path. A key with no member is absent.
func (fk *fakeKeycloak) mappings(canon string) map[string]interface{} {
	views := func(path string) []interface{} {
		var list []interface{}
		for _, id := range fk.links[path] {
			if object := fk.byID[id]; object != nil {
				list = append(list, fakeView(object))
			}
		}
		return list
	}
	answer := map[string]interface{}{}
	if realm := views(canon + "/realm"); realm != nil {
		answer["realmMappings"] = realm
	}
	clients := map[string]interface{}{}
	for path := range fk.links {
		id, ok := strings.CutPrefix(path, canon+"/clients/")
		client := fk.byID[id]
		if list := views(path); ok && client != nil && list != nil {
			clients[fmt.Sprint(client["clientId"])] = map[string]interface{}{"id": id, "client": client["clientId"], "mappings": list}
		}
	}
	if len(clients) > 0 {
		answer["clientMappings"] = clients
	}
	return answer
}

// create stores a new object in the collection.
func (fk *fakeKeycloak) create(w http.ResponseWriter, collection string, object map[string]interface{}) {
	fk.dropZero(object)
	fk.addEmbeddedDefaults(object)
	name := collection[strings.LastIndex(collection, "/")+1:]
	if field, ok := fakeUniqueNames[name]; ok {
		for _, existing := range fk.collections[collection] {
			if existing[field] == object[field] {
				http.Error(w, fmt.Sprintf("%s %v exists", field, object[field]), http.StatusConflict)
				return
			}
		}
	}
	// As Keycloak for most types: the id in the body is not used. A component keeps it.
	id, _ := object["id"].(string)
	if name != "components" {
		id = ""
	}
	if fk.byID[id] != nil {
		http.Error(w, "id exists", http.StatusConflict)
		return
	}
	if id == "" {
		fk.nextID++
		id = fmt.Sprintf("%s-0000-4000-8000-%012d", fk.idPrefix, fk.nextID)
	}
	if name == "instances" {
		// An identity provider has no id field, only an internal id.
		delete(object, "id")
		object["internalId"] = id
	} else {
		object["id"] = id
		fk.byID[id] = object
		fk.home[id] = collection
	}
	// The owner is the object two segments up (…/{owner}/roles, …/{owner}/children).
	ownerPath := collection[:strings.LastIndex(collection, "/")]
	owner := fk.find(ownerPath[:max(strings.LastIndex(ownerPath, "/"), 0)], ownerPath[strings.LastIndex(ownerPath, "/")+1:])
	switch name {
	case "children":
		object["parentId"] = owner["id"]
	case "components":
		// As Keycloak: a component with no parent has the id of the realm.
		if object["parentId"] == nil {
			object["parentId"] = owner["id"]
		}
	case "roles":
		object["containerId"] = owner["id"]
		object["clientRole"] = owner["clientId"] != nil
	}
	fk.collections[collection] = append(fk.collections[collection], object)
	if name == "realms" && fk.serverDefaults {
		attributes, _ := object["attributes"].(map[string]interface{})
		if attributes == nil {
			attributes = map[string]interface{}{}
		}
		attributes["cibaBackchannelTokenDeliveryMode"] = "poll"
		object["attributes"] = attributes
		fk.nextID++
		client := map[string]interface{}{
			"id": fmt.Sprintf("%s-0000-4000-8000-%012d", fk.idPrefix, fk.nextID), "clientId": fakeBuiltInClient, "enabled": true, "bearerOnly": true,
			"defaultClientScopes": []interface{}{"web-origins", "acr", "roles", "profile"},
		}
		clients := collection + "/" + fakeKey(collection, object) + "/clients"
		fk.byID[client["id"].(string)], fk.home[client["id"].(string)] = client, clients
		fk.collections[clients] = append(fk.collections[clients], client)
	}
	w.Header().Set("Location", fk.server.URL+"/"+collection+"/"+fakeKey(collection, object))
	w.WriteHeader(http.StatusCreated)
}

// fakeClientAttributes are attributes that Keycloak adds to each client and
// keeps when an update does not send them.
var fakeClientAttributes = map[string]string{"realm_client": "false", "backchannel.logout.session.required": "true"}

// addEmbeddedDefaults adds the server defaults of embeddedDefaults to the object.
func (fk *fakeKeycloak) addEmbeddedDefaults(object map[string]interface{}) {
	if !fk.embeddedDefaults {
		return
	}
	mappers, _ := object["protocolMappers"].([]interface{})
	for _, item := range mappers {
		mapper, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if _, has := mapper["id"]; !has {
			fk.nextID++
			mapper["id"] = fmt.Sprintf("%s-0000-4000-8000-%012d", fk.idPrefix, fk.nextID)
		}
		if _, has := mapper["consentRequired"]; !has {
			mapper["consentRequired"] = false
		}
	}
	if object["clientId"] == nil {
		return
	}
	attributes, _ := object["attributes"].(map[string]interface{})
	if attributes == nil {
		attributes = map[string]interface{}{}
		object["attributes"] = attributes
	}
	for key, value := range fakeClientAttributes {
		if _, has := attributes[key]; !has {
			attributes[key] = value
		}
	}
}

// dropZero removes the fields of dropZeroFields that have the zero value.
func (fk *fakeKeycloak) dropZero(object map[string]interface{}) {
	for _, field := range fk.dropZeroFields {
		if value, ok := object[field]; ok && (value == "" || value == false) {
			delete(object, field)
		}
	}
}

// fakeBuiltInClient is the client that the fake makes with each realm when serverDefaults is set.
const fakeBuiltInClient = "realm-management"

// fakeSetFields are the top-level fields that Keycloak keeps as a set.
var fakeSetFields = []string{"redirectUris", "webOrigins", "defaultClientScopes", "optionalClientScopes"}

// view is fakeView, with the fields of fakeSetFields and the lists in config
// (the values of a component) in reverse order when reorderLists is set.
func (fk *fakeKeycloak) view(object map[string]interface{}) map[string]interface{} {
	view := fakeView(object)
	if !fk.reorderLists {
		return view
	}
	view = maps.Clone(view)
	if config, ok := view["config"].(map[string]interface{}); ok {
		config = maps.Clone(config)
		for key, value := range config {
			if list, ok := value.([]interface{}); ok {
				reversed := slices.Clone(list)
				slices.Reverse(reversed)
				config[key] = reversed
			}
		}
		view["config"] = config
	}
	for _, field := range fakeSetFields {
		if list, ok := view[field].([]interface{}); ok {
			reversed := slices.Clone(list)
			slices.Reverse(reversed)
			view[field] = reversed
		}
	}
	return view
}

// fakeView is the object as a GET shows it: the client secret in config is
// masked, and the credentials are not shown (Keycloak does not return them).
func fakeView(object map[string]interface{}) map[string]interface{} {
	if _, ok := object["credentials"]; ok {
		object = maps.Clone(object)
		delete(object, "credentials")
	}
	config, ok := object["config"].(map[string]interface{})
	if !ok || config["clientSecret"] == nil {
		return object
	}
	view := make(map[string]interface{}, len(object))
	for key, value := range object {
		view[key] = value
	}
	masked := make(map[string]interface{}, len(config))
	for key, value := range config {
		masked[key] = value
	}
	masked["clientSecret"] = fakeSecretMask
	view["config"] = masked
	return view
}

func fakeWrite(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
