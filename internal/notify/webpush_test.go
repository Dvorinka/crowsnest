package notify

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func decryptAsUserAgent(t *testing.T, packet []byte, uaPriv *ecdh.PrivateKey, authSecret []byte) []byte {
	t.Helper()
	if len(packet) < 16+4+1+65 {
		t.Fatalf("packet too short: %d", len(packet))
	}
	salt := packet[:16]
	rs := binary.BigEndian.Uint32(packet[16:20])
	if rs != 4096 {
		t.Fatalf("rs = %d, want 4096", rs)
	}
	idLen := int(packet[20])
	asPubBytes := packet[21 : 21+idLen]
	ciphertext := packet[21+idLen:]
	asPub, err := ecdh.P256().NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := uaPriv.ECDH(asPub)
	if err != nil {
		t.Fatal(err)
	}
	uaPubBytes := uaPriv.PublicKey().Bytes()
	keyInfo := append([]byte("WebPush: info\x00"), uaPubBytes...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm, err := hkdfRead(shared, authSecret, keyInfo, 32)
	if err != nil {
		t.Fatal(err)
	}
	cek, err := hkdfRead(ikm, salt, []byte("Content-Encoding: aes128gcm\x00"), 16)
	if err != nil {
		t.Fatal(err)
	}
	nonce, err := hkdfRead(ikm, salt, []byte("Content-Encoding: nonce\x00"), 12)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		t.Fatalf("missing RFC 8188 final delimiter: %x", plain)
	}
	return plain[:len(plain)-1]
}

func TestWebPushEncryptDecryptAndVAPID(t *testing.T) {
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := rand.Read(authSecret); err != nil {
		t.Fatal(err)
	}
	p256dhB64 := base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes())
	authB64 := base64.RawURLEncoding.EncodeToString(authSecret)
	if err := ValidateWebPushSubscriptionKeys(p256dhB64, authB64); err != nil {
		t.Fatalf("valid keys rejected: %v", err)
	}
	if err := ValidateWebPushSubscriptionKeys("bad", authB64); err == nil {
		t.Fatal("expected invalid p256dh error")
	}

	want := []byte(`{"title":"API down","body":"Two regions failed."}`)
	packet, err := EncryptWebPush(want, p256dhB64, authB64)
	if err != nil {
		t.Fatal(err)
	}
	got := decryptAsUserAgent(t, packet, uaPriv, authSecret)
	if !bytes.Equal(got, want) {
		t.Fatalf("decrypted = %q, want %q", got, want)
	}

	keys, err := GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	header, err := SignVAPID("https://push.example.test", "mailto:ops@example.test", keys, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	tokenPart, _, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	if !ok {
		t.Fatalf("unexpected VAPID header: %q", header)
	}
	parts := strings.Split(tokenPart, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 JWT segments, got %d", len(parts))
	}
	sig, err := decodeBase64URL(parts[2])
	if err != nil || len(sig) != 64 {
		t.Fatalf("bad signature bytes: %v len=%d", err, len(sig))
	}
	pubBytes, _ := decodeBase64URL(keys.PublicKey)
	pub := &ecdsa.PublicKey{
		Curve: elliptic.P256(),
		X:     new(big.Int).SetBytes(pubBytes[1:33]),
		Y:     new(big.Int).SetBytes(pubBytes[33:65]),
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("VAPID ES256 signature failed verification")
	}
}

func TestSendWebPushStatusHandling(t *testing.T) {
	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	keys, _ := GenerateVAPIDKeys()
	sub := WebPushSubscription{
		P256DH: base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:   base64.RawURLEncoding.EncodeToString(authSecret),
	}

	var status int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Encoding") != "aes128gcm" || !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") {
			t.Errorf("unexpected headers: %v", r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		if got := string(decryptAsUserAgent(t, body, uaPriv, authSecret)); got != `{"title":"Hi"}` {
			t.Errorf("decrypted body = %q", got)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	sub.Endpoint = srv.URL + "/push/1"

	status = http.StatusCreated
	if err := SendWebPush(t.Context(), srv.Client(), sub, keys, "https://watch.example.test", "high", []byte(`{"title":"Hi"}`)); err != nil {
		t.Fatalf("201 failed: %v", err)
	}
	status = http.StatusGone
	if err := SendWebPush(t.Context(), srv.Client(), sub, keys, "https://watch.example.test", "", []byte(`{"title":"Hi"}`)); !errors.Is(err, ErrSubscriptionExpired) {
		t.Fatalf("410 err = %v, want ErrSubscriptionExpired", err)
	}
	status = http.StatusNotFound
	if err := SendWebPush(t.Context(), srv.Client(), sub, keys, "https://watch.example.test", "", []byte(`{"title":"Hi"}`)); !errors.Is(err, ErrSubscriptionExpired) {
		t.Fatalf("404 err = %v, want ErrSubscriptionExpired", err)
	}
	status = http.StatusInternalServerError
	if err := SendWebPush(t.Context(), srv.Client(), sub, keys, "https://watch.example.test", "", []byte(`{"title":"Hi"}`)); err == nil || errors.Is(err, ErrSubscriptionExpired) {
		t.Fatalf("500 err = %v, want retryable error", err)
	}
}
