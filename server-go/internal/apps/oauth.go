package apps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// oauthMeta is the authorization server metadata the connect flow needs
// (RFC 8414, discovered through RFC 9728 when only the resource is known).
type oauthMeta struct {
	AuthorizationEndpoint string
	TokenEndpoint         string
	Resource              string
}

// discoveryTimeout bounds every metadata/token HTTP call.
var discoveryTimeout = 10 * time.Second

func (s *Service) httpClient() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: discoveryTimeout}
}

// discover resolves the authorization server and its endpoints from the
// app's auth block: authorizationServer directly, or the protected resource
// metadata (RFC 9728) of the resource URL, then the server metadata
// (RFC 8414).
func (s *Service) discover(ctx context.Context, m Manifest) (oauthMeta, error) {
	meta := oauthMeta{Resource: m.Auth.Resource}
	if meta.Resource == "" {
		meta.Resource = m.Endpoint.URL
	}
	issuer := strings.TrimRight(m.Auth.AuthorizationServer, "/")
	if issuer == "" && meta.Resource != "" {
		var prm struct {
			AuthorizationServers []string `json:"authorization_servers"`
			Resource             string   `json:"resource"`
		}
		if err := s.getJSON(ctx, strings.TrimRight(meta.Resource, "/")+"/.well-known/oauth-protected-resource", &prm); err == nil {
			if len(prm.AuthorizationServers) > 0 {
				issuer = strings.TrimRight(prm.AuthorizationServers[0], "/")
			}
			if prm.Resource != "" && len(prm.AuthorizationServers) > 0 {
				meta.Resource = prm.Resource
			}
		}
	}
	if issuer == "" {
		return meta, errors.New("oauth: no authorization server declared")
	}
	var as struct {
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
	}
	if err := s.getJSON(ctx, issuer+"/.well-known/oauth-authorization-server", &as); err != nil {
		return meta, err
	}
	if as.AuthorizationEndpoint == "" || as.TokenEndpoint == "" {
		return meta, errors.New("oauth: authorization server metadata is incomplete")
	}
	meta.AuthorizationEndpoint = as.AuthorizationEndpoint
	meta.TokenEndpoint = as.TokenEndpoint
	return meta, nil
}

func (s *Service) getJSON(ctx context.Context, u string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("oauth: %s answered %d", u, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

// newPKCE makes a S256 code verifier and challenge (RFC 7636).
func newPKCE() (verifier, challenge string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	verifier = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge
}

func newState() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) getenv(k string) string {
	if s.Getenv != nil {
		return s.Getenv(k)
	}
	return getenv(k)
}

// connectStart is the answer of POST /api/apps/:id/connect for an OAuth app:
// where the user signs in. The state row carries the PKCE verifier; the
// response itself carries no secret.
type connectStart struct {
	AppID            string `json:"appId"`
	AuthorizationURL string `json:"authorizationUrl"`
	State            string `json:"state"`
	RedirectURI      string `json:"redirectUri"`
	Resource         string `json:"resource,omitempty"`
	ExpiresAt        string `json:"expiresAt"`
}

// startConnect begins an OAuth 2.1 PKCE authorization for the app: the
// minimal readScopes only (never offline_access), the RFC 8707 resource
// indicator, and a one-time state stored in app_oauth_states.
func (s *Service) startConnect(ctx context.Context, m Manifest, redirectURI string) (*connectStart, error) {
	if m.Driver != "oauth-mcp" {
		return nil, errors.New("oauth: the app does not use an OAuth driver")
	}
	meta, err := s.discover(ctx, m)
	if err != nil {
		return nil, err
	}
	scopes := m.Auth.ReadScopes
	for _, sc := range scopes {
		if sc == "offline_access" {
			return nil, errors.New("oauth: offline_access is not requested")
		}
	}
	verifier, challenge := newPKCE()
	state := newState()
	clientID := s.getenv("ALMA_APP_" + strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(m.ID)) + "_CLIENT_ID")
	if clientID == "" {
		clientID = m.ID
	}
	if redirectURI == "" {
		redirectURI = s.redirectURI()
	}
	now := s.now().UTC()
	exp := now.Add(10 * time.Minute)
	s.saveOAuthState(&oauthState{
		State:         state,
		AppID:         m.ID,
		CodeVerifier:  verifier,
		RedirectURI:   redirectURI,
		Resource:      meta.Resource,
		TokenEndpoint: meta.TokenEndpoint,
		CreatedAt:     now.Format("2006-01-02T15:04:05.000Z"),
		ExpiresAt:     exp.Format("2006-01-02T15:04:05.000Z"),
	})
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	if len(scopes) > 0 {
		q.Set("scope", strings.Join(scopes, " "))
	}
	if meta.Resource != "" {
		q.Set("resource", meta.Resource)
	}
	authURL := meta.AuthorizationEndpoint
	if strings.Contains(authURL, "?") {
		authURL += "&" + q.Encode()
	} else {
		authURL += "?" + q.Encode()
	}
	s.saveConnection(m.ID, map[string]any{"status": "not_connected", "last_error": nil})
	return &connectStart{
		AppID:            m.ID,
		AuthorizationURL: authURL,
		State:            state,
		RedirectURI:      redirectURI,
		Resource:         meta.Resource,
		ExpiresAt:        exp.Format("2006-01-02T15:04:05.000Z"),
	}, nil
}

