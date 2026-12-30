package apps

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/secrets"
)

// ErrNoStorageKey is the fixed Fail-Closed message of review card A5: no
// keychain key (ALMA_SAFE_STORAGE_KEY), so no OAuth credential is saved.
var ErrNoStorageKey = errors.New("安全存储不可用 · 无法保存 OAuth 凭据（Fail-Closed）")

// KeyPrefix is the fixed primary-key prefix of an app's credential row in
// mcp_oauth_tokens: "app:<appId>" (one key per app, no pending:/url: split).
const KeyPrefix = "app:"

func TokenKey(appID string) string { return KeyPrefix + appID }

// connection is one app_connections row.
type connection struct {
	AppID       string
	Status      string // not_connected | connected | reauth_required | needs_permission | unavailable
	Account     string
	Scopes      string
	LastError   string
	Health      string // ok | needs_permission | host_offline | unavailable
	HealthCode  string
	ConnectedAt string
	UpdatedAt   string
}

func (s *Service) db() *sql.DB {
	if s.DB == nil {
		return nil
	}
	return s.DB()
}

func (s *Service) nowISO() string {
	return s.now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return ""
	}
}

// getConnection returns the app's row, nil when it has none (or no DB).
func (s *Service) getConnection(appID string) *connection {
	db := s.db()
	if db == nil {
		return nil
	}
	var c connection
	var status, account, scopes, lastErr, health, healthCode, connectedAt, updatedAt any
	err := db.QueryRow(`SELECT app_id, status, account, scopes, last_error, health, health_code, connected_at, updated_at FROM app_connections WHERE app_id = ? LIMIT 1`, appID).
		Scan(&c.AppID, &status, &account, &scopes, &lastErr, &health, &healthCode, &connectedAt, &updatedAt)
	if err != nil {
		return nil
	}
	c.Status, c.Account, c.Scopes, c.LastError = str(status), str(account), str(scopes), str(lastErr)
	c.Health, c.HealthCode, c.ConnectedAt, c.UpdatedAt = str(health), str(healthCode), str(connectedAt), str(updatedAt)
	return &c
}

// saveConnection upserts the named columns of the app's row.
func (s *Service) saveConnection(appID string, cols map[string]any) {
	db := s.db()
	if db == nil || len(cols) == 0 {
		return
	}
	now := s.nowISO()
	names := make([]string, 0, len(cols))
	for k := range cols {
		names = append(names, k)
	}
	// deterministic column order
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	var one int
	err := db.QueryRow(`SELECT 1 FROM app_connections WHERE app_id = ? LIMIT 1`, appID).Scan(&one)
	if err == nil {
		set := make([]string, 0, len(names)+1)
		args := make([]any, 0, len(names)+2)
		for _, n := range names {
			set = append(set, n+" = ?")
			args = append(args, cols[n])
		}
		set = append(set, "updated_at = ?")
		args = append(args, now, appID)
		_, _ = db.Exec(`UPDATE app_connections SET `+strings.Join(set, ", ")+` WHERE app_id = ?`, args...)
		return
	}
	// Insert: explicit columns plus the row defaults the DDL gives.
	insertCols := []string{"app_id"}
	insertVals := []any{appID}
	placeholders := []string{"?"}
	withDefaults := map[string]any{}
	if _, ok := cols["status"]; !ok {
		withDefaults["status"] = "not_connected"
	}
	if _, ok := cols["health"]; !ok {
		withDefaults["health"] = "ok"
	}
	for n, v := range withDefaults {
		insertCols = append(insertCols, n)
		insertVals = append(insertVals, v)
		placeholders = append(placeholders, "?")
	}
	for _, n := range names {
		insertCols = append(insertCols, n)
		insertVals = append(insertVals, cols[n])
		placeholders = append(placeholders, "?")
	}
	insertCols = append(insertCols, "updated_at")
	insertVals = append(insertVals, now)
	placeholders = append(placeholders, "?")
	_, _ = db.Exec(`INSERT INTO app_connections (`+strings.Join(insertCols, ", ")+`) VALUES (`+strings.Join(placeholders, ", ")+`)`, insertVals...)
}

// tokenRow is an app's OAuth credential, decrypted in memory only.
type tokenRow struct {
	ClientID            string
	ClientSecret        string
	AccessToken         string
	RefreshToken        string
	TokenType           string
	Scope               string
	AuthorizationServer string
	Resource            string
	ExpiresAt           float64
	HasExpires          bool
	LastError           string
}

