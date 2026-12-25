package manifest

import (
	"context"
	"net/http"
	"time"

	"github.com/thedataflows/keycloak-cli/v2/pkg/auth"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
)

type Config struct {
	BaseURL  string
	SpecPath string
	Timeout  time.Duration

	// Spec optionally gives a spec that is already loaded (the Spec of an
	// other service). SpecPath is then not read. A loaded spec does not
	// change, so services can share it.
	Spec *kcapi.Spec

	// Auth optionally injects a custom auth.Service. When nil, NewService
	// falls back to auth.New() (the password-grant default), preserving
	// backward compatibility. The syncengine migration injects a
	// client_credentials provider here.
	Auth auth.Service

	// HTTP optionally overrides the HTTP client used for Keycloak requests.
	// The token request of Auth does not use it.
	HTTP *http.Client
}

// Service is the public manifest API used by command handlers.
type Service interface {
	Spec() *kcapi.Spec
	Fetch(ctx context.Context, query FetchQuery) (FetchReport, error)
	// FetchChildren returns one child collection of one parent resource (e.g. the
	// roles of a client) with exactly one HTTP GET — no depth fan-out and no
	// realm-wide reference-resolution sweep. See fetch.go for the contract.
	FetchChildren(ctx context.Context, parent Resource, childType string, query ChildFetchQuery) (FetchReport, error)
	Apply(ctx context.Context, resources []Resource, relationships []RelationshipOperation, options ApplyOptions) (ApplyReport, error)
	// Compare reads from the realm what the manifest holds and compares it
	// with the manifest. See compare.go.
	Compare(ctx context.Context, realm string, resources []Resource, relationships []RelationshipOperation) (ComparisonReport, error)
}

type service struct {
	specClient *kcapi.RuntimeClient
	timeout    time.Duration
	config     Config
}

// NewService builds a manifest Service on top of a kcapi client: the runtime
// client is constructed first, then wrapped in the thin service below.
func NewService(config Config) (Service, error) {
	var authSvc auth.Service = auth.New()
	if config.Auth != nil {
		authSvc = config.Auth
	}
	impl, err := kcapi.NewRuntimeClient(kcapi.RuntimeConfig{
		BaseURL:  config.BaseURL,
		SpecPath: config.SpecPath,
		Spec:     config.Spec,
		Timeout:  config.Timeout,
		HTTP:     config.HTTP,
	}, authSvc)
	if err != nil {
		return nil, err
	}

	return &service{specClient: impl, timeout: config.Timeout, config: config}, nil
}

// WithSpec builds a separate service so that calls already using s keep
// their spec. The loaded spec takes precedence over the configured path.
func (s *service) WithSpec(spec *kcapi.Spec) (Service, error) {
	if s.Spec() == spec {
		return s, nil
	}
	config := s.config
	config.Spec = spec
	return NewService(config)
}

func (s *service) Spec() *kcapi.Spec {
	return s.specClient.Spec()
}

func (s *service) resourceIdentity(resourceType string) (kcapi.ResourceIdentity, bool) {
	identities, _ := s.Spec().ResourceIdentities()
	identity, ok := identities[resourceType]
	return identity, ok
}