func (s *Service) redirectURIForRequest(r *http.Request) string {
	if s.RedirectURI != "" {
		return s.RedirectURI
	}
	if r != nil {
		if host := strings.TrimSpace(r.Host); host != "" {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			return scheme + "://" + host + "/api/apps/oauth/callback"
		}
	}
	if s.LocalURL != nil {
		if base := strings.TrimRight(strings.TrimSpace(s.LocalURL()), "/"); base != "" {
			return base + "/api/apps/oauth/callback"
		}
	}
	return s.redirectURI()
}

func (s *Service) redirectURI() string {
	if s.RedirectURI != "" {
		return s.RedirectURI
	}
	return "http://127.0.0.1:23001/api/apps/oauth/callback"
}

// tokenResponse is the token endpoint's JSON body.
type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
}

// completeConnect exchanges the authorization code (with the PKCE
// verifier) and stores the credentials sealed. A 401/403 from the token
// endpoint sets reauth_required and is not retried.
func (s *Service) completeConnect(ctx context.Context, m Manifest, code, state string) (*tokenRow, string, error) {
	st := s.takeOAuthState(state)
	return s.completeConnectWithState(ctx, m, code, st)
}

func (s *Service) completeConnectWithState(ctx context.Context, m Manifest, code string, st *oauthState) (*tokenRow, string, error) {
	if st == nil || st.AppID != m.ID {
		return nil, "invalid_state", errors.New("oauth: unknown or expired state")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", st.RedirectURI)
	form.Set("client_id", s.clientID(m))
	form.Set("code_verifier", st.CodeVerifier)
	if st.Resource != "" {
		form.Set("resource", st.Resource)
	}
	tok, status, err := s.tokenRequest(ctx, st.TokenEndpoint, form)
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			s.saveConnection(m.ID, map[string]any{"status": "reauth_required", "last_error": "reauth_required"})
			return nil, "reauth_required", err
		}
		s.saveConnection(m.ID, map[string]any{"last_error": err.Error()})
		return nil, "token_exchange_failed", err
	}
	tr := &tokenRow{
		ClientID:            s.clientID(m),
		AccessToken:         tok.AccessToken,
		RefreshToken:        tok.RefreshToken,
		TokenType:           tok.TokenType,
		Scope:               tok.Scope,
		AuthorizationServer: m.Auth.AuthorizationServer,
		Resource:            st.Resource,
		LastError:           "",
	}
	if tr.TokenType == "" {
		tr.TokenType = "Bearer"
	}
	if tok.ExpiresIn > 0 {
		tr.ExpiresAt = float64(s.now().Unix() + tok.ExpiresIn)
		tr.HasExpires = true
	}
	if tr.Scope == "" {
		tr.Scope = strings.Join(m.Auth.ReadScopes, " ")
	}
	if err := s.saveToken(m.ID, tr); err != nil {
		s.saveConnection(m.ID, map[string]any{"status": "not_connected", "last_error": err.Error()})
		return nil, "no_secret_store", err
	}
	s.saveConnection(m.ID, map[string]any{
		"status":       "connected",
		"scopes":       nullable(tr.Scope),
		"last_error":   nil,
		"health":       "ok",
		"health_code":  nil,
		"connected_at": s.nowISO(),
	})
	return tr, "", nil
}

func (s *Service) clientID(m Manifest) string {
	envName := "ALMA_APP_" + strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(m.ID)) + "_CLIENT_ID"
	if v := strings.TrimSpace(s.getenv(envName)); v != "" {
		return v
	}
	return m.ID
}

// tokenRequest POSTs a form to the token endpoint and decodes the answer.
// status is the HTTP status code (0 for a transport error).
func (s *Service) tokenRequest(ctx context.Context, endpoint string, form url.Values) (*tokenResponse, int, error) {
	ctx, cancel := context.WithTimeout(ctx, discoveryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, resp.StatusCode, fmt.Errorf("oauth: token endpoint answered %d", resp.StatusCode)
	}
	if resp.StatusCode != 200 {
		return nil, resp.StatusCode, fmt.Errorf("oauth: token endpoint answered %d", resp.StatusCode)
	}
	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, resp.StatusCode, err
	}
	if tr.AccessToken == "" {
		return nil, resp.StatusCode, errors.New("oauth: the token endpoint returned no access_token")
	}
	return &tr, resp.StatusCode, nil
}