// sealSecret seals one credential value; without a keychain key it fails
// (ErrNoStorageKey) — a token is never written unsealed.
func (s *Service) sealSecret(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	key := s.key()
	if len(key) == 0 {
		return "", ErrNoStorageKey
	}
	sealed, err := secrets.SealKey(key, v)
	if err != nil || !strings.HasPrefix(sealed, "enc:") {
		return "", ErrNoStorageKey
	}
	return sealed, nil
}

// openSecret opens a stored credential value: the sealed "enc:" form, or a
// legacy base64 row (Buffer.from(s, 'base64')), so an older install keeps
// working; the next write seals it.
func (s *Service) openSecret(v string) string {
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "enc:") {
		out, err := secrets.OpenKey(s.key(), v)
		if err != nil {
			return ""
		}
		return out
	}
	return legacyBase64(v)
}

func (s *Service) key() []byte {
	if s.Key != nil {
		return s.Key()
	}
	if StorageKey != nil {
		return StorageKey()
	}
	return nil
}

// StorageKey is ALMA_SAFE_STORAGE_KEY's 32-byte key, set by the server the
// way mcpoauth.StorageKey is.
var StorageKey func() []byte

// legacyBase64 is Buffer.from(s, 'base64').toString('utf8').
func legacyBase64(s string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var buf []byte
	bits, n := uint(0), uint(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '=' {
			break
		}
		var v int
		switch {
		case c >= 'A' && c <= 'Z':
			v = int(c - 'A')
		case c >= 'a' && c <= 'z':
			v = int(c-'a') + 26
		case c >= '0' && c <= '9':
			v = int(c-'0') + 52
		case c == '+' || c == '-':
			v = 62
		case c == '/' || c == '_':
			v = 63
		default:
			continue
		}
		bits = bits<<6 | uint(v)
		n += 6
		if n >= 8 {
			n -= 8
			buf = append(buf, byte(bits>>n))
			bits &= 1<<n - 1
		}
	}
	_ = alphabet
	return string(buf)
}

// loadToken reads the app's row from mcp_oauth_tokens (fixed key
// "app:<appId>"), decrypted for use in memory. nil when there is none.
func (s *Service) loadToken(appID string) *tokenRow {
	db := s.db()
	if db == nil {
		return nil
	}
	var cid, cs, at, rt, tt, sc, as, res, le, exp any
	err := db.QueryRow(`SELECT client_id, client_secret, access_token, refresh_token, token_type, scope, authorization_server_url, resource_url, last_error, expires_at FROM mcp_oauth_tokens WHERE server_id = ? LIMIT 1`, TokenKey(appID)).
		Scan(&cid, &cs, &at, &rt, &tt, &sc, &as, &res, &le, &exp)
	if err != nil {
		return nil
	}
	t := &tokenRow{
		ClientID:            str(cid),
		ClientSecret:        s.openSecret(str(cs)),
		AccessToken:         s.openSecret(str(at)),
		RefreshToken:        s.openSecret(str(rt)),
		TokenType:           str(tt),
		Scope:               str(sc),
		AuthorizationServer: str(as),
		Resource:            str(res),
		LastError:           str(le),
	}
	switch e := exp.(type) {
	case int64:
		t.ExpiresAt, t.HasExpires = float64(e), e != 0
	case float64:
		t.ExpiresAt, t.HasExpires = e, e != 0
	}
	return t
}

