package manifest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/internal/testutil"
	"github.com/thedataflows/keycloak-cli/pkg/auth"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/pkg/output"
	"github.com/thedataflows/keycloak-cli/pkg/realmgen"
	"golang.org/x/oauth2"
)

// The live conformance tests run against a real Keycloak server. They run
// only when KEYCLOAK_LIVE_BASE_URL is set. Existing realms are read-only:
// the transport refuses each write outside a throwaway realm.
const (
	liveRealmPrefix = "kcapi-conformance-"
	liveCoreTypes   = "realm,user,client,group,role,clientscope,identityprovider,organization,component,authenticationflow"
)

// liveTick limits all live tests together to 8 requests per second.
var liveTick = time.NewTicker(time.Second / 8)

// liveTransport limits the request rate, counts the requests by method and
// refuses a write that is not in a throwaway realm.
type liveTransport struct {
	t               *testing.T
	realmCollection string

	mu     sync.Mutex
	counts map[string]int
	writes []string // method and path of each write request
}

func (l *liveTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	method := req.Method
	switch {
	case method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/protocol/openid-connect/token"):
		method = "TOKEN"
	case method != http.MethodGet && !l.writeAllowed(req):
		l.t.Errorf("refused %s %s: a write is permitted only in a %s* realm", req.Method, req.URL.Path, liveRealmPrefix)
		return nil, fmt.Errorf("live test guard: refused %s %s", req.Method, req.URL.Path)
	}
	select {
	case <-liveTick.C:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	l.mu.Lock()
	l.counts[method]++
	if method != http.MethodGet && method != "TOKEN" {
		l.writes = append(l.writes, method+" "+req.URL.Path)
	}
	l.mu.Unlock()
	return http.DefaultTransport.RoundTrip(req)
}

func (l *liveTransport) writeAllowed(req *http.Request) bool {
	if strings.HasPrefix(req.URL.Path, l.realmCollection+"/"+liveRealmPrefix) && !strings.Contains(req.URL.Path, "/..") {
		return true
	}
	if req.Method != http.MethodPost || req.URL.Path != l.realmCollection || req.Body == nil {
		return false
	}
	body, err := io.ReadAll(req.Body)
	req.Body = io.NopCloser(bytes.NewReader(body))
	var realm struct {
		Realm string `json:"realm"`
	}
	return err == nil && json.Unmarshal(body, &realm) == nil && strings.HasPrefix(realm.Realm, liveRealmPrefix)
}

// snapshot returns the request counts by method. The token requests have the
// key TOKEN.
func (l *liveTransport) snapshot() map[string]int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maps.Clone(l.counts)
}

// writesSince returns the number of requests that are not GET and not token
// requests since the snapshot before.
func (l *liveTransport) writesSince(before map[string]int) int {
	writes := 0
	for method, count := range l.snapshot() {
		if method != http.MethodGet && method != "TOKEN" {
			writes += count - before[method]
		}
	}
	return writes
}

// liveAuth gets the admin token with the password grant and keeps it in
// memory only: no token goes to the environment or to a .env file.
type liveAuth struct {
	auth.Service
	http               *http.Client
	username, password string

	mu    sync.Mutex
	token oauth2.Token
}

func (a *liveAuth) AccessToken(ctx context.Context, baseURL, _, _ string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Until(a.token.Expiry) < 15*time.Second {
		token, err := a.Service.PasswordToken(context.WithValue(ctx, oauth2.HTTPClient, a.http), baseURL, "master", a.username, a.password)
		if err != nil {
			return "", err
		}
		a.token = token
	}
	return a.token.AccessToken, nil
}

func (a *liveAuth) SetEnvToken(_, _, _ string) error { return nil }

type liveEnv struct {
	svc       manifest.Service
	client    *kcapi.Client
	transport *liveTransport
	specPath  string
}

