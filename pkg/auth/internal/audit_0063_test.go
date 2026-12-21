package internal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Issue 0063: a renewal that waits for the process lock or the .env file lock
// must stop when its context ends, and a waiter that starts from an already
// replaced single-use refresh token must adopt the stored pair.
//
// Expected RED today:
//   - cancellation_while_waiting: the cancelled waiter returns only after the
//     held lock is released (or, for the process lock, returns the other
//     renewal's token).
//   - rotated_pair_across_processes/same_server_realm_*: the second process
//     sends the replaced refresh token, gets invalid_grant and falls back to
//     the password grant.
//
// Positive and negative controls already pass: a live waiter keeps waiting and
// then renews once; a context that ended before the call makes no request; a
// pair stored for another server or realm, and an explicit process refresh
// token that differs from the file, are never replaced by the stored pair.
func TestAudit0063RespectCancellationAndTokenRotationWhileWaitingForRenewal(t *testing.T) {
	t.Run("cancellation_while_waiting", func(t *testing.T) {
		holds := []struct {
			name    string
			acquire func(*testing.T, *audit0063Server, string) (release func(), requests int)
		}{
			{"process_lock_held_by_unfinished_renewal", audit0063HoldProcessLock},
			{"env_file_lock_held", audit0063HoldFileLock},
		}
		kinds := []struct {
			name    string
			wantErr error
			newCtx  func(*testing.T) (ctx context.Context, end func())
		}{
			{"cancelled", context.Canceled, func(t *testing.T) (context.Context, func()) {
				ctx, cancel := context.WithCancel(t.Context())
				t.Cleanup(cancel)
				return ctx, cancel
			}},
			{"deadline_exceeded", context.DeadlineExceeded, func(t *testing.T) (context.Context, func()) {
				ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
				t.Cleanup(cancel)
				return ctx, func() {}
			}},
		}

		for _, hold := range holds {
			t.Run(hold.name, func(t *testing.T) {
				for _, kind := range kinds {
					t.Run("waiter_"+kind.name+"_returns_before_release_without_token_request", func(t *testing.T) {
						srv, expired := audit0063Fixture(t)
						release, baseline := hold.acquire(t, srv, expired)
						ctx, end := kind.newCtx(t)
						done := audit0063StartWaiter(ctx, srv.URL, expired)
						time.Sleep(50 * time.Millisecond)
						end()

						outcome, returned := audit0063Receive(done, 2*time.Second)
						release()
						if !returned {
							var finished bool
							outcome, finished = audit0063Receive(done, 5*time.Second)
							require.True(t, finished, "waiter never returned, even after the lock was released")
						}
						assert.True(t, returned, "waiter must return while the lock is still held")
						assert.ErrorIs(t, outcome.err, kind.wantErr)
						assert.Empty(t, outcome.token)
						assert.Len(t, srv.snapshot(), baseline, "a cancelled waiter must send no token request")

						// The cancelled waiter must not keep either lock.
						follow, finished := audit0063Receive(audit0063StartWaiter(t.Context(), srv.URL, expired), 5*time.Second)
						require.True(t, finished, "a later renewal is blocked by the cancelled waiter")
						assert.NoError(t, follow.err)
						assert.NoError(t, TokenValid(follow.token))
					})
				}

				t.Run("live_waiter_keeps_waiting_then_renews_once", func(t *testing.T) {
					srv, expired := audit0063Fixture(t)
					release, _ := hold.acquire(t, srv, expired)
					done := audit0063StartWaiter(t.Context(), srv.URL, expired)
					_, early := audit0063Receive(done, 150*time.Millisecond)
					assert.False(t, early, "a live waiter must wait while the lock is held")
					release()

					outcome, finished := audit0063Receive(done, 5*time.Second)
					require.True(t, finished, "live waiter did not finish after release")
					require.NoError(t, outcome.err)
					assert.NoError(t, TokenValid(outcome.token))
					assert.Equal(t, []audit0063Request{{"master", "refresh_token", "old"}}, srv.snapshot())
				})
			})
		}

		t.Run("context_ended_before_call_makes_no_request", func(t *testing.T) {
			srv, expired := audit0063Fixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			outcome, finished := audit0063Receive(audit0063StartWaiter(ctx, srv.URL, expired), 5*time.Second)
			require.True(t, finished)
			assert.ErrorIs(t, outcome.err, context.Canceled)
			assert.Empty(t, outcome.token)
			assert.Empty(t, srv.snapshot())
		})
	})

	t.Run("rotated_pair_across_processes", func(t *testing.T) {
		ctx := t.Context()
		master := func(refresh string) audit0063Request { return audit0063Request{"master", "refresh_token", refresh} }

		// Two commands start from one .env pair. The first renews and replaces the
		// single-use refresh token; the second must adopt that pair.
		shared := func(concurrent bool) func(*testing.T) {
			return func(t *testing.T) {
				expired := audit0063Must(t, time.Now().Add(-time.Hour), "expired")
				srv := newAudit0063Server(t, "A", "old")
				dir := audit0063EnvDir(t, expired, "old")
				child := audit0063Child{baseURL: srv.URL, access: expired, refresh: "old"}

				var first, second audit0063Result
				if concurrent {
					waitFirst, waitSecond := audit0063StartChild(ctx, t, dir, child), audit0063StartChild(ctx, t, dir, child)
					first, second = waitFirst(), waitSecond()
				} else {
					first = audit0063StartChild(ctx, t, dir, child)()
					second = audit0063StartChild(ctx, t, dir, child)()
				}

				for _, result := range []audit0063Result{first, second} {
					assert.Empty(t, result.errText, result.stderr)
					assert.True(t, strings.HasPrefix(audit0063ID(result.token), "A-master-refresh"), "token %q", audit0063ID(result.token))
				}
				assert.Equal(t, first.token, second.token, "both processes share the renewed pair")
				assert.Equal(t, []audit0063Request{master("old")}, srv.snapshot(), "one refresh and no password fallback")
				stored, err := os.ReadFile(filepath.Join(dir, ".env"))
				require.NoError(t, err)
				assert.Contains(t, string(stored), "KEEP=setting\n")
				assert.Contains(t, string(stored), "KEYCLOAK_REFRESH_TOKEN=rotated-A-1\n")
			}
		}

		// The second process renews for another server or realm. It keeps its own
		// pair and gets the answer of its own server and realm.
		isolated := func(otherServer bool, otherRealm string) func(*testing.T) {
			return func(t *testing.T) {
				expired := audit0063Must(t, time.Now().Add(-time.Hour), "expired")
				a, b := newAudit0063Server(t, "A", "old"), newAudit0063Server(t, "B", "old")
				dir := audit0063EnvDir(t, expired, "old")
				first := audit0063StartChild(ctx, t, dir, audit0063Child{baseURL: a.URL, access: expired, refresh: "old"})()
				secondChild := audit0063Child{baseURL: a.URL, realm: otherRealm, access: expired, refresh: "old"}
				wantTag, wantRealm := "A", "master"
				if otherServer {
					secondChild.baseURL, wantTag = b.URL, "B"
				}
				if otherRealm != "" {
					wantRealm = otherRealm
				}
				second := audit0063StartChild(ctx, t, dir, secondChild)()

				assert.Empty(t, first.errText, first.stderr)
				assert.Empty(t, second.errText, second.stderr)
				wantID := wantTag + "-" + wantRealm + "-refresh"
				assert.True(t, strings.HasPrefix(audit0063ID(second.token), wantID), "token %q", audit0063ID(second.token))
				assert.NotEqual(t, first.token, second.token)
				if otherServer {
					assert.Equal(t, []audit0063Request{master("old")}, a.snapshot())
					assert.Equal(t, []audit0063Request{master("old")}, b.snapshot())
				} else {
					assert.Equal(t, []audit0063Request{master("old"), {otherRealm, "refresh_token", "old"}}, a.snapshot())
					assert.Empty(t, b.snapshot())
				}
			}
		}

		t.Run("same_server_realm_concurrent", shared(true))
		t.Run("same_server_realm_sequential", shared(false))
		t.Run("same_server_realm_expired_replacement", func(t *testing.T) {
			srv := newAudit0063Server(t, "A", "old")
			srv.mu.Lock()
			srv.expireFirstAccess = true
			srv.mu.Unlock()
			expired := audit0063Must(t, time.Now().Add(-time.Hour), "expired")
			dir := audit0063EnvDir(t, expired, "old")
			child := audit0063Child{baseURL: srv.URL, access: expired, refresh: "old"}

			first := audit0063StartChild(ctx, t, dir, child)()
			require.True(t, first.errText == "", "first renewal failed")
			require.Equal(t, "A-master-refresh-1", audit0063ID(first.token))
			require.Error(t, TokenValid(first.token))

			// The second process still has the original pair in its environment.
			second := audit0063StartChild(ctx, t, dir, child)()
			requests := srv.snapshot()
			require.Equal(t, 2, len(requests), "expected two refreshes and no password fallback")
			assert.True(t, requests[0] == master("old"), "first renewal must use the original refresh token")
			assert.True(t, requests[1] == master("rotated-A-1"), "second renewal must use the rotated refresh token")
			assert.True(t, second.errText == "", "second renewal failed")
			assert.Equal(t, "A-master-refresh-2", audit0063ID(second.token))
			assert.NoError(t, TokenValid(second.token))
		})
		t.Run("other_server_negative_control", isolated(true, ""))
		t.Run("other_realm_negative_control", isolated(false, "other"))
		t.Run("explicit_process_refresh_token_negative_control", func(t *testing.T) {
			// The process pair differs from the stored pair, so it is an override.
			srv := newAudit0063Server(t, "A", "override-refresh")
			dir := audit0063EnvDir(t, audit0063Must(t, time.Now().Add(-time.Hour), "file-expired"), "file-refresh")
			override := audit0063Must(t, time.Now().Add(-time.Hour), "override-expired")
			result := audit0063StartChild(ctx, t, dir, audit0063Child{baseURL: srv.URL, access: override, refresh: "override-refresh"})()

			assert.Empty(t, result.errText, result.stderr)
			assert.True(t, strings.HasPrefix(audit0063ID(result.token), "A-master-refresh"), "token %q", audit0063ID(result.token))
			assert.Equal(t, []audit0063Request{master("override-refresh")}, srv.snapshot())
		})
	})
}

