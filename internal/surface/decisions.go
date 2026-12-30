package surface

import (
	"fmt"
	"sort"
	"strings"
)

// excludedReason returns the deliberate exclusion reason for an operation, if any.
func excludedReason(op Operation) string {
	p := op.Path
	switch {
	case p == "/mcp":
		return "MCP transport itself (use `crowsnest mcp stdio` or an HTTP MCP client)"
	case p == "/probes/connect":
		return "runner/agent protocol (regional probe WebSocket upgrade)"
	case p == "/agent/connect":
		return "runner/agent protocol (host agent WebSocket upgrade)"
	case p == "/push/{token}":
		return "ingest endpoint (push heartbeat receiver)"
	case p == "/write":
		return "ingest endpoint (Prometheus remote write receiver)"
	case p == "/ingest/reports":
		return "webhook/browser receiver (Inbox intake)"
	case p == "/ingest/email/{provider}":
		return "webhook receiver (Inbox inbound email)"
	case p == "/snippet.js":
		return "browser-only script endpoint"
	case p == "/change-events/stream":
		return "SSE stream (live updates for the dashboard; use `crowsnest change-events list` for the snapshot)"
	case op.Method == "POST" && p == "/events":
		return "ingest endpoint (custom event receiver)"
	case p == "/auth/state", p == "/auth/setup", p == "/auth/login", p == "/auth/logout",
		p == "/auth/oidc/start", p == "/auth/oidc/callback":
		return "login/session plumbing (CLI login and logout handle sessions locally)"
	case p == "/me/oidc":
		return "login/session plumbing (OIDC link is managed during sign-in)"
	}
	return ""
}

// nounFor derives a stable CLI noun from the path.
func nounFor(path string) string {
	switch {
	case path == "/flag-definitions":
		return "flags"
	case strings.HasPrefix(path, "/projects/{id}/conversations"), strings.HasPrefix(path, "/projects/{id}/reports"),
		strings.HasPrefix(path, "/projects/{id}/inbox/"), strings.HasPrefix(path, "/projects/{id}/routing-rules"),
		strings.HasPrefix(path, "/projects/{id}/reply-targets"), strings.HasPrefix(path, "/conversations"),
		strings.HasPrefix(path, "/customers"), strings.HasPrefix(path, "/inbox/"),
		strings.HasPrefix(path, "/routing-rules"), strings.HasPrefix(path, "/reply-targets"):
		return "inbox"
	case strings.HasPrefix(path, "/workspaces/") && strings.Contains(path, "/projects"):
		return "projects"
	case strings.HasPrefix(path, "/events/measures"):
		return "event-measures"
	case strings.HasPrefix(path, "/events/field-roles"):
		return "event-field-roles"
	case strings.HasPrefix(path, "/events"):
		return "events"
	case strings.HasPrefix(path, "/oncall/"):
		return "oncall"
	case strings.HasPrefix(path, "/privacy/deletions"):
		return "privacy-deletions"
	case strings.HasPrefix(path, "/admin/audit"):
		return "admin"
	case strings.HasPrefix(path, "/analytics/"):
		return "analytics"
	case strings.HasPrefix(path, "/share/dashboards"):
		return "public"
	case strings.HasPrefix(path, "/public/"):
		return "public"
	case strings.HasPrefix(path, "/calendar.ics"):
		return "calendar"
	case strings.HasPrefix(path, "/import/"):
		return "imports"
	case strings.HasPrefix(path, "/proxmox/"):
		return "proxmox"
	case strings.HasPrefix(path, "/webpush/"):
		return "webpush"
	case strings.HasPrefix(path, "/dashboard-builtins"):
		return "dashboard-builtins"
	case strings.HasPrefix(path, "/dashboards/"):
		return "dashboards"
	case path == "/dashboards":
		return "dashboards"
	case strings.HasPrefix(path, "/panels/"):
		return "panels"
	case strings.HasPrefix(path, "/shares/"):
		return "shares"
	case strings.HasPrefix(path, "/issues/"):
		return "issues"
	case path == "/issues":
		return "issues"
	case strings.HasPrefix(path, "/attachments/"):
		return "attachments"
	case strings.HasPrefix(path, "/hosts/"):
		return "hosts"
	case path == "/hosts":
		return "hosts"
	case strings.HasPrefix(path, "/metrics/"), path == "/label/{name}/values", path == "/metadata",
		path == "/query", path == "/query_range", path == "/series", path == "/labels":
		return "metrics"
	case path == "/me":
		return "auth"
	case path == "/me/preferences":
		return "preferences"
	case path == "/calendar":
		return "calendar"
	case path == "/export":
		return "export"
	case path == "/service-map":
		return "service-map"
	case path == "/bootstrap":
		return "bootstrap"
	}
	trimmed := strings.TrimPrefix(path, "/")
	if i := strings.Index(trimmed, "/"); i >= 0 {
		trimmed = trimmed[:i]
	}
	trimmed = strings.ReplaceAll(trimmed, ".ics", "")
	return trimmed
}