// newLiveEnv builds the manifest service and the kcapi client of a live test
// through the public constructors. It skips the test when no live server is
// configured, and it deletes the throwaway realms that a stopped run left.
func newLiveEnv(t *testing.T) *liveEnv {
	t.Helper()
	baseURL := os.Getenv("KEYCLOAK_LIVE_BASE_URL")
	if baseURL == "" {
		t.Skip("KEYCLOAK_LIVE_BASE_URL is not set")
	}
	envOr := func(name, fallback string) string {
		if value := os.Getenv(name); value != "" {
			return value
		}
		return fallback
	}
	specPath := testutil.KeycloakSpecPath(t)
	transport := &liveTransport{t: t, counts: map[string]int{}}
	httpClient := &http.Client{Transport: transport, Timeout: 2 * time.Minute}
	authSvc := &liveAuth{Service: auth.New(), http: httpClient, username: envOr("KEYCLOAK_LIVE_USERNAME", "admin"), password: envOr("KEYCLOAK_LIVE_PASSWORD", "admin")}

	svc, err := manifest.NewService(manifest.Config{BaseURL: baseURL, SpecPath: specPath, Timeout: 2 * time.Minute, Auth: authSvc, HTTP: httpClient})
	require.NoError(t, err)
	client, err := kcapi.New(kcapi.Config{BaseURL: baseURL, Spec: kcapi.SpecSource{Path: specPath}, Auth: authSvc, Timeout: 2 * time.Minute, HTTP: httpClient})
	require.NoError(t, err)
	transport.realmCollection = svc.Spec().RealmCollectionPath()

	env := &liveEnv{svc: svc, client: client, transport: transport, specPath: specPath}
	for _, realm := range env.serverRealms(t) {
		if strings.HasPrefix(realm, liveRealmPrefix) {
			t.Logf("delete throwaway realm %s that an earlier run left", realm)
			env.deleteRealm(t, realm)
		}
	}
	t.Cleanup(func() { t.Logf("requests by method: %v", transport.snapshot()) })
	return env
}

// serverRealms returns the names of all realms of the server.
func (e *liveEnv) serverRealms(t *testing.T) []string {
	t.Helper()
	report, err := e.svc.Fetch(context.Background(), manifest.FetchQuery{Resources: "realm"})
	require.NoError(t, err)
	require.Empty(t, report.Failures)
	var realms []string
	for _, realm := range report.Resources {
		realms = append(realms, realm.Name())
	}
	sort.Strings(realms)
	return realms
}

// readOnlyRealms returns the existing realms that the read-only tests use:
// KEYCLOAK_LIVE_REALMS, or each realm of the server.
func (e *liveEnv) readOnlyRealms(t *testing.T) []string {
	t.Helper()
	if list := os.Getenv("KEYCLOAK_LIVE_REALMS"); list != "" {
		return strings.Split(list, ",")
	}
	return slices.DeleteFunc(e.serverRealms(t), func(realm string) bool { return strings.HasPrefix(realm, liveRealmPrefix) })
}

// throwawayRealm returns the name of a realm that the test can write. The
// realm is deleted when the test ends, also after a failure.
func (e *liveEnv) throwawayRealm(t *testing.T) string {
	t.Helper()
	realm := fmt.Sprintf("%s%d", liveRealmPrefix, time.Now().Unix())
	t.Cleanup(func() { e.deleteRealm(t, realm) })
	return realm
}

func (e *liveEnv) deleteRealm(t *testing.T, realm string) {
	t.Helper()
	require.True(t, strings.HasPrefix(realm, liveRealmPrefix))
	realmPath := e.svc.Spec().RealmPath()
	if _, err := e.client.Invoke(context.Background(), kcapi.Call{Path: realmPath, Verb: kcapi.Delete, Realm: realm}); err != nil && !errors.Is(err, kcapi.ErrNotFound) {
		t.Errorf("delete realm %s: %v", realm, err)
	}
	if _, err := e.client.Invoke(context.Background(), kcapi.Call{Path: realmPath, Verb: kcapi.Get, Realm: realm}); !errors.Is(err, kcapi.ErrNotFound) {
		t.Errorf("realm %s is still on the server: %v", realm, err)
	}
}

