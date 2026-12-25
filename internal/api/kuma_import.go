package api

// Uptime Kuma import support: a read-only SQLite snapshot and JSON rows are
// mapped into crowsnest monitors, tags, notifications, status pages,
// maintenance windows and check history. Provenance is recorded on each
// imported object so repeated imports update in place instead of duplicating.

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
	projectID := store.DefaultProjectID
	if resolved, ok := store.ProjectFromContext(ctx); ok {
		projectID = resolved
	}
	workspaceID := store.DefaultWorkspaceID
	if resolved, ok := store.WorkspaceFromContext(ctx); ok {
		workspaceID = resolved
	}
	return queue.EnqueueForWorkspace(ctx, workspaceID, "monitor.check", map[string]any{
		"monitor_id": monitorID,
		"project_id": projectID,
	}, time.Now(), 3)
}

// importKumaRows applies the shared mapping, dedupe, domain linking, pause
// handling, push-token preservation and queue behavior for the JSON and
// SQLite importers. A non-empty source enables source-ID updates and legacy
// row adoption; an empty source keeps the JSON importer's name+target dedupe.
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
	for _, monitor := range existing {
		byName[kumaMonitorKey(monitor.Name, monitor.Target)] = monitor
		if monitor.Source != "" && monitor.SourceID != "" {
			bySource[kumaSourceKey(monitor.Source, monitor.SourceID)] = monitor
		}
	}

	for _, raw := range list {
		mapped := mapKumaMonitor(raw)
		if mapped.Reason != "" {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: mapped.Name, Reason: mapped.Reason})
			continue
		}
		incoming := mapped.Monitor
		if source != "" {
			if sourceID := kumaSourceID(raw); sourceID != "" {
				incoming.Source = source
				incoming.SourceID = sourceID
			}
		}
		key := kumaMonitorKey(incoming.Name, incoming.Target)
		sourceKey := ""
		if incoming.Source != "" && incoming.SourceID != "" {
			sourceKey = kumaSourceKey(incoming.Source, incoming.SourceID)
		}

		var match store.Monitor
		hasMatch := false
		action := "created"
		if sourceKey != "" {
			if candidate, found := bySource[sourceKey]; found {
				match, hasMatch, action = candidate, true, "updated"
			} else if candidate, found := byName[key]; found {
				if candidate.SourceID == "" && (candidate.Source == "" || candidate.Source == source) {
					match, hasMatch, action = candidate, true, "adopted"
				} else {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: incoming.Name, Reason: "a monitor with this name and target already exists"})
					continue
				}
			}
		} else if _, found := byName[key]; found {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: incoming.Name, Reason: "a monitor with this name and target already exists"})
			continue
		}
		if hasMatch {
			if other, found := byName[key]; found && other.ID != match.ID {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: incoming.Name, Reason: "a monitor with this name and target already exists"})
				continue
			}
			incoming = mergeKumaMonitor(match, incoming)
		}

		if incoming.Type != "push" {
			if normalized, err := intel.NormalizeDomain(hostOf(incoming.Target)); err == nil {
				for _, candidate := range []string{normalized.Name, normalized.Registrable} {
					if domain, err := st.DomainByName(ctx, candidate); err == nil {
						incoming.DomainID = &domain.ID
						break
					}
				}
			}
		}
		if incoming.Type == "push" {
			configObject := map[string]any{}
			_ = json.Unmarshal(incoming.Config, &configObject)
			if configObject == nil {
				configObject = map[string]any{}
			}
			token := kumaString(raw, "pushToken", "push_token")
			if token == "" {
				token, _ = configObject["pushToken"].(string)
			}
			if token == "" && !dryRun {
				token, err = randomToken()
				if err != nil {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: incoming.Name, Reason: "could not generate a push token"})
					continue
				}
			}
			if token != "" {
				configObject["pushToken"] = token
				incoming.Config, _ = json.Marshal(configObject)
			}
		}

		inactive := raw["active"] != nil && !kumaBool(raw, "active")
		if hasMatch && action == "updated" && kumaMonitorImportEqual(match, incoming) {
			if !(inactive && match.Status != "paused") {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: incoming.Name, Reason: "a monitor with this source id already exists"})
				continue
			}
		}

		if dryRun {
			if !hasMatch {
				incoming.Status = "up"
			}
			if inactive {
				incoming.Status = "paused"
			}
		} else {
			if hasMatch {
				updated, err := st.UpdateMonitorImport(ctx, incoming)
				if err != nil {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: incoming.Name, Reason: "database error"})
					continue
				}
				incoming = updated
				if inactive {
					_ = st.SetMonitorPaused(ctx, incoming.ID, true)
					if refreshed, err := st.MonitorByID(ctx, incoming.ID); err == nil {
						incoming = refreshed
					}
				}
			} else {
				created, err := st.CreateMonitor(ctx, incoming)
				if err != nil {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: incoming.Name, Reason: "database error"})
					continue
				}
				incoming = created
				if inactive {
					_ = st.SetMonitorPaused(ctx, created.ID, true)
					if refreshed, err := st.MonitorByID(ctx, created.ID); err == nil {
						incoming = refreshed
					}
				}
			}
			if queue != nil && incoming.Status != "paused" {
				_ = enqueueKumaMonitorJob(ctx, queue, incoming.ID)
			}
		}

		if hasMatch {
			oldKey := kumaMonitorKey(match.Name, match.Target)
			if oldKey != key {
				if current, found := byName[oldKey]; found && current.ID == match.ID {
					delete(byName, oldKey)
				}
			}
		}
		byName[key] = incoming
		if incoming.Source != "" && incoming.SourceID != "" {
			bySource[kumaSourceKey(incoming.Source, incoming.SourceID)] = incoming
		} else if sourceKey != "" {
			delete(bySource, sourceKey)
		}
		result.Imported = append(result.Imported, KumaImportedMonitor{Monitor: incoming, Notes: mapped.Notes, Action: action})
	}
	return result, nil
}