// verbOverride handles nested resources and action endpoints where the default
// method + shape rule is ambiguous or reads poorly in a terminal.
var verbOverrides = map[string]string{
	"GET /bootstrap":                                       "get",
	"GET /me":                                              "whoami",
	"GET /health":                                          "get",
	"GET /me/preferences":                                  "get",
	"PUT /me/preferences":                                  "update",
	"POST /setup/cover":                                    "cover",
	"PATCH /users/{id}":                                    "update-role",
	"GET /domains/{name}/favicon":                          "favicon",
	"POST /domains/{name}/refresh":                         "refresh",
	"POST /domains/{name}/verify":                          "verify",
	"GET /domains/{name}/subdomains":                       "subdomains",
	"POST /domains/{name}/subdomains/discover":             "discover-subdomains",
	"DELETE /domains/{name}/subdomains/{subdomain}":        "delete-subdomain",
	"GET /domains/{name}/screenshots":                      "screenshots",
	"POST /domains/{name}/screenshots":                     "capture-screenshot",
	"GET /domains/{name}/screenshots/{shotId}":             "get-screenshot",
	"DELETE /domains/{name}/screenshots/{shotId}":          "delete-screenshot",
	"DELETE /domains/{name}":                               "archive",
	"GET /exports/never":                                   "never",
	"GET /projects/{id}/conversations":                     "list-conversations",
	"POST /projects/{id}/conversations":                    "create-conversation",
	"POST /projects/{id}/reports":                          "submit-report",
	"GET /projects/{id}/inbox/misses":                      "misses",
	"GET /projects/{id}/routing-rules":                     "list-routing-rules",
	"POST /projects/{id}/routing-rules":                    "create-routing-rule",
	"PATCH /routing-rules/{id}":                            "update-routing-rule",
	"DELETE /routing-rules/{id}":                           "delete-routing-rule",
	"GET /projects/{id}/reply-targets":                     "list-reply-targets",
	"POST /projects/{id}/reply-targets":                    "create-reply-target",
	"PATCH /reply-targets/{id}":                            "update-reply-target",
	"DELETE /reply-targets/{id}":                           "delete-reply-target",
	"GET /conversations/{id}":                              "get-conversation",
	"PATCH /conversations/{id}":                            "update-conversation",
	"POST /conversations/{id}/messages":                    "send-message",
	"POST /conversations/{id}/links":                       "link-conversation",
	"GET /conversations/{id}/context":                      "conversation-context",
	"GET /customers/{id}":                                  "customer",
	"GET /inbox/address":                                   "address",
	"POST /inbox/address":                                  "create-address",
	"GET /incidents/{id}/events":                           "events",
	"POST /incidents/{id}/events":                          "add-event",
	"GET /incidents/{id}/sightline":                        "sightline",
	"POST /incidents/{id}/acknowledge":                     "acknowledge",
	"POST /incidents/{id}/resolve":                         "resolve",
	"GET /oncall/schedules":                                "schedules",
	"POST /oncall/schedules":                               "create-schedule",
	"DELETE /oncall/schedules/{id}":                        "delete-schedule",
	"POST /oncall/schedules/{id}/overrides":                "create-override",
	"DELETE /oncall/schedules/{id}/overrides/{overrideId}": "delete-override",
	"GET /oncall/current":                                  "current",
	"GET /oncall/ical":                                     "ics",
	"POST /oncall/import":                                  "import",
	"POST /alert-rules/preview":                            "preview",
	"POST /alert-rules/{id}/evaluate":                      "evaluate",
	"DELETE /alert-rules/{id}":                             "delete",
	"GET /analytics/overview":                              "overview",
	"GET /analytics/trends":                                "trends",
	"GET /analytics/funnels":                               "funnels",
	"GET /analytics/retention":                             "retention",
	"GET /analytics/persons":                               "persons",
	"GET /analytics/persons/{id}":                          "get-person",
	"POST /analytics/delete":                               "delete-person",
	"POST /privacy/deletions/{id}/retry":                   "retry",
	"GET /privacy/deletions/{id}":                          "get",
	"GET /api-keys":                                        "list",
	"POST /api-keys":                                       "create",
	"DELETE /api-keys/{id}":                                "revoke",
	"GET /calendar":                                        "show",
	"GET /calendar.ics":                                    "ics",
	"GET /export":                                          "data",
	"GET /settings":                                        "info",
	"PUT /settings":                                        "update",
	"GET /settings/schema":                                 "schema",
	"GET /settings/runtime":                                "list",
	"GET /settings/runtime/{key}":                          "get",
	"PATCH /settings/runtime":                              "set",
	"DELETE /settings/runtime/{key}":                       "unset",
	"POST /settings/runtime/sync":                          "sync",
	"GET /settings/diff":                                   "diff",
	"GET /flag-definitions":                                "local-eval",
	"POST /flags/import":                                   "import",
	"GET /experiments/{id}/results":                        "results",
	"GET /maintenance-windows":                             "list",
	"POST /maintenance-windows":                            "create",
	"DELETE /maintenance-windows/{id}":                     "delete",
	"GET /probes":                                          "list",
	"DELETE /probes/{id}":                                  "delete",
	"PATCH /project-modules/{module}":                      "update",
	"GET /workspaces":                                      "list",
	"GET /workspaces/{workspaceId}":                        "get",
	"GET /workspaces/{workspaceId}/projects":               "list",
	"POST /workspaces/{workspaceId}/projects":              "create",
	"GET /projects/{id}":                                   "get",
	"PATCH /projects/{id}":                                 "update",
	"DELETE /projects/{id}":                                "delete",
	"GET /events/measures":                                 "list",
	"POST /events/measures":                                "create",
	"DELETE /events/measures/{id}":                         "delete",
	"GET /events/field-roles":                              "list",
	"PUT /events/field-roles/{key}":                        "set",
	"GET /ingest-keys":                                     "list",
	"POST /ingest-keys":                                    "create",
	"POST /ingest-keys/{id}/rotate":                        "rotate",
	"DELETE /ingest-keys/{id}":                             "revoke",
	"GET /ingest-sources":                                  "list",
	"GET /webhook-mappings":                                "list",
	"POST /webhook-mappings":                               "create",
	"PATCH /webhook-mappings/{id}":                         "update",
	"DELETE /webhook-mappings/{id}":                        "delete",
	"GET /changes":                                         "list",
	"GET /change-events":                                   "list",
	"POST /change-events":                                  "create",
	"GET /events":                                          "list",
	"GET /events/schema":                                   "schema",
	"POST /events/query":                                   "query",
	"GET /monitors":                                        "list",
	"POST /monitors":                                       "create",
	"POST /monitors/{id}/check":                            "check",
	"POST /monitors/{id}/pause":                            "pause",
	"POST /monitors/{id}/resume":                           "resume",
	"GET /monitors/{id}":                                   "get",
	"PATCH /monitors/{id}":                                 "update",
	"DELETE /monitors/{id}":                                "delete",
	"GET /incidents":                                       "list",
	"GET /incidents/{id}":                                  "get",
	"GET /silences":                                        "list",
	"POST /silences":                                       "create",
	"DELETE /silences/{id}":                                "expire",
	"GET /escalation-policies":                             "list",
	"POST /escalation-policies":                            "create",
	"DELETE /escalation-policies/{id}":                     "delete",
	"GET /alert-rules":                                     "list",
	"POST /alert-rules":                                    "create",
	"PATCH /alert-rules/{id}":                              "update",
	"GET /alerts":                                          "list",
	"GET /sessions":                                        "list",
	"GET /sessions/{id}":                                   "get",
	"GET /status-pages":                                    "list",
	"GET /status-pages/{slug}":                             "get",
	"PUT /status-pages/{slug}":                             "set",
	"GET /notification-channels":                           "list",
	"POST /notification-channels":                          "create",
	"PATCH /notification-channels/{id}":                    "update",
	"DELETE /notification-channels/{id}":                   "delete",
	"POST /notification-channels/{id}/test":                "test",
	"GET /webpush/vapid-key":                               "vapid-key",
	"GET /webpush/subscriptions":                           "list-subscriptions",
	"POST /webpush/subscriptions":                          "create-subscription",
	"DELETE /webpush/subscriptions/{id}":                   "delete-subscription",
	"GET /notification-rules":                              "list",
	"POST /notification-rules":                             "create",
	"PATCH /notification-rules/{id}":                       "update",
	"DELETE /notification-rules/{id}":                      "delete",
	"GET /query":                                           "query",
	"POST /query":                                          "query-post",
	"GET /query_range":                                     "query-range",
	"POST /query_range":                                    "query-range-post",
	"GET /series":                                          "series",
	"POST /series":                                         "series-post",
	"GET /labels":                                          "labels",
	"POST /labels":                                         "labels-post",
	"GET /label/{name}/values":                             "label-values",
	"GET /metadata":                                        "metadata",
	"GET /metrics/cardinality":                             "cardinality",
	"GET /metrics/targets":                                 "list-targets",
	"POST /metrics/targets":                                "create-target",
	"PATCH /metrics/targets/{id}":                          "update-target",
	"DELETE /metrics/targets/{id}":                         "delete-target",
	"POST /metrics/targets/{id}/scrape":                    "scrape",
	"GET /metrics/discoveries":                             "list-discoveries",
	"POST /metrics/discoveries":                            "create-discovery",
	"PATCH /metrics/discoveries/{id}":                      "update-discovery",
	"DELETE /metrics/discoveries/{id}":                     "delete-discovery",
	"GET /metrics/alerts":                                  "list-alerts",
	"POST /metrics/alerts":                                 "create-alert",
	"PATCH /metrics/alerts/{id}":                           "update-alert",
	"DELETE /metrics/alerts/{id}":                          "delete-alert",
	"POST /metrics/alerts/{id}/evaluate":                   "evaluate-alert",
	"POST /import/prometheus":                              "prometheus",
	"POST /import/uptime-kuma":                             "uptime-kuma",
	"GET /proxmox/connections":                             "connections",
	"POST /proxmox/connections":                            "create-connection",
	"GET /proxmox/connections/{id}":                        "connection",
	"PATCH /proxmox/connections/{id}":                      "update-connection",
	"DELETE /proxmox/connections/{id}":                     "delete-connection",
	"POST /proxmox/connections/{id}/check":                 "check-connection",
	"GET /proxmox/guests":                                  "guests",
	"POST /proxmox/guests/{id}/actions":                    "guest-action",
	"GET /proxmox/tasks":                                   "tasks",
	"GET /proxmox/tasks/{id}":                              "task",
	"GET /hosts/heatmap":                                   "heatmap",
	"GET /hosts/containers":                                "containers",
	"POST /hosts/default-alerts":                           "default-alerts",
	"GET /hosts":                                           "list",
	"POST /hosts":                                          "create",
	"GET /hosts/{id}":                                      "get",
	"PATCH /hosts/{id}":                                    "update",
	"DELETE /hosts/{id}":                                   "delete",
	"POST /hosts/{id}/rotate-token":                        "rotate-token",
	"GET /dashboards":                                      "list",
	"POST /dashboards":                                     "create",
	"GET /dashboards/{id}":                                 "get",
	"PATCH /dashboards/{id}":                               "update",
	"DELETE /dashboards/{id}":                              "delete",
	"POST /dashboards/{id}/panels":                         "create-panel",
	"PATCH /panels/{id}":                                   "update",
	"DELETE /panels/{id}":                                  "delete",
	"GET /dashboards/{id}/shares":                          "shares",
	"POST /dashboards/{id}/shares":                         "create-share",
	"DELETE /shares/{id}":                                  "revoke",
	"GET /dashboard-builtins":                              "list",
	"POST /dashboard-builtins/{id}":                        "apply",
	"POST /dashboards/import/grafana":                      "import-grafana",
	"GET /error-keys":                                      "list",
	"POST /error-keys":                                     "create",
	"PATCH /error-keys/{id}":                               "update",
	"DELETE /error-keys/{id}":                              "delete",
	"POST /error-keys/{id}/rotate":                         "rotate",
	"GET /issues":                                          "list",
	"GET /issues/{id}":                                     "get",
	"PATCH /issues/{id}":                                   "update",
	"GET /issues/{id}/events":                              "events",
	"GET /issues/{id}/attachments":                         "attachments",
	"GET /attachments/{id}":                                "get",
	"GET /releases":                                        "list",
	"GET /error-rules":                                     "list",
	"POST /error-rules":                                    "create",
	"PATCH /error-rules/{id}":                              "update",
	"DELETE /error-rules/{id}":                             "delete",
	"GET /service-map":                                     "get",
	"GET /traces":                                          "list",
	"GET /traces/{traceId}":                                "get",
	"GET /logs":                                            "list",
	"GET /logs/tail":                                       "tail",
	"GET /cloudflare/connection":                           "get-connection",
	"PUT /cloudflare/connection":                           "connect",
	"DELETE /cloudflare/connection":                        "disconnect",
	"GET /cloudflare/zones":                                "list-zones",
	"POST /cloudflare/import":                              "import-zones",
	"GET /telemetry/status":                                "status",
	"POST /telemetry/prune":                                "prune",
	"POST /telemetry/copy":                                 "copy",
	"POST /telemetry/sql":                                  "sql",
	"GET /telemetry/sql/audit":                             "sql-audit",
	"GET /query-rules":                                     "list",
	"POST /query-rules":                                    "create",
	"PATCH /query-rules/{id}":                              "update",
	"DELETE /query-rules/{id}":                             "delete",
	"POST /query-rules/{id}/evaluate":                      "evaluate",
	"GET /public/status/{slug}":                            "status",
	"POST /public/status/{slug}/unlock":                    "status-unlock",
	"POST /public/status/{slug}/subscribe":                 "status-subscribe",
	"GET /public/status/{slug}/confirm":                    "status-confirm",
	"GET /public/status/{slug}/unsubscribe":                "status-unsubscribe",
	"GET /status-pages/{slug}/subscribers":                 "subscribers",
	"DELETE /status-pages/{slug}/subscribers/{id}":         "delete-subscriber",
	"GET /public/badge/status/{slug}":                      "badge-status",
	"GET /public/badge/monitor/{id}":                       "badge-monitor",
	"GET /public/badge/expiry/{name}":                      "badge-expiry",
	"GET /share/dashboards/{token}":                        "dashboard-share",
	"GET /share/dashboards/{token}/data":                   "dashboard-share-data",
	"GET /domains":                                         "list",
	"POST /domains":                                        "create",
	"GET /domains/{name}":                                  "get",
	"PATCH /domains/{name}":                                "update",
	"GET /entities":                                        "list",
	"GET /entities/{id}":                                   "get",
	"GET /admin/audit":                                     "audit",
}

