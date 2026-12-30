package cloudflare

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"strings"
)

// TokenHint returns a short non-secret display hint for a token.
func TokenHint(token string) string {
	token = strings.TrimSpace(token)
	if len(token) <= 8 {
		if len(token) <= 2 {
			return "••••"
		}
		return token[:1] + "••••" + token[len(token)-1:]
	}
	return token[:4] + "••••" + token[len(token)-4:]
}

// EncryptToken encrypts a Cloudflare API token with AES-256-GCM. The key is
// derived from the server secret key with SHA-256 so any configured
// CROWSNEST_SECRET_KEY length works.
func EncryptToken(secretKey, token string) ([]byte, string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, "", errors.New("cloudflare: token is required")
	}
	if strings.TrimSpace(secretKey) == "" {
		return nil, "", errors.New("cloudflare: server secret key is required to store tokens")
	}
	key := sha256.Sum256([]byte(secretKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, []byte(token), nil)
	return ciphertext, TokenHint(token), nil
}

// DecryptToken reverses EncryptToken.
func DecryptToken(secretKey string, ciphertext []byte) (string, error) {
	if strings.TrimSpace(secretKey) == "" {
		return "", errors.New("cloudflare: server secret key is required to read tokens")
	}
	key := sha256.Sum256([]byte(secretKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return "", errors.New("cloudflare: stored token is invalid")
	}
	nonce, data := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, data, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