// seed generates a manifest for the realm with realmgen, writes it as the
// generate command does, and applies it one time. It returns the manifest
// directory and the report of the apply.
func (e *liveEnv) seed(t *testing.T, realm string) (string, manifest.ApplyReport) {
	t.Helper()
	generated, err := realmgen.New().Generate(e.specPath, realmgen.Options{
		Realm: realm, WithUsers: 3, WithClients: 2, WithRoles: 3, WithGroups: 2,
		WithOrganizations: 1, WithIdentityProviders: 1, WithClientScopes: 1, WithAuthenticationFlows: 1,
	})
	require.NoError(t, err)
	dir := t.TempDir()
	liveWriteJSON(t, filepath.Join(dir, "realm.json"), generated.Resources)
	liveWriteJSON(t, filepath.Join(dir, "relationships.json"), map[string]interface{}{"relationships": generated.Relationships})
	report, _ := e.apply(t, dir, manifest.ApplyOptions{})
	require.Zero(t, report.Failed, "apply of the generated manifest to the new realm %s", realm)
	return dir, report
}

func liveWriteJSON(t *testing.T, path string, payload interface{}) {
	t.Helper()
	var buffer bytes.Buffer
	require.NoError(t, output.WritePayload(&buffer, payload, "json"))
	require.NoError(t, os.WriteFile(path, buffer.Bytes(), 0o600))
}

func liveLoad(t *testing.T, path string) manifest.LoadResult {
	t.Helper()
	loaded, err := manifest.LoadPaths([]string{path})
	require.NoError(t, err)
	return loaded
}

// apply loads the manifest at path and applies it. Each failed result is in
// the test log. The second result is the number of write requests.
func (e *liveEnv) apply(t *testing.T, path string, options manifest.ApplyOptions) (manifest.ApplyReport, int) {
	t.Helper()
	return e.applyLoaded(t, liveLoad(t, path), options)
}

func (e *liveEnv) applyLoaded(t *testing.T, loaded manifest.LoadResult, options manifest.ApplyOptions) (manifest.ApplyReport, int) {
	t.Helper()
	options.ContinueOnError = true
	before := e.transport.snapshot()
	report, err := e.svc.Apply(context.Background(), loaded.Resources, loaded.Relationships, options)
	writes := e.transport.writesSince(before)
	for _, result := range report.Results {
		switch {
		case result.Error != "":
			t.Logf("apply failure: %s %q action=%s status=%d: %s", result.Resource, result.Name, result.Action, result.Status, result.Error)
		case result.Action == "updated" || result.Warning != "":
			t.Logf("apply %s: %s %q %s", result.Action, result.Resource, result.Name, result.Warning)
		}
	}
	if liveActions(report)["created"] == 0 && !options.Delete {
		// An apply that creates nothing must change nothing: show what it wrote.
		e.transport.mu.Lock()
		for _, write := range e.transport.writes[len(e.transport.writes)-writes:] {
			t.Logf("apply write request: %s", write)
		}
		e.transport.mu.Unlock()
	}
	if report.Failed == 0 {
		require.NoError(t, err)
	}
	t.Logf("apply %+v: %d results %v, %d failed, %d write requests", options, len(report.Results), liveActions(report), report.Failed, writes)
	return report, writes
}

// liveActions counts the results of an apply by action.
func liveActions(report manifest.ApplyReport) map[string]int {
	actions := make(map[string]int)
	for _, result := range report.Results {
		actions[result.Action]++
	}
	return actions
}

