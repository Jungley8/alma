package secrets

import (
	"bytes"
	"strings"
	"testing"
)

// SealKey never falls back to "plain:": without a key, or with one that
// cannot seal, it fails instead of returning a value at rest in the clear.
func TestSealKeyFailsClosed(t *testing.T) {
	if v, err := SealKey(nil, "sk-1"); err == nil || v != "" {
		t.Fatalf("no key: %q, %v", v, err)
	}
	if v, err := SealKey([]byte("short"), "sk-1"); err == nil || v != "" {
		t.Fatalf("short key: %q, %v", v, err)
	}
	key := bytes.Repeat([]byte{5}, 32)
	got, err := SealKey(key, "sk-1")
	if err != nil || !strings.HasPrefix(got, "enc:") || strings.Contains(got, "sk-1") {
		t.Fatalf("sealed: %q, %v", got, err)
	}
	if plain, err := OpenKey(key, got); err != nil || plain != "sk-1" {
		t.Fatalf("opens: %q, %v", plain, err)
	}
}
