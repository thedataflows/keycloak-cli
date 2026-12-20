package manifest_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/pkg/kcapi"
	"github.com/thedataflows/keycloak-cli/pkg/manifest"
)

// TestLive_ExportMatchesItsRealm (ADR 0003, read-only): the canonical export
// of a realm, written to a file and loaded again, matches the realm. A second
// export is equal, a dry run of the export writes nothing, and no
// relationship is in the export two times.
func TestLive_ExportMatchesItsRealm(t *testing.T) {
	env := newLiveEnv(t)
	for _, realm := range env.readOnlyRealms(t) {
		t.Run(realm, func(t *testing.T) {
			first := env.export(t, realm)

			seen := make(map[string]int)
			for _, relationship := range env.load(t, first).Relationships {
				seen[relationship.Kind+" "+relationship.Path+" "+string(relationship.Data)]++
			}
			for relationship, count := range seen {
				if count > 1 {
					t.Errorf("relationship is %d times in the export: %.200s", count, relationship)
				}
			}

			report := env.compare(t, env.load(t, first), realm)
			assert.True(t, report.Match, "the export of %s does not match its realm", realm)

			second := env.export(t, realm)
			diff := liveExportDiff(env.svc.Spec(), env.load(t, first), env.load(t, second))
			assert.Empty(t, diff, "the second export of %s is not equal to the first", realm)

			dryRun, writes := env.apply(t, first, manifest.ApplyOptions{DryRun: true})
			assert.Zero(t, dryRun.Failed, "dry run of the export of %s", realm)
			assert.Zero(t, writes, "a dry run must send no write request")
		})
	}
}

// TestLive_ApplyTwiceAndRoundTrip (ADR 0002, ADR 0003): a second apply of a
// manifest creates nothing, and the apply of the export of a realm to that
// realm sends no write request.
func TestLive_ApplyTwiceAndRoundTrip(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	generated, _ := env.seed(t, realm)

	second, secondWrites := env.apply(t, generated, manifest.ApplyOptions{})
	assert.Zero(t, second.Failed, "second apply of the generated manifest")
	assert.Equal(t, liveActions(second)["updated"], secondWrites, "the second apply must send one write request for each updated object and no other")
	assert.Zero(t, liveActions(second)["created"], "the second apply must create nothing")
	// Only an object with a write-only value can be updated again: the server
	// does not return the value, so the apply cannot compare it.
	env.assertUpdatedHaveWriteOnlyValue(t, env.load(t, generated), second)

	first := env.export(t, realm)
	exportApply, writes := env.apply(t, first, manifest.ApplyOptions{})
	assert.Zero(t, exportApply.Failed, "apply of the export to its realm")
	assert.Zero(t, liveActions(exportApply)["created"], "the apply of the export must create nothing")
	assert.Zero(t, writes, "the apply of the export to its realm must send no write request")

	diff := liveExportDiff(env.svc.Spec(), env.load(t, first), env.load(t, env.export(t, realm)))
	assert.Empty(t, diff, "the export after the apply is not equal to the export before")

	report := env.compare(t, env.load(t, first), realm)
	assert.True(t, report.Match, "the export does not match its realm")

	// Negative control: one changed field of one client must be a difference
	// for compare and one update for apply.
	changed := env.load(t, first)
	seeded := env.load(t, generated).Resources
	index := slices.IndexFunc(changed.Resources, func(resource manifest.Resource) bool {
		return resource.Type == "client" && resource.ParentType == "" && slices.ContainsFunc(seeded, func(seed manifest.Resource) bool {
			return seed.Type == "client" && env.svc.Spec().NameOf(seed) == env.svc.Spec().NameOf(resource)
		})
	})
	require.GreaterOrEqual(t, index, 0, "the export has no client of the generated manifest")
	client := changed.Resources[index]
	client.Data["description"] = "changed by the live test"
	report = env.compare(t, changed, realm)
	assert.False(t, report.Match, "compare must find the changed description of client %s", env.svc.Spec().NameOf(client))
	if assert.Len(t, report.MismatchedResources, 1) {
		assert.Equal(t, env.svc.Spec().NameOf(client), env.svc.Spec().NameOf(report.MismatchedResources[0].Expected))
	}
	changedApply, writes := env.applyLoaded(t, changed, manifest.ApplyOptions{})
	assert.Zero(t, changedApply.Failed, "apply of the changed export")
	assert.Equal(t, 1, liveActions(changedApply)["updated"], "the apply must update the changed client and no other object")
	assert.Positive(t, writes, "the apply of the changed export must send a write request")
}

