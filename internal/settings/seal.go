package settings

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const sealPrefix = "enc:v1:"

// Sealer encrypts persisted runtime setting values with a key derived from
// CROWSNEST_SECRET_KEY.
type Sealer struct {
	key []byte
}

// NewSealer derives an AES-256 key from the instance secret.
func NewSealer(secretKey string) (*Sealer, error) {
	if strings.TrimSpace(secretKey) == "" {
		return nil, errors.New("CROWSNEST_SECRET_KEY is required to store runtime settings")
	}
	sum := sha256.Sum256([]byte(secretKey))
	return &Sealer{key: sum[:]}, nil
}

// Seal encrypts one value with AES-256-GCM and a random nonce.
func (s *Sealer) Seal(plaintext string) (string, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := append(nonce, gcm.Seal(nil, nonce, []byte(plaintext), nil)...)
	return sealPrefix + base64.RawStdEncoding.EncodeToString(out), nil
}

// Unseal decrypts a value produced by Seal.
func (s *Sealer) Unseal(sealed string) (string, error) {
	if !strings.HasPrefix(sealed, sealPrefix) {
		return "", errors.New("unsupported sealed value format")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealed, sealPrefix))
	if err != nil {
		return "", fmt.Errorf("decode sealed value: %w", err)
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("sealed value is truncated")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", errors.New("sealed value cannot be decrypted with CROWSNEST_SECRET_KEY")
	}
	return string(plain), nil
}
