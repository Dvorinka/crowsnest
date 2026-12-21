package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// importKumaHeartbeat imports final Kuma heartbeat states into the existing
// check-result and daily-rollup model. PENDING and MAINTENANCE are transient or
// maintenance states, not check outcomes, so they are reported rather than
// approximated as up or down.
func importKumaHeartbeat(ctx context.Context, st *store.Store, objects *kumaSQLiteObjects, result *KumaImportResult, dryRun bool) error {
	if !objects.HeartbeatsPresent {
		return nil
	}
	monitorIDs, _, err := kumaMonitorImportIDs(ctx, st, objects.Monitors, result, dryRun)
	if err != nil {
		return err
	}
	imports, err := st.ListCheckResultImports(ctx)
	if err != nil {
		return err
	}
	existing := map[string]string{}
	ambiguous := map[string]bool{}
	for _, item := range imports {
		key := kumaSourceKey(item.Source, item.SourceID)
		if previous, ok := existing[key]; ok && previous != item.MonitorID {
			ambiguous[key] = true
		}
		existing[key] = item.MonitorID
	}

	rows := append([]map[string]any(nil), objects.Heartbeats...)
	sort.SliceStable(rows, func(i, j int) bool {
		return kumaHeartbeatLess(rows[i], rows[j])
	})
	seen := map[string]bool{}
	for _, raw := range rows {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			kumaHeartbeatSkip(result, "", "heartbeat requires an id")
			continue
		}
		if seen[sourceID] {
			kumaHeartbeatSkip(result, sourceID, "duplicate Kuma heartbeat source id")
			continue
		}
		seen[sourceID] = true

		status, code, reason := kumaHeartbeatStatus(raw)
		if reason != "" {
			kumaHeartbeatSkip(result, sourceID, reason)
			continue
		}
		createdAt, ok := kumaMaintenanceTime(raw, "time")
		if !ok {
			kumaHeartbeatSkip(result, sourceID, "heartbeat requires a valid time")
			continue
		}
		monitorSourceID := kumaIDString(raw["monitor_id"])
		monitorID := monitorIDs["source:"+monitorSourceID]
		if monitorID == "" {
			kumaHeartbeatSkip(result, sourceID, "heartbeat references an unknown or unsupported monitor")
			continue
		}

		key := kumaSourceKey(kumaImportSource, sourceID)
		if ambiguous[key] {
			kumaHeartbeatSkip(result, sourceID, "source id has conflicting monitor provenance")
			continue
		}
		if previous, ok := existing[key]; ok {
			if previous != monitorID {
				kumaHeartbeatSkip(result, sourceID, "source id already belongs to another monitor")
			}
			continue
		}

		details, warnings, err := kumaHeartbeatDetails(raw, sourceID, status, code)
		if err != nil {
			return fmt.Errorf("encode Kuma heartbeat %s: %w", sourceID, err)
		}
		result.Warnings = append(result.Warnings, warnings...)
		var latency *int
		if raw["ping"] != nil {
			if value, valid := kumaHeartbeatInteger(raw, "ping"); valid {
				latency = &value
			} else {
				result.Warnings = append(result.Warnings, "Kuma heartbeat "+sourceID+": invalid ping was not imported")
			}
		}
		var message *string
		if status == "down" {
			if text := kumaString(raw, "msg"); text != "" {
				message = &text
			}
		}
		item := store.CheckResult{
			MonitorID: monitorID, Status: status, LatencyMS: latency, Error: message,
			Details: details, CreatedAt: createdAt, Source: kumaImportSource, SourceID: sourceID,
		}
		if dryRun {
			result.HeartbeatResults++
			existing[key] = monitorID
			continue
		}
		saved, inserted, err := st.ImportCheckResult(ctx, item)
		if err != nil {
			return fmt.Errorf("import Kuma heartbeat %s: %w", sourceID, err)
		}
		if inserted {
			result.HeartbeatResults++
			existing[key] = monitorID
			continue
		}
		if saved.MonitorID != "" {
			existing[key] = saved.MonitorID
			if saved.MonitorID != monitorID {
				kumaHeartbeatSkip(result, sourceID, "source id already belongs to another monitor")
			}
		} else {
			existing[key] = monitorID
		}
	}
	return nil
}

