package secrets

import "errors"

// SealKey is provider-key-routes.ts sealKey: value sealed with key ("enc:",
// checked to open to the same value). Unlike Node's sealKey it never falls
// back to "plain:" + base64: without a key (or when the sealed value does not
// open back) it fails, so a secret is never written unsealed.
func SealKey(key []byte, value string) (string, error) {
	s, err := sealValue(key, value)
	if err != nil {
		return "", err
	}
	if len(s) < len(encPrefix) || s[:len(encPrefix)] != encPrefix {
		return "", errors.New("secrets: the OS keychain key is not available")
	}
	return s, nil
}
