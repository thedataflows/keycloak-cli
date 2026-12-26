// Package internal is an implementation detail of the auth module.
// Do not import from outside auth/. The public contract is auth.Service.
// AI: you may freely refactor this package as long as auth_test.go passes.
package internal

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/rs/zerolog/log"
	"golang.org/x/oauth2"
)

const pkgAuth = "auth"

type Service struct{}

func New() *Service {
	return &Service{}
}

func tokenEndpointURL(baseURL, realm string) string {
	return strings.TrimRight(baseURL, "/") + "/realms/" + realm + "/protocol/openid-connect/token"
}

func (s *Service) PasswordToken(ctx context.Context, baseURL, realm, username, password string) (oauth2.Token, error) {
	return passwordToken(ctx, baseURL, realm, username, password, oauth2.AuthStyleAutoDetect)
}

func passwordToken(ctx context.Context, baseURL, realm, username, password string, style oauth2.AuthStyle) (oauth2.Token, error) {
	config := &oauth2.Config{
		ClientID: "admin-cli",
		Endpoint: oauth2.Endpoint{TokenURL: tokenEndpointURL(baseURL, realm), AuthStyle: style},
		Scopes:   []string{"openid", "offline_access"},
	}

	token, err := config.PasswordCredentialsToken(ctx, username, password)
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("password credentials token: %w", safeGrantError(err))
	}

	if token.AccessToken == "" {
		return oauth2.Token{}, fmt.Errorf("no access token returned")
	}
	if token.RefreshToken == "" {
		return oauth2.Token{}, fmt.Errorf("no refresh token returned")
	}

	return *token, nil
}

// OAuth error descriptions and response bodies can echo credentials. Keep the
// cause for errors.Is/As, but only print the status from the token endpoint.
type grantError struct {
	status int
	err    error
}

func (e *grantError) Error() string            { return fmt.Sprintf("token endpoint returned HTTP %d", e.status) }
func (e *grantError) Unwrap() error            { return e.err }
func (e *grantError) TokenEndpointStatus() int { return e.status }

func safeGrantError(err error) error {
	if failure, ok := errors.AsType[*oauth2.RetrieveError](err); ok && failure.Response != nil {
		return &grantError{status: failure.Response.StatusCode, err: err}
	}
	return err
}

// ClientCredentialsToken exchanges client credentials for an access token via
// the RFC 6749 client_credentials grant. Unlike PasswordToken it does not
// return a refresh token (the grant is confidential-only and refresh tokens
// are not issued), so only the access token is validated.
func (s *Service) ClientCredentialsToken(ctx context.Context, baseURL, realm, clientID, clientSecret string) (oauth2.Token, error) {
	config := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     oauth2.Endpoint{TokenURL: tokenEndpointURL(baseURL, realm)},
	}

	form := url.Values{
		"grant_type": {"client_credentials"},
	}
	if len(config.Scopes) > 0 {
		form.Set("scope", strings.Join(config.Scopes, " "))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, config.Endpoint.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("client credentials token: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(config.ClientID), url.QueryEscape(config.ClientSecret))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("client credentials token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		failure := &grantError{status: resp.StatusCode}
		var response struct {
			Code string `json:"error"`
		}
		if err == nil && json.Unmarshal(body, &response) == nil {
			switch response.Code {
			case "invalid_request", "invalid_client", "invalid_grant",
				"unauthorized_client", "unsupported_grant_type", "invalid_scope":
				return oauth2.Token{}, fmt.Errorf("client credentials token: %w: %s", failure, response.Code)
			}
		}
		return oauth2.Token{}, fmt.Errorf("client credentials token: %w", failure)
	}
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("client credentials token: %w", err)
	}

	var token oauth2.Token
	if err := json.Unmarshal(body, &token); err != nil {
		return oauth2.Token{}, fmt.Errorf("client credentials token: %w", err)
	}
	if token.AccessToken == "" {
		return oauth2.Token{}, fmt.Errorf("no access token returned")
	}
	// oauth2.Token.Valid checks Expiry, not ExpiresIn.
	if token.ExpiresIn > 0 {
		token.Expiry = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	}

	return token, nil
}

func (s *Service) SetEnvToken(key, value, envFile string) error {
	return setEnvTokens(envFile, setting{key, value})
}

