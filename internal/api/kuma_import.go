// Rewritten from uptime-kuma monitor import semantics and SQLite schema behavior (MIT, Louis Lam).
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
)

const (
	maxKumaImportMonitors      = 500
	maxKumaSQLiteRelatedRows   = 5000
	maxKumaSQLiteHeartbeatRows = 100000
	maxKumaSQLiteBytes         = 100 << 20
)

// KumaImportedMonitor is one monitor accepted by an import, with operator notes.
type KumaImportedMonitor struct {
	Monitor store.Monitor
	Notes   []string
	Action  string // created, updated, or adopted; not part of the HTTP response shape
}

// KumaImportSkipped describes a row or object that was not imported.
type KumaImportSkipped struct {
	Name   string
	Reason string
}

// KumaImportResult is the shared result of JSON and SQLite imports.
type KumaImportResult struct {
	Imported []KumaImportedMonitor
	Skipped  []KumaImportSkipped
	Warnings []string
	// Tags, Groups, Associations, and AssociationsRemoved are CLI/import
	// accounting only; they do not change the HTTP response shape.
	Tags                                     int
	Groups                                   int
	Associations                             int
	AssociationsRemoved                      int
	NotificationChannels                     int
	NotificationAssociations                 int
	NotificationAssociationsRemoved          int
	StatusPages                              int
	StatusPageGroups                         int
	StatusPageAssociations                   int
	StatusPageAssociationsRemoved            int
	MaintenanceWindows                       int
	MaintenanceWindowsRemoved                int
	MaintenanceAssociations                  int
	MaintenanceAssociationsRemoved           int
	MaintenanceStatusPageAssociations        int
	MaintenanceStatusPageAssociationsRemoved int
	HeartbeatResults                         int
}

// kumaSQLiteObjects is the read-only Kuma SQLite snapshot used by the import.
// Related tables are optional in older Kuma databases.
type kumaSQLiteObjects struct {
	Monitors                      []map[string]any
	Tags                          []map[string]any
	Groups                        []map[string]any
	MonitorTags                   []map[string]any
	MonitorGroups                 []map[string]any
	Notifications                 []map[string]any
	MonitorNotifications          []map[string]any
	StatusPages                   []map[string]any
	Maintenance                   []map[string]any
	MaintenanceTimeslots          []map[string]any
	MonitorMaintenance            []map[string]any
	MaintenanceStatusPages        []map[string]any
	Heartbeats                    []map[string]any
	TagsPresent                   bool
	GroupsPresent                 bool
	MonitorTagsPresent            bool
	MonitorGroupsPresent          bool
	NotificationsPresent          bool
	MonitorNotificationsPresent   bool
	StatusPagesPresent            bool
	MaintenancePresent            bool
	MaintenanceTimeslotsPresent   bool
	MonitorMaintenancePresent     bool
	MaintenanceStatusPagesPresent bool
	HeartbeatsPresent             bool
	Warnings                      []string
}

func kumaMonitorKey(name, target string) string {
	return strings.ToLower(name) + "\x00" + target
}

func enqueueKumaMonitorJob(ctx context.Context, queue *jobs.Queue, monitorID string) error {
	// Legacy context-less import callers keep the default scope; the API and CLI pass the resolved project and workspace.
	projectID := store.DefaultProjectID
	if resolved, ok := store.ProjectFromContext(ctx); ok {
		projectID = resolved
	}
	workspaceID := store.DefaultWorkspaceID
	if resolved, ok := store.WorkspaceFromContext(ctx); ok {
		workspaceID = resolved
	}
	return queue.EnqueueForWorkspace(ctx, workspaceID, "monitor.check", map[string]any{
		"monitor_id": monitorID, "project_id": projectID,
	}, time.Now(), 3)
}

