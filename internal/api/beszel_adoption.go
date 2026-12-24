package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	maxBeszelSystems         = 1000
	maxBeszelAlerts          = 5000
	maxBeszelUsers           = 1000
	maxBeszelNetworkMonitors = 5000
)

// BeszelImportedSystem describes one host adopted from a systems row.
type BeszelImportedSystem struct {
	Host   store.Host
	Action string
}

// BeszelImportedAlert describes one metric rule created from an alert row.
type BeszelImportedAlert struct {
	Rule   store.MetricAlertRule
	Action string
}

// BeszelSkippedUser describes a user row reported without importing secrets.
type BeszelSkippedUser struct {
	Email  string
	Reason string
}

type beszelAdoptionObjects struct {
	Systems         []map[string]any
	Fingerprints    []map[string]any
	Alerts          []map[string]any
	Users           []map[string]any
	NetworkMonitors []map[string]any
	Warnings        []string
}

// readBeszelAdoptionObjects reads the optional hub collections used for agent
// and monitor adoption. Missing tables are simply absent; an incompatible table
// adds one warning and is skipped.
func readBeszelAdoptionObjects(ctx context.Context, db *sql.DB) (*beszelAdoptionObjects, error) {
	out := &beszelAdoptionObjects{Warnings: []string{}}
	var err error
	if out.Systems, err = readBeszelAdoptionTable(ctx, db, "systems",
		[]string{"id", "name"},
		"Beszel systems collection is missing required id/name fields; systems were not imported",
		maxBeszelSystems, out); err != nil {
		return nil, err
	}
	if out.Fingerprints, err = readBeszelAdoptionTable(ctx, db, "fingerprints",
		[]string{"id", "system", "token"},
		"Beszel fingerprints collection is missing required id/system/token fields; agent tokens were not imported",
		maxBeszelSystems, out); err != nil {
		return nil, err
	}
	if out.Alerts, err = readBeszelAdoptionTable(ctx, db, "alerts",
		[]string{"id", "name"},
		"Beszel alerts collection is missing required id/name fields; alert thresholds were not imported",
		maxBeszelAlerts, out); err != nil {
		return nil, err
	}
	if out.Users, err = readBeszelAdoptionTable(ctx, db, "users",
		[]string{"id", "email"},
		"Beszel users collection is missing required id/email fields; users were not inspected",
		maxBeszelUsers, out); err != nil {
		return nil, err
	}
	if out.NetworkMonitors, err = readBeszelAdoptionTable(ctx, db, "network_monitors",
		[]string{"id"},
		"Beszel network_monitors collection is missing required id field; network monitors were not imported",
		maxBeszelNetworkMonitors, out); err != nil {
		return nil, err
	}
	return out, nil
}

func readBeszelAdoptionTable(ctx context.Context, db *sql.DB, table string, required []string, missingWarning string, limit int, out *beszelAdoptionObjects) ([]map[string]any, error) {
	exists, err := kumaSQLiteTableExists(ctx, db, table)
	if err != nil || !exists {
		return nil, err
	}
	columns, err := kumaSQLiteTableColumns(ctx, db, table)
	if err != nil {
		return nil, err
	}
	for _, column := range required {
		if !columns[column] {
			out.Warnings = append(out.Warnings, missingWarning)
			return nil, nil
		}
	}
	return readSQLiteTable(ctx, db, table, limit, "Beszel", false)
}