var riskyOps = map[string]bool{
	"pauseMonitor":             true,
	"resolveIncidentManual":    true,
	"createSilence":            true,
	"testNotificationChannel":  true,
	"importUptimeKuma":         true,
	"importPrometheusYAML":     true,
	"importGrafanaDashboard":   true,
	"submitProxmoxGuestAction": true,
	"rotateHostToken":          true,
	"rotateErrorKey":           true,
	"rotateIngestKey":          true,
	"createDeletionRequest":    true,
	"retryDeletionRequest":     true,
	"deleteAnalyticsPerson":    true,
	"revokeAPIKey":             true,
	"archiveDomain":            true,
	"runTelemetrySQL":          true,
	"syncRuntimeSettings":      true,
}

// mcpMapping maps operations to the task-shaped MCP tool that serves them.
// Operations without an entry remain CLI-only; the coverage decision is still
// recorded by CLICommand.
var mcpMapping = map[string]string{
	"GET /":                            "",
	"GET /domains":                     "search_domains",
	"GET /domains/{name}":              "get_domain",
	"GET /entities":                    "search_entities",
	"GET /entities/{id}":               "get_entity",
	"GET /change-events":               "search_entities",
	"GET /monitors":                    "search_monitors",
	"GET /monitors/{id}":               "get_monitor",
	"POST /monitors/{id}/pause":        "pause_monitor",
	"POST /monitors/{id}/resume":       "resume_monitor",
	"GET /incidents":                   "search_incidents",
	"GET /incidents/{id}":              "get_incident",
	"GET /incidents/{id}/sightline":    "get_sightline",
	"POST /incidents/{id}/events":      "add_incident_event",
	"POST /incidents/{id}/acknowledge": "acknowledge_incident",
	"POST /incidents/{id}/resolve":     "resolve_incident",
	"GET /silences":                    "search_alerts",
	"POST /silences":                   "create_silence",
	"GET /alert-rules":                 "search_alerts",
	"GET /alerts":                      "search_alerts",
	"GET /metrics/alerts":              "search_alerts",
	"GET /metrics/targets":             "search_metrics",
	"GET /metrics/discoveries":         "search_metrics",
	"GET /metrics/cardinality":         "search_metrics",
	"GET /query":                       "query_metrics",
	"POST /query":                      "query_metrics",
	"GET /query_range":                 "query_metrics",
	"POST /query_range":                "query_metrics",
	"GET /series":                      "search_metrics",
	"POST /series":                     "search_metrics",
	"GET /labels":                      "search_metrics",
	"POST /labels":                     "search_metrics",
	"GET /label/{name}/values":         "search_metrics",
	"GET /metadata":                    "search_metrics",
	"GET /oncall/schedules":            "search_alerts",
	"GET /oncall/current":              "search_alerts",
	"GET /escalation-policies":         "search_alerts",
	"GET /analytics/overview":          "search_analytics",
	"GET /analytics/trends":            "search_analytics",
	"GET /analytics/funnels":           "search_analytics",
	"GET /analytics/retention":         "search_analytics",
	"GET /analytics/persons":           "search_analytics",
	"GET /analytics/persons/{id}":      "search_analytics",
	"GET /sessions":                    "search_sessions",
	"GET /sessions/{id}":               "search_sessions",
	"GET /calendar":                    "get_calendar",
	"GET /maintenance-windows":         "get_calendar",
	"GET /settings":                    "get_platform_status",
	"GET /settings/schema":             "get_settings",
	"GET /settings/runtime":            "get_settings",
	"GET /settings/runtime/{key}":      "get_settings",
	"PATCH /settings/runtime":          "update_setting",
	"DELETE /settings/runtime/{key}":   "reset_setting",
	"POST /settings/runtime/sync":      "sync_settings_env",
	"GET /settings/diff":               "get_settings",
	"GET /project-modules":             "get_platform_status",
	"GET /workspaces":                  "get_platform_status",
	"GET /telemetry/status":            "get_platform_status",
	"GET /admin/audit":                 "get_platform_status",
	"GET /notification-channels":       "get_platform_status",
	"GET /notification-rules":          "get_platform_status",
	"GET /ingest-keys":                 "get_platform_status",
	"GET /ingest-sources":              "get_platform_status",
	"GET /error-keys":                  "get_platform_status",
	"GET /status-pages":                "search_status_pages",
	"GET /status-pages/{slug}":         "get_status_page",
	"GET /issues":                      "search_issues",
	"GET /issues/{id}":                 "get_issue",
	"GET /issues/{id}/events":          "get_issue",
	"GET /error-rules":                 "search_alerts",
	"GET /query-rules":                 "search_alerts",
	"GET /hosts":                       "search_hosts",
	"GET /hosts/heatmap":               "search_hosts",
	"GET /hosts/containers":            "search_hosts",
	"GET /hosts/{id}":                  "get_host",
	"GET /proxmox/connections":         "search_hosts",
	"GET /proxmox/connections/{id}":    "search_hosts",
	"GET /proxmox/guests":              "search_hosts",
	"GET /proxmox/tasks":               "search_hosts",
	"GET /proxmox/tasks/{id}":          "search_hosts",
	"GET /service-map":                 "get_service_map",
	"GET /traces":                      "search_traces",
	"GET /traces/{traceId}":            "get_trace",
	"GET /logs":                        "search_logs",
	"GET /events":                      "query_events",
	"GET /events/schema":               "query_events",
	"POST /events/query":               "query_events",
	"GET /events/measures":             "query_events",
	"GET /events/field-roles":          "query_events",
	"GET /dashboards":                  "search_dashboards",
	"GET /dashboards/{id}":             "search_dashboards",
	"GET /dashboards/{id}/shares":      "search_dashboards",
	"GET /dashboard-builtins":          "search_dashboards",
	"GET /projects/{id}/conversations": "search_inbox",
	"GET /projects/{id}/inbox/misses":  "search_inbox",
	"GET /conversations/{id}":          "search_inbox",
	"GET /conversations/{id}/context":  "search_inbox",
	"GET /customers/{id}":              "search_inbox",
	"GET /inbox/address":               "search_inbox",
}

