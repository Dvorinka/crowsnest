package intel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

func certView(c *x509.Certificate) Certificate {
	subject := c.Subject.String()
	issuer := c.Issuer.String()
	return Certificate{
		Subject:    subject,
		Issuer:     issuer,
		CommonName: c.Subject.CommonName,
		SANs:       uniqueStrings(append(append([]string{}, c.DNSNames...), ipsToStrings(c)...)),
		NotBefore:  c.NotBefore,
		NotAfter:   c.NotAfter,
		Serial:     c.SerialNumber.String(),
	}
}

// x509.Certificate has no IPAddressesToStrings helper. Keep conversion tiny
// and explicit instead of adding a dependency.
func ipsToStrings(c *x509.Certificate) []string {
	out := make([]string, 0, len(c.IPAddresses))
	for _, ip := range c.IPAddresses {
		out = append(out, ip.String())
	}
	return out
}

func certificateChain(ctx context.Context, dialer *safenet.Dialer, host string, insecure bool) (*tls.ConnectionState, error) {
	if dialer == nil {
		dialer = &safenet.Dialer{Timeout: 10 * time.Second}
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if insecure {
		// Used only after the validating handshake fails, and the stored
		// verdict carries Verified=false plus that original error.
		cfg.InsecureSkipVerify = true //nolint:gosec
	}
	tlsConn := tls.Client(conn, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	state := tlsConn.ConnectionState()
	return &state, nil
}

// LookupTLS performs a real SNI handshake on port 443. Invalid certificates
// are still reported, but only after a second capture-only handshake and with
// the original validation error stored next to Verified=false.
func LookupTLS(ctx context.Context, dialer *safenet.Dialer, host string) (TLSData, error) {
	state, secureErr := certificateChain(ctx, dialer, host, false)
	verificationErr := ""
	if secureErr != nil {
		verificationErr = secureErr.Error()
		state, secureErr = certificateChain(ctx, dialer, host, true)
		if secureErr != nil {
			return TLSData{}, secureErr
		}
	}
	out := TLSData{Verified: verificationErr == "", VerificationErr: verificationErr, Chain: []Certificate{}}
	for i, c := range state.PeerCertificates {
		cv := certView(c)
		cv.SANs = uniqueStrings(append(c.DNSNames, ipsToStrings(c)...))
		out.Chain = append(out.Chain, cv)
		if i == 0 {
			out.Issuer = firstIssuerName(c)
			out.SANs = cv.SANs
			nb, na := c.NotBefore, c.NotAfter
			out.NotBefore = &nb
			out.NotAfter = &na
		}
	}
	if len(out.Chain) == 0 {
		return out, fmt.Errorf("%s presented no certificates", host)
	}
	return out, nil
}

func firstIssuerName(c *x509.Certificate) string {
	if c.Issuer.CommonName != "" {
		return c.Issuer.CommonName
	}
	if len(c.Issuer.Organization) > 0 {
		return c.Issuer.Organization[0]
	}
	return strings.TrimSpace(c.Issuer.String())
}