// TestLive_ExportAppliesToEmptyRealm (ADR 0003): the export of a realm, with
// the realm renamed, makes an equal realm on a server that does not have it.
func TestLive_ExportAppliesToEmptyRealm(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	copyRealm := realm + "-b"
	t.Cleanup(func() { env.deleteRealm(t, copyRealm) })
	env.seed(t, realm)

	export, err := os.ReadFile(env.export(t, realm))
	require.NoError(t, err)
	renamed := filepath.Join(t.TempDir(), "export.json")
	require.NoError(t, os.WriteFile(renamed, []byte(strings.ReplaceAll(string(export), realm, copyRealm)), 0o600))

	first, _ := env.apply(t, renamed, manifest.ApplyOptions{})
	assert.Zero(t, first.Failed, "apply of the renamed export to a server without the realm")

	second, writes := env.apply(t, renamed, manifest.ApplyOptions{})
	assert.Zero(t, second.Failed, "second apply of the renamed export")
	assert.Zero(t, liveActions(second)["created"], "the second apply must create nothing")
	assert.Zero(t, writes, "the second apply must send no write request")

	report := env.compare(t, env.load(t, renamed), copyRealm)
	assert.True(t, report.Match, "the renamed export does not match realm %s", copyRealm)
	if writes > 0 {
		env.logDifferences(t, env.load(t, renamed), copyRealm, "realm", "component")
	}
}

// TestLive_OmittedObjectStaysAndDeleteIsExplicit (ADR 0002): an object that
// is not in the manifest stays on the server. Only a delete run deletes.
func TestLive_OmittedObjectStaysAndDeleteIsExplicit(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	generated, _ := env.seed(t, realm)

	withoutUser := env.load(t, generated)
	userIndex := slices.IndexFunc(withoutUser.Resources, func(resource manifest.Resource) bool { return resource.Type == "user" })
	require.GreaterOrEqual(t, userIndex, 0)
	user := withoutUser.Resources[userIndex]
	userID, _ := user.Data["id"].(string)
	require.NotEmpty(t, userID)
	withoutUser.Resources = slices.Delete(withoutUser.Resources, userIndex, userIndex+1)
	withoutUser.Relationships = slices.DeleteFunc(withoutUser.Relationships, func(relationship manifest.RelationshipOperation) bool {
		return strings.Contains(relationship.Path, userID) || strings.Contains(string(relationship.Data), userID)
	})

	deletesBefore := env.transport.snapshot()[http.MethodDelete]
	omitted, _ := env.applyLoaded(t, withoutUser, manifest.ApplyOptions{})
	assert.Zero(t, omitted.Failed, "apply of the manifest without user %s", env.svc.Spec().NameOf(user))
	assert.Zero(t, env.transport.snapshot()[http.MethodDelete]-deletesBefore, "an apply must send no DELETE request")
	kept, err := env.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: realm, Resources: "user", Filter: env.svc.Spec().NameOf(user)})
	require.NoError(t, err)
	assert.Len(t, kept.Resources, 1, "user %s must stay: it is only omitted from the manifest", env.svc.Spec().NameOf(user))

	withoutRealm := func() manifest.LoadResult {
		loaded := env.load(t, generated)
		loaded.Resources = slices.DeleteFunc(loaded.Resources, func(resource manifest.Resource) bool { return resource.Type == "realm" })
		return loaded
	}
	deleted, _ := env.applyLoaded(t, withoutRealm(), manifest.ApplyOptions{Delete: true})
	assert.Zero(t, deleted.Failed, "delete run")

	expected := withoutRealm().Resources
	types := make(map[string]struct{})
	for _, resource := range expected {
		types[resource.Type] = struct{}{}
	}
	after, err := env.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: realm, Resources: strings.Join(slices.Sorted(maps.Keys(types)), ",")})
	require.NoError(t, err)
	left := 0
	for _, resource := range expected {
		if slices.ContainsFunc(after.Resources, func(actual manifest.Resource) bool {
			return actual.Type == resource.Type && actual.ParentType == resource.ParentType && env.svc.Spec().NameOf(actual) == env.svc.Spec().NameOf(resource)
		}) {
			left++
			t.Errorf("%s %q is still on the server after the delete run", resource.Type, env.svc.Spec().NameOf(resource))
		}
	}
	t.Logf("delete run: %d of %d manifest objects are gone, %d objects of these types stay in the realm", len(expected)-left, len(expected), len(after.Resources))

	again, _ := env.applyLoaded(t, withoutRealm(), manifest.ApplyOptions{Delete: true})
	assert.Zero(t, again.Failed, "second delete run")
}