// export fetches the core types of the realm with relationships at depth 2
// and writes the canonical export to a file, as fetch --canonicalize does.
func (e *liveEnv) export(t *testing.T, realm string) string {
	t.Helper()
	before := e.transport.snapshot()[http.MethodGet]
	report, err := e.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: realm, Resources: liveCoreTypes, IncludeRelationships: true, Depth: 2})
	require.NoError(t, err)
	absent := 0
	for _, failure := range report.Failures {
		if failure.NotFound {
			absent++
			continue
		}
		t.Errorf("fetch failure in realm %s: %s", realm, failure)
	}
	resources, relationships := manifest.NormalizeForApply(report.Resources, report.Relationships, report.RealmIDs...)
	resources = output.SanitizeResources(resources, []string{"containerId"})
	var payload interface{} = map[string]interface{}{"resources": resources, "relationships": relationships}
	if len(relationships) == 0 {
		payload = map[string]interface{}{"resources": resources}
	}
	path := filepath.Join(t.TempDir(), "export.json")
	liveWriteJSON(t, path, payload)
	t.Logf("export of %s: %d resources, %d relationships, %d optional collections absent, %d GET requests", realm, len(resources), len(relationships), absent, e.transport.snapshot()[http.MethodGet]-before)
	return path
}

// compare compares a loaded manifest with the realm with the library call
// of the compare command, and writes each difference class to the test log.
func (e *liveEnv) compare(t *testing.T, loaded manifest.LoadResult, realm string) manifest.ComparisonReport {
	t.Helper()
	report, err := e.svc.Compare(context.Background(), realm, loaded.Resources, loaded.Relationships)
	require.NoError(t, err)

	classes := make(map[string]int)
	object := func(resource manifest.Resource) string { return resource.Type + "<" + resource.ParentType }
	for _, resource := range report.MissingResources {
		classes["missing resource "+object(resource)]++
	}
	for _, resource := range report.UnexpectedResources {
		classes["unexpected resource "+object(resource)]++
	}
	for _, mismatch := range report.MismatchedResources {
		classes[fmt.Sprintf("mismatched resource %s fields %v", object(mismatch.Expected), liveDifferentFields(mismatch.Expected.Data, mismatch.Actual.Data))]++
	}
	for _, relationship := range report.MissingRelationships {
		classes["missing relationship "+relationship.Kind]++
	}
	for _, relationship := range report.UnexpectedRelationships {
		classes["unexpected relationship "+relationship.Kind]++
	}
	t.Logf("compare with %s: match=%v, %d expected resources, %d expected relationships", realm, report.Match, len(loaded.Resources), len(loaded.Relationships))
	for _, class := range slices.Sorted(maps.Keys(classes)) {
		t.Logf("  difference: %s (%d)", class, classes[class])
	}
	return report
}

// liveDifferentFields returns the names of the fields that are not equal.
func liveDifferentFields(left, right map[string]interface{}) []string {
	var fields []string
	for field, value := range left {
		if !reflect.DeepEqual(value, right[field]) {
			fields = append(fields, field)
		}
	}
	for field := range right {
		if _, ok := left[field]; !ok {
			fields = append(fields, field)
		}
	}
	sort.Strings(fields)
	return fields
}