// kumaHeartbeatStatus maps only final states with an existing check-result
// equivalent. The numeric code is retained in internal details for auditing.
func kumaHeartbeatStatus(raw map[string]any) (string, int, string) {
	text := kumaIDString(raw["status"])
	if text == "" {
		return "", 0, "heartbeat has a missing or invalid status"
	}
	code, err := strconv.Atoi(text)
	if err != nil {
		return "", 0, "heartbeat has a missing or invalid status"
	}
	switch code {
	case 0:
		return "down", code, ""
	case 1:
		return "up", code, ""
	case 2:
		return "", code, "status 2 (pending) has no crowsnest check-result equivalent"
	case 3:
		return "", code, "status 3 (maintenance) is represented by maintenance windows, not a check result"
	default:
		return "", code, fmt.Sprintf("status %d has no crowsnest check-result equivalent", code)
	}
}

// kumaHeartbeatInteger decodes SQLite integer values without turning a missing
// or malformed value into a zero latency/count.
func kumaHeartbeatInteger(raw map[string]any, key string) (int, bool) {
	value, ok := raw[key]
	if !ok || value == nil {
		return 0, false
	}
	text := kumaIDString(value)
	if text == "" {
		return 0, false
	}
	number, err := strconv.Atoi(text)
	if err != nil || number < 0 {
		return 0, false
	}
	return number, true
}

func kumaHeartbeatDetails(raw map[string]any, sourceID, status string, code int) (json.RawMessage, []string, error) {
	details := map[string]any{"kumaStatus": code}
	warnings := []string{}
	if _, ok := raw["important"]; ok {
		details["kumaImportant"] = kumaBool(raw, "important")
	}
	for _, item := range []struct {
		key   string
		label string
	}{
		{key: "duration", label: "kumaDuration"},
		{key: "down_count", label: "kumaDownCount"},
		{key: "retries", label: "kumaRetries"},
	} {
		if raw[item.key] == nil {
			continue
		}
		if value, ok := kumaHeartbeatInteger(raw, item.key); ok {
			details[item.label] = value
		} else {
			warnings = append(warnings, "Kuma heartbeat "+sourceID+": invalid "+item.key+" was not imported")
		}
	}
	if status == "up" && kumaString(raw, "msg") != "" {
		warnings = append(warnings, "Kuma heartbeat "+sourceID+": up-sample message was not imported because crowsnest has no equivalent field")
	}
	if kumaString(raw, "response") != "" {
		warnings = append(warnings, "Kuma heartbeat "+sourceID+": response payload was not imported because it has no safe crowsnest equivalent")
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return nil, nil, err
	}
	return encoded, warnings, nil
}

func kumaHeartbeatLess(a, b map[string]any) bool {
	aTime, aOK := kumaMaintenanceTime(a, "time")
	bTime, bOK := kumaMaintenanceTime(b, "time")
	if aOK != bOK {
		return aOK
	}
	if aOK && !aTime.Equal(bTime) {
		return aTime.Before(bTime)
	}
	aID, bID := kumaIDString(a["id"]), kumaIDString(b["id"])
	aNumber, aErr := strconv.Atoi(aID)
	bNumber, bErr := strconv.Atoi(bID)
	if aErr == nil && bErr == nil && aNumber != bNumber {
		return aNumber < bNumber
	}
	return aID < bID
}

func kumaHeartbeatSkip(result *KumaImportResult, sourceID, reason string) {
	name := "heartbeat"
	if sourceID != "" {
		name += ":" + sourceID
	}
	result.Skipped = append(result.Skipped, KumaImportSkipped{Name: name, Reason: reason})
	result.Warnings = append(result.Warnings, "Kuma "+name+": "+reason)
}