// importBeszelSystems adopts systems as hosts with source "beszel". Matching
// fingerprint tokens become host token hashes for the agent connect endpoint.
func importBeszelSystems(ctx context.Context, st *store.Store, adoption *beszelAdoptionObjects, dryRun bool, result *BeszelImportResult) error {
	tokenBySystem := map[string]string{}
	for _, fingerprint := range adoption.Fingerprints {
		systemID := kumaString(fingerprint, "system")
		token := kumaString(fingerprint, "token")
		if systemID != "" && token != "" {
			tokenBySystem[systemID] = token
		}
	}
	for _, raw := range adoption.Systems {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			result.Warnings = append(result.Warnings, "Beszel system: missing id, skipped")
			continue
		}
		name := kumaString(raw, "name")
		if name == "" {
			name = kumaString(raw, "host")
		}
		if name == "" {
			result.Warnings = append(result.Warnings, "Beszel system "+sourceID+": missing name and host, skipped")
			continue
		}
		role := ""
		if info := kumaString(raw, "info"); info != "" {
			var details map[string]any
			if json.Unmarshal([]byte(info), &details) == nil {
				if value, ok := details["role"].(string); ok {
					role = value
				}
			}
		}
		desired := store.Host{
			Name:     name,
			Hostname: kumaString(raw, "host"),
			Role:     role,
			Source:   "beszel",
			SourceID: sourceID,
		}
		if dryRun {
			result.ImportedSystems = append(result.ImportedSystems, BeszelImportedSystem{Host: desired, Action: "created"})
			result.Systems++
			continue
		}
		imported, err := st.ImportBeszelSystem(ctx, desired, tokenBySystem[sourceID])
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel system %s: import failed: %v", sourceID, err))
			continue
		}
		if imported.Action == "unchanged" {
			continue
		}
		result.ImportedSystems = append(result.ImportedSystems, BeszelImportedSystem{Host: imported.Host, Action: imported.Action})
		result.Systems++
	}
	return nil
}

// importBeszelAlerts turns per-system threshold alerts into metric alert rules
// over the host series written by the agent adapter.
func importBeszelAlerts(ctx context.Context, st *store.Store, adoption *beszelAdoptionObjects, dryRun bool, result *BeszelImportResult) error {
	for _, raw := range adoption.Alerts {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			result.Warnings = append(result.Warnings, "Beszel alert: missing id, skipped")
			continue
		}
		name := kumaString(raw, "name")
		if name == "" {
			result.Warnings = append(result.Warnings, "Beszel alert "+sourceID+": missing name, skipped")
			continue
		}
		alertType := strings.ToLower(kumaString(raw, "type"))
		value := beszelFloatField(raw, "value")
		minValue := beszelFloatField(raw, "min")
		var expression string
		switch alertType {
		case "cpu":
			expression = fmt.Sprintf("crowsnest_host_cpu_percent > %v", value)
		case "memory", "mem":
			expression = fmt.Sprintf("crowsnest_host_memory_percent > %v", value)
		case "disk":
			expression = fmt.Sprintf("node_filesystem_usage_percent > %v", value)
		case "temperature", "temp":
			expression = fmt.Sprintf("crowsnest_host_temperature_celsius > %v", value)
		case "bandwidth", "network":
			expression = fmt.Sprintf("crowsnest_host_network_bytes_per_sec > %v", value)
		default:
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel alert %s: unsupported type %q, skipped", sourceID, alertType))
			continue
		}
		severity := "warning"
		if triggered, ok := beszelBoolField(raw, "triggered"); ok && triggered {
			severity = "critical"
		}
		rule := store.MetricAlertRule{
			Name:       "beszel: " + name,
			Expr:       expression,
			ForSeconds: 300,
			Severity:   severity,
			Enabled:    true,
			Labels:     map[string]string{"source": "beszel", "beszel_alert_id": sourceID},
		}
		if minValue > 0 {
			rule.Annotations = map[string]string{"beszel_min": fmt.Sprintf("%v", minValue)}
		}
		if dryRun {
			result.ImportedAlerts = append(result.ImportedAlerts, BeszelImportedAlert{Rule: rule, Action: "created"})
			result.Alerts++
			continue
		}
		existing, err := st.ListMetricAlertRules(ctx)
		if err != nil {
			return err
		}
		alreadyImported := false
		for _, candidate := range existing {
			if candidate.Labels["beszel_alert_id"] == sourceID {
				alreadyImported = true
				break
			}
		}
		if alreadyImported {
			continue
		}
		created, err := st.CreateMetricAlertRule(ctx, rule)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel alert %s: create failed: %v", sourceID, err))
			continue
		}
		result.ImportedAlerts = append(result.ImportedAlerts, BeszelImportedAlert{Rule: created, Action: "created"})
		result.Alerts++
	}
	return nil
}

