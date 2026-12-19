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
			for _, relationship := range liveLoad(t, first).Relationships {
				seen[relationship.Kind+" "+relationship.Path+" "+string(relationship.Data)]++
			}
			for relationship, count := range seen {
				if count > 1 {
					t.Errorf("relationship is %d times in the export: %.200s", count, relationship)
				}
			}

			report := env.compare(t, liveLoad(t, first), realm)
			assert.True(t, report.Match, "the export of %s does not match its realm", realm)

			second := env.export(t, realm)
			diff := liveExportDiff(liveLoad(t, first), liveLoad(t, second))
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

	second, _ := env.apply(t, generated, manifest.ApplyOptions{})
	assert.Zero(t, second.Failed, "second apply of the generated manifest")
	assert.Zero(t, liveActions(second)["created"], "the second apply must create nothing")
	t.Logf("still updated in the second apply: %d objects (see the apply lines above)", liveActions(second)["updated"])

	first := env.export(t, realm)
	exportApply, writes := env.apply(t, first, manifest.ApplyOptions{})
	assert.Zero(t, exportApply.Failed, "apply of the export to its realm")
	assert.Zero(t, liveActions(exportApply)["created"], "the apply of the export must create nothing")
	assert.Zero(t, writes, "the apply of the export to its realm must send no write request")

	diff := liveExportDiff(liveLoad(t, first), liveLoad(t, env.export(t, realm)))
	assert.Empty(t, diff, "the export after the apply is not equal to the export before")

	report := env.compare(t, liveLoad(t, first), realm)
	assert.True(t, report.Match, "the export does not match its realm")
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

	report := env.compare(t, liveLoad(t, renamed), copyRealm)
	assert.True(t, report.Match, "the renamed export does not match realm %s", copyRealm)
	if writes > 0 {
		env.logDifferences(t, liveLoad(t, renamed), copyRealm, "realm", "component")
	}
}

// TestLive_OmittedObjectStaysAndDeleteIsExplicit (ADR 0002): an object that
// is not in the manifest stays on the server. Only a delete run deletes.
func TestLive_OmittedObjectStaysAndDeleteIsExplicit(t *testing.T) {
	env := newLiveEnv(t)
	realm := env.throwawayRealm(t)
	generated, _ := env.seed(t, realm)

	withoutUser := liveLoad(t, generated)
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
	assert.Zero(t, omitted.Failed, "apply of the manifest without user %s", user.Name())
	assert.Zero(t, env.transport.snapshot()[http.MethodDelete]-deletesBefore, "an apply must send no DELETE request")
	kept, err := env.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: realm, Resources: "user", Filter: user.Name()})
	require.NoError(t, err)
	assert.Len(t, kept.Resources, 1, "user %s must stay: it is only omitted from the manifest", user.Name())

	withoutRealm := func() manifest.LoadResult {
		loaded := liveLoad(t, generated)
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
			return actual.Type == resource.Type && actual.ParentType == resource.ParentType && actual.Name() == resource.Name()
		}) {
			left++
			t.Errorf("%s %q is still on the server after the delete run", resource.Type, resource.Name())
		}
	}
	t.Logf("delete run: %d of %d manifest objects are gone, %d objects of these types stay in the realm", len(expected)-left, len(expected), len(after.Resources))

	again, _ := env.applyLoaded(t, withoutRealm(), manifest.ApplyOptions{Delete: true})
	assert.Zero(t, again.Failed, "second delete run")
}

// TestLive_EveryCollectionTypeIsFetchable (ADR 0004, read-only): each
// resource type of the spec with a collection GET is fetched with no failure,
// but for the statuses with which the server says that it does not have the
// collection.
func TestLive_EveryCollectionTypeIsFetchable(t *testing.T) {
	env := newLiveEnv(t)
	contracts, err := env.svc.Spec().ResourceContracts()
	require.NoError(t, err)

	total, clean := 0, 0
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
		failed := false
		absent := make(map[int]int)
		for _, failure := range report.Failures {
			switch status := liveStatus(failure.Err); {
			case errors.Is(failure.Err, manifest.ErrNotListable):
				// The best candidate of the resolver was an item path: the type
				// has no collection GET, and the fetch reports that.
				total--
				failed = true
				t.Logf("fetch %s: reported as not listable, not a type with a collection GET", resourceType)
			case slices.Contains([]int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusNotImplemented}, status):
				// An answer of the server, not a fault of the library.
				absent[status]++
			default:
				failed = true
				t.Errorf("fetch %s: %s", resourceType, failure)
			}
		}
		if len(absent) > 0 {
			t.Logf("fetch %s: %d objects, server statuses of absent collections (status: count) %v", resourceType, len(report.Resources), absent)
		}
		if !failed {
			clean++
		}
	}
	t.Logf("%d of %d resource types with a collection GET are fetched with no failure (the spec has %d types)", clean, total, len(contracts))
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

// TestLive_RelationshipKindsMatchDirectReads (ADR 0005, read-only): the
// number of relationships of each kind in a fetch is the number that direct
// reads of the relationship paths give for the same parents.
func TestLive_RelationshipKindsMatchDirectReads(t *testing.T) {
	env := newLiveEnv(t)
	const realm = "sync-source"
	if !slices.Contains(env.serverRealms(t), realm) {
		t.Skipf("the server has no realm %s", realm)
	}
	spec := env.svc.Spec()
	fetched, err := env.svc.Fetch(context.Background(), manifest.FetchQuery{Realm: realm, Resources: liveCoreTypes, IncludeRelationships: true})
	require.NoError(t, err)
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
}
