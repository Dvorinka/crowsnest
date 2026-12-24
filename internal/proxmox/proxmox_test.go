package proxmox

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Fixture credentials only; no real secret material appears in tests.
const (
	testTokenID     = "monitor@pam!crowsnest"
	testTokenSecret = "fixture-secret-not-a-real-credential"
)

// newFakeCA generates a throwaway CA and a loopback server certificate.
func newFakeCA(t *testing.T) (caPEM []byte, serverCert tls.Certificate) {
	t.Helper()
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "crowsnest proxmox test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	serverCert, err = tls.X509KeyPair(leafPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	return caPEM, serverCert
}

// newFakePVE starts an HTTPS test server presenting a certificate signed by
// a generated CA, and returns the CA PEM for client configuration.
func newFakePVE(t *testing.T, handler http.Handler) (*httptest.Server, []byte) {
	t.Helper()
	caPEM, cert := newFakeCA(t)
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, caPEM
}

// newTestClient builds a client against the fake server, trusting its CA
// and allowing the loopback target.
func newTestClient(t *testing.T, srv *httptest.Server, caPEM []byte, mutate func(*Config)) *Client {
	t.Helper()
	cfg := Config{
		Origin:       srv.URL,
		TokenID:      testTokenID,
		TokenSecret:  testTokenSecret,
		ClusterCAPEM: caPEM,
		AllowPrivate: true,
		Timeout:      5 * time.Second,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

// injectedClient builds an *http.Client trusting the fake CA, for tests
// that inject Config.HTTPClient.
func injectedClient(t *testing.T, caPEM []byte) *http.Client {
	t.Helper()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("bad CA PEM")
	}
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		},
		Timeout: 5 * time.Second,
	}
}

func TestNewClientValidation(t *testing.T) {
	valid := Config{
		Origin:      "https://pve.example.com:8006",
		TokenID:     testTokenID,
		TokenSecret: testTokenSecret,
	}
	if _, err := NewClient(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	bad := []Config{
		{Origin: "", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "http://pve.example.com:8006", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "pve.example.com:8006", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "https://", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "https://user:pass@pve.example.com:8006", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "https://pve.example.com:8006/?x=1", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "https://pve.example.com:8006/#frag", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "https://pve.example.com:8006/api2", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "https://pve.example.com:bad", TokenID: testTokenID, TokenSecret: testTokenSecret},
		{Origin: "https://pve.example.com:8006", TokenID: "", TokenSecret: testTokenSecret},
		{Origin: "https://pve.example.com:8006", TokenID: "bad token", TokenSecret: testTokenSecret},
		{Origin: "https://pve.example.com:8006", TokenID: testTokenID, TokenSecret: ""},
		{Origin: "https://pve.example.com:8006", TokenID: testTokenID, TokenSecret: "bad\nsecret"},
		{Origin: "https://pve.example.com:8006", TokenID: testTokenID, TokenSecret: testTokenSecret, ClusterCAPEM: []byte("not a pem")},
	}
	for i, cfg := range bad {
		if _, err := NewClient(cfg); err == nil {
			t.Errorf("case %d: expected error for origin %q", i, cfg.Origin)
		}
	}
	// A trailing slash and surrounding whitespace normalize away.
	c, err := NewClient(Config{
		Origin:      "  https://pve.example.com:8006/ ",
		TokenID:     testTokenID,
		TokenSecret: testTokenSecret,
	})
	if err != nil {
		t.Fatalf("normalized origin rejected: %v", err)
	}
	if c.origin != "https://pve.example.com:8006" {
		t.Errorf("origin = %q", c.origin)
	}
}

func TestVersionAndCheckConnection(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"version":"8.1.4","release":"8.1","repoid":"debian-bookworm"}}`)
	}))
	c := newTestClient(t, srv, caPEM, nil)
	v, err := c.Version(t.Context())
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if v.Version != "8.1.4" || v.Release != "8.1" || v.RepoID != "debian-bookworm" {
		t.Errorf("Version = %+v", v)
	}
	if err := c.CheckConnection(t.Context()); err != nil {
		t.Errorf("CheckConnection: %v", err)
	}
	if gotMethod != http.MethodGet || gotPath != "/api2/json/version" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	wantAuth := "PVEAPIToken=" + testTokenID + "=" + testTokenSecret
	if gotAuth != wantAuth {
		t.Errorf("Authorization = %q, want %q", gotAuth, wantAuth)
	}
}

func TestStatusCodeClassification(t *testing.T) {
	cases := []struct {
		code int
		kind Kind
	}{
		{http.StatusUnauthorized, KindAuth},
		{http.StatusForbidden, KindAuth},
		{http.StatusNotFound, KindNotFound},
		{http.StatusInternalServerError, KindStatus},
		{http.StatusBadGateway, KindStatus},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d", tc.code), func(t *testing.T) {
			srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.code)
				// A body that must never leak into error strings.
				fmt.Fprintf(w, `{"data":null,"message":"secret marker %s"}`, testTokenSecret)
			}))
			c := newTestClient(t, srv, caPEM, nil)
			_, err := c.Version(t.Context())
			if err == nil {
				t.Fatal("expected error")
			}
			var perr *Error
			if !errors.As(err, &perr) {
				t.Fatalf("error type = %T", err)
			}
			if perr.Kind != tc.kind || perr.Status != tc.code {
				t.Errorf("kind = %q status = %d, want %q/%d", perr.Kind, perr.Status, tc.kind, tc.code)
			}
			if KindOf(err) != tc.kind {
				t.Errorf("KindOf = %q", KindOf(err))
			}
			msg := err.Error()
			if strings.Contains(msg, testTokenSecret) || strings.Contains(msg, "secret marker") {
				t.Errorf("error leaked secret or body: %q", msg)
			}
		})
	}
}

func TestClusterCATrust(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"version":"8.1.4","release":"8.1"}}`)
	})
	srv, caPEM := newFakePVE(t, handler)

	t.Run("trusted with cluster CA", func(t *testing.T) {
		c := newTestClient(t, srv, caPEM, nil)
		if _, err := c.Version(t.Context()); err != nil {
			t.Fatalf("Version with cluster CA: %v", err)
		}
	})
	t.Run("untrusted without cluster CA", func(t *testing.T) {
		c := newTestClient(t, srv, caPEM, func(cfg *Config) { cfg.ClusterCAPEM = nil })
		_, err := c.Version(t.Context())
		if KindOf(err) != KindTLS {
			t.Fatalf("kind = %q, err = %v", KindOf(err), err)
		}
	})
}