func TestAudit0063RenewedFilePairScope(t *testing.T) {
	for _, tc := range []struct {
		name, realm                   string
		otherServer, override, reject bool
	}{
		{name: "same_scope", realm: "X"},
		{name: "other_realm", realm: "Y", reject: true},
		{name: "other_server", realm: "X", otherServer: true, reject: true},
		{name: "process_override", realm: "Y", otherServer: true, override: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAudit0063Server(t, "A", "old")
			expired := audit0063Must(t, time.Now().Add(-time.Hour), "expired")
			dir := audit0063EnvDir(t, expired, "old")
			first := audit0063StartChild(t.Context(), t, dir, audit0063Child{baseURL: a.URL, realm: "X", access: expired, refresh: "old"})()
			require.Empty(t, first.errText, first.stderr)

			// A later command loads only the replacement pair, not the old pair.
			t.Chdir(dir)
			stored, err := godotenv.Read(".env")
			require.NoError(t, err)
			access, refresh := stored["KEYCLOAK_ACCESS_TOKEN"], stored["KEYCLOAK_REFRESH_TOKEN"]
			require.Equal(t, first.token, access)
			require.NoError(t, TokenValid(access))
			require.Equal(t, "rotated-A-1", refresh)

			target := a
			if tc.otherServer {
				target = newAudit0063Server(t, "B", "unused")
			}
			if tc.override {
				access, refresh = audit0063Must(t, time.Now().Add(time.Hour), "override"), "override-refresh"
			}
			t.Setenv("KEYCLOAK_BASE_URL", target.URL)
			t.Setenv("KEYCLOAK_REALM", tc.realm)
			t.Setenv("KEYCLOAK_ACCESS_TOKEN", access)
			t.Setenv("KEYCLOAK_REFRESH_TOKEN", refresh)
			t.Setenv("KEYCLOAK_USERNAME", "fixture-admin")
			t.Setenv("KEYCLOAK_PASSWORD", "fixture-password")

			got, err := New().AccessToken(t.Context(), target.URL, access, refresh)
			if tc.reject {
				assert.Error(t, err)
				assert.Empty(t, got, "must not return the renewed A/X token for another scope")
			} else {
				assert.NoError(t, err)
				assert.Equal(t, access, got)
			}
			assert.Equal(t, []audit0063Request{{"X", "refresh_token", "old"}}, a.snapshot())
			if tc.otherServer {
				assert.Empty(t, target.snapshot())
			}
		})
	}
}

