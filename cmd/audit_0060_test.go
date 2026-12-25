package cmd

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thedataflows/keycloak-cli/v2/internal/testutil"
	"github.com/thedataflows/keycloak-cli/v2/pkg/auth"
	"github.com/thedataflows/keycloak-cli/v2/pkg/kcapi"
	"golang.org/x/oauth2"
)

// Issue 0060: with --timeout 400ms, an automatic refresh or password grant must
// carry its own deadline, so a stalled token endpoint cannot hold the command.
// A caller cancellation must still stop the exchange, a valid cached token must
// need no exchange, and a successful login must leave the API request its own
// budget.
//
// The token endpoint and the API run on one local server. A stalled grant is
// held until the client abandons it; the test only releases it after
// audit0060Bound, so a missing deadline fails fast instead of hanging.
//
// The bound_* cases are the negative controls (red today). The cancel_* and
// control_* cases already pass and must keep passing after the fix.
func TestAudit0060ApplyRequestTimeoutToAutomaticTokenRequests(t *testing.T) {
	const refresh, password = "refresh_token", "password"
	expired := audit0060Token(1, "expired")
	cached := audit0060Token(4102444800, "cached")
	issued := audit0060Token(4102444800, "issued")

	stall := audit0060Grant{mode: audit0060Stall}
	reject := audit0060Grant{mode: audit0060Reject}
	issue := audit0060Grant{mode: audit0060Issue}
	// Each stage stays under the 400 ms limit; both together do not.
	slowIssue := audit0060Grant{mode: audit0060Issue, delay: 250 * time.Millisecond}
	const slowAPI = 250 * time.Millisecond

	cases := []struct {
		name          string
		access        string // KEYCLOAK_ACCESS_TOKEN: empty or expired
		refreshToken  string // KEYCLOAK_REFRESH_TOKEN
		grants        map[string]audit0060Grant
		apiDelay      time.Duration
		cancel        audit0060Cancel
		wantGrants    []string
		wantBearerJWT string // empty: the call must fail and the API must not be reached
	}{
		{
			name:         "bound_missing_token_refresh_and_password_stall",
			refreshToken: "r-1",
			grants:       map[string]audit0060Grant{refresh: stall, password: stall},
			wantGrants:   []string{refresh, password},
		},
		{
			name:         "bound_expired_token_refresh_and_password_stall",
			access:       expired,
			refreshToken: "r-2",
			grants:       map[string]audit0060Grant{refresh: stall, password: stall},
			wantGrants:   []string{refresh, password},
		},
		{
			name:       "bound_password_stalls_without_refresh_token",
			grants:     map[string]audit0060Grant{password: stall},
			wantGrants: []string{password},
		},
		{
			name:         "bound_refresh_rejected_then_password_stalls",
			refreshToken: "r-4",
			grants:       map[string]audit0060Grant{refresh: reject, password: stall},
			wantGrants:   []string{refresh, password},
		},
		{
			// The fallback needs its own deadline, and the API request its own budget.
			name:          "bound_refresh_stalls_then_password_fallback_succeeds",
			refreshToken:  "r-5",
			grants:        map[string]audit0060Grant{refresh: stall, password: issue},
			wantGrants:    []string{refresh, password},
			wantBearerJWT: issued,
		},
		{
			name:         "cancel_while_refresh_stalls",
			refreshToken: "r-6",
			grants:       map[string]audit0060Grant{refresh: stall, password: stall},
			cancel:       audit0060CancelOnEntry,
			wantGrants:   []string{refresh}, // no password fallback after the cancellation
		},
		{
			name:       "cancel_while_password_stalls",
			grants:     map[string]audit0060Grant{password: stall},
			cancel:     audit0060CancelOnEntry,
			wantGrants: []string{password},
		},
		{
			name:         "cancel_before_call_with_refresh_token",
			refreshToken: "r-8",
			grants:       map[string]audit0060Grant{refresh: stall, password: stall},
			cancel:       audit0060CancelBefore,
		},
		{
			name:   "cancel_before_call_without_refresh_token",
			grants: map[string]audit0060Grant{password: stall},
			cancel: audit0060CancelBefore,
		},
		{
			name:          "control_valid_cached_token_needs_no_exchange",
			access:        cached,
			refreshToken:  "r-10",
			grants:        map[string]audit0060Grant{refresh: stall, password: stall},
			wantBearerJWT: cached,
		},
		{
			name:          "control_refresh_success_leaves_api_its_own_budget",
			refreshToken:  "r-11",
			grants:        map[string]audit0060Grant{refresh: slowIssue},
			apiDelay:      slowAPI,
			wantGrants:    []string{refresh},
			wantBearerJWT: issued,
		},
		{
			name:          "control_password_success_leaves_api_its_own_budget",
			grants:        map[string]audit0060Grant{password: slowIssue},
			apiDelay:      slowAPI,
			wantGrants:    []string{password},
			wantBearerJWT: issued,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The renewal writes .env in the working directory and the process environment.
			t.Chdir(t.TempDir())
			t.Setenv(auth.AccessTokenEnvVar, tc.access)
			t.Setenv(auth.RefreshTokenEnvVar, tc.refreshToken)
			t.Setenv("KEYCLOAK_USERNAME", "audit-0060-user")
			t.Setenv("KEYCLOAK_PASSWORD", "audit-0060-password")
			t.Setenv("KEYCLOAK_REALM", "master")

			s := newAudit0060Server(t, issued, tc.grants, tc.apiDelay)
			cli := &CLI{Globals: Globals{KeycloakBaseURL: s.URL, SpecPath: testutil.KeycloakSpecPath(t), Timeout: audit0060Timeout}}
			client, err := cli.Kcapi()
			require.NoError(t, err)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var cancelOnEntry context.CancelFunc
			switch tc.cancel {
			case audit0060CancelBefore:
				cancel()
			case audit0060CancelOnEntry:
				cancelOnEntry = cancel
			}

			timedOut, err := s.invoke(ctx, client, cancelOnEntry)
			require.False(t, timedOut, "a stalled token exchange kept the call waiting longer than %v although --timeout is %v", audit0060Bound, audit0060Timeout)
			// The client can return before a stalled handler sees the cut; wait for each one.
			require.True(t, s.settle(), "a started token handler did not finish within %v", audit0060Bound)

			grants, outcomes, apiAuth := s.seen()
			assert.Equal(t, tc.wantGrants, grants, "token grants sent, in order")
			for _, grant := range grants {
				if tc.grants[grant].mode == audit0060Stall {
					assert.Equal(t, "cut", outcomes[grant], "the client must abandon the stalled %s grant", grant)
				}
			}
			if tc.wantBearerJWT == "" {
				require.Error(t, err)
				assert.Empty(t, apiAuth, "no API request after a failed token exchange")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{"Bearer " + tc.wantBearerJWT}, apiAuth)
		})
	}
}

