// Ported from henrygd/beszel v0.21.2 internal/migrations
// (0_collections_snapshot_0_20_0.go) PocketBase collections schema and
// internal/hub/agent_connect.go fingerprints collection (MIT, henrygd).
// https://github.com/henrygd/beszel/tree/v0.21.2
//
// This file extends the Beszel SQLite import with the v0.21.2 hub collections
// needed for agent adoption: systems (as hosts), alerts (as metric alert
// rules/thresholds), users (read-only mapping report; never imports passwords
// or secrets) and network_monitors (as monitors). All imports are idempotent.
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

// BeszelImportedSystem describes one imported Beszel system (host).
type BeszelImportedSystem struct {
	Host   store.Host
	Action string
}

// BeszelImportedAlert describes one imported Beszel alert threshold.
type BeszelImportedAlert struct {
	Rule   store.MetricAlertRule
	Action string
}

// BeszelSkippedUser describes a Beszel user that was inspected but not imported.
type BeszelSkippedUser struct {
	Email  string
	Reason string
}

// beszelAdoptionObjects holds the additional PocketBase collections read for
// the A4c adoption slice.
type beszelAdoptionObjects struct {
	Systems         []map[string]any
	Fingerprints    []map[string]any
	Alerts          []map[string]any
	Users           []map[string]any
	NetworkMonitors []map[string]any
	Warnings        []string
}

// readBeszelAdoptionObjects reads the systems, fingerprints, alerts, users and
// network_monitors collections from the PocketBase SQLite file. Each collection
// is optional; missing collections produce no error, only a note in warnings
// when other collections reference them.
func readBeszelAdoptionObjects(ctx context.Context, db *sql.DB) (*beszelAdoptionObjects, error) {
	out := &beszelAdoptionObjects{Warnings: []string{}}

	// systems collection -> hosts
	if exists, err := kumaSQLiteTableExists(ctx, db, "systems"); err != nil {
		return nil, err
	} else if exists {
		cols, err := kumaSQLiteTableColumns(ctx, db, "systems")
		if err != nil {
			return nil, err
		}
		if !cols["id"] || !cols["name"] {
			out.Warnings = append(out.Warnings, "Beszel systems collection is missing required id/name fields; systems were not imported")
		} else {
			rows, err := readSQLiteTable(ctx, db, "systems", maxBeszelSystems, "Beszel", false)
			if err != nil {
				return nil, err
			}
			out.Systems = rows
		}
	}

	// fingerprints collection -> Beszel agent tokens for systems
	if exists, err := kumaSQLiteTableExists(ctx, db, "fingerprints"); err != nil {
		return nil, err
	} else if exists {
		cols, err := kumaSQLiteTableColumns(ctx, db, "fingerprints")
		if err != nil {
			return nil, err
		}
		if !cols["id"] || !cols["system"] || !cols["token"] {
			out.Warnings = append(out.Warnings, "Beszel fingerprints collection is missing required id/system/token fields; agent tokens were not imported")
		} else {
			rows, err := readSQLiteTable(ctx, db, "fingerprints", maxBeszelSystems, "Beszel", false)
			if err != nil {
				return nil, err
			}
			out.Fingerprints = rows
		}
	}

	// alerts collection -> metric alert rules (thresholds)
	if exists, err := kumaSQLiteTableExists(ctx, db, "alerts"); err != nil {
		return nil, err
	} else if exists {
		cols, err := kumaSQLiteTableColumns(ctx, db, "alerts")
		if err != nil {
			return nil, err
		}
		if !cols["id"] || !cols["name"] {
			out.Warnings = append(out.Warnings, "Beszel alerts collection is missing required id/name fields; alert thresholds were not imported")
		} else {
			rows, err := readSQLiteTable(ctx, db, "alerts", maxBeszelAlerts, "Beszel", false)
			if err != nil {
				return nil, err
			}
			out.Alerts = rows
		}
	}

	// users collection -> read-only mapping report (never import secrets)
	if exists, err := kumaSQLiteTableExists(ctx, db, "users"); err != nil {
		return nil, err
	} else if exists {
		cols, err := kumaSQLiteTableColumns(ctx, db, "users")
		if err != nil {
			return nil, err
		}
		if !cols["id"] || !cols["email"] {
			out.Warnings = append(out.Warnings, "Beszel users collection is missing required id/email fields; users were not inspected")
		} else {
			rows, err := readSQLiteTable(ctx, db, "users", maxBeszelUsers, "Beszel", false)
			if err != nil {
				return nil, err
			}
			out.Users = rows
		}
	}

	// network_monitors collection -> monitors
	if exists, err := kumaSQLiteTableExists(ctx, db, "network_monitors"); err != nil {
		return nil, err
	} else if exists {
		cols, err := kumaSQLiteTableColumns(ctx, db, "network_monitors")
		if err != nil {
			return nil, err
		}
		if !cols["id"] {
			out.Warnings = append(out.Warnings, "Beszel network_monitors collection is missing required id field; network monitors were not imported")
		} else {
			rows, err := readSQLiteTable(ctx, db, "network_monitors", maxBeszelNetworkMonitors, "Beszel", false)
			if err != nil {
				return nil, err
			}
			out.NetworkMonitors = rows
		}
	}

	return out, nil
}