// importBeszelUsers reports user rows for manual invitation. Passwords, token
// keys and OAuth secrets are intentionally never read into the result.
func importBeszelUsers(ctx context.Context, st *store.Store, adoption *beszelAdoptionObjects, dryRun bool, result *BeszelImportResult) error {
	for _, raw := range adoption.Users {
		displayName := kumaString(raw, "email")
		if displayName == "" {
			displayName = kumaString(raw, "username")
		}
		if displayName == "" {
			displayName = kumaIDString(raw["id"])
		}
		role := kumaString(raw, "role")
		result.SkippedUsers = append(result.SkippedUsers, BeszelSkippedUser{
			Email:  displayName,
			Reason: fmt.Sprintf("read-only mapping (role=%s); passwords, token keys and OAuth secrets are never imported", role),
		})
	}
	if len(adoption.Users) > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel users: %d user(s) inspected but not imported (crowsnest manages its own auth); invite matching emails manually", len(adoption.Users)))
	}
	return nil
}

// importBeszelNetworkMonitors imports supported agent network checks as regular
// crowsnest monitors.
func importBeszelNetworkMonitors(ctx context.Context, st *store.Store, adoption *beszelAdoptionObjects, dryRun bool, result *BeszelImportResult) error {
	for _, raw := range adoption.NetworkMonitors {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			result.Warnings = append(result.Warnings, "Beszel network_monitor: missing id, skipped")
			continue
		}
		name := kumaString(raw, "name")
		if name == "" {
			name = "beszel-netmon-" + sourceID
		}
		target := kumaString(raw, "host")
		if target == "" {
			target = kumaString(raw, "target")
		}
		if target == "" {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel network_monitor %s: missing target, skipped", sourceID))
			continue
		}
		var monitorType string
		switch strings.ToLower(kumaString(raw, "type")) {
		case "ping", "icmp":
			monitorType = "ping"
		case "tcp":
			monitorType = "tcp"
		case "http", "https":
			monitorType = "http"
		default:
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel network_monitor %s: unsupported type %q, skipped", sourceID, strings.ToLower(kumaString(raw, "type"))))
			continue
		}
		monitor := store.Monitor{
			Name:            name,
			Type:            monitorType,
			Target:          target,
			Status:          "up",
			IntervalSeconds: 60,
			TimeoutSeconds:  10,
			Source:          beszelImportSource,
			SourceID:        sourceID,
		}
		config := map[string]any{}
		if port, ok := beszelInt(raw, "port"); ok && port > 0 {
			config["port"] = port
		}
		monitor.Config, _ = json.Marshal(config)
		if dryRun {
			result.ImportedMonitors = append(result.ImportedMonitors, BeszelImportedMonitor{Monitor: monitor, Action: "created", Notes: []string{}})
			result.Monitors++
			continue
		}
		existing, err := st.ListMonitors(ctx)
		if err != nil {
			return err
		}
		alreadyImported := false
		for _, candidate := range existing {
			if candidate.Source == beszelImportSource && candidate.SourceID == sourceID {
				alreadyImported = true
				break
			}
		}
		if alreadyImported {
			continue
		}
		created, err := st.CreateMonitor(ctx, monitor)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel network_monitor %s: create failed: %v", sourceID, err))
			continue
		}
		result.ImportedMonitors = append(result.ImportedMonitors, BeszelImportedMonitor{Monitor: created, Action: "created", Notes: []string{}})
		result.Monitors++
	}
	return nil
}

func beszelFloatField(raw map[string]any, key string) float64 {
	value, ok := raw[key]
	if !ok || value == nil {
		return 0
	}
	switch v := value.(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case string:
		var parsed float64
		if _, err := fmt.Sscanf(v, "%g", &parsed); err == nil {
			return parsed
		}
	}
	return 0
}