// importKumaRows applies the same mapping, dedupe, domain linking, pause,
// push-token and queue behavior for the HTTP and command-line importers. A
// non-empty source enables source-ID updates and legacy-row adoption; an empty
// source retains the JSON importer's name+target-only behavior.
func importKumaRows(ctx context.Context, st *store.Store, queue *jobs.Queue, list []map[string]any, dryRun bool, source string) (KumaImportResult, error) {
	result := KumaImportResult{
		Imported: []KumaImportedMonitor{},
		Skipped:  []KumaImportSkipped{},
		Warnings: []string{},
	}
	existing, err := st.ListMonitors(ctx)
	if err != nil {
		return KumaImportResult{}, err
	}
	byName := map[string]store.Monitor{}
	bySource := map[string]store.Monitor{}
	for _, m := range existing {
		byName[kumaMonitorKey(m.Name, m.Target)] = m
		if m.Source != "" && m.SourceID != "" {
			bySource[kumaSourceKey(m.Source, m.SourceID)] = m
		}
	}
	for _, raw := range list {
		src := mapKumaMonitor(raw)
		if src.Reason != "" {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: src.Name, Reason: src.Reason})
			continue
		}
		m := src.Monitor
		if source != "" {
			if sourceID := kumaSourceID(raw); sourceID != "" {
				m.Source = source
				m.SourceID = sourceID
			}
		}
		key := kumaMonitorKey(m.Name, m.Target)
		sourceKey := ""
		if m.Source != "" && m.SourceID != "" {
			sourceKey = kumaSourceKey(m.Source, m.SourceID)
		}
		var match store.Monitor
		hasMatch := false
		action := "created"
		if sourceKey != "" {
			if candidate, ok := bySource[sourceKey]; ok {
				match = candidate
				hasMatch = true
				action = "updated"
			} else if candidate, ok := byName[key]; ok {
				if candidate.SourceID == "" && (candidate.Source == "" || candidate.Source == source) {
					match = candidate
					hasMatch = true
					action = "adopted"
				} else {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: m.Name, Reason: "a monitor with this name and target already exists"})
					continue
				}
			}
		} else if _, ok := byName[key]; ok {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: m.Name, Reason: "a monitor with this name and target already exists"})
			continue
		}
		if hasMatch {
			if other, ok := byName[key]; ok && other.ID != match.ID {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: m.Name, Reason: "a monitor with this name and target already exists"})
				continue
			}
			m = mergeKumaMonitor(match, m)
		}

		// Link to a tracked domain when the target host matches one.
		if m.Type != "push" {
			if normalized, err := intel.NormalizeDomain(hostOf(m.Target)); err == nil {
				for _, candidate := range []string{normalized.Name, normalized.Registrable} {
					if d, err := st.DomainByName(ctx, candidate); err == nil {
						m.DomainID = &d.ID
						break
					}
				}
			}
		}
		if m.Type == "push" {
			var obj map[string]any
			_ = json.Unmarshal(m.Config, &obj)
			if obj == nil {
				obj = map[string]any{}
			}
			token := kumaString(raw, "pushToken", "push_token")
			if token == "" {
				token, _ = obj["pushToken"].(string)
			}
			if token == "" && !dryRun {
				token, err = randomToken()
				if err != nil {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: m.Name, Reason: "could not generate a push token"})
					continue
				}
			}
			if token != "" {
				obj["pushToken"] = token
				m.Config, _ = json.Marshal(obj)
			}
		}
		if hasMatch && action == "updated" && kumaMonitorImportEqual(match, m) {
			needsPause := !kumaBool(raw, "active") && raw["active"] != nil && match.Status != "paused"
			if !needsPause {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: m.Name, Reason: "a monitor with this source id already exists"})
				continue
			}
		}
		if dryRun {
			if !hasMatch {
				m.Status = "up"
			}
			if !kumaBool(raw, "active") && raw["active"] != nil {
				m.Status = "paused"
			}
		} else if hasMatch {
			updated, err := st.UpdateMonitorImport(ctx, m)
			if err != nil {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: m.Name, Reason: "database error"})
				continue
			}
			m = updated
			if !kumaBool(raw, "active") && raw["active"] != nil {
				_ = st.SetMonitorPaused(ctx, m.ID, true)
				if refreshed, err := st.MonitorByID(ctx, m.ID); err == nil {
					m = refreshed
				}
			}
			if queue != nil && m.Status != "paused" {
				_ = enqueueKumaMonitorJob(ctx, queue, m.ID)
			}
		} else {
			created, err := st.CreateMonitor(ctx, m)
			if err != nil {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: m.Name, Reason: "database error"})
				continue
			}
			m = created
			if !kumaBool(raw, "active") && raw["active"] != nil {
				_ = st.SetMonitorPaused(ctx, created.ID, true)
				if refreshed, err := st.MonitorByID(ctx, created.ID); err == nil {
					m = refreshed
				}
			}
			if queue != nil && m.Status != "paused" {
				_ = enqueueKumaMonitorJob(ctx, queue, m.ID)
			}
		}
		if hasMatch {
			oldKey := kumaMonitorKey(match.Name, match.Target)
			if oldKey != key {
				if current, ok := byName[oldKey]; ok && current.ID == match.ID {
					delete(byName, oldKey)
				}
			}
		}
		byName[key] = m
		if m.Source != "" && m.SourceID != "" {
			bySource[kumaSourceKey(m.Source, m.SourceID)] = m
		} else if sourceKey != "" {
			delete(bySource, sourceKey)
		}
		result.Imported = append(result.Imported, KumaImportedMonitor{Monitor: m, Notes: src.Notes, Action: action})
	}
	return result, nil
}