func TestPrivateTargetBlockedByDefault(t *testing.T) {
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"version":"8.1.4"}}`)
	}))
	c := newTestClient(t, srv, caPEM, func(cfg *Config) { cfg.AllowPrivate = false })
	_, err := c.Version(t.Context())
	if KindOf(err) != KindTransport {
		t.Fatalf("kind = %q, err = %v", KindOf(err), err)
	}
	if !strings.Contains(err.Error(), "blocked") {
		t.Errorf("error = %q, want mention of a blocked address", err.Error())
	}
}

func TestRedirectBlocked(t *testing.T) {
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api2/json/version", http.StatusFound)
	}))
	c := newTestClient(t, srv, caPEM, nil)
	_, err := c.Version(t.Context())
	if KindOf(err) != KindRedirect {
		t.Fatalf("kind = %q, err = %v", KindOf(err), err)
	}
	if strings.Contains(err.Error(), testTokenSecret) {
		t.Errorf("error leaked secret: %q", err.Error())
	}
}

func TestInjectedHTTPClient(t *testing.T) {
	t.Run("serves requests", func(t *testing.T) {
		srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":{"version":"8.1.4","release":"8.1"}}`)
		}))
		c := newTestClient(t, srv, caPEM, func(cfg *Config) {
			cfg.HTTPClient = injectedClient(t, caPEM)
			cfg.ClusterCAPEM = nil
		})
		v, err := c.Version(t.Context())
		if err != nil || v.Version != "8.1.4" {
			t.Fatalf("Version = %+v, %v", v, err)
		}
	})
	t.Run("redirects still blocked", func(t *testing.T) {
		srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		}))
		c := newTestClient(t, srv, caPEM, func(cfg *Config) {
			cfg.HTTPClient = injectedClient(t, caPEM)
			cfg.ClusterCAPEM = nil
		})
		if _, err := c.Version(t.Context()); KindOf(err) != KindRedirect {
			t.Fatalf("kind = %q, err = %v", KindOf(err), err)
		}
	})
}

func TestTimeout(t *testing.T) {
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"version":"8.1.4"}}`)
	}))
	c := newTestClient(t, srv, caPEM, func(cfg *Config) { cfg.Timeout = 50 * time.Millisecond })
	start := time.Now()
	_, err := c.Version(t.Context())
	if KindOf(err) != KindTimeout {
		t.Fatalf("kind = %q, err = %v", KindOf(err), err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("errors.Is(err, context.DeadlineExceeded) = false, err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("request took %v", elapsed)
	}
}

func TestContextCancellation(t *testing.T) {
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"version":"8.1.4"}}`)
	}))
	c := newTestClient(t, srv, caPEM, nil)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err := c.Version(ctx)
	if KindOf(err) != KindCanceled {
		t.Fatalf("kind = %q, err = %v", KindOf(err), err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false, err = %v", err)
	}
}

func TestMalformedResponses(t *testing.T) {
	bodies := map[string]string{
		"not json":         `this is not json`,
		"null data":        `{"data":null}`,
		"missing data":     `{"nodata":true}`,
		"wrong field type": `{"data":{"version":123}}`,
		"array data":       `{"data":[1,2,3]}`,
		"empty data":       `{"data":{}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, body)
			}))
			c := newTestClient(t, srv, caPEM, nil)
			_, err := c.Version(t.Context())
			if KindOf(err) != KindMalformed {
				t.Fatalf("kind = %q, err = %v", KindOf(err), err)
			}
		})
	}
}

func TestBodyLimit(t *testing.T) {
	srv, caPEM := newFakePVE(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"version":"8.1.4","release":"8.1","repoid":"x"}}`)
	}))
	c := newTestClient(t, srv, caPEM, func(cfg *Config) { cfg.MaxBodyBytes = 16 })
	_, err := c.Version(t.Context())
	if KindOf(err) != KindTooLarge {
		t.Fatalf("kind = %q, err = %v", KindOf(err), err)
	}
}

func TestTransportErrorSansSecret(t *testing.T) {
	// A freshly closed loopback port refuses connections deterministically.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	c, err := NewClient(Config{
		Origin:       "https://" + addr,
		TokenID:      testTokenID,
		TokenSecret:  testTokenSecret,
		AllowPrivate: true,
		Timeout:      2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Version(t.Context())
	if KindOf(err) != KindTransport {
		t.Fatalf("kind = %q, err = %v", KindOf(err), err)
	}
	if strings.Contains(err.Error(), testTokenSecret) || strings.Contains(err.Error(), testTokenID) {
		t.Errorf("error leaked credential material: %q", err.Error())
	}
}
