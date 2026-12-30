package cloudflare

import (
	"strings"
	"testing"
)

func TestEncryptDecryptTokenRoundTripAndHint(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	token := "cf-read-only-token-value-1234567890"
	cipher, hint, err := EncryptToken(secret, token)
	if err != nil {
		t.Fatal(err)
	}
	if len(cipher) == 0 || strings.Contains(string(cipher), token) {
		t.Fatalf("ciphertext stores token in plaintext: %q", cipher)
	}
	if strings.Contains(hint, token) || !strings.Contains(hint, token[len(token)-4:]) {
		t.Fatalf("hint = %q", hint)
	}
	plain, err := DecryptToken(secret, cipher)
	if err != nil || plain != token {
		t.Fatalf("decrypt = %q, %v", plain, err)
	}
	// Wrong key or tampered ciphertext fails.
	if _, err := DecryptToken("another-secret-key-0123456789abc", cipher); err == nil {
		t.Fatal("decrypt with wrong key succeeded")
	}
	bad := append([]byte(nil), cipher...)
	bad[len(bad)-1] ^= 0xff
	if _, err := DecryptToken(secret, bad); err == nil {
		t.Fatal("decrypt tampered ciphertext succeeded")
	}
	if _, _, err := EncryptToken("", token); err == nil {
		t.Fatal("encrypt without secret key succeeded")
	}
}