// ImportKumaSQLite imports monitors and their related metadata from a Kuma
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

type kumaTableSpec struct {
	name            string
	limit           int
	requiredColumns []string
	assign          func(*kumaSQLiteObjects, []map[string]any)
}

func kumaSQLiteTableSpecs() []kumaTableSpec {
	related := maxKumaSQLiteRelatedRows
	return []kumaTableSpec{
		{name: "tag", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.Tags, o.TagsPresent = rows, true
		}},
		{name: "group", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.Groups, o.GroupsPresent = rows, true
		}},
		{name: "monitor_tag", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.MonitorTags, o.MonitorTagsPresent = rows, true
		}},
		{name: "monitor_group", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.MonitorGroups, o.MonitorGroupsPresent = rows, true
		}},
		{name: "notification", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.Notifications, o.NotificationsPresent = rows, true
		}},
		{name: "monitor_notification", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.MonitorNotifications, o.MonitorNotificationsPresent = rows, true
		}},
		{name: "status_page", limit: related, requiredColumns: []string{"slug", "title"}, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.StatusPages, o.StatusPagesPresent = rows, true
		}},
		{name: "maintenance", limit: related, requiredColumns: []string{"title"}, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.Maintenance, o.MaintenancePresent = rows, true
		}},
		{name: "maintenance_timeslot", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.MaintenanceTimeslots, o.MaintenanceTimeslotsPresent = rows, true
		}},
		{name: "monitor_maintenance", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.MonitorMaintenance, o.MonitorMaintenancePresent = rows, true
		}},
		{name: "maintenance_status_page", limit: related, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.MaintenanceStatusPages, o.MaintenanceStatusPagesPresent = rows, true
		}},
		{name: "heartbeat", limit: maxKumaSQLiteHeartbeatRows, requiredColumns: []string{"id", "monitor_id", "status", "time"}, assign: func(o *kumaSQLiteObjects, rows []map[string]any) {
			o.Heartbeats, o.HeartbeatsPresent = rows, true
		}},
	}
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
	for _, spec := range kumaSQLiteTableSpecs() {
		present, err := kumaSQLiteTableExists(ctx, db, spec.name)
		if err != nil {
			return nil, err
		}
		if !present {
			continue
		}
		if len(spec.requiredColumns) > 0 {
			columns, err := kumaSQLiteTableColumns(ctx, db, spec.name)
			if err != nil {
				return nil, err
			}
			usable := true
			for _, column := range spec.requiredColumns {
				if !columns[column] {
					usable = false
					break
				}
			}
			// Incomplete older or fixture schemas are left to the deferred
			// optional-object warning instead of becoming an import plan.
			if !usable {
				continue
			}
		}
		rows, err := readKumaSQLiteTable(ctx, db, spec.name, spec.limit)
		if err != nil {
			return nil, err
		}
		spec.assign(objects, rows)
	}
	objects.Warnings, err = kumaSQLiteWarnings(ctx, db, objects.StatusPagesPresent, objects.MaintenancePresent, objects.HeartbeatsPresent)
	if err != nil {
		return nil, err
	}
	return objects, nil
}

func normalizeKumaSQLiteRow(row map[string]any) map[string]any {
	aliases := [][2]string{
		{"upside_down", "upsideDown"},
		{"invert_keyword", "invertKeyword"},
		{"auth_method", "authMethod"},
		{"basic_auth_user", "username"},
		{"basic_auth_pass", "password"},
		{"json_path", "jsonPath"},
		{"expected_value", "expectedValue"},
		{"push_token", "pushToken"},
	}
	for _, alias := range aliases {
		value, ok := row[alias[0]]
		if !ok {
			continue
		}
		if _, exists := row[alias[1]]; !exists {
			row[alias[1]] = value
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
	checks := []struct {
		table    string
		label    string
		imported bool
	}{
		{"status_page", "Kuma status pages", statusPagesPresent},
		{"maintenance", "Kuma maintenance windows", maintenancePresent},
		{"heartbeat", "Kuma heartbeat history", heartbeatsPresent},
		{"incident", "Kuma incidents", false},
		{"status_page_cname", "Kuma custom domains", false},
	}
	for _, check := range checks {
		if check.imported {
			continue
		}
		exists, err := kumaSQLiteTableExists(ctx, db, check.table)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		var count int
		// check.table comes only from this fixed list, never request input.
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+check.table).Scan(&count); err != nil {
			return nil, fmt.Errorf("inspect Kuma SQLite table %s: %w", check.table, err)
		}
		if count > 0 {
			warnings = append(warnings, check.label+" were found but are not imported by this SQLite slice")
		}
	}
	return warnings, nil
}