// TestHelperAudit0063Renew is the child process of the tests above. It does
// nothing in a normal run.
func TestHelperAudit0063Renew(t *testing.T) {
	if os.Getenv("AUDIT0063_HELPER") != "1" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	token, err := New().AccessToken(ctx, os.Getenv("AUDIT0063_BASE_URL"), os.Getenv("KEYCLOAK_ACCESS_TOKEN"), os.Getenv("KEYCLOAK_REFRESH_TOKEN"))
	if err != nil {
		fmt.Println("AUDIT0063_ERR=" + err.Error())
		return
	}
	fmt.Println("AUDIT0063_TOKEN=" + token)
}

type audit0063Request struct{ realm, grant, refresh string }

// audit0063Server is a token endpoint that accepts one refresh token per realm
// once, then replaces it. Password grants are answered but recorded.
type audit0063Server struct {
	*httptest.Server
	tag, initial string

	expireFirstAccess bool

	mu        sync.Mutex
	valid     map[string]string
	rotations int
	requests  []audit0063Request
	gate      chan struct{}
	open      func()
	arrived   chan struct{}
}

func newAudit0063Server(t *testing.T, tag, initial string) *audit0063Server {
	t.Helper()
	s := &audit0063Server{tag: tag, initial: initial, valid: map[string]string{}, arrived: make(chan struct{}, 1)}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(func() {
		s.mu.Lock()
		open := s.open
		s.mu.Unlock()
		if open != nil {
			open()
		}
		s.Close()
	})
	return s
}

