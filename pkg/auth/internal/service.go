// Package internal is an implementation detail of the auth module.
// Do not import from outside auth/. The public contract is auth.Service.
// AI: you may freely refactor this package as long as auth_test.go passes.
package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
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
	config := &oauth2.Config{
		ClientID: "admin-cli",
		Endpoint: oauth2.Endpoint{TokenURL: tokenEndpointURL(baseURL, realm)},
		Scopes:   []string{"openid", "offline_access"},
	}

	token, err := config.PasswordCredentialsToken(ctx, username, password)
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("password credentials token: %w", err)
	}

	if token.AccessToken == "" {
		return oauth2.Token{}, fmt.Errorf("no access token returned")
	}
	if token.RefreshToken == "" {
		return oauth2.Token{}, fmt.Errorf("no refresh token returned")
	}

	return *token, nil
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
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("client credentials token: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return oauth2.Token{}, fmt.Errorf("client credentials token: %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var token oauth2.Token
	if err := json.Unmarshal(body, &token); err != nil {
		return oauth2.Token{}, fmt.Errorf("client credentials token: %w", err)
	}
	if token.AccessToken == "" {
		return oauth2.Token{}, fmt.Errorf("no access token returned")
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

	renewal.Lock()
	defer renewal.Unlock()
	lock, err := lockEnv(envFile)
	if err != nil {
		return err
	}
	defer lock.Close()
	return saveEnv(envFile, changes...)
}

// Separate service instances share process credentials. Only reuse a renewal
// for the same server, realm and expired credentials.
var renewal struct {
	sync.Mutex
	baseURL, realm, access, refresh, result string
}

func (s *Service) AccessToken(ctx context.Context, baseURL, accessToken, refreshToken string) (string, error) {
	if err := TokenValid(accessToken); err == nil {
		return accessToken, nil
	} else {
		log.Logger.Warn().Err(err).Str("pkg", pkgAuth).Msg("access token validation failure")
	}

	renewal.Lock()
	defer renewal.Unlock()
	realm := adminRealm()
	if renewal.baseURL == baseURL && renewal.realm == realm && renewal.access == accessToken && renewal.refresh == refreshToken &&
		renewal.result == os.Getenv("KEYCLOAK_ACCESS_TOKEN") && TokenValid(renewal.result) == nil {
		return renewal.result, nil
	}
	lock, err := lockEnv(".env")
	if err != nil {
		return "", err
	}
	defer lock.Close()

	var token oauth2.Token
	if refreshToken != "" {
		token, err = s.refreshAccessToken(ctx, baseURL, refreshToken)
		if err != nil {
			log.Logger.Warn().Err(err).Str("pkg", pkgAuth).Msg("refresh token exchange failed; falling back to password grant")
		}
	}
	if token.AccessToken == "" {
		token, err = s.PasswordToken(ctx, baseURL, realm, adminUsername(), adminPassword())
		if err != nil {
			return "", fmt.Errorf("auto-fetch admin token: %w (obtain one manually with `keycloak-cli admin-token`)", err)
		}
	}
	if err := saveEnv(".env", setting{"KEYCLOAK_ACCESS_TOKEN", token.AccessToken}, setting{"KEYCLOAK_REFRESH_TOKEN", token.RefreshToken}); err != nil {
		return "", fmt.Errorf("save renewed tokens: %w", err)
	}
	renewal.baseURL, renewal.realm = baseURL, realm
	renewal.access, renewal.refresh, renewal.result = accessToken, refreshToken, token.AccessToken
	return token.AccessToken, nil
}

func (s *Service) refreshAccessToken(ctx context.Context, baseURL, refreshToken string) (oauth2.Token, error) {
	config := &oauth2.Config{
		ClientID: "admin-cli",
		Endpoint: oauth2.Endpoint{TokenURL: tokenEndpointURL(baseURL, adminRealm())},
		Scopes:   []string{"openid", "offline_access"},
	}

	tokenSource := config.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken})
	refreshedToken, err := tokenSource.Token()
	if err != nil {
		return oauth2.Token{}, fmt.Errorf("refresh token exchange: %w", err)
	}
	if refreshedToken == nil || refreshedToken.AccessToken == "" {
		return oauth2.Token{}, fmt.Errorf("no access_token returned from token endpoint")
	}
	if refreshedToken.RefreshToken == "" {
		refreshedToken.RefreshToken = refreshToken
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
	if value := envFirst("KEYCLOAK_PASSWORD", "KC_BOOTSTRAP_ADMIN_PASSWORD"); value != "" {
		return value
	}
	return "admin"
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