// TestLive_PartialNestedMapConverges (ADR 0002): the manifest of a realm has
// one key of the attributes, and the server adds its own keys. The third
// apply of the same manifest sends no write request.
func TestLive_PartialNestedMapConverges(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	loaded := func() manifest.LoadResult {
		return manifest.LoadResult{Resources: []manifest.Resource{{Type: "realm", Realm: realm, Data: map[string]interface{}{
			"realm": realm, "enabled": true, "attributes": map[string]interface{}{"frontendUrl": "http://example.invalid"},
		}}}}
	}
	for run := 1; run <= 3; run++ {
		report, writes := env.applyLoaded(t, loaded(), manifest.ApplyOptions{})
		assert.Zero(t, report.Failed, "apply %d", run)
		for _, result := range report.Results {
			t.Logf("apply %d: %s %q action=%s, %d write requests", run, result.Resource, result.Name, result.Action, writes)
		}
		if run > 1 && writes > 0 {
			env.logDifferences(t, loaded(), realm, "realm")
		}
		if run == 3 {
			assert.Zero(t, writes, "the third apply of the same manifest must send no write request")
		}
	}
}

// TestLive_PartialManifestConverges (ADR 0002): hand-written objects that
// omit keys that the server adds. The third apply of the same manifest sends
// a write only for an object with a write-only value. Each other update is
// in the test log as type.field.key = server value, and the test fails.
func TestLive_PartialManifestConverges(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	spec := env.svc.Spec()
	loaded := func() manifest.LoadResult {
		mapper := func() []interface{} {
			return []interface{}{map[string]interface{}{
				"name": "partial-mapper", "protocol": "openid-connect", "protocolMapper": "oidc-usermodel-attribute-mapper",
				"config": map[string]interface{}{"user.attribute": "a", "claim.name": "a"},
			}}
		}
		object := func(resourceType, parentType string, data map[string]interface{}) manifest.Resource {
			return manifest.Resource{Type: resourceType, Realm: realm, ParentType: parentType, Data: data}
		}
		return manifest.LoadResult{Resources: []manifest.Resource{
			object("realm", "", map[string]interface{}{"realm": realm, "enabled": true}),
			object("clientscope", "", map[string]interface{}{"name": "partial-scope", "protocol": "openid-connect", "protocolMappers": mapper()}),
			object("client", "", map[string]interface{}{"clientId": "partial-client", "protocol": "openid-connect", "protocolMappers": mapper(), "attributes": map[string]interface{}{"a": "1"}}),
			object("group", "", map[string]interface{}{"name": "partial-group"}),
			object("group", "group", map[string]interface{}{"name": "partial-sub", "groupId": "partial-group"}),
			object("user", "", map[string]interface{}{"username": "partial-user"}),
			object("identityprovider", "", map[string]interface{}{"alias": "partial-idp", "providerId": "oidc", "config": map[string]interface{}{"clientId": "x", "clientSecret": "y"}}),
		}}
	}
	for run := 1; run <= 3; run++ {
		report, writes := env.applyLoaded(t, loaded(), manifest.ApplyOptions{})
		require.Zero(t, report.Failed, "apply %d", run)
		if run < 3 {
			continue
		}
		permitted := 0
		for _, result := range report.Results {
			if result.Action != "updated" {
				continue
			}
			manifestObjects := loaded().Resources
			index := slices.IndexFunc(manifestObjects, func(resource manifest.Resource) bool {
				return resource.Type == result.Resource && spec.NameOf(resource) == result.Name
			})
			require.GreaterOrEqual(t, index, 0, "updated %s %q is not an object of the manifest", result.Resource, result.Name)
			differences := env.serverDifferences(t, realm, manifestObjects[index])
			for _, difference := range differences {
				t.Logf("apply 3 updated %s %q: %s", result.Resource, result.Name, difference)
			}
			fields, err := spec.WriteOnlyFields(result.Resource)
			require.NoError(t, err)
			if liveHasKey(manifestObjects[index].Data, fields) {
				permitted++
				continue
			}
			t.Errorf("apply 3 updated %s %q, which has no write-only value: %v", result.Resource, result.Name, differences)
		}
		assert.Equal(t, permitted, writes, "the third apply must send a write request only for each object with a write-only value")
	}
}