// holdNext blocks every token request until the returned function runs.
func (s *audit0063Server) holdNext() func() {
	gate := make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(gate) }) }
	s.mu.Lock()
	s.gate, s.open = gate, open
	s.mu.Unlock()
	return open
}

func (s *audit0063Server) snapshot() []audit0063Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]audit0063Request(nil), s.requests...)
}

func (s *audit0063Server) serve(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	realm := ""
	if len(parts) > 1 {
		realm = parts[1]
	}
	req := audit0063Request{realm, r.PostForm.Get("grant_type"), r.PostForm.Get("refresh_token")}
	s.mu.Lock()
	s.requests = append(s.requests, req)
	gate := s.gate
	s.mu.Unlock()
	if gate != nil {
		select {
		case s.arrived <- struct{}{}:
		default:
		}
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch req.grant {
	case "refresh_token":
		want, ok := s.valid[realm]
		if !ok {
			want = s.initial
		}
		if req.refresh != want {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		s.rotations++
		next := fmt.Sprintf("rotated-%s-%d", s.tag, s.rotations)
		s.valid[realm] = next
		s.reply(w, fmt.Sprintf("%s-%s-refresh-%d", s.tag, realm, s.rotations), next)
	case "password":
		s.reply(w, fmt.Sprintf("%s-%s-password", s.tag, realm), "password-refresh")
	default:
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"unsupported_grant_type"}`)
	}
}

func (s *audit0063Server) reply(w http.ResponseWriter, id, refresh string) {
	exp := time.Now().Add(time.Hour)
	if s.expireFirstAccess && s.rotations == 1 {
		exp = time.Now().Add(-time.Hour)
	}
	access, err := audit0063Token(exp, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, `{"access_token":%q,"refresh_token":%q,"token_type":"Bearer"}`, access, refresh)
}

func audit0063Token(exp time.Time, id string) (string, error) {
	claims := jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(exp), ID: id}
	return jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
}

func audit0063Must(t *testing.T, exp time.Time, id string) string {
	t.Helper()
	token, err := audit0063Token(exp, id)
	require.NoError(t, err)
	return token
}

func audit0063ID(token string) string {
	claims := jwt.RegisteredClaims{}
	_, _, _ = jwt.NewParser().ParseUnverified(token, &claims)
	return claims.ID
}

// audit0063Fixture runs the test in a fresh directory. The subtest name makes
// the expired token unique, so the process-wide renewal reuse cannot leak
// between subtests.
func audit0063Fixture(t *testing.T) (*audit0063Server, string) {
	t.Helper()
	t.Chdir(t.TempDir())
	expired := audit0063Must(t, time.Now().Add(-time.Hour), "expired-"+t.Name())
	t.Setenv("KEYCLOAK_ACCESS_TOKEN", expired)
	t.Setenv("KEYCLOAK_REFRESH_TOKEN", "old")
	t.Setenv("KEYCLOAK_REALM", "")
	t.Setenv("KEYCLOAK_USERNAME", "fixture-admin")
	t.Setenv("KEYCLOAK_PASSWORD", "fixture-password")
	require.NoError(t, os.WriteFile(".env", []byte("KEEP=setting\nKEYCLOAK_ACCESS_TOKEN="+expired+"\nKEYCLOAK_REFRESH_TOKEN=old\n"), 0o600))
	return newAudit0063Server(t, "A", "old"), expired
}

// audit0063HoldProcessLock leaves one renewal blocked at the token endpoint. It
// holds the process lock and the file lock until release.
func audit0063HoldProcessLock(t *testing.T, srv *audit0063Server, expired string) (func(), int) {
	t.Helper()
	openGate := srv.holdNext()
	holder := audit0063StartWaiter(t.Context(), srv.URL, expired)
	select {
	case <-srv.arrived:
	case <-time.After(5 * time.Second):
		openGate()
		require.FailNow(t, "the first renewal never reached the token endpoint")
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			openGate()
			outcome, finished := audit0063Receive(holder, 5*time.Second)
			assert.True(t, finished, "the first renewal did not finish")
			assert.NoError(t, outcome.err)
		})
	}
	t.Cleanup(release)
	return release, 1
}

// audit0063HoldFileLock holds the .env file lock, as another process would.
func audit0063HoldFileLock(t *testing.T, _ *audit0063Server, _ string) (func(), int) {
	t.Helper()
	lock, err := lockEnv(".env")
	require.NoError(t, err)
	var once sync.Once
	release := func() { once.Do(func() { _ = lock.Close() }) }
	t.Cleanup(release)
	return release, 0
}

type audit0063Outcome struct {
	token string
	err   error
}

func audit0063StartWaiter(ctx context.Context, baseURL, expired string) <-chan audit0063Outcome {
	done := make(chan audit0063Outcome, 1)
	go func() {
		token, err := New().AccessToken(ctx, baseURL, expired, "old")
		done <- audit0063Outcome{token, err}
	}()
	return done
}

func audit0063Receive(done <-chan audit0063Outcome, limit time.Duration) (audit0063Outcome, bool) {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case outcome := <-done:
		return outcome, true
	case <-timer.C:
		return audit0063Outcome{}, false
	}
}

func audit0063EnvDir(t *testing.T, access, refresh string) string {
	t.Helper()
	dir := t.TempDir()
	content := "KEEP=setting\nKEYCLOAK_ACCESS_TOKEN=" + access + "\nKEYCLOAK_REFRESH_TOKEN=" + refresh + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o600))
	return dir
}

type audit0063Child struct{ baseURL, realm, access, refresh string }

type audit0063Result struct{ token, errText, stderr string }

// audit0063StartChild starts the test binary as a separate process in dir. The
// process gets the pair as its explicit environment, as the CLI does after it
// loads .env. Host KEYCLOAK_* and KC_* variables are removed.
func audit0063StartChild(ctx context.Context, t *testing.T, dir string, c audit0063Child) func() audit0063Result {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)

	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "KEYCLOAK_") && !strings.HasPrefix(kv, "KC_") && !strings.HasPrefix(kv, "AUDIT0063_") {
			env = append(env, kv)
		}
	}
	env = append(env,
		"AUDIT0063_HELPER=1", "AUDIT0063_BASE_URL="+c.baseURL,
		"KEYCLOAK_ACCESS_TOKEN="+c.access, "KEYCLOAK_REFRESH_TOKEN="+c.refresh,
		"KEYCLOAK_USERNAME=fixture-admin", "KEYCLOAK_PASSWORD=fixture-password",
	)
	if c.realm != "" {
		env = append(env, "KEYCLOAK_REALM="+c.realm)
	}

	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestHelperAudit0063Renew$", "-test.count=1", "-test.timeout=40s")
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, env, 5*time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		require.NoError(t, err)
	}

	return func() audit0063Result {
		defer cancel()
		runErr := cmd.Wait()
		result := audit0063Result{stderr: stderr.String()}
		for _, line := range strings.Split(stdout.String(), "\n") {
			if token, ok := strings.CutPrefix(line, "AUDIT0063_TOKEN="); ok {
				result.token = strings.TrimSpace(token)
			}
			if text, ok := strings.CutPrefix(line, "AUDIT0063_ERR="); ok {
				result.errText = strings.TrimSpace(text)
			}
		}
		if result.token == "" && result.errText == "" {
			result.errText = errors.Join(errors.New("child gave no result"), runErr).Error()
		}
		return result
	}
}