const (
	audit0060Timeout = 400 * time.Millisecond
	// Two cut exchanges take about 800 ms; a call that needs more is not bounded.
	audit0060Bound = 2 * time.Second
)

type audit0060Mode int

const (
	audit0060Reject audit0060Mode = iota // answer 401 at once (the zero value)
	audit0060Stall                       // hold the response until the client gives up
	audit0060Issue                       // answer with a token after delay
)

type audit0060Cancel int

const (
	audit0060CancelNone    audit0060Cancel = iota
	audit0060CancelOnEntry                 // cancel when the first token request reaches the server
	audit0060CancelBefore                  // cancel before the call starts
)

type audit0060Grant struct {
	mode  audit0060Mode
	delay time.Duration
}

// audit0060Server is both the token endpoint and the API of one local Keycloak.
type audit0060Server struct {
	*httptest.Server
	issued   string
	grants   map[string]audit0060Grant
	apiDelay time.Duration
	entered  chan struct{}
	finished chan struct{} // one signal when each started token handler returns
	release  chan struct{}
	once     sync.Once

	mu       sync.Mutex
	sent     []string          // grant types in arrival order
	outcomes map[string]string // grant type to cut, released, rejected or answered
	apiAuth  []string          // Authorization header of each API request
}

func newAudit0060Server(t *testing.T, issued string, grants map[string]audit0060Grant, apiDelay time.Duration) *audit0060Server {
	t.Helper()
	s := &audit0060Server{
		issued:   issued,
		grants:   grants,
		apiDelay: apiDelay,
		entered:  make(chan struct{}, 8),
		finished: make(chan struct{}, 8),
		release:  make(chan struct{}),
		outcomes: map[string]string{},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	// Cleanups run last in, first out: free held handlers before Close waits for them.
	t.Cleanup(s.Server.Close)
	t.Cleanup(s.releaseAll)
	return s
}

func (s *audit0060Server) releaseAll() { s.once.Do(func() { close(s.release) }) }

func (s *audit0060Server) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/realms/master/protocol/openid-connect/token":
		s.token(w, r)
	case "/admin/realms/demo/users":
		s.mu.Lock()
		s.apiAuth = append(s.apiAuth, r.Header.Get("Authorization"))
		s.mu.Unlock()
		if !audit0060Wait(r, s.apiDelay) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]"))
	default:
		http.NotFound(w, r)
	}
}

