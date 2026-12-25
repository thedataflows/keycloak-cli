package manifest_test

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/thedataflows/keycloak-cli/v2/pkg/manifest"
)

func TestAuditConcurrentServiceIdentity(t *testing.T) {
	svc := newServiceForTest(t, "http://example.invalid")
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, name := range []string{"alice", "bob"} {
		wg.Go(func() {
			user := manifest.Resource{Type: "user", Realm: "demo", Data: map[string]any{"username": name}}
			<-start
			report, err := svc.Apply(t.Context(), []manifest.Resource{user}, nil, manifest.ApplyOptions{DryRun: true})
			if assert.NoError(t, err) && assert.Len(t, report.Results, 1) {
				assert.Equal(t, name, report.Results[0].Name)
			}
		})
	}
	close(start)
	wg.Wait()
}