func SetEnvTokens(accessKey, refreshKey string, token oauth2.Token) error {
	if accessKey == refreshKey {
		return errors.New("access and refresh token keys must differ")
	}
	return setEnvTokens(".env", setting{accessKey, token.AccessToken}, setting{refreshKey, token.RefreshToken})
}

func setEnvTokens(envFile string, changes ...setting) error {
	for _, change := range changes {
		if change.key == "" || change.value == "" ||
			strings.ContainsAny(change.key, "=\x00\r\n") || strings.ContainsAny(change.value, "\x00\r\n") {
			return errors.New("invalid key or value")
		}
	}

	if envFile == "" {
		envFile = ".env"
	}

	renewalLock <- struct{}{}
	defer func() { <-renewalLock }()
	lock, err := lockEnv(envFile)
	if err != nil {
		return err
	}
	defer lock.Close()
	return saveEnv(envFile, changes...)
}

const (
	accessKey  = "KEYCLOAK_ACCESS_TOKEN"
	refreshKey = "KEYCLOAK_REFRESH_TOKEN"
)

// Separate service instances share process credentials.
var renewalLock = make(chan struct{}, 1)
var lastRenewal string
var processBinding atomic.Pointer[tokenBinding]

type tokenBinding struct {
	pair, scope string
}

type tokenPair struct {
	access, refresh string
}

type renewalRequest struct {
	baseURL, realm string
	before         tokenPair
}

// Bind both pairs to the endpoint without storing a second copy of any token.
func (r renewalRequest) fingerprint(after tokenPair) string {
	return tokenDigest(r.baseURL, r.realm, r.before.access, r.before.refresh, after.access, after.refresh)
}

func tokenDigest(fields ...string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%q", fields))
	return fmt.Sprintf("%x", sum)
}

// A later process can recognize the replacement pair without knowing its predecessor.
func (r renewalRequest) rotationProof() (string, error) {
	data, err := readRotation()
	if err != nil {
		return "", fmt.Errorf("read token rotation: %w", err)
	}
	proof, binding, _ := strings.Cut(data, "\n")
	pair, scope, _ := strings.Cut(binding, "\n")
	digest := tokenDigest(r.before.access, r.before.refresh)
	if local := processBinding.Load(); pair != digest && local != nil {
		pair, scope = local.pair, local.scope
	}
	if pair == digest && scope != tokenDigest(r.baseURL, r.realm, pair) {
		return "", errors.New("renewed tokens belong to another server or realm")
	}
	return proof, nil
}

func (s *Service) AccessToken(ctx context.Context, baseURL, accessToken, refreshToken string) (string, error) {
	request := renewalRequest{baseURL, adminRealm(), tokenPair{accessToken, refreshToken}}
	if err := TokenValid(accessToken); err == nil {
		if _, err := request.rotationProof(); err != nil {
			return "", err
		}
		return accessToken, nil
	} else {
		log.Logger.Warn().Err(err).Str("pkg", pkgAuth).Msg("access token validation failure")
	}

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case renewalLock <- struct{}{}:
		defer func() { <-renewalLock }()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	lock, err := lockEnvContext(ctx, ".env")
	if err != nil {
		return "", err
	}
	defer lock.Close()

	if err := ctx.Err(); err != nil {
		return "", err
	}
	process := tokenPair{os.Getenv(accessKey), os.Getenv(refreshKey)}
	if lastRenewal == request.fingerprint(process) {
		if TokenValid(process.access) == nil {
			return process.access, nil
		}
		request.before = process
	}
	proof, err := request.rotationProof()
	if err != nil {
		return "", err
	}
	stored, sameScope, err := storedTokens(baseURL, request.realm)
	if err != nil {
		return "", err
	}
	canShare := sameScope && process == request.before && request.before.refresh != "" && stored.refresh != ""
	if canShare && proof == request.fingerprint(stored) {
		if TokenValid(stored.access) == nil {
			if err := setProcessEnv(setting{accessKey, stored.access}, setting{refreshKey, stored.refresh}); err != nil {
				return "", err
			}
			lastRenewal = proof
			return stored.access, nil
		}
		// The access token expired, but its predecessor refresh token was spent.
		request.before = stored
	}

	result, refreshed, err := request.exchange(ctx)
	if err != nil {
		return "", err
	}
	proof = request.fingerprint(result)
	access, refresh := setting{accessKey, result.access}, setting{refreshKey, result.refresh}
	pair := tokenDigest(result.access, result.refresh)
	scope := tokenDigest(baseURL, request.realm, pair)
	if !sameScope || (stored != (tokenPair{}) && stored != request.before) {
		// An explicit override must not replace another grant in .env.
		previous := processBinding.Swap(&tokenBinding{pair, scope})
		err = setProcessEnv(access, refresh)
		if err != nil {
			processBinding.Store(previous)
		}
	} else {
		// Publish the scope before the pair becomes visible to lock-free readers.
		transition := ""
		if refreshed && canShare {
			transition = proof
		}
		if err := replaceEnvFile(rotationFile, transition+"\n"+pair+"\n"+scope); err != nil {
			return "", fmt.Errorf("record token rotation: %w", err)
		}
		err = saveEnv(".env", access, refresh)
	}
	if err != nil {
		return "", fmt.Errorf("save renewed tokens: %w", err)
	}
	lastRenewal = proof
	return result.access, nil
}

