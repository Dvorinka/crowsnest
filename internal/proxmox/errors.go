package proxmox

import (
	"errors"
	"fmt"
	"strings"
)

// Kind classifies a client error so callers can react without parsing
// message strings.
type Kind string

const (
	// KindAuth means 401 or 403: a bad token or a missing permission.
	KindAuth Kind = "auth"
	// KindNotFound means 404: the guest, node or endpoint is unknown.
	KindNotFound Kind = "not_found"
	// KindTLS means a certificate or TLS handshake failure.
	KindTLS Kind = "tls"
	// KindTimeout means a context deadline or client timeout was exceeded.
	KindTimeout Kind = "timeout"
	// KindCanceled means the caller canceled the context.
	KindCanceled Kind = "canceled"
	// KindRedirect means the server answered with a redirect, which the
	// client refuses.
	KindRedirect Kind = "redirect"
	// KindTooLarge means the response body exceeded the configured bound.
	KindTooLarge Kind = "too_large"
	// KindMalformed means the response was not valid Proxmox JSON.
	KindMalformed Kind = "malformed"
	// KindStatus means any other non-2xx status.
	KindStatus Kind = "status"
	// KindTransport means a dial, DNS or other transport failure.
	KindTransport Kind = "transport"
)

// Error is a typed client failure. Its message is safe to show in the UI
// and logs: it never contains the API token secret or response bodies.
type Error struct {
	Kind   Kind
	Op     string // e.g. "GET /cluster/resources"
	Status int    // HTTP status code when the server answered
	Err    error  // wrapped cause for transport, TLS, timeout and decode failures
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("proxmox: ")
	if e.Op != "" {
		b.WriteString(e.Op)
		b.WriteString(": ")
	}
	switch e.Kind {
	case KindAuth:
		fmt.Fprintf(&b, "authentication or permission denied (HTTP %d)", e.Status)
	case KindNotFound:
		fmt.Fprintf(&b, "not found (HTTP %d)", e.Status)
	case KindStatus:
		fmt.Fprintf(&b, "unexpected HTTP status %d", e.Status)
	case KindTLS:
		b.WriteString("TLS certificate verification failed")
	case KindTimeout:
		b.WriteString("request timed out")
	case KindCanceled:
		b.WriteString("request canceled")
	case KindRedirect:
		b.WriteString("redirect refused")
	case KindTooLarge:
		b.WriteString("response body too large")
	case KindMalformed:
		b.WriteString("malformed response")
	default:
		b.WriteString("transport error")
	}
	if e.Err != nil {
		b.WriteString(": ")
		b.WriteString(e.Err.Error())
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.Err }

// KindOf returns the classification of err, or "" when err is not an
// *Error.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

// errRedirectBlocked is returned by the client's CheckRedirect so redirects
// never leave the configured origin.
var errRedirectBlocked = errors.New("redirects are not allowed")
