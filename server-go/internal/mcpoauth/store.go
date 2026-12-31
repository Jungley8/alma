package mcpoauth

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"math"
	"strings"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/secrets"
)

// The mcp_oauth_tokens rows, as databaseService's getMCPOAuthTokenByServerId,
// saveMCPOAuthToken, updateMCPOAuthToken and deleteMCPOAuthToken keep them.
//
// Secret values are sealed at rest with ALMA_SAFE_STORAGE_KEY ("enc:" +
// AES-256-GCM, the secrets table's format): a stored token is never written
// in the clear again. Rows written before that hold the old form — base64
// (decryptString: Buffer.from(…, 'base64')) — and are still opened so an
// existing install keeps working; the next write seals them.

// StorageKey is ALMA_SAFE_STORAGE_KEY's 32-byte key (nil without one), set
// by the server the way providers.KeyRoutesKey is. Without a key a secret is
// never written: encrypt fails closed.
var StorageKey func() []byte

func storageKey() []byte {
	if StorageKey == nil {
		return nil
	}
	return StorageKey()
}

// errNoStorageKey: a token cannot be stored sealed without the keychain key.
var errNoStorageKey = errors.New("mcpoauth: ALMA_SAFE_STORAGE_KEY is not available; refusing to store a token unsealed")

// encrypt is the stored form of a token value: sealed with the keychain key.
// "" stays "" (callers write NULL for it); without a key, or when the seal
// fails, it returns an error — never a plaintext value.
func encrypt(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	key := storageKey()
	if key == nil {
		return "", errNoStorageKey
	}
	sealed, err := secrets.SealKey(key, s)
	if err != nil {
		return "", err
	}
	return sealed, nil
}

// decrypt opens a stored token value: "enc:" sealed with the keychain key, or
// a legacy row's base64 (Buffer.from(s, 'base64').toString('utf8'): both
// alphabets, other characters skipped, stopping at padding). "" when the
// value cannot be opened (no key, or a row another key sealed).
func decodeBase64(s string) []byte {
	var bits, n uint
	out := make([]byte, 0, len(s)*3/4)
	for i := 0; i < len(s); i++ {
		c := s[i]
		var v byte
		switch {
		case c >= 'A' && c <= 'Z':
			v = c - 'A'
		case c >= 'a' && c <= 'z':
			v = c - 'a' + 26
		case c >= '0' && c <= '9':
			v = c - '0' + 52
		case c == '+' || c == '-':
			v = 62
		case c == '/' || c == '_':
			v = 63
		case c == '=':
			i = len(s)
			continue
		default:
			continue
		}
		bits = bits<<6 | uint(v)
		n += 6
		if n >= 8 {
			n -= 8
			out = append(out, byte(bits>>n))
			bits &= 1<<n - 1
		}
	}
	return out
}

func decrypt(s string) string {
	if strings.HasPrefix(s, "enc:") {
		v, err := secrets.OpenKey(storageKey(), s)
		if err != nil || v == "" {
			log.Printf("[MCP OAuth] a stored token cannot be opened (is ALMA_SAFE_STORAGE_KEY set?): %v", err)
		}
		return v
	}
	out := decodeBase64(s)
	if secrets.Sealed(out) {
		v, err := secrets.OpenSealed(storageKey(), out)
		if err != nil {
			log.Printf("[MCP OAuth] a stored token cannot be opened (is ALMA_SAFE_STORAGE_KEY set?): %v", err)
		}
		return v
	}
	return jsonx.DecodeUTF8(out)
}