// Send the public admin-cli ID in the form for both grants. Otherwise
// OAuth retries even a timed-out grant to probe a second auth style.
func (r renewalRequest) exchange(ctx context.Context) (pair tokenPair, refreshed bool, err error) {
	if r.before.refresh != "" {
		token, err := r.refreshAccessToken(ctx)
		if err == nil {
			return tokenPair{token.AccessToken, token.RefreshToken}, true, nil
		}
		if ctx.Err() != nil {
			return tokenPair{}, false, err
		}
		log.Logger.Warn().Err(err).Str("pkg", pkgAuth).Msg("refresh token exchange failed; falling back to password grant")
	}
	token, err := passwordToken(ctx, r.baseURL, r.realm, adminUsername(), adminPassword(), oauth2.AuthStyleInParams)
	if err != nil {
		return tokenPair{}, false, fmt.Errorf("auto-fetch admin token: %w (obtain one manually with `keycloak-cli admin-token`)", err)
	}
	return tokenPair{token.AccessToken, token.RefreshToken}, false, nil
}

func (r renewalRequest) refreshAccessToken(ctx context.Context) (oauth2.Token, error) {
	config := &oauth2.Config{
		ClientID: "admin-cli",
		Endpoint: oauth2.Endpoint{TokenURL: tokenEndpointURL(r.baseURL, r.realm), AuthStyle: oauth2.AuthStyleInParams},
		Scopes:   []string{"openid", "offline_access"},
	}

	tokenSource := config.TokenSource(ctx, &oauth2.Token{RefreshToken: r.before.refresh})
	refreshedToken, err := tokenSource.Token()
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("refresh token exchange: %w", safeGrantError(err))
	}
	if refreshedToken == nil || refreshedToken.AccessToken == "" {
		return oauth2.Token{}, fmt.Errorf("no access_token returned from token endpoint")
	}
	if refreshedToken.RefreshToken == "" {
		refreshedToken.RefreshToken = r.before.refresh
	}
	return *refreshedToken, nil
}

// envFirst returns the trimmed value of the first set environment variable,
// matching kong's env resolution order on the CLI flags.
func envFirst(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}

// adminUsername mirrors AdminTokenCmd.Username: env override, then default.
func adminUsername() string {
	if value := envFirst("KEYCLOAK_USERNAME", "KC_BOOTSTRAP_ADMIN_USERNAME"); value != "" {
		return value
	}
	return "admin"
}

// adminPassword mirrors AdminTokenCmd.Password: env override, then default.
func adminPassword() string {
	return cmp.Or(os.Getenv("KEYCLOAK_PASSWORD"), os.Getenv("KC_BOOTSTRAP_ADMIN_PASSWORD"), "admin")
}

// adminRealm mirrors AdminTokenCmd.Realm: env override, then default.
func adminRealm() string {
	if value := envFirst("KEYCLOAK_REALM"); value != "" {
		return value
	}
	return "master"
}

func TokenValid(token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("empty token")
	}

	parser := jwt.NewParser()
	parsedToken, _, err := parser.ParseUnverified(token, &jwt.RegisteredClaims{})
	if err != nil {
		return fmt.Errorf("token parse: %w", err)
	}

	expiresAt, err := parsedToken.Claims.GetExpirationTime()
	if err != nil {
		return fmt.Errorf("get expiration: %w", err)
	}
	if expiresAt == nil {
		return errors.New("token has no exp claim")
	}
	if expiresAt.Before(time.Now()) {
		return errors.New("token expired")
	}

	return nil
}
