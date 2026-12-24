package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestRemoteMetricsStoreFailureReturnsRetryable503(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer remote.Close()
	ms, err := metrics.Open(metrics.Config{
		RemoteWriteURL:   remote.URL + "/write",
		RemoteQueryURL:   remote.URL + "/query",
		RemoteHTTPClient: remote.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ms.Close()
	engine := New(Deps{
		DB:        pool,
		Store:     st,
		Queue:     jobs.NewQueue(pool),
		Metrics:   ms,
		PublicURL: "http://127.0.0.1:8080",
		SecretKey: strings.Repeat("k", 40),
		Version:   "test",
	})
	ts := testServer{t: t, engine: engine, pool: pool}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	w, _ := ts.do(http.MethodPatch, "/api/v1/project-modules/metrics", `{"enabled":true}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("enable metrics: %d %s", w.Code, w.Body.String())
	}
	w, created := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Remote metrics","protocols":["metrics"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key: %d %s", w.Code, w.Body.String())
	}
	secret := created["secret"].(string)
	raw := &prompb.WriteRequest{Timeseries: []prompb.TimeSeries{{
		Labels:  []prompb.Label{{Name: "__name__", Value: "remote_failure_probe"}, {Name: "job", Value: "test"}},
		Samples: []prompb.Sample{{Value: 1, Timestamp: 1700000000000}},
	}}}
	body, err := raw.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	rec := ts.doRaw(http.MethodPost, "/api/v1/write", snappy.Encode(nil, body), map[string]string{
		"Authorization": "Bearer " + secret,
		"Content-Type":  "application/x-protobuf",
	}, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("remote store failure status = %d, want 503; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "unavailable") {
		t.Fatalf("remote store failure body = %s, want unavailable code", rec.Body.String())
	}
}