// ImportKumaSQLite imports monitors and their tag/group metadata from a Kuma
// kuma.db file. The source is opened read-only; dryRun reports the same result
// without writing monitors, related objects, links, or queue jobs.
func ImportKumaSQLite(ctx context.Context, st *store.Store, queue *jobs.Queue, path string, dryRun bool) (KumaImportResult, error) {
	objects, err := readKumaSQLiteObjects(ctx, path)
	if err != nil {
		return KumaImportResult{}, err
	}
	if len(objects.Monitors) > maxKumaImportMonitors {
		return KumaImportResult{}, fmt.Errorf("import at most %d monitors at once", maxKumaImportMonitors)
	}
	result, err := importKumaRows(ctx, st, queue, objects.Monitors, dryRun, kumaImportSource)
	result.Warnings = objects.Warnings
	if err != nil {
		return result, err
	}
	if err := importKumaTagsGroups(ctx, st, objects, &result, dryRun); err != nil {
		return result, err
	}
	if err := importKumaNotifications(ctx, st, objects, &result, dryRun); err != nil {
		return result, err
	}
	if err := importKumaStatusPages(ctx, st, objects, &result, dryRun); err != nil {
		return result, err
	}
	if err := importKumaMaintenance(ctx, st, objects, &result, dryRun); err != nil {
		return result, err
	}
	if err := importKumaHeartbeat(ctx, st, objects, &result, dryRun); err != nil {
		return result, err
	}
	return result, nil
}

func readKumaSQLite(ctx context.Context, path string) ([]map[string]any, []string, error) {
	objects, err := readKumaSQLiteObjects(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	return objects.Monitors, objects.Warnings, nil
}

func readKumaSQLiteObjects(ctx context.Context, path string) (*kumaSQLiteObjects, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("open Kuma SQLite database: %w", err)
	}
	if info.IsDir() || info.Size() == 0 || info.Size() > maxKumaSQLiteBytes {
		return nil, fmt.Errorf("Kuma SQLite database must be a non-empty file up to %d bytes", maxKumaSQLiteBytes)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve Kuma SQLite path: %w", err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, fmt.Errorf("open Kuma SQLite database: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("open Kuma SQLite database read-only: %w", err)
	}

	objects := &kumaSQLiteObjects{}
	objects.Monitors, err = readKumaSQLiteTable(ctx, db, "monitor", maxKumaImportMonitors)
	if err != nil {
		return nil, err
	}
	for _, item := range []struct {
		table string
		limit int
	}{
		{table: "tag", limit: maxKumaSQLiteRelatedRows},
		{table: "group", limit: maxKumaSQLiteRelatedRows},
		{table: "monitor_tag", limit: maxKumaSQLiteRelatedRows},
		{table: "monitor_group", limit: maxKumaSQLiteRelatedRows},
		{table: "notification", limit: maxKumaSQLiteRelatedRows},
		{table: "monitor_notification", limit: maxKumaSQLiteRelatedRows},
		{table: "status_page", limit: maxKumaSQLiteRelatedRows},
		{table: "maintenance", limit: maxKumaSQLiteRelatedRows},
		{table: "maintenance_timeslot", limit: maxKumaSQLiteRelatedRows},
		{table: "monitor_maintenance", limit: maxKumaSQLiteRelatedRows},
		{table: "maintenance_status_page", limit: maxKumaSQLiteRelatedRows},
		{table: "heartbeat", limit: maxKumaSQLiteHeartbeatRows},
	} {
		exists, err := kumaSQLiteTableExists(ctx, db, item.table)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		if item.table == "status_page" {
			columns, err := kumaSQLiteTableColumns(ctx, db, item.table)
			if err != nil {
				return nil, err
			}
			// Very small or older fixture databases may contain only an id.
			// Keep the existing deferred-object warning for that incompatible
			// shape instead of treating it as a valid status-page import.
			if !columns["slug"] || !columns["title"] {
				continue
			}
		}
		if item.table == "maintenance" {
			columns, err := kumaSQLiteTableColumns(ctx, db, item.table)
			if err != nil {
				return nil, err
			}
			// Older/minimal fixtures may contain only an id. They retain the
			// deferred maintenance warning rather than becoming an import plan.
			if !columns["title"] {
				continue
			}
		}
		if item.table == "heartbeat" {
			columns, err := kumaSQLiteTableColumns(ctx, db, item.table)
			if err != nil {
				return nil, err
			}
			// Minimal fixtures and older incompatible schemas retain the
			// deferred heartbeat warning instead of becoming an import plan.
			if !columns["id"] || !columns["monitor_id"] || !columns["status"] || !columns["time"] {
				continue
			}
		}
		rows, err := readKumaSQLiteTable(ctx, db, item.table, item.limit)
		if err != nil {
			return nil, err
		}
		switch item.table {
		case "tag":
			objects.Tags = rows
			objects.TagsPresent = true
		case "group":
			objects.Groups = rows
			objects.GroupsPresent = true
		case "monitor_tag":
			objects.MonitorTags = rows
			objects.MonitorTagsPresent = true
		case "monitor_group":
			objects.MonitorGroups = rows
			objects.MonitorGroupsPresent = true
		case "notification":
			objects.Notifications = rows
			objects.NotificationsPresent = true
		case "monitor_notification":
			objects.MonitorNotifications = rows
			objects.MonitorNotificationsPresent = true
		case "status_page":
			objects.StatusPages = rows
			objects.StatusPagesPresent = true
		case "maintenance":
			objects.Maintenance = rows
			objects.MaintenancePresent = true
		case "maintenance_timeslot":
			objects.MaintenanceTimeslots = rows
			objects.MaintenanceTimeslotsPresent = true
		case "monitor_maintenance":
			objects.MonitorMaintenance = rows
			objects.MonitorMaintenancePresent = true
		case "maintenance_status_page":
			objects.MaintenanceStatusPages = rows
			objects.MaintenanceStatusPagesPresent = true
		case "heartbeat":
			objects.Heartbeats = rows
			objects.HeartbeatsPresent = true
		}
	}
	objects.Warnings, err = kumaSQLiteWarnings(ctx, db, objects.StatusPagesPresent, objects.MaintenancePresent, objects.HeartbeatsPresent)
	if err != nil {
		return nil, err
	}
	return objects, nil
}