// refreshFlight is one in-progress refresh; concurrent callers for the same
// app wait on done and read the same outcome (singleflight).
type refreshFlight struct {
	done    chan struct{}
	token   string
	errCode string
}

// freshAccessToken returns a usable access token for the app, refreshing it
// (one refresh per app at a time) when it is expired or about to be. The
// second result is the failure code ("" on success):
//
//	needs_signin   no credentials stored
//	reauth_required the token endpoint or a call answered 401/403 (no retry)
//	refresh_failed transport or 5xx (never a loop; the caller reports it)
func (s *Service) freshAccessToken(ctx context.Context, app App) (string, string) {
	// A grant the token endpoint already refused stays refused: no retry.
	if c := s.getConnection(app.ID); c != nil && c.Status == "reauth_required" {
		return "", "reauth_required"
	}
	tok := s.loadToken(app.ID)
	if tok == nil || (tok.AccessToken == "" && tok.RefreshToken == "") {
		return "", "needs_signin"
	}
	if tok.AccessToken != "" && (!tok.HasExpires || tok.ExpiresAt > float64(s.now().Unix())+60) {
		return tok.AccessToken, ""
	}
	return s.singleflightRefresh(ctx, app, tok)
}

// singleflightRefresh coordinates one refresh per app id: the first caller
// does the work, the others wait for its result.
func (s *Service) singleflightRefresh(ctx context.Context, app App, tok *tokenRow) (string, string) {
	s.refMu.Lock()
	if s.flights == nil {
		s.flights = map[string]*refreshFlight{}
	}
	if fl, ok := s.flights[app.ID]; ok {
		s.refMu.Unlock()
		select {
		case <-fl.done:
			return fl.token, fl.errCode
		case <-ctx.Done():
			return "", "timeout"
		}
	}
	fl := &refreshFlight{done: make(chan struct{})}
	s.flights[app.ID] = fl
	s.refMu.Unlock()

	token, errCode := s.doRefresh(ctx, app, tok)
	fl.token, fl.errCode = token, errCode
	close(fl.done)
	s.refMu.Lock()
	delete(s.flights, app.ID)
	s.refMu.Unlock()
	return token, errCode
}

func (s *Service) doRefresh(ctx context.Context, app App, seen *tokenRow) (string, string) {
	// Another flight may have rotated the token just before this one ran.
	tok := s.loadToken(app.ID)
	if tok == nil {
		return "", "needs_signin"
	}
	if tok.AccessToken != "" && (!tok.HasExpires || tok.ExpiresAt > float64(s.now().Unix())+60) {
		return tok.AccessToken, ""
	}
	if tok.RefreshToken == "" {
		s.saveConnection(app.ID, map[string]any{"status": "reauth_required", "last_error": "needs_signin"})
		return "", "needs_signin"
	}
	meta, err := s.discover(ctx, app.Manifest)
	if err != nil || meta.TokenEndpoint == "" {
		return "", "refresh_failed"
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", tok.RefreshToken)
	form.Set("client_id", s.clientID(app.Manifest))
	if meta.Resource != "" {
		form.Set("resource", meta.Resource)
	}
	tr, status, err := s.tokenRequest(ctx, meta.TokenEndpoint, form)
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			// 401/403: the grant is gone. Stop, do not retry.
			s.saveConnection(app.ID, map[string]any{"status": "reauth_required", "last_error": "reauth_required", "health": "unavailable", "health_code": "reauth_required"})
			_ = s.saveToken(app.ID, &tokenRow{
				AccessToken: "", RefreshToken: tok.RefreshToken, ClientID: tok.ClientID,
				AuthorizationServer: tok.AuthorizationServer, Resource: tok.Resource,
				TokenType: tok.TokenType, Scope: tok.Scope, LastError: "reauth_required",
			})
			return "", "reauth_required"
		}
		s.saveConnection(app.ID, map[string]any{"last_error": err.Error()})
		return "", "refresh_failed"
	}
	tok.AccessToken = tr.AccessToken
	tok.TokenType = tr.TokenType
	if tok.TokenType == "" {
		tok.TokenType = "Bearer"
	}
	if tr.RefreshToken != "" {
		tok.RefreshToken = tr.RefreshToken // rotation
	}
	if tr.ExpiresIn > 0 {
		tok.ExpiresAt = float64(s.now().Unix() + tr.ExpiresIn)
		tok.HasExpires = true
	}
	if tr.Scope != "" {
		tok.Scope = tr.Scope
	}
	tok.LastError = ""
	if err := s.saveToken(app.ID, tok); err != nil {
		return "", "no_secret_store"
	}
	s.saveConnection(app.ID, map[string]any{"status": "connected", "last_error": nil, "health": "ok", "health_code": nil})
	return tok.AccessToken, ""
}