// TestLive_YAMLExportRoundTrip (ADR 0003): the canonical export of a realm as
// a YAML file, loaded with the library and applied to its realm, changes
// nothing.
func TestLive_YAMLExportRoundTrip(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	env.seed(t, realm)

	loaded := env.load(t, env.exportAs(t, realm, "yaml"))
	require.NotEmpty(t, loaded.Resources, "the YAML export has no resource")
	require.NotEmpty(t, loaded.Relationships, "the YAML export has no relationship")
	report, writes := env.applyLoaded(t, loaded, manifest.ApplyOptions{})
	assert.Zero(t, report.Failed, "apply of the YAML export to its realm")
	assert.Equal(t, map[string]int{"unchanged": len(report.Results)}, liveActions(report), "each result of the apply of the YAML export must be unchanged")
	assert.Zero(t, writes, "the apply of the YAML export to its realm must send no write request")
}

// TestLive_FetchCostOfLargeRealm (read-only) measures the GET requests of one
// export fetch of the realm KEYCLOAK_LIVE_COST_REALM. It stops the fetch
// when the fetch passes liveCostBudget requests, and fails.
func TestLive_FetchCostOfLargeRealm(t *testing.T) {
	realm := os.Getenv("KEYCLOAK_LIVE_COST_REALM")
	if realm == "" {
		t.Skip("KEYCLOAK_LIVE_COST_REALM is not set")
	}
	env := newLiveEnv(t)
	gets := func() int { return env.transport.snapshot()[http.MethodGet] }
	before := gets()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if gets()-before > liveCostBudget {
				cancel()
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()

	start := time.Now()
	report, err := env.svc.Fetch(ctx, manifest.FetchQuery{Realm: realm, Resources: liveCoreTypes, IncludeRelationships: true, Depth: 2})
	stopped := ctx.Err() != nil
	t.Logf("fetch of %s: %d GET requests in %s, stopped=%v, %d resources, %d relationships, %d failures, error %v",
		realm, gets()-before, time.Since(start).Round(time.Second), stopped, len(report.Resources), len(report.Relationships), len(report.Failures), err)
	assert.False(t, stopped, "one fetch of %s needs more than %d GET requests", realm, liveCostBudget)
}

// TestLive_EveryCollectionTypeIsFetchable (ADR 0004, read-only): each
// resource type of the spec with a collection GET is fetched with no failure,
// but for the statuses with which the server says that it does not have the
// collection.
func TestLive_EveryCollectionTypeIsFetchable(t *testing.T) {
	env := newLiveEnv(t)
	contracts, err := env.svc.Spec().ResourceContracts()
	require.NoError(t, err)

	total, read, absent := 0, 0, 0
	for _, resourceType := range slices.Sorted(maps.Keys(contracts)) {
		if _, err := env.svc.Spec().Resolver().ResolveResourceOperation(resourceType, "", http.MethodGet, kcapi.OperationCollection); err != nil {
			continue
		}
		total++
		report, err := env.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: "master", Resources: resourceType})
		if err != nil {
			t.Errorf("fetch %s: %v", resourceType, err)
			continue
		}
		notListable := false
		var statuses []int
		for _, failure := range report.Failures {
			if errors.Is(failure.Err, manifest.ErrNotListable) {
				// The best candidate of the resolver was an item path: the type
				// has no collection GET, and the fetch reports that.
				notListable = true
				continue
			}
			statuses = append(statuses, liveStatus(failure.Err))
		}
		if notListable {
			total--
			t.Logf("fetch %s: reported as not listable, not a type with a collection GET", resourceType)
			continue
		}
		if len(statuses) > 0 {
			slices.Sort(statuses)
			t.Logf("fetch %s: %d objects, statuses of the failures %v", resourceType, len(report.Resources), statuses)
		}
		switch liveFetchClass(len(report.Resources), statuses) {
		case "read":
			read++
		case "absent":
			absent++
		default:
			for _, failure := range report.Failures {
				t.Errorf("fetch %s: %s", resourceType, failure)
			}
		}
	}
	t.Logf("%d of %d resource types with a collection GET are read; %d types have no object, the server says that it does not have their collections (the spec has %d types)", read, total, absent, len(contracts))
}