func normalizeKumaSQLiteRow(row map[string]any) map[string]any {
	aliases := map[string]string{
		"upside_down":     "upsideDown",
		"invert_keyword":  "invertKeyword",
		"auth_method":     "authMethod",
		"basic_auth_user": "username",
		"basic_auth_pass": "password",
		"json_path":       "jsonPath",
		"expected_value":  "expectedValue",
		"push_token":      "pushToken",
	}
	for from, to := range aliases {
		if value, ok := row[from]; ok {
			if _, exists := row[to]; !exists {
				row[to] = value
			}
		}
	}
	if text, ok := row["accepted_statuscodes_json"].(string); ok {
		var codes []any
		if json.Unmarshal([]byte(text), &codes) == nil {
			row["accepted_statuscodes"] = codes
		}
	}
	return row
}

func kumaSQLiteWarnings(ctx context.Context, db *sql.DB, statusPagesPresent, maintenancePresent, heartbeatsPresent bool) ([]string, error) {
	warnings := []string{}
	for _, item := range []struct {
		table string
		label string
	}{
		{table: "status_page", label: "Kuma status pages"},
		{table: "maintenance", label: "Kuma maintenance windows"},
		{table: "heartbeat", label: "Kuma heartbeat history"},
		{table: "incident", label: "Kuma incidents"},
		{table: "status_page_cname", label: "Kuma custom domains"},
	} {
		if item.table == "status_page" && statusPagesPresent {
			continue
		}
		if item.table == "maintenance" && maintenancePresent {
			continue
		}
		if item.table == "heartbeat" && heartbeatsPresent {
			continue
		}
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = $1`, item.table).Scan(&exists); err != nil {
			return nil, fmt.Errorf("inspect Kuma SQLite table %s: %w", item.table, err)
		}
		if exists == 0 {
			continue
		}
		var count int
		// The table name is from the fixed list above, never request input.
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+item.table).Scan(&count); err != nil {
			return nil, fmt.Errorf("inspect Kuma SQLite table %s: %w", item.table, err)
		}
		if count > 0 {
			warnings = append(warnings, item.label+" were found but are not imported by this SQLite slice")
		}
	}
	return warnings, nil
}