func (s *audit0060Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	grant := r.PostForm.Get("grant_type")
	s.mu.Lock()
	s.sent = append(s.sent, grant)
	s.mu.Unlock()
	defer func() { s.finished <- struct{}{} }()
	select {
	case s.entered <- struct{}{}:
	default:
	}

	behavior := s.grants[grant]
	switch behavior.mode {
	case audit0060Stall:
		select {
		case <-r.Context().Done():
			s.record(grant, "cut")
		case <-s.release:
			s.record(grant, "released")
			http.Error(w, "released", http.StatusInternalServerError)
		}
	case audit0060Issue:
		if !audit0060Wait(r, behavior.delay) {
			s.record(grant, "cut")
			return
		}
		s.record(grant, "answered")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"rotated-refresh","token_type":"Bearer","expires_in":3600}`, s.issued)
	default:
		s.record(grant, "rejected")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}
}

func (s *audit0060Server) record(grant, outcome string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outcomes[grant] = outcome
}

func (s *audit0060Server) seen() (grants []string, outcomes map[string]string, apiAuth []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	outcomes = make(map[string]string, len(s.outcomes))
	for grant, outcome := range s.outcomes {
		outcomes[grant] = outcome
	}
	return append([]string(nil), s.sent...), outcomes, append([]string(nil), s.apiAuth...)
}

// settle waits until every token handler that recorded a grant has returned,
// so its outcome is recorded. It reports false after audit0060Bound.
func (s *audit0060Server) settle() bool {
	s.mu.Lock()
	started := len(s.sent)
	s.mu.Unlock()
	timer := time.NewTimer(audit0060Bound)
	defer timer.Stop()
	for range started {
		select {
		case <-s.finished:
		case <-timer.C:
			return false
		}
	}
	return true
}

// invoke runs one raw API call. It reports timedOut when the call is still
// running after audit0060Bound; the stalled grants are then released so the
// call and the server can finish. cancelOnEntry, if set, runs when the first
// token request reaches the server.
func (s *audit0060Server) invoke(ctx context.Context, client *kcapi.Client, cancelOnEntry context.CancelFunc) (timedOut bool, err error) {
	done := make(chan error, 1)
	go func() {
		_, err := client.InvokeResponse(ctx, kcapi.Call{Resource: "users", Verb: kcapi.Get, Realm: "demo"})
		done <- err
	}()

	stop := make(chan struct{})
	defer close(stop)
	if cancelOnEntry != nil {
		go func() {
			select {
			case <-s.entered:
				cancelOnEntry()
			case <-stop:
			}
		}()
	}

	timer := time.NewTimer(audit0060Bound)
	defer timer.Stop()
	select {
	case err = <-done:
		return false, err
	case <-timer.C:
		s.releaseAll()
		return true, <-done
	}
}

// audit0060Wait sleeps for d and reports false when the client leaves first.
func audit0060Wait(r *http.Request, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	select {
	case <-time.After(d):
		return true
	case <-r.Context().Done():
		return false
	}
}

// audit0060Token builds an unsigned JWT; only its exp claim matters to the CLI.
func audit0060Token(expires int64, id string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d,"jti":%q}`, expires, id)))
	return strings.Join([]string{header, payload, ""}, ".")
}

