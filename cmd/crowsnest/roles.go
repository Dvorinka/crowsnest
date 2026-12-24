package main

import (
	"log/slog"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"time"
)

// rolePlan is the startup contract for one process role. It keeps the metrics
// store owner explicit: the embedded TSDB belongs to serve, ingest never opens
// its own, and metrics loops start only where the store can be written.
type rolePlan struct {
	OpenLocal         bool
	OpenRemote        bool
	StartWorkers      bool
	StartLoopsInServe bool
	MetricsNote       string
}

func remoteMetricsConfigured(cfg config) bool {
	return cfg.metricsRemoteWriteURL != "" && cfg.metricsRemoteQueryURL != ""
}

func planRoles(cfg config, command string, noWorker bool) rolePlan {
	remote := remoteMetricsConfigured(cfg)
	p := rolePlan{}
	switch command {
	case "ingest":
		p.OpenRemote = remote
		if !remote {
			p.MetricsNote = "crowsnest ingest does not open the embedded TSDB; metric writes are refused with 503; send metrics to serve or set CROWSNEST_METRICS_REMOTE_WRITE_URL and CROWSNEST_METRICS_REMOTE_QUERY_URL"
		}
	case "worker":
		p.OpenRemote = remote
		p.StartWorkers = true
		if !remote {
			p.MetricsNote = "crowsnest worker has no local TSDB; metric scrapes and alerts run in serve, or set remote metrics URLs to run metrics loops on this worker"
		}
	case "serve":
		serveRole := cfg.roles["serve"]
		workerRole := cfg.roles["worker"]
		ingestRole := cfg.roles["ingest"]
		p.OpenLocal = !remote && serveRole
		p.OpenRemote = remote && (serveRole || ingestRole || workerRole)
		p.StartWorkers = !noWorker && workerRole
		switch {
		case p.StartWorkers && (p.OpenLocal || p.OpenRemote):
			// startWorkers starts the metrics loops once for the process.
		case p.StartWorkers && !p.OpenLocal && !p.OpenRemote:
			p.MetricsNote = "no metrics store on this process; metric loops are not running"
		case serveRole && p.OpenLocal:
			// The process that owns the embedded TSDB runs the metrics loops,
			// even with --no-worker.
			p.StartLoopsInServe = true
		case serveRole && remote && !workerRole:
			// No worker role exists in this process to own remote metric loops.
			p.StartLoopsInServe = true
		case serveRole && remote && workerRole && noWorker:
			p.MetricsNote = "serve --no-worker is not running remote metrics loops; run a worker with the same remote metrics settings"
		case ingestRole && !remote:
			p.MetricsNote = "the ingest role does not own the embedded TSDB; metric writes are refused with 503; send metrics to serve or configure remote metrics"
		}
	}
	return p
}

func openPlannedMetrics(cfg config, log *slog.Logger, plan rolePlan) (*metrics.Store, error) {
	if !plan.OpenLocal && !plan.OpenRemote {
		return nil, nil
	}
	mc := metrics.Config{
		Retention:          cfg.metricsRetention,
		MaxBytes:           cfg.metricsMaxBytes,
		MaxSeriesPerMetric: cfg.metricsMaxSeriesPer,
		Logger:             log,
	}
	if plan.OpenRemote {
		mc.RemoteWriteURL = cfg.metricsRemoteWriteURL
		mc.RemoteQueryURL = cfg.metricsRemoteQueryURL
		mc.RemoteHTTPClient = safenet.HTTPClient(cfg.allowPrivateTarget, 30*time.Second)
	} else {
		mc.Dir = cfg.metricsDir
	}
	return metrics.Open(mc)
}
