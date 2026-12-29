package mcpoauth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"os"
	"testing"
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