// Build computes CLI, MCP and exclusion decisions for every operation.
func Build(ops []Operation) ([]Operation, error) {
	out := make([]Operation, len(ops))
	copy(out, ops)
	seen := map[string]string{}
	for i := range out {
		op := &out[i]
		key := op.Method + " " + op.Path
		if reason := excludedReason(*op); reason != "" {
			op.Excluded = reason
			continue
		}
		if op.OperationID == "" {
			return nil, fmt.Errorf("%s has no operationId", key)
		}
		noun := nounFor(op.Path)
		verb, ok := verbOverrides[key]
		if !ok {
			verb = defaultVerb(*op, noun)
		}
		if noun == "" || verb == "" {
			return nil, fmt.Errorf("%s has no CLI noun/verb decision", key)
		}
		command := noun + " " + verb
		if other, dup := seen[command]; dup {
			return nil, fmt.Errorf("CLI command %q collides between %s and %s", command, other, key)
		}
		seen[command] = key
		op.CLICommand = command
		if mcpTool, ok := mcpMapping[key]; ok && mcpTool != "" {
			op.MCPTool = mcpTool
		}
		op.Destructive = op.Method == "DELETE" || riskyOps[op.OperationID]
		op.DryRun = op.Method != "GET" && op.Method != "HEAD" && op.Method != "OPTIONS"
		op.Streaming = key == "GET /logs/tail"
		if op.CLICommand == "" && op.MCPTool == "" && op.Excluded == "" {
			return nil, fmt.Errorf("%s has no coverage decision", key)
		}
	}
	return out, nil
}

func defaultVerb(op Operation, noun string) string {
	if op.Method == "GET" && op.Path == "/" {
		return "list"
	}
	segments := strings.Split(strings.Trim(op.Path, "/"), "/")
	last := segments[len(segments)-1]
	if strings.HasPrefix(last, "{") {
		switch op.Method {
		case "GET":
			return "get"
		case "PATCH", "PUT":
			return "update"
		case "DELETE":
			return "delete"
		}
	}
	switch op.Method {
	case "GET":
		return "list"
	case "POST":
		return "create"
	}
	return strings.ToLower(strings.ReplaceAll(op.OperationID, "_", "-"))
}

// Commands returns the CLI command table sorted by command name.
func Commands(ops []Operation) []Operation {
	out := make([]Operation, 0, len(ops))
	for _, op := range ops {
		if op.CLICommand != "" {
			out = append(out, op)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CLICommand < out[j].CLICommand })
	return out
}