// SealLegacy seals any legacy base64-encoded plaintext rows in
// mcp_oauth_tokens (client_secret, access_token, refresh_token) using key
// ("enc:" AES-256-GCM). Rows already sealed ("enc:" or Node safeStorage
// "\x00an1" blobs) are left untouched. Returns the number of rows updated.
func SealLegacy(ctx context.Context, db *sql.DB, key []byte) (int, error) {
	if db == nil || len(key) == 0 {
		return 0, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT id, client_secret, access_token, refresh_token FROM mcp_oauth_tokens`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, err
	}
	type legacyRow struct {
		id, clientSecret, accessToken, refreshToken string
	}
	var todo []legacyRow
	for rows.Next() {
		var id, cs, at, rt any
		if err := rows.Scan(&id, &cs, &at, &rt); err != nil {
			rows.Close()
			return 0, err
		}
		todo = append(todo, legacyRow{
			id:           text(id),
			clientSecret: text(cs),
			accessToken:  text(at),
			refreshToken: text(rt),
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	sealIfLegacy := func(v string) (string, bool, error) {
		if v == "" || strings.HasPrefix(v, "enc:") {
			return "", false, nil
		}
		raw := decodeBase64(v)
		if secrets.Sealed(raw) {
			return "", false, nil
		}
		plain := jsonx.DecodeUTF8(raw)
		if plain == "" {
			return "", false, nil
		}
		sealed, err := secrets.SealKey(key, plain)
		if err != nil {
			return "", false, err
		}
		return sealed, true, nil
	}
	sealedRows := 0
	for _, r := range todo {
		var cols []col
		for _, field := range []struct {
			name, val string
		}{
			{"client_secret", r.clientSecret},
			{"access_token", r.accessToken},
			{"refresh_token", r.refreshToken},
		} {
			sealed, changed, err := sealIfLegacy(field.val)
			if err != nil {
				return sealedRows, err
			}
			if changed {
				cols = append(cols, col{field.name, sealed})
			}
		}
		if len(cols) == 0 {
			continue
		}
		set, args := setClause(cols)
		if _, err := db.ExecContext(ctx, `UPDATE mcp_oauth_tokens SET `+set+` WHERE id = ?`, append(args, r.id)...); err != nil {
			return sealedRows, err
		}
		sealedRows++
	}
	return sealedRows, nil
}

// row is the part of a token row the flow reads.
type row struct {
	clientID, clientSecret, accessToken, refreshToken, scope, codeVerifier, lastError string
	expiresAt                                                                         float64
	hasExpires                                                                        bool
}

type store struct{ db func() *sql.DB }

func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}
	return ""
}

// get is getMCPOAuthTokenByServerId: nil when there is none.
func (s store) get(serverID string) (*row, error) {
	var cid, cs, at, rt, sc, cv, le, exp any
	err := s.db().QueryRow(`SELECT client_id, client_secret, access_token, refresh_token, scope, code_verifier, last_error, expires_at FROM mcp_oauth_tokens WHERE server_id = ? LIMIT 1`, serverID).
		Scan(&cid, &cs, &at, &rt, &sc, &cv, &le, &exp)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r := &row{clientID: text(cid), clientSecret: text(cs), accessToken: text(at), refreshToken: text(rt), scope: text(sc), codeVerifier: text(cv), lastError: text(le)}
	switch e := exp.(type) {
	case int64:
		r.expiresAt, r.hasExpires = float64(e), e != 0
	case float64:
		r.expiresAt, r.hasExpires = e, e != 0
	}
	return r, nil
}

// col is one column write; a nil value writes NULL.
type col struct {
	name string
	v    any
}

// num is a JS number as better-sqlite3 binds it into an INTEGER column.
func num(f float64) any {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int64(f)
	}
	return f
}

func setClause(cols []col) (string, []any) {
	parts := make([]string, 0, len(cols)+1)
	args := make([]any, 0, len(cols)+2)
	for _, c := range cols {
		parts = append(parts, c.name+" = ?")
		args = append(args, c.v)
	}
	parts = append(parts, "updated_at = ?")
	args = append(args, dbrow.Now())
	return strings.Join(parts, ", "), args
}

// save is saveMCPOAuthToken: an update of the server's rows, or a new row.
func (s store) save(serverID string, cols []col) error {
	db := s.db()
	var one int
	err := db.QueryRow(`SELECT 1 FROM mcp_oauth_tokens WHERE server_id = ? LIMIT 1`, serverID).Scan(&one)
	if err == nil {
		set, args := setClause(cols)
		_, err = db.Exec(`UPDATE mcp_oauth_tokens SET `+set+` WHERE server_id = ?`, append(args, serverID)...)
		return err
	}
	if err != sql.ErrNoRows {
		return err
	}
	now := dbrow.Now()
	names := []string{"id", "server_id"}
	args := []any{dbrow.NewID(), serverID}
	for _, c := range cols {
		names = append(names, c.name)
		args = append(args, c.v)
	}
	names = append(names, "created_at", "updated_at")
	args = append(args, now, now)
	_, err = db.Exec(`INSERT INTO mcp_oauth_tokens (`+strings.Join(names, ", ")+`) VALUES (?`+strings.Repeat(", ?", len(names)-1)+`)`, args...)
	return err
}

// update is updateMCPOAuthToken: nothing when there is no row.
func (s store) update(serverID string, cols []col) error {
	set, args := setClause(cols)
	_, err := s.db().Exec(`UPDATE mcp_oauth_tokens SET `+set+` WHERE server_id = ?`, append(args, serverID)...)
	return err
}

// remove is deleteMCPOAuthToken.
func (s store) remove(serverID string) error {
	_, err := s.db().Exec(`DELETE FROM mcp_oauth_tokens WHERE server_id = ?`, serverID)
	return err
}

// serverName is getMCPServerById(id)?.name.
func (s store) serverName(id string) (string, bool) {
	var name any
	if err := s.db().QueryRow(`SELECT name FROM mcp_servers WHERE id = ?`, id).Scan(&name); err != nil {
		return "", false
	}
	return text(name), true
}
