package mcpoauth

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// testStorageKey is the 32-byte ALMA_SAFE_STORAGE_KEY the package's tests seal
// token values with.
var testStorageKey = bytes.Repeat([]byte{7}, 32)

func TestMain(m *testing.M) {
	StorageKey = func() []byte { return testStorageKey }
	os.Exit(m.Run())
}

// enc is encrypt for a test fixture: the sealed stored form, failing the test
// when it cannot seal.
func enc(s string) string {
	out, err := encrypt(s)
	if err != nil {
		panic(err)
	}
	return out
}

func TestEncryptFailsClosedWithoutKey(t *testing.T) {
	prev := StorageKey
	StorageKey = nil
	defer func() { StorageKey = prev }()

	if got, err := encrypt("tok"); err == nil || got != "" {
		t.Fatalf("encrypt without a key: %q, %v", got, err)
	}
	if got, err := encrypt(""); err != nil || got != "" {
		t.Fatalf("encrypt empty: %q, %v", got, err)
	}
	// A legacy base64 row still opens without a key.
	if got := decrypt("aGk="); got != "hi" {
		t.Fatalf("legacy row: %q", got)
	}
	// A sealed row cannot be opened without the key: "" (fail closed).
	if got := decrypt(encSealed("tok")); got != "" {
		t.Fatalf("sealed row without a key: %q", got)
	}
}

// encSealed is a sealed value made with the test key, for the no-key case.
func encSealed(s string) string {
	prev := StorageKey
	StorageKey = func() []byte { return testStorageKey }
	defer func() { StorageKey = prev }()
	return enc(s)
}

// TestDecryptOpensNodeSealedRow: a row the Node server wrote through its
// safeStorage (the keychain key, "\0an1" | nonce | ciphertext | tag, base64 in
// the row) opens here, the same key and format.
func TestDecryptOpensNodeSealedRow(t *testing.T) {
	block, err := aes.NewCipher(testStorageKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := bytes.Repeat([]byte{1}, 12)
	blob := []byte{0x00, 0x61, 0x6e, 0x31}
	blob = append(blob, nonce...)
	blob = append(blob, gcm.Seal(nil, nonce, []byte("node-token"), nil)...)
	if got := decrypt(base64.StdEncoding.EncodeToString(blob)); got != "node-token" {
		t.Fatalf("node-sealed row: %q", got)
	}
	// Sealed with another key: "" (fail closed), never garbage.
	other := append([]byte{}, blob...)
	other[len(other)-1] ^= 0xff
	if got := decrypt(base64.StdEncoding.EncodeToString(other)); got != "" {
		t.Fatalf("other key's row: %q", got)
	}
}

func TestEncryptSealsAtRest(t *testing.T) {
	stored, err := encrypt("secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if stored == "" || stored[:4] != "enc:" {
		t.Fatalf("not sealed: %q", stored)
	}
	if bytes.Contains([]byte(stored), []byte("secret-token")) {
		t.Fatalf("plaintext in stored value: %q", stored)
	}
	if got := decrypt(stored); got != "secret-token" {
		t.Fatalf("round trip: %q", got)
	}
}

func TestSealLegacyTokens(t *testing.T) {
	ctx := context.Background()
	db := routetest.DB(t, `CREATE TABLE mcp_oauth_tokens (
		id TEXT PRIMARY KEY, server_id TEXT NOT NULL, client_id TEXT, client_secret TEXT,
		access_token TEXT, refresh_token TEXT, token_type TEXT, expires_at INTEGER, scope TEXT,
		code_verifier TEXT, last_refresh_at TEXT, last_error_at TEXT, last_error TEXT,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`)
	csOld := base64.StdEncoding.EncodeToString([]byte("cs-old"))
	atOld := base64.StdEncoding.EncodeToString([]byte("at-old"))
	rtOld := base64.StdEncoding.EncodeToString([]byte("rt-old"))
	alreadyEnc := enc("already-token")

	block, err := aes.NewCipher(testStorageKey)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := bytes.Repeat([]byte{2}, 12)
	nodeBlob := append([]byte{0x00, 0x61, 0x6e, 0x31}, nonce...)
	nodeBlob = append(nodeBlob, gcm.Seal(nil, nonce, []byte("node-token"), nil)...)
	nodeSealed := base64.StdEncoding.EncodeToString(nodeBlob)

	if _, err := db.Exec(`INSERT INTO mcp_oauth_tokens (id, server_id, client_secret, access_token, refresh_token, created_at, updated_at) VALUES
		('legacy', 's-legacy', ?, ?, ?, 't0', 't0'),
		('already-enc', 's-enc', NULL, ?, NULL, 't0', 't0'),
		('node-sealed', 's-node', NULL, ?, NULL, 't0', 't0')`,
		csOld, atOld, rtOld, alreadyEnc, nodeSealed); err != nil {
		t.Fatal(err)
	}

	if n, err := SealLegacy(ctx, db, nil); err != nil || n != 0 {
		t.Fatalf("without key: n=%d err=%v", n, err)
	}
	var gotCS, gotAT, gotRT string
	if err := db.QueryRow(`SELECT client_secret, access_token, refresh_token FROM mcp_oauth_tokens WHERE id = 'legacy'`).Scan(&gotCS, &gotAT, &gotRT); err != nil {
		t.Fatal(err)
	}
	if gotAT != atOld {
		t.Fatalf("legacy row modified without key: %q", gotAT)
	}

	if n, err := SealLegacy(ctx, db, testStorageKey); err != nil || n != 1 {
		t.Fatalf("with key: n=%d err=%v", n, err)
	}
	if err := db.QueryRow(`SELECT client_secret, access_token, refresh_token FROM mcp_oauth_tokens WHERE id = 'legacy'`).Scan(&gotCS, &gotAT, &gotRT); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ stored, old, want string }{
		"client_secret": {gotCS, csOld, "cs-old"},
		"access_token":  {gotAT, atOld, "at-old"},
		"refresh_token": {gotRT, rtOld, "rt-old"},
	} {
		if !strings.HasPrefix(tc.stored, "enc:") || strings.Contains(tc.stored, tc.want) || tc.stored == tc.old {
			t.Fatalf("%s not sealed: %q", name, tc.stored)
		}
		if got := decrypt(tc.stored); got != tc.want {
			t.Fatalf("%s decrypt = %q, want %q", name, got, tc.want)
		}
	}

	var gotEnc, gotNode string
	if err := db.QueryRow(`SELECT access_token FROM mcp_oauth_tokens WHERE id = 'already-enc'`).Scan(&gotEnc); err != nil || gotEnc != alreadyEnc || decrypt(gotEnc) != "already-token" {
		t.Fatalf("already-enc changed: %q (%v)", gotEnc, err)
	}
	if err := db.QueryRow(`SELECT access_token FROM mcp_oauth_tokens WHERE id = 'node-sealed'`).Scan(&gotNode); err != nil || gotNode != nodeSealed || decrypt(gotNode) != "node-token" {
		t.Fatalf("node-sealed changed: %q (%v)", gotNode, err)
	}

	if n, err := SealLegacy(ctx, db, testStorageKey); err != nil || n != 0 {
		t.Fatalf("second run not idempotent: n=%d err=%v", n, err)
	}
}
