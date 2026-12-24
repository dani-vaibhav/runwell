package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// NewToken returns a URL-safe random token.
func NewToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// HashToken hashes a bearer or cookie token with the process session secret.
func HashToken(secret, token string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(token))
	return mac.Sum(nil)
}

// TokensEqual compares two token hashes in constant time.
func TokensEqual(a, b []byte) bool {
	return hmac.Equal(a, b)
}
