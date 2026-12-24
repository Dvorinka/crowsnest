package agent

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
)

// ScrapeLocalTargets polls local Prometheus/OpenMetrics HTTP endpoints and
// converts them into CBOR MetricSamples for forwarding over the agent socket.
func ScrapeLocalTargets(ctx context.Context, targets []string, host string, allowPrivate bool) []proto.MetricSample {
	if len(targets) == 0 {
		return nil
	}
	client := safenet.HTTPClient(allowPrivate, 5*time.Second)
	var out []proto.MetricSample
	for _, raw := range targets {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		res := metrics.ScrapeOnce(ctx, client, metrics.ScrapeSpec{
			Job:    "agent_local",
			URL:    raw,
			Labels: map[string]string{"host": host},
		})
		for _, sm := range res.Samples {
			lbls := make([]proto.MetricLabel, 0, len(sm.Labels))
			for _, l := range sm.Labels {
				lbls = append(lbls, proto.MetricLabel{Name: l.Name, Value: l.Value})
			}
			out = append(out, proto.MetricSample{Labels: lbls, TimestampMS: sm.TimestampMS, Value: sm.Value})
		}
	}
	return out
}

func scrapeClient(allowPrivate bool) *http.Client {
	return safenet.HTTPClient(allowPrivate, 5*time.Second)
}
