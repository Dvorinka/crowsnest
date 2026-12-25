package intel

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

func TestDisabledDomainSourcesReportUnavailable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	subs, unavailable, err := DiscoverSubdomainsWithOptions(ctx, "example.com", "127.0.0.1:1", DiscoveryOptions{DisableCRTSH: true})
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(subs) != 0 {
		t.Fatalf("subdomains = %v", subs)
	}
	if len(unavailable) == 0 || !strings.Contains(unavailable[0], "crt.sh disabled") {
		t.Fatalf("unavailable = %v, want crt.sh disabled", unavailable)
	}
	_, err = LookupRegistrationWithOptions(ctx, &http.Client{Timeout: 10 * time.Millisecond}, &safenet.Dialer{Timeout: 10 * time.Millisecond}, "example.com", true)
	if err == nil || !strings.Contains(err.Error(), "registration source unavailable") || !strings.Contains(err.Error(), "RDAP disabled") {
		t.Fatalf("disabled RDAP error = %v", err)
	}
}
