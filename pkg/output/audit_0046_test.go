package output_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
	"github.com/thedataflows/keycloak-cli/v2/pkg/output"
)

// audit0046Export is one call of WriteResourcesToDir.
type audit0046Export struct {
	resources     []manifest.Resource
	relationships []manifest.RelationshipOperation
	format        string
}

func audit0046User(name, email string) manifest.Resource {
	return manifest.Resource{Type: "user", Realm: "demo", Data: map[string]interface{}{
		"id": "uid-" + name, "username": name, "email": email,
	}}
}

func audit0046Link(group string) manifest.RelationshipOperation {
	return manifest.RelationshipOperation{Kind: "user", Path: "demo/users/uid-alice/groups/" + group}
}

// audit0046Snapshot maps every path below dir to its content ("<dir>" for a
// directory).
func audit0046Snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." {
			return err
		}
		if entry.IsDir() {
			snapshot[rel] = "<dir>"
			return nil
		}
		data, err := os.ReadFile(path)
		snapshot[rel] = string(data)
		return err
	}))
	return snapshot
}

// audit0046Diff lists what changed between two snapshots.
func audit0046Diff(before, after map[string]string) []string {
	var changes []string
	for path, content := range after {
		old, existed := before[path]
		switch {
		case !existed:
			changes = append(changes, "added "+path)
		case old != content:
			changes = append(changes, "changed "+path)
		}
	}
	for path := range before {
		if _, kept := after[path]; !kept {
			changes = append(changes, "removed "+path)
		}
	}
	slices.Sort(changes)
	return changes
}

func audit0046UserKeys(resources []manifest.Resource) []string {
	keys := make([]string, 0, len(resources))
	for _, resource := range resources {
		keys = append(keys, fmt.Sprintf("%s/%v:%v", resource.Type, resource.Data["username"], resource.Data["email"]))
	}
	slices.Sort(keys)
	return keys
}

func audit0046LinkPaths(links []manifest.RelationshipOperation) []string {
	paths := make([]string, 0, len(links))
	for _, link := range links {
		paths = append(paths, link.Path)
	}
	slices.Sort(paths)
	return paths
}