// TestLive_EveryRealmGetOperationInvokes (ADR 0001, read-only): each GET
// operation of the spec that has only the realm in its path is invoked with
// no validation error.
func TestLive_EveryRealmGetOperationInvokes(t *testing.T) {
	env := newLiveEnv(t)
	operations, err := env.client.Operations(kcapi.OpFilter{Method: kcapi.Get})
	require.NoError(t, err)
	placeholder := regexp.MustCompile(`\{[^}]+\}`)
	onlyRealm := []string{"{" + env.svc.Spec().RealmParam() + "}"}

	total, good := 0, 0
	for _, operation := range operations {
		if !slices.Equal(placeholder.FindAllString(operation.Path, -1), onlyRealm) {
			continue
		}
		if slices.ContainsFunc(operation.Params, func(param kcapi.Param) bool { return param.In == "query" && param.Required }) {
			t.Logf("not invoked, a query parameter is necessary: GET %s", operation.Path)
			continue
		}
		total++
		_, err := env.client.Invoke(context.Background(), kcapi.Call{Path: operation.Path, Verb: kcapi.Get, Realm: "master"})
		switch status := liveStatus(err); {
		case err == nil:
			good++
		case status == http.StatusNotImplemented || status == http.StatusNotFound:
			good++
			t.Logf("GET %s: the server gives status %d", operation.Path, status)
		default:
			t.Errorf("GET %s: %v", operation.Path, err)
		}
	}
	t.Logf("%d of %d GET operations with only the realm in the path are invoked with no error", good, total)
}

