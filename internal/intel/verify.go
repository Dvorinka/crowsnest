package intel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

// VerifyDNSTXT looks for the exact token as either the whole TXT value or a
// crowsnest-verify=<token> fragment.
func VerifyDNSTXT(ctx context.Context, resolver, name, token string) (bool, string, error) {
	values, err := LookupTXT(ctx, resolver, name)
	if err != nil {
		return false, "TXT lookup failed", err
	}
	want := "crowsnest-verify=" + token
	for _, value := range values {
		if value == token || value == want || strings.Contains(value, want) {
			return true, "TXT record found", nil
		}
	}
	return false, fmt.Sprintf("TXT record %q was not present", want), nil
}

func fetchText(ctx context.Context, client *http.Client, url string, limit int64) (string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", "crowsnest-verification/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	return string(body), resp.StatusCode, err
}

// VerifyHTMLFile checks https://domain/.well-known/crowsnest.txt.
func VerifyHTMLFile(ctx context.Context, client *http.Client, name, token string) (bool, string, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 10*time.Second)
	}
	body, status, err := fetchText(ctx, client, "https://"+name+"/.well-known/crowsnest.txt", 64<<10)
	if err != nil {
		return false, "verification file could not be fetched", err
	}
	if status != http.StatusOK {
		return false, fmt.Sprintf("verification file returned HTTP %d", status), nil
	}
	if strings.TrimSpace(body) == token {
		return true, "verification file matched", nil
	}
	return false, "verification file did not contain the exact token", nil
}

var metaTokenPattern = regexp.MustCompile(`(?is)<meta\s+[^>]*name=["']crowsnest-verify["'][^>]*content=["']([^"']+)["'][^>]*>`)

// VerifyMetaTag fetches the root document and checks the meta tag content.
func VerifyMetaTag(ctx context.Context, client *http.Client, name, token string) (bool, string, error) {
	if client == nil {
		client = safenet.HTTPClient(false, 10*time.Second)
	}
	body, status, err := fetchText(ctx, client, "https://"+name+"/", 512<<10)
	if err != nil {
		return false, "root document could not be fetched", err
	}
	if status < 200 || status >= 400 {
		return false, fmt.Sprintf("root document returned HTTP %d", status), nil
	}
	match := metaTokenPattern.FindStringSubmatch(body)
	if len(match) == 2 && strings.TrimSpace(match[1]) == token {
		return true, "meta tag matched", nil
	}
	return false, "crowsnest-verify meta tag did not contain the token", nil
}