// liveExportDiff returns the difference classes between two loaded exports,
// in any order of their objects. An empty result means equal exports.
func liveExportDiff(first, second manifest.LoadResult) []string {
	encode := func(value interface{}) string {
		data, _ := json.Marshal(value)
		return string(data)
	}
	name := func(resource manifest.Resource) string {
		return resource.Type + "<" + resource.ParentType + " " + resource.DisplayName()
	}
	items := func(loaded manifest.LoadResult) (map[string]int, map[string]string, map[string]manifest.Resource) {
		counts := make(map[string]int)
		class := make(map[string]string)
		byName := make(map[string]manifest.Resource)
		for _, resource := range loaded.Resources {
			key := encode(resource)
			counts[key]++
			class[key] = name(resource)
			byName[name(resource)] = resource
		}
		for _, relationship := range loaded.Relationships {
			key := encode(relationship)
			counts[key]++
			class[key] = "relationship " + relationship.Kind
		}
		return counts, class, byName
	}
	firstCounts, firstClass, firstByName := items(first)
	secondCounts, secondClass, secondByName := items(second)

	classes := make(map[string]int)
	oneSide := func(side string, counts, other map[string]int, class map[string]string, byName, otherByName map[string]manifest.Resource) {
		for key, count := range counts {
			if count <= other[key] {
				continue
			}
			label := class[key]
			if resource, ok := byName[label]; ok {
				label = resource.Type + "<" + resource.ParentType
				if pair, paired := otherByName[class[key]]; paired {
					label += fmt.Sprintf(" %q", resource.DisplayName())
					for _, field := range liveDifferentFields(resource.Data, pair.Data) {
						label += fmt.Sprintf(" field %s=%.300v", field, resource.Data[field])
					}
				}
			}
			classes[side+": "+label] += count - other[key]
		}
	}
	oneSide("only in the first export", firstCounts, secondCounts, firstClass, firstByName, secondByName)
	oneSide("only in the second export", secondCounts, firstCounts, secondClass, secondByName, firstByName)
	var lines []string
	for _, class := range slices.Sorted(maps.Keys(classes)) {
		lines = append(lines, fmt.Sprintf("%s (%d)", class, classes[class]))
	}
	return lines
}

// logDifferences writes to the test log each top-level field of a manifest
// object of the given types that is not equal to a new fetch of the realm,
// with the two values (key by key for a map). It reads only.
func (e *liveEnv) logDifferences(t *testing.T, loaded manifest.LoadResult, realm string, types ...string) {
	t.Helper()
	fetched, err := e.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: realm, Resources: strings.Join(types, ",")})
	require.NoError(t, err)
	show := func(key string, value interface{}) string {
		for _, secret := range []string{"secret", "private", "password"} {
			if strings.Contains(strings.ToLower(key), secret) {
				return "<not shown>"
			}
		}
		return fmt.Sprintf("%.160v", value)
	}
	for _, want := range loaded.Resources {
		if !slices.Contains(types, want.Type) || want.ParentType != "" {
			continue
		}
		index := slices.IndexFunc(fetched.Resources, func(have manifest.Resource) bool {
			if id, _ := want.Data["id"].(string); id != "" {
				return have.Type == want.Type && have.Data["id"] == id
			}
			return have.Type == want.Type && have.DisplayName() == want.DisplayName() && have.Data["providerId"] == want.Data["providerId"] && have.Data["subType"] == want.Data["subType"]
		})
		label := fmt.Sprintf("%s %q providerType=%v providerId=%v", want.Type, want.DisplayName(), want.Data["providerType"], want.Data["providerId"])
		if index < 0 {
			t.Logf("difference: %s is not in the fetch", label)
			continue
		}
		have := fetched.Resources[index].Data
		for field, value := range want.Data {
			if reflect.DeepEqual(value, have[field]) {
				continue
			}
			wantMap, _ := value.(map[string]interface{})
			haveMap, _ := have[field].(map[string]interface{})
			if wantMap == nil && haveMap == nil {
				t.Logf("difference: %s field %s: manifest %s, server %s", label, field, show(field, value), show(field, have[field]))
				continue
			}
			keys := slices.Sorted(maps.Keys(wantMap))
			for key := range haveMap {
				if _, ok := wantMap[key]; !ok {
					keys = append(keys, key)
				}
			}
			for _, key := range keys {
				if !reflect.DeepEqual(wantMap[key], haveMap[key]) {
					_, inManifest := wantMap[key]
					_, onServer := haveMap[key]
					t.Logf("difference: %s field %s key %s: manifest (present=%v) %s, server (present=%v) %s", label, field, key, inManifest, show(key, wantMap[key]), onServer, show(key, haveMap[key]))
				}
			}
		}
	}
}

// liveStatus returns the HTTP status of a kcapi error, or 0.
func liveStatus(err error) int {
	var typed *kcapi.Error
	if errors.As(err, &typed) && typed != nil {
		return typed.Status
	}
	return 0
}
