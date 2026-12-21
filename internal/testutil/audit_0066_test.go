package testutil

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Issue 0066: the tagged release workflow must not publish the container
// image for a revision whose vet or unit tests fail. These tests read the real
// workflow file and simulate its job graph. They never run the workflow.

type releaseWorkflow struct {
	On map[string]struct {
		Tags []string `yaml:"tags"`
	} `yaml:"on"`
	Env  map[string]string     `yaml:"env"`
	Jobs map[string]releaseJob `yaml:"jobs"`
}

type releaseJob struct {
	Needs any           `yaml:"needs"`
	If    string        `yaml:"if"`
	Steps []releaseStep `yaml:"steps"`
}

type releaseStep struct {
	ID              string         `yaml:"id"`
	Uses            string         `yaml:"uses"`
	Run             string         `yaml:"run"`
	With            map[string]any `yaml:"with"`
	ContinueOnError any            `yaml:"continue-on-error"`
}

// needList returns the job names in the "needs" key (a string or a list).
func (j releaseJob) needList() []string {
	switch v := j.Needs.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, n := range v {
			out = append(out, fmt.Sprint(n))
		}
		return out
	}
	return nil
}

// output names the release output a step publishes: "image", "release" or "".
func (s releaseStep) output() string {
	switch {
	case strings.HasPrefix(s.Uses, "docker/build-push-action@") && fmt.Sprint(s.With["push"]) == "true":
		return "image"
	case strings.HasPrefix(s.Uses, "goreleaser/goreleaser-action@") && strings.Contains(fmt.Sprint(s.With["args"]), "release"):
		return "release"
	}
	return ""
}

// failsFor reports whether the step fails the job when the check "failing"
// (for example "go vet") fails. A step with continue-on-error never does.
func (s releaseStep) failsFor(failing string) bool {
	if failing == "" || fmt.Sprint(s.ContinueOnError) == "true" {
		return false
	}
	return strings.Contains(s.Run, failing)
}

func (j releaseJob) step(usesPrefix string) (releaseStep, bool) {
	for _, s := range j.Steps {
		if strings.HasPrefix(s.Uses, usesPrefix) {
			return s, true
		}
	}
	return releaseStep{}, false
}

func loadReleaseWorkflow(t *testing.T) releaseWorkflow {
	t.Helper()
	// thisFile = <repo>/internal/testutil/audit_0066_test.go: three Dir calls reach <repo>.
	_, thisFile, _, _ := runtime.Caller(0)
	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
	data, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "release.yml"))
	require.NoError(t, err)
	var wf releaseWorkflow
	require.NoError(t, yaml.Unmarshal(data, &wf))
	return wf
}

var statusFunction = regexp.MustCompile(`\b(always|failure|cancelled)\s*\(`)

// simulate runs the job graph the way GitHub Actions does for one tag push when
// the check "failing" fails ("" means every check passes). A job runs only when
// every job in its needs succeeded, unless its if uses a status function. Steps
// stop at the first failure. It returns the release outputs that were published.
func (w releaseWorkflow) simulate(failing string) map[string]bool {
	type result struct{ ran, ok bool }
	done := map[string]result{}
	published := map[string]bool{}
	var visit func(name string) result
	visit = func(name string) result {
		if r, seen := done[name]; seen {
			return r
		}
		done[name] = result{} // a job that needs itself never runs
		job, exists := w.Jobs[name]
		if !exists {
			return result{}
		}
		runs := true
		for _, need := range job.needList() {
			if dep := visit(need); !dep.ran || !dep.ok {
				runs = false
			}
		}
		if !runs && statusFunction.MatchString(job.If) {
			runs = true
		}
		r := result{ran: runs, ok: runs}
		for _, s := range job.Steps {
			if !r.ok {
				break
			}
			if s.failsFor(failing) {
				r.ok = false
			} else if out := s.output(); out != "" {
				published[out] = true
			}
		}
		done[name] = r
		return r
	}
	for name := range w.Jobs {
		visit(name)
	}
	return published
}

// TestAudit0066ReleasePublicationGate: a tag push publishes the binary release
// and the container image only after vet and unit tests pass. A failed check
// leaves the registry untouched; a successful one publishes both outputs from
// the same tag with the existing image tags.
func TestAudit0066ReleasePublicationGate(t *testing.T) {
	wf := loadReleaseWorkflow(t)

	t.Run("control/only a version tag push triggers the workflow", func(t *testing.T) {
		require.Len(t, wf.On, 1)
		require.Contains(t, wf.On, "push")
		assert.Equal(t, []string{"v*.*.*"}, wf.On["push"].Tags)
	})

	t.Run("control/vet and test are release checks and each output exists", func(t *testing.T) {
		checked := map[string]bool{}
		for _, job := range wf.Jobs {
			for _, s := range job.Steps {
				for _, check := range []string{"go vet", "go test"} {
					if s.failsFor(check) {
						checked[check] = true
					}
				}
			}
		}
		assert.Equal(t, map[string]bool{"go vet": true, "go test": true}, checked)
		assert.Equal(t, map[string]bool{"image": true, "release": true}, wf.simulate(""))
	})

	for _, failing := range []string{"go vet", "go test"} {
		t.Run("negative/"+failing+" fails so no image push and no release", func(t *testing.T) {
			published := wf.simulate(failing)
			assert.False(t, published["image"], "container image is pushed although %s failed", failing)
			assert.False(t, published["release"], "binary release is published although %s failed", failing)
		})
	}

	t.Run("positive/checks pass so both outputs are published", func(t *testing.T) {
		assert.Equal(t, map[string]bool{"image": true, "release": true}, wf.simulate(""))
	})

	t.Run("positive/both outputs share one tag source and keep the image tags", func(t *testing.T) {
		var imageJob, binaryJob *releaseJob
		for name := range wf.Jobs {
			job := wf.Jobs[name]
			for _, s := range job.Steps {
				switch s.output() {
				case "image":
					imageJob = &job
				case "release":
					binaryJob = &job
				}
			}
		}
		require.NotNil(t, imageJob, "no job pushes the container image")
		require.NotNil(t, binaryJob, "no job publishes the binary release")

		for _, job := range []*releaseJob{imageJob, binaryJob} {
			checkout, ok := job.step("actions/checkout@")
			require.True(t, ok, "publishing job has no checkout step")
			assert.NotContains(t, checkout.With, "ref", "checkout must use the tag that triggered the workflow")
		}

		meta, ok := imageJob.step("docker/metadata-action@")
		require.True(t, ok)
		assert.Equal(t, "${{ env.REGISTRY }}/${{ env.IMAGE_NAME }}", fmt.Sprint(meta.With["images"]))
		var tags []string
		for _, line := range strings.Split(fmt.Sprint(meta.With["tags"]), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				tags = append(tags, line)
			}
		}
		assert.Equal(t, []string{
			"type=ref,event=tag",
			"type=semver,pattern={{version}}",
			"type=semver,pattern={{major}}.{{minor}}",
			"type=semver,pattern={{major}}",
			"type=raw,value=latest,enable={{is_default_branch}}",
		}, tags)

		push, ok := imageJob.step("docker/build-push-action@")
		require.True(t, ok)
		assert.Equal(t, "meta", meta.ID)
		assert.Equal(t, "${{ steps.meta.outputs.tags }}", fmt.Sprint(push.With["tags"]))
		assert.Contains(t, fmt.Sprint(push.With["build-args"]), "VERSION=${{ github.ref_name }}")
	})
}
