package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/metrics"
)

func TestParseQueryPayloadPoints(t *testing.T) {
	payload := metrics.QueryPayload{
		ResultType: "matrix",
		Result: []map[string]any{
			{"values": [][2]any{{float64(1700000000), "1.5"}, {float64(1700003600), "2.5"}}},
		},
	}
	// Round-trip through JSON like the remote client does to cover both shapes.
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var decoded metrics.QueryPayload
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	pts := parseQueryPayloadPoints(decoded)
	if len(pts) != 2 {
		t.Fatalf("points = %d, want 2: %+v", len(pts), pts)
	}
	if !pts[0].t.Equal(time.Unix(1700000000, 0).UTC()) || pts[0].v != 1.5 || pts[1].v != 2.5 {
		t.Fatalf("unexpected points: %+v", pts)
	}
}
