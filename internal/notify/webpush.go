package notify

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/hkdf"
)

// ErrSubscriptionExpired indicates the push service answered 404 or 410 and
// the subscription should be revoked so future deliveries skip it.
var ErrSubscriptionExpired = errors.New("web push subscription expired")

type VAPIDKeys struct {
	PublicKey  string
	PrivateKey string
}

type WebPushSubscription struct {
	Endpoint string
	P256DH   string
	Auth     string
}

type webPushConfig struct {
	Urgency string `json:"urgency"`
}

// ValidateWebPushConfig accepts an empty object or an optional RFC 8030 urgency.
func ValidateWebPushConfig(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var cfg webPushConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("webpush config must be a JSON object")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Urgency)) {
	case "", "very-low", "low", "normal", "high":
		return nil
	default:
		return fmt.Errorf("config.urgency must be very-low, low, normal or high")
	}
}

func decodeBase64URL(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "=")
	return base64.RawURLEncoding.DecodeString(s)
}

// ValidateWebPushSubscriptionKeys verifies subscriber P-256 and auth lengths.
func ValidateWebPushSubscriptionKeys(p256dhB64, authB64 string) error {
	pub, err := decodeBase64URL(p256dhB64)
	if err != nil || len(pub) != 65 || pub[0] != 0x04 {
		return fmt.Errorf("p256dh must be a base64url uncompressed P-256 public key")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return fmt.Errorf("p256dh is not a valid P-256 public key")
	}
	auth, err := decodeBase64URL(authB64)
	if err != nil || len(auth) != 16 {
		return fmt.Errorf("auth must be a 16-byte base64url secret")
	}
	return nil
}

// GenerateVAPIDKeys creates a fresh P-256 VAPID key pair encoded as raw base64url.
func GenerateVAPIDKeys() (VAPIDKeys, error) {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return VAPIDKeys{}, fmt.Errorf("generate VAPID key: %w", err)
	}
	return VAPIDKeys{
		PublicKey:  base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		PrivateKey: base64.RawURLEncoding.EncodeToString(priv.Bytes()),
	}, nil
}

func hkdfRead(secret, salt, info []byte, n int) ([]byte, error) {
	r := hkdf.New(sha256.New, secret, salt, info)
	out := make([]byte, n)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, err
	}
	return out, nil
}

// EncryptWebPush encrypts payload using RFC 8291 aes128gcm content encoding.
func EncryptWebPush(payload []byte, p256dhB64, authB64 string) ([]byte, error) {
	uaPubBytes, err := decodeBase64URL(p256dhB64)
	if err != nil || len(uaPubBytes) != 65 || uaPubBytes[0] != 0x04 {
		return nil, fmt.Errorf("invalid subscriber p256dh key")
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, fmt.Errorf("parse subscriber p256dh key: %w", err)
	}
	authSecret, err := decodeBase64URL(authB64)
	if err != nil || len(authSecret) != 16 {
		return nil, fmt.Errorf("invalid subscriber auth secret")
	}

	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ephemeral key: %w", err)
	}
	asPubBytes := asPriv.PublicKey().Bytes()
	shared, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, fmt.Errorf("compute ECDH secret: %w", err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	keyInfo := make([]byte, 0, len("WebPush: info\x00")+len(uaPubBytes)+len(asPubBytes))
	keyInfo = append(keyInfo, "WebPush: info\x00"...)
	keyInfo = append(keyInfo, uaPubBytes...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm, err := hkdfRead(shared, authSecret, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdfRead(ikm, salt, []byte("Content-Encoding: aes128gcm\x00"), 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdfRead(ikm, salt, []byte("Content-Encoding: nonce\x00"), 12)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(payload)+1)
	copy(plain, payload)
	plain[len(payload)] = 0x02 // final record delimiter per RFC 8188
	ciphertext := gcm.Seal(nil, nonce, plain, nil)

	out := make([]byte, 0, 16+4+1+len(asPubBytes)+len(ciphertext))
	out = append(out, salt...)
	var rs [4]byte
	binary.BigEndian.PutUint32(rs[:], 4096)
	out = append(out, rs[:]...)
	out = append(out, byte(len(asPubBytes)))
	out = append(out, asPubBytes...)
	out = append(out, ciphertext...)
	return out, nil
}

func ecdsaKeyFromVAPID(keys VAPIDKeys) (*ecdsa.PrivateKey, error) {
	privBytes, err := decodeBase64URL(keys.PrivateKey)
	if err != nil || len(privBytes) != 32 {
		return nil, fmt.Errorf("invalid VAPID private key")
	}
	pubBytes, err := decodeBase64URL(keys.PublicKey)
	if err != nil || len(pubBytes) != 65 || pubBytes[0] != 0x04 {
		return nil, fmt.Errorf("invalid VAPID public key")
	}
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     new(big.Int).SetBytes(pubBytes[1:33]),
			Y:     new(big.Int).SetBytes(pubBytes[33:65]),
		},
		D: new(big.Int).SetBytes(privBytes),
	}, nil
}

// SignVAPID returns the RFC 8292 Authorization header value (`vapid t=..., k=...`).
func SignVAPID(audience, subject string, keys VAPIDKeys, exp time.Time) (string, error) {
	priv, err := ecdsaKeyFromVAPID(keys)
	if err != nil {
		return "", err
	}
	header, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims, _ := json.Marshal(map[string]any{"aud": audience, "exp": exp.Unix(), "sub": subject})
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign VAPID token: %w", err)
	}
	var sig [64]byte
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	jwt := unsigned + "." + base64.RawURLEncoding.EncodeToString(sig[:])
	return "vapid t=" + jwt + ", k=" + strings.TrimRight(strings.TrimSpace(keys.PublicKey), "="), nil
}

// SendWebPush encrypts and delivers one RFC 8030/8291/8292 Web Push message.
func SendWebPush(ctx context.Context, client *http.Client, sub WebPushSubscription, keys VAPIDKeys, subject, urgency string, payload []byte) error {
	if client == nil {
		return fmt.Errorf("web push HTTP client is not configured")
	}
	u, err := url.Parse(strings.TrimSpace(sub.Endpoint))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("invalid web push endpoint")
	}
	body, err := EncryptWebPush(payload, sub.P256DH, sub.Auth)
	if err != nil {
		return err
	}
	if subject == "" {
		subject = "mailto:noreply@localhost"
	} else if !strings.HasPrefix(subject, "mailto:") && !strings.HasPrefix(subject, "https://") && !strings.HasPrefix(subject, "http://") {
		subject = "mailto:noreply@localhost"
	}
	authHeader, err := SignVAPID(u.Scheme+"://"+u.Host, subject, keys, time.Now().Add(12*time.Hour))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Authorization", authHeader)
	if urgency = strings.ToLower(strings.TrimSpace(urgency)); urgency != "" {
		req.Header.Set("Urgency", urgency)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return ErrSubscriptionExpired
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("web push service returned HTTP %d", resp.StatusCode)
	}
	return nil
}
