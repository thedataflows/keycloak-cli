package output_test

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

// Encoding the enabled field runs after the directory check, before publication.
type audit0054OnMarshal func()

func (f audit0054OnMarshal) MarshalJSON() ([]byte, error) {
	f()
	return []byte("true"), nil
}

func TestAudit0054DirectoryPublication(t *testing.T) {
	spec := bundledSpec(t)
	const target = "demo__user__uid-bob.json"
	assertCollision := func(t *testing.T, err error) {
		t.Helper()
		if assert.Error(t, err) && !errors.Is(err, os.ErrExist) {
			assert.ErrorContains(t, err, "already exists")
		}
	}

	for _, tc := range []struct {
		name  string
		force bool
	}{
		{"late_collision", false},
		{"force", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep me"), 0o600))
			alice := audit0046User("alice", "alice@example.test")
			bob := audit0046User("bob", "bob@example.test")
			bob.Data["enabled"] = audit0054OnMarshal(func() {
				require.NoError(t, os.WriteFile(filepath.Join(dir, target), []byte("winner"), 0o600))
			})

			err := output.WriteResourcesToDir(dir, spec, []manifest.Resource{alice, bob}, nil, "json", tc.force)

			files := audit0046Snapshot(t, dir)
			if !tc.force {
				assertCollision(t, err)
				assert.Equal(t, map[string]string{"notes.txt": "keep me", target: "winner"}, files,
					"a collision must preserve the winner and leave no Alice or staging files")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "keep me", files["notes.txt"])
			assert.Len(t, files, 3)
			loaded, err := manifest.LoadPaths(spec, []string{dir})
			require.NoError(t, err)
			bob.Data["enabled"] = true
			assert.ElementsMatch(t, []manifest.Resource{alice, bob}, loaded.Resources)
		})
	}

	t.Run("two_writers", func(t *testing.T) {
		dir := t.TempDir()
		staging := make(chan struct{})
		published := make(chan struct{})
		done := make(chan error)
		loser := audit0046User("bob", "loser@example.test")
		loser.Data["enabled"] = audit0054OnMarshal(func() {
			close(staging)
			<-published
		})
		go func() {
			done <- output.WriteResourcesToDir(dir, spec, []manifest.Resource{loser}, nil, "json", false)
		}()

		select {
		case <-staging:
		case err := <-done:
			t.Fatalf("first writer returned before staging: %v", err)
		}
		winner := []manifest.Resource{audit0046User("bob", "winner@example.test")}
		err := output.WriteResourcesToDir(dir, spec, winner, nil, "json", false)
		close(published)
		assertCollision(t, <-done)
		require.NoError(t, err)
		files := audit0046Snapshot(t, dir)
		assert.Len(t, files, 1)
		assert.Contains(t, files, target)
		loaded, err := manifest.LoadPaths(spec, []string{dir})
		require.NoError(t, err)
		assert.Equal(t, winner, loaded.Resources)
	})
}

// Issues 0046 and 0054: two directory exports without force run at the same
// time. The first passes the directory check and stages, then waits in
// encoding while the second publishes. At most one export may succeed, and the
// directory must load as exactly one complete export.
func TestAudit0054ConcurrentDirectoryExports(t *testing.T) {
	spec := bundledSpec(t)
	users := func(writer string, names []string) []manifest.Resource {
		resources := make([]manifest.Resource, 0, len(names))
		for _, name := range names {
			resources = append(resources, audit0046User(name, name+"@"+writer+".test"))
		}
		return resources
	}

	for _, tc := range []struct {
		name          string
		first, second []string
	}{
		// Control: a shared name makes the late writer collide and roll back.
		{"shared_name", []string{"alice", "bob"}, []string{"bob"}},
		{"disjoint_names", []string{"alice"}, []string{"bob"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep me"), 0o600))
			first, second := users("first", tc.first), users("second", tc.second)

			staging, release := make(chan struct{}), make(chan struct{})
			var staged, released sync.Once
			releaseFirst := func() { released.Do(func() { close(release) }) }
			defer releaseFirst()
			first[0].Data["enabled"] = audit0054OnMarshal(func() {
				staged.Do(func() { close(staging) })
				<-release
			})
			done := make(chan error, 1)
			go func() {
				done <- output.WriteResourcesToDir(dir, spec, first, nil, "json", false)
			}()

			bound := time.After(30 * time.Second)
			select {
			case <-staging:
			case err := <-done:
				t.Fatalf("first writer returned before staging: %v", err)
			case <-bound:
				t.Fatal("first writer did not reach staging")
			}
			secondErr := output.WriteResourcesToDir(dir, spec, second, nil, "json", false)
			releaseFirst()
			var firstErr error
			select {
			case firstErr = <-done:
			case <-bound:
				t.Fatal("first writer did not return after release")
			}

			assert.False(t, firstErr == nil && secondErr == nil,
				"at most one export may succeed without force")
			var complete [][]string
			for _, w := range []struct {
				err       error
				resources []manifest.Resource
			}{{firstErr, first}, {secondErr, second}} {
				if w.err == nil {
					complete = append(complete, audit0046UserKeys(w.resources))
				}
			}
			if len(complete) == 0 {
				complete = [][]string{{}}
			}
			loaded, err := manifest.LoadPaths(spec, []string{dir})
			require.NoError(t, err)
			got := audit0046UserKeys(loaded.Resources)
			assert.Contains(t, complete, got,
				"the directory must load as one complete export, never a mixture")

			files := audit0046Snapshot(t, dir)
			assert.Equal(t, "keep me", files["notes.txt"])
			assert.Len(t, files, 1+len(got),
				"only notes.txt and the loaded manifests may remain, with no staging files")
		})
	}
}