// TestLive_RelationshipKindsMatchDirectReads (ADR 0005): the number of
// relationships of each kind in a fetch is the number that direct reads of
// the relationship paths give for the same parents, and the fetch has each
// relationship of the manifest that made the realm.
func TestLive_RelationshipKindsMatchDirectReads(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	generated, _ := env.seed(t, realm)
	spec := env.svc.Spec()

	// The generated manifest has no relationship between two different parent
	// types. Add one: a role of the first client for the first user.
	pair := env.load(t, generated)
	first := func(resourceType string) string {
		index := slices.IndexFunc(pair.Resources, func(resource manifest.Resource) bool {
			return resource.Type == resourceType && resource.ParentType == ""
		})
		require.GreaterOrEqual(t, index, 0, "the generated manifest has no %s", resourceType)
		return env.svc.Spec().NameOf(pair.Resources[index])
	}
	user, client := first("user"), first("client")
	mapping, err := manifest.NewRelationshipOperation("{realm}/users/{user-id}/role-mappings/clients/{client-id}", http.MethodPost,
		map[string]string{"realm": realm, "user-id": user, "client-id": client}, []interface{}{map[string]interface{}{"name": "live-reader"}})
	require.NoError(t, err)
	mapping.Kind = "user-client-role-mapping"
	pairApply, _ := env.applyLoaded(t, manifest.LoadResult{
		Resources:     []manifest.Resource{{Type: "role", Realm: realm, ParentType: "client", Data: map[string]interface{}{"name": "live-reader", "clientUuid": client}}},
		Relationships: []manifest.RelationshipOperation{mapping},
	}, manifest.ApplyOptions{})
	require.Zero(t, pairApply.Failed, "apply of the role of client %s and its mapping to user %s", client, user)

	getsBefore := env.transport.snapshot()[http.MethodGet]
	fetched, err := env.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: realm, Resources: liveCoreTypes, IncludeRelationships: true})
	require.NoError(t, err)
	t.Logf("fetch of %s with relationships: %d GET requests", realm, env.transport.snapshot()[http.MethodGet]-getsBefore)
	for _, failure := range fetched.Failures {
		if !failure.NotFound {
			t.Errorf("fetch failure: %s", failure)
		}
	}
	patterns, err := spec.DiscoverRelationshipPatterns()
	require.NoError(t, err)

	inFetch := make(map[string]int)
	for _, relationship := range fetched.Relationships {
		inFetch[relationship.Kind]++
	}
	kinds := 0
	for _, pattern := range patterns {
		// The parents of the kind: those of the fetched relationships, and each
		// fetched object of the parent type when the path has one parent.
		parents := spec.Resolver().PathParents(pattern.Path)
		sets := make(map[string]kcapi.P)
		add := func(value func(parent kcapi.PathParent) string) {
			set := kcapi.P{spec.RealmParam(): realm}
			for _, parent := range parents {
				if set[parent.Placeholder] = value(parent); set[parent.Placeholder] == "" {
					return
				}
			}
			sets[fmt.Sprint(set)] = set
		}
		for _, relationship := range fetched.Relationships {
			if relationship.Kind == pattern.Kind {
				add(func(parent kcapi.PathParent) string { return relationship.PathParams[parent.Placeholder] })
			}
		}
		if len(parents) <= 1 {
			for _, resource := range fetched.Resources {
				if len(parents) == 0 || (resource.Type == parents[0].Type && resource.ParentType == "") {
					add(func(parent kcapi.PathParent) string { return spec.Resolver().ParentPathValue(parent, resource) })
				}
			}
		}

		direct := 0
		for _, set := range sets {
			items, err := env.client.ListAll(context.Background(), kcapi.Call{Path: pattern.Path, Verb: kcapi.Get, Params: set})
			if err != nil && items == nil {
				if !errors.Is(err, kcapi.ErrNotFound) {
					t.Errorf("%s: direct read of %s: %v", pattern.Kind, kcapi.RenderPath(pattern.Path, set), err)
				}
				continue
			}
			switch {
			case !pattern.BulkPayload:
				direct += len(items)
			case len(items) > 0:
				direct++
			}
		}
		if inFetch[pattern.Kind] > 0 || direct > 0 {
			kinds++
			t.Logf("%s: %d in the fetch, %d from direct reads of %d parents", pattern.Kind, inFetch[pattern.Kind], direct, len(sets))
		}
		assert.Equal(t, direct, inFetch[pattern.Kind], "relationship kind %s (%s)", pattern.Kind, pattern.Path)
	}
	t.Logf("%d relationship kinds with relationships, %d kinds in the spec, %d relationships in the fetch", kinds, len(patterns), len(fetched.Relationships))

	// The parents of a pair kind come from the fetch itself, so the direct
	// reads cannot find a lost pair. The manifest is the independent source.
	seeded := make(map[string]map[string]struct{})
	for _, relationship := range append(pair.Relationships, mapping) {
		if seeded[relationship.Kind] == nil {
			seeded[relationship.Kind] = make(map[string]struct{})
		}
		seeded[relationship.Kind][relationship.Path] = struct{}{}
	}
	require.NotEmpty(t, seeded, "the generated manifest has no relationship")
	for _, kind := range slices.Sorted(maps.Keys(seeded)) {
		t.Logf("%s: %d in the manifest, %d in the fetch", kind, len(seeded[kind]), inFetch[kind])
		assert.GreaterOrEqual(t, inFetch[kind], len(seeded[kind]), "the fetch lost relationships of kind %s", kind)
	}
}
