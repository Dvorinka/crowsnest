package intel

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

var securityHeaderNames = []string{
	"Strict-Transport-Security",
	"Content-Security-Policy",
	"X-Content-Type-Options",
	"X-Frame-Options",
	"Referrer-Policy",
	"Permissions-Policy",
	"Cross-Origin-Opener-Policy",
	"Cross-Origin-Resource-Policy",
}

func headerGrade(h http.Header) (string, map[string]bool) {
	present := map[string]bool{}
	score := 0
	for _, name := range securityHeaderNames {
		ok := h.Get(name) != ""
		present[name] = ok
		if ok {
			score++
		}
	}
	if h.Get("Content-Security-Policy") != "" && strings.Contains(strings.ToLower(h.Get("Content-Security-Policy")), "frame-ancestors") {
		score++
	}
	if h.Get("Strict-Transport-Security") != "" && strings.Contains(strings.ToLower(h.Get("Strict-Transport-Security")), "includesubdomains") {
		score++
	}
	grade := "F"
	switch {
	case score >= 9:
		grade = "A+"
	case score >= 7:
		grade = "A"
	case score >= 5:
		grade = "B"
	case score >= 3:
		grade = "C"
	case score >= 1:
		grade = "D"
	}
	return grade, present
}

func flattenHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for key, values := range h {
		out[http.CanonicalHeaderKey(key)] = strings.Join(values, ", ")
	}
	return out
}

// LookupHeaders follows up to five redirects manually so every hop is
// visible in the snapshot. Bodies are discarded; headers are the product.
func LookupHeaders(ctx context.Context, client *http.Client, host string) (HeadersData, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 10*time.Second)
	}
	out := HeadersData{URL: "https://" + host, Headers: map[string]string{}, SecurityHeaders: map[string]bool{}, Redirects: []Redirect{}}
	current := out.URL
	for redirects := 0; redirects <= 5; redirects++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			return out, err
		}
		req.Header.Set("User-Agent", "crowsnest/0.1 (+https://github.com/Dvorinka/crowsnest)")
		req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
		resp, err := client.Transport.RoundTrip(req)
		if err != nil {
			if redirects == 0 && strings.HasPrefix(current, "https://") {
				current = "http://" + host
				out.URL = current
				continue
			}
			return out, err
		}
		_ = resp.Body.Close()
		out.StatusCode = resp.StatusCode
		out.Server = resp.Header.Get("Server")
		out.Headers = flattenHeaders(resp.Header)
		out.Grade, out.SecurityHeaders = headerGrade(resp.Header)
		out.FinalURL = current
		if resp.StatusCode < 300 || resp.StatusCode >= 400 || resp.Header.Get("Location") == "" {
			return out, nil
		}
		loc, err := resp.Location()
		if err != nil {
			return out, err
		}
		out.Redirects = append(out.Redirects, Redirect{URL: loc.String(), StatusCode: resp.StatusCode})
		if redirects == 5 {
			return out, fmt.Errorf("too many redirects")
		}
		current = loc.String()
	}
	return out, nil
}