// Issue 0046: a directory export is complete or it does not happen. The
// directory that the loader reads (manifest.LoadPaths, as upload and compare
// do) must never hold a mix of old and new manifests.
//
// Allowed outcomes for a reused directory: the export refuses and the whole
// directory is unchanged, or it succeeds and the directory loads as exactly the
// new selection. Files that are not manifests are never touched.
func TestAudit0046DirectoryExportIsCompleteAndFreeOfStaleManifests(t *testing.T) {
	spec := bundledSpec(t)
	oldBob := audit0046User("bob", "old-bob@example.test")
	oldAlice := audit0046User("alice", "old-alice@example.test")
	newBob := audit0046User("bob", "new-bob@example.test")
	newAlice := audit0046User("alice", "new-alice@example.test")
	oldLink := audit0046Link("old-group")
	newLink := audit0046Link("new-group")

	tests := []struct {
		name      string
		previous  *audit0046Export // earlier export into the directory
		obstacles []string         // directories that block these file names
		next      audit0046Export
		force     bool
		// wantOK: the export must succeed (positive control). wantRefusal: the
		// only acceptable result is an error that leaves the directory as it was.
		// Neither: both outcomes are allowed, as long as the directory is safe.
		wantOK      bool
		wantRefusal bool
	}{
		{
			name:   "control: fresh directory loads as exactly the selection (json)",
			next:   audit0046Export{[]manifest.Resource{newAlice, newBob}, []manifest.RelationshipOperation{newLink}, "json"},
			wantOK: true,
		},
		{
			name:   "control: fresh directory loads as exactly the selection (yaml)",
			next:   audit0046Export{[]manifest.Resource{newAlice, newBob}, []manifest.RelationshipOperation{newLink}, "yaml"},
			wantOK: true,
		},
		{
			name:     "control: forced refresh of the same selection replaces every file",
			previous: &audit0046Export{[]manifest.Resource{oldAlice, oldBob}, []manifest.RelationshipOperation{oldLink}, "json"},
			next:     audit0046Export{[]manifest.Resource{newAlice, newBob}, []manifest.RelationshipOperation{newLink}, "json"},
			force:    true,
			wantOK:   true,
		},
		{
			name:        "late name collision on Bob leaves the previous set unchanged",
			previous:    &audit0046Export{[]manifest.Resource{oldBob}, nil, "json"},
			next:        audit0046Export{[]manifest.Resource{newAlice, newBob}, nil, "json"},
			wantRefusal: true,
		},
		{
			name:        "late collision on a previous relationships file leaves the directory unchanged",
			previous:    &audit0046Export{[]manifest.Resource{oldBob}, []manifest.RelationshipOperation{oldLink}, "json"},
			next:        audit0046Export{[]manifest.Resource{newAlice}, []manifest.RelationshipOperation{newLink}, "json"},
			wantRefusal: true,
		},
		{
			name:        "failed write of the second resource leaves no partial set",
			obstacles:   []string{"demo__user__uid-bob.json"},
			next:        audit0046Export{[]manifest.Resource{newAlice, newBob}, nil, "json"},
			force:       true,
			wantRefusal: true,
		},
		{
			name:        "failed write of the relationships file leaves no partial set",
			obstacles:   []string{"relationships.json"},
			next:        audit0046Export{[]manifest.Resource{newAlice}, []manifest.RelationshipOperation{newLink}, "json"},
			force:       true,
			wantRefusal: true,
		},
		{
			name:     "forced smaller export does not leave the old Bob loadable",
			previous: &audit0046Export{[]manifest.Resource{oldAlice, oldBob}, nil, "json"},
			next:     audit0046Export{[]manifest.Resource{newAlice}, nil, "json"},
			force:    true,
		},
		{
			name:     "forced export without relationships does not keep the old relationships file",
			previous: &audit0046Export{[]manifest.Resource{oldAlice}, []manifest.RelationshipOperation{oldLink}, "json"},
			next:     audit0046Export{[]manifest.Resource{newAlice}, nil, "json"},
			force:    true,
		},
		{
			name:     "format change json to yaml does not leave the old json set loadable",
			previous: &audit0046Export{[]manifest.Resource{oldAlice, oldBob}, nil, "json"},
			next:     audit0046Export{[]manifest.Resource{newAlice}, nil, "yaml"},
		},
		{
			name:     "format change json to yaml with force does not leave the old json set loadable",
			previous: &audit0046Export{[]manifest.Resource{oldAlice, oldBob}, nil, "json"},
			next:     audit0046Export{[]manifest.Resource{newAlice}, nil, "yaml"},
			force:    true,
		},
		{
			name:     "format change of the relationships file does not load both files",
			previous: &audit0046Export{[]manifest.Resource{oldAlice}, []manifest.RelationshipOperation{oldLink}, "json"},
			next:     audit0046Export{[]manifest.Resource{newAlice}, []manifest.RelationshipOperation{newLink}, "yaml"},
			force:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			// Files that are not manifests: an export must never touch them.
			unrelated := map[string]string{
				"notes.txt":                    "keep me",
				filepath.Join("keep", "x.txt"): "keep me too",
			}
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "keep"), 0o755))
			for name, content := range unrelated {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
			}
			if tt.previous != nil {
				require.NoError(t, output.WriteResourcesToDir(dir, spec, tt.previous.resources, tt.previous.relationships, tt.previous.format, false))
			}
			for _, name := range tt.obstacles {
				require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0o755))
			}
			before := audit0046Snapshot(t, dir)

			err := output.WriteResourcesToDir(dir, spec, tt.next.resources, tt.next.relationships, tt.next.format, tt.force)

			after := audit0046Snapshot(t, dir)
			for name, content := range unrelated {
				assert.Equal(t, content, after[name], "unrelated file %s must stay as it was", name)
			}
			if err != nil {
				require.False(t, tt.wantOK, "export must succeed: %v", err)
				assert.Empty(t, audit0046Diff(before, after), "a refused or failed export must leave the directory unchanged")
				return
			}
			require.False(t, tt.wantRefusal, "export must be refused, and it succeeded")
			loaded, loadErr := manifest.LoadPaths(spec, []string{dir})
			require.NoError(t, loadErr)
			assert.Equal(t, audit0046UserKeys(tt.next.resources), audit0046UserKeys(loaded.Resources),
				"the directory must load as exactly the new resources")
			assert.Equal(t, audit0046LinkPaths(tt.next.relationships), audit0046LinkPaths(loaded.Relationships),
				"the directory must load as exactly the new relationships")
		})
	}
}