// importBeszelSystems imports Beszel systems collection rows as crowsnest
// hosts with source="beszel". Fingerprint tokens are mapped to host Beszel
// token hashes so unmodified agents can authenticate on /api/beszel/agent-connect.
func importBeszelSystems(ctx context.Context, st *store.Store, adoption *beszelAdoptionObjects, dryRun bool, result *BeszelImportResult) error {
	// Build a map of system ID -> fingerprint token for token assignment.
	tokenBySystem := map[string]string{}
	for _, fp := range adoption.Fingerprints {
		systemID := kumaString(fp, "system")
		token := kumaString(fp, "token")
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
		hostname := kumaString(raw, "host")
		role := ""
		if info := kumaString(raw, "info"); info != "" {
			var infoMap map[string]any
			if json.Unmarshal([]byte(info), &infoMap) == nil {
				if r, ok := infoMap["role"].(string); ok {
					role = r
				}
			}
		}

		desired := store.Host{
			Name:     name,
			Hostname: hostname,
			Role:     role,
			Source:   "beszel",
			SourceID: sourceID,
		}
		token := tokenBySystem[sourceID]

		if dryRun {
			result.ImportedSystems = append(result.ImportedSystems, BeszelImportedSystem{Host: desired, Action: "created"})
			result.Systems++
			continue
		}

		imported, err := st.ImportBeszelSystem(ctx, desired, token)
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

// importBeszelAlerts imports Beszel alerts collection rows as metric alert
// rules. Beszel alerts are per-system thresholds (CPU %, memory %, disk %, etc.)
// that map to PromQL expressions against the host metrics written by the Beszel
// agent adapter.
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
		minVal := beszelFloatField(raw, "min")

		// Map Beszel alert types to PromQL expressions against host metrics.
		var expr string
		switch alertType {
		case "cpu":
			expr = fmt.Sprintf("crowsnest_host_cpu_percent > %v", value)
		case "memory", "mem":
			expr = fmt.Sprintf("crowsnest_host_memory_percent > %v", value)
		case "disk":
			expr = fmt.Sprintf("node_filesystem_usage_percent > %v", value)
		case "temperature", "temp":
			expr = fmt.Sprintf("crowsnest_host_temperature_celsius > %v", value)
		case "bandwidth", "network":
			expr = fmt.Sprintf("crowsnest_host_network_bytes_per_sec > %v", value)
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
			Expr:       expr,
			ForSeconds: 300,
			Severity:   severity,
			Enabled:    true,
			Labels:     map[string]string{"source": "beszel", "beszel_alert_id": sourceID},
		}
		if minVal > 0 {
			rule.Annotations = map[string]string{"beszel_min": fmt.Sprintf("%v", minVal)}
		}

		if dryRun {
			result.ImportedAlerts = append(result.ImportedAlerts, BeszelImportedAlert{Rule: rule, Action: "created"})
			result.Alerts++
			continue
		}

		// Check for existing rule with the same Beszel alert id label.
		existing, err := st.ListMetricAlertRules(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, r := range existing {
			if r.Labels["beszel_alert_id"] == sourceID {
				found = true
				break
			}
		}
		if found {
			continue // idempotent: already imported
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

// importBeszelUsers inspects the Beszel users collection and reports what was
// found. Users are NOT imported: crowsnest has its own auth system, and Beszel
// password hashes, token keys and OAuth secrets must never be copied. The
// report lists emails and roles so the operator can invite matching users.
func importBeszelUsers(ctx context.Context, st *store.Store, adoption *beszelAdoptionObjects, dryRun bool, result *BeszelImportResult) error {
	for _, raw := range adoption.Users {
		email := kumaString(raw, "email")
		username := kumaString(raw, "username")
		role := kumaString(raw, "role")
		displayName := email
		if displayName == "" {
			displayName = username
		}
		if displayName == "" {
			displayName = kumaIDString(raw["id"])
		}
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

// importBeszelNetworkMonitors imports Beszel network_monitors collection rows
// as crowsnest monitors. Network monitors are ICMP/TCP/HTTP checks that Beszel
// agents run against remote targets.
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
		monitorType := strings.ToLower(kumaString(raw, "type"))
		target := kumaString(raw, "host")
		if target == "" {
			target = kumaString(raw, "target")
		}
		if target == "" {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel network_monitor %s: missing target, skipped", sourceID))
			continue
		}

		var crowsnestType string
		switch monitorType {
		case "ping", "icmp":
			crowsnestType = "ping"
		case "tcp":
			crowsnestType = "tcp"
		case "http", "https":
			crowsnestType = "http"
		default:
			result.Warnings = append(result.Warnings, fmt.Sprintf("Beszel network_monitor %s: unsupported type %q, skipped", sourceID, monitorType))
			continue
		}

		monitor := store.Monitor{
			Name:            name,
			Type:            crowsnestType,
			Target:          target,
			Status:          "up",
			IntervalSeconds: 60,
			TimeoutSeconds:  10,
			Source:          beszelImportSource,
			SourceID:        sourceID,
		}
		cfg := map[string]any{}
		if port, ok := beszelInt(raw, "port"); ok && port > 0 {
			cfg["port"] = port
		}
		config, _ := json.Marshal(cfg)
		monitor.Config = config

		if dryRun {
			result.ImportedMonitors = append(result.ImportedMonitors, BeszelImportedMonitor{Monitor: monitor, Action: "created", Notes: []string{}})
			result.Monitors++
			continue
		}

		// Check for existing monitor with this source ID.
		existing, err := st.ListMonitors(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, m := range existing {
			if m.Source == beszelImportSource && m.SourceID == sourceID {
				found = true
				break
			}
		}
		if found {
			continue // idempotent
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

// beszelFloatField extracts a float64 from a PocketBase row value.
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
		var f float64
		if _, err := fmt.Sscanf(v, "%g", &f); err == nil {
			return f
		}
	}
	return 0
}
