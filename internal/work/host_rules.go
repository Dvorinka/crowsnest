package work

import "github.com/Dvorinka/crowsnest/internal/store"

// DefaultHostAlertRules returns the four idempotent host rules installed by
// the Hosts default-alerts action. They operate on the host series written by
// the agent into the project TSDB.
func DefaultHostAlertRules() []store.MetricAlertRule {
	return []store.MetricAlertRule{
		{
			Name: "Host CPU high", Expr: `max by (host) (node_cpu_usage_percent) > 90`, ForSeconds: 120, Severity: "warning",
			Labels: map[string]string{"kind": "host_cpu"}, Annotations: map[string]string{"summary": "Host CPU is above 90%."},
		},
		{
			Name: "Host memory high", Expr: `100 * (1 - max by (host) (node_memory_MemAvailable_bytes) / max by (host) (node_memory_MemTotal_bytes)) > 90`, ForSeconds: 120, Severity: "warning",
			Labels: map[string]string{"kind": "host_memory"}, Annotations: map[string]string{"summary": "Host memory is above 90%."},
		},
		{
			Name: "Host disk filling", Expr: `predict_linear(node_filesystem_avail_bytes[4h], 24 * 3600) < 0`, ForSeconds: 1800, Severity: "warning",
			Labels: map[string]string{"kind": "host_disk"}, Annotations: map[string]string{"summary": "Host disk is predicted to fill within 24 hours."},
		},
		{
			Name: "Host silent", Expr: `max by (host) (crowsnest_host_up) == 0`, ForSeconds: 60, Severity: "critical",
			Labels: map[string]string{"kind": "host_silent"}, Annotations: map[string]string{"summary": "Host agent has stopped reporting."},
		},
	}
}