// saveToken writes the app's credentials sealed. Without a key it fails
// with ErrNoStorageKey and writes nothing.
func (s *Service) saveToken(appID string, t *tokenRow) error {
	db := s.db()
	if db == nil {
		return errors.New("apps: database is not open")
	}
	cs, err := s.sealSecret(t.ClientSecret)
	if err != nil {
		return err
	}
	at, err := s.sealSecret(t.AccessToken)
	if err != nil {
		return err
	}
	rt, err := s.sealSecret(t.RefreshToken)
	if err != nil {
		return err
	}
	now := s.nowISO()
	exp := any(nil)
	if t.HasExpires {
		exp = int64(t.ExpiresAt)
	}
	cols := map[string]any{
		"authorization_server_url": nullable(t.AuthorizationServer),
		"resource_url":             nullable(t.Resource),
		"client_id":                nullable(t.ClientID),
		"client_secret":            nullable(cs),
		"access_token":             nullable(at),
		"refresh_token":            nullable(rt),
		"token_type":               nullable(t.TokenType),
		"expires_at":               exp,
		"scope":                    nullable(t.Scope),
		"last_error":               nullable(t.LastError),
	}
	var one int
	err = db.QueryRow(`SELECT 1 FROM mcp_oauth_tokens WHERE server_id = ? LIMIT 1`, TokenKey(appID)).Scan(&one)
	names := make([]string, 0, len(cols))
	for k := range cols {
		names = append(names, k)
	}
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[j] < names[i] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	if err == nil {
		set := make([]string, 0, len(names)+1)
		args := make([]any, 0, len(names)+2)
		for _, n := range names {
			set = append(set, n+" = ?")
			args = append(args, cols[n])
		}
		set = append(set, "updated_at = ?")
		args = append(args, now, TokenKey(appID))
		_, err = db.Exec(`UPDATE mcp_oauth_tokens SET `+strings.Join(set, ", ")+` WHERE server_id = ?`, args...)
		return err
	}
	insCols := []string{"id", "server_id"}
	insVals := []any{newID(), TokenKey(appID)}
	marks := []string{"?", "?"}
	for _, n := range names {
		insCols = append(insCols, n)
		insVals = append(insVals, cols[n])
		marks = append(marks, "?")
	}
	insCols = append(insCols, "created_at", "updated_at")
	insVals = append(insVals, now, now)
	marks = append(marks, "?", "?")
	_, err = db.Exec(`INSERT INTO mcp_oauth_tokens (`+strings.Join(insCols, ", ")+`) VALUES (`+strings.Join(marks, ", ")+`)`, insVals...)
	return err
}

// deleteToken removes the app's credential row.
func (s *Service) deleteToken(appID string) {
	if db := s.db(); db != nil {
		_, _ = db.Exec(`DELETE FROM mcp_oauth_tokens WHERE server_id = ?`, TokenKey(appID))
	}
}

func (s *Service) deleteOAuthStates(appID string) {
	if db := s.db(); db != nil {
		_, _ = db.Exec(`DELETE FROM app_oauth_states WHERE app_id = ?`, appID)
	}
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// oauthState is one pending PKCE authorization.
type oauthState struct {
	State         string
	AppID         string
	CodeVerifier  string
	RedirectURI   string
	Resource      string
	TokenEndpoint string
	CreatedAt     string
	ExpiresAt     string
}

func (s *Service) saveOAuthState(st *oauthState) {
	db := s.db()
	if db == nil {
		return
	}
	// Drop expired states opportunistically.
	_, _ = db.Exec(`DELETE FROM app_oauth_states WHERE expires_at < ?`, s.nowISO())
	_, _ = db.Exec(`INSERT OR REPLACE INTO app_oauth_states (state, app_id, code_verifier, redirect_uri, resource, token_endpoint, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		st.State, st.AppID, st.CodeVerifier, st.RedirectURI, st.Resource, st.TokenEndpoint, st.CreatedAt, st.ExpiresAt)
}

// takeOAuthState consumes a pending state (one use only); nil when unknown
// or expired.
func (s *Service) takeOAuthState(state string) *oauthState {
	db := s.db()
	if db == nil {
		return nil
	}
	var st oauthState
	err := db.QueryRow(`SELECT state, app_id, code_verifier, redirect_uri, resource, token_endpoint, created_at, expires_at FROM app_oauth_states WHERE state = ?`, state).
		Scan(&st.State, &st.AppID, &st.CodeVerifier, &st.RedirectURI, &st.Resource, &st.TokenEndpoint, &st.CreatedAt, &st.ExpiresAt)
	if err != nil {
		return nil
	}
	_, _ = db.Exec(`DELETE FROM app_oauth_states WHERE state = ?`, state)
	if st.ExpiresAt != "" && st.ExpiresAt < s.nowISO() {
		return nil
	}
	return &st
}

// audit records a call without any input text or credential.
func (s *Service) audit(appID, verb, risk, outcome, caller string) {
	db := s.db()
	if db == nil {
		return
	}
	_, _ = db.Exec(`INSERT INTO app_call_audit (id, app_id, verb, risk, outcome, caller, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		newID(), appID, verb, risk, outcome, caller, s.nowISO())
}