// The recording transport answers every token request before any network I/O,
// so the test reads the deadline that each grant carries. With --timeout
// 400ms, each grant needs a deadline no later than its own 400 ms budget. A
// shorter caller deadline must stay in force: the budget must not extend it.
//
// The bound_* cases are the negative controls (red without a token deadline).
// The keep_* and control_* cases must keep passing after the fix.
func TestAudit0060AutomaticTokenRequestDeadlines(t *testing.T) {
	const refresh, password = "refresh_token", "password"
	cached := audit0060Token(4102444800, "cached")

	cases := []struct {
		name          string
		access        string        // KEYCLOAK_ACCESS_TOKEN
		refreshToken  string        // KEYCLOAK_REFRESH_TOKEN
		callerTimeout time.Duration // 0: the caller sets no deadline
		wantGrants    []string
		wantBearerJWT string // empty: the call must fail and the API must not be reached
	}{
		{
			name:         "bound_refresh_and_password_without_caller_deadline",
			refreshToken: "d-1",
			wantGrants:   []string{refresh, password},
		},
		{
			name:       "bound_password_without_refresh_token",
			wantGrants: []string{password},
		},
		{
			name:          "bound_refresh_and_password_under_longer_caller_deadline",
			refreshToken:  "d-3",
			callerTimeout: time.Minute,
			wantGrants:    []string{refresh, password},
		},
		{
			name:          "keep_shorter_caller_deadline_for_refresh_and_password",
			refreshToken:  "d-4",
			callerTimeout: 300 * time.Millisecond,
			wantGrants:    []string{refresh, password},
		},
		{
			name:          "control_valid_cached_token_sends_no_grant",
			access:        cached,
			refreshToken:  "d-5",
			wantBearerJWT: cached,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv(auth.AccessTokenEnvVar, tc.access)
			t.Setenv(auth.RefreshTokenEnvVar, tc.refreshToken)
			t.Setenv("KEYCLOAK_USERNAME", "audit-0060-user")
			t.Setenv("KEYCLOAK_PASSWORD", "audit-0060-password")
			t.Setenv("KEYCLOAK_REALM", "master")

			// The local server only answers the API; the transport takes all token requests.
			s := newAudit0060Server(t, cached, nil, 0)
			cli := &CLI{Globals: Globals{KeycloakBaseURL: s.URL, SpecPath: testutil.KeycloakSpecPath(t), Timeout: audit0060Timeout}}
			client, err := cli.Kcapi()
			require.NoError(t, err)

			rec := &audit0060Recorder{}
			ctx := context.WithValue(t.Context(), oauth2.HTTPClient, &http.Client{Transport: rec})
			var callerDeadline time.Time
			if tc.callerTimeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.callerTimeout)
				defer cancel()
				callerDeadline, _ = ctx.Deadline()
			}

			start := time.Now()
			_, err = client.InvokeResponse(ctx, kcapi.Call{Resource: "users", Verb: kcapi.Get, Realm: "demo"})

			var grants []string
			for _, req := range rec.seen() {
				grants = append(grants, req.grant)
				if !assert.True(t, req.hasDeadline, "the %s request carries no deadline although --timeout is %v", req.grant, audit0060Timeout) {
					continue
				}
				assert.True(t, req.deadline.After(start), "the %s deadline is before the call started", req.grant)
				assert.False(t, req.deadline.After(req.sent.Add(audit0060Timeout)),
					"the %s deadline is %v after the send, more than --timeout %v", req.grant, req.deadline.Sub(req.sent), audit0060Timeout)
				if !callerDeadline.IsZero() {
					assert.False(t, req.deadline.After(callerDeadline),
						"the %s deadline extends the caller deadline by %v", req.grant, req.deadline.Sub(callerDeadline))
				}
			}
			// A grant sent twice (an auth style probe) still counts once for the order.
			assert.Equal(t, tc.wantGrants, slices.Compact(grants), "token grants sent, in order")

			_, _, apiAuth := s.seen()
			if tc.wantBearerJWT == "" {
				require.Error(t, err)
				assert.Empty(t, apiAuth, "no API request after a failed token exchange")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{"Bearer " + tc.wantBearerJWT}, apiAuth)
		})
	}
}

type audit0060TokenRequest struct {
	grant       string
	sent        time.Time
	deadline    time.Time
	hasDeadline bool
}

// audit0060Recorder records the grant and the context deadline of each token
// request and fails it at once, so no request leaves the process.
type audit0060Recorder struct {
	mu       sync.Mutex
	requests []audit0060TokenRequest
}

func (rec *audit0060Recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	seen := audit0060TokenRequest{sent: time.Now()}
	seen.deadline, seen.hasDeadline = req.Context().Deadline()
	if req.Body != nil {
		body, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err == nil {
			if form, err := url.ParseQuery(string(body)); err == nil {
				seen.grant = form.Get("grant_type")
			}
		}
	}
	rec.mu.Lock()
	rec.requests = append(rec.requests, seen)
	rec.mu.Unlock()
	return nil, errors.New("audit 0060: recorded token request, no network")
}

func (rec *audit0060Recorder) seen() []audit0060TokenRequest {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]audit0060TokenRequest(nil), rec.requests...)
}
