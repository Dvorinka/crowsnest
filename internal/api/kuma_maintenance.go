package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type kumaMaintenanceSpan struct {
	sourceID string
	startsAt time.Time
	endsAt   time.Time
}

type kumaMaintenancePlan struct {
	window          store.MaintenanceWindow
	monitorLinks    []store.MaintenanceWindowMonitorLink
	statusPageLinks []store.MaintenanceWindowStatusPageLink
	monitorComplete bool
	pageComplete    bool
	action          string
}

// importKumaMaintenance imports concrete Kuma maintenance timeslots. Kuma's
// cron and manual strategies are not approximated when no concrete timeslots
// are available. Monitor links suppress alerts; status-page links control
// public display, matching the two distinct Kuma tables.
func importKumaMaintenance(ctx context.Context, st *store.Store, objects *kumaSQLiteObjects, result *KumaImportResult, dryRun bool) error {
	if !objects.MaintenancePresent {
		return nil
	}
	monitorIDs, _, err := kumaMonitorImportIDs(ctx, st, objects.Monitors, result, dryRun)
	if err != nil {
		return err
	}
	statusPageIDs, err := kumaMaintenanceStatusPageIDs(ctx, st, objects, dryRun)
	if err != nil {
		return err
	}
	windows, err := st.ListMaintenanceWindows(ctx)
	if err != nil {
		return err
	}
	monitorLinks, err := st.ListMaintenanceWindowMonitorLinks(ctx, "")
	if err != nil {
		return err
	}
	statusPageLinks, err := st.ListMaintenanceWindowStatusPageLinks(ctx, "")
	if err != nil {
		return err
	}

	windowsBySource := map[string]store.MaintenanceWindow{}
	for _, window := range windows {
		if window.Source != "" && window.SourceID != "" {
			windowsBySource[kumaSourceKey(window.Source, window.SourceID)] = window
		}
	}
	monitorLinksByKey := map[string]store.MaintenanceWindowMonitorLink{}
	for _, link := range monitorLinks {
		monitorLinksByKey[kumaMaintenanceMonitorLinkKey(link.WindowID, link.MonitorID)] = link
	}
	statusPageLinksByKey := map[string]store.MaintenanceWindowStatusPageLink{}
	for _, link := range statusPageLinks {
		statusPageLinksByKey[kumaMaintenanceStatusPageLinkKey(link.WindowID, link.StatusPageID)] = link
	}

	knownMaintenance := map[string]bool{}
	for _, raw := range objects.Maintenance {
		if id := kumaIDString(raw["id"]); id != "" {
			knownMaintenance[id] = true
		}
	}
	sourceComplete := true
	timeslotsByMaintenance := map[string][]map[string]any{}
	for _, raw := range objects.MaintenanceTimeslots {
		maintenanceID := kumaIDString(raw["maintenance_id"])
		if maintenanceID == "" || !knownMaintenance[maintenanceID] {
			sourceComplete = false
			kumaMaintenanceSkip(result, "maintenance_timeslot:"+kumaIDString(raw["id"]), "timeslot references an unknown maintenance row")
			continue
		}
		timeslotsByMaintenance[maintenanceID] = append(timeslotsByMaintenance[maintenanceID], raw)
	}
	monitorLinksByMaintenance := map[string][]map[string]any{}
	for _, raw := range objects.MonitorMaintenance {
		maintenanceID := kumaIDString(raw["maintenance_id"])
		if maintenanceID == "" || !knownMaintenance[maintenanceID] {
			sourceComplete = false
			kumaMaintenanceSkip(result, "monitor_maintenance:"+kumaIDString(raw["id"]), "association references an unknown maintenance row")
			continue
		}
		monitorLinksByMaintenance[maintenanceID] = append(monitorLinksByMaintenance[maintenanceID], raw)
	}
	pageLinksByMaintenance := map[string][]map[string]any{}
	for _, raw := range objects.MaintenanceStatusPages {
		maintenanceID := kumaIDString(raw["maintenance_id"])
		if maintenanceID == "" || !knownMaintenance[maintenanceID] {
			sourceComplete = false
			kumaMaintenanceSkip(result, "maintenance_status_page:"+kumaIDString(raw["id"]), "association references an unknown maintenance row")
			continue
		}
		pageLinksByMaintenance[maintenanceID] = append(pageLinksByMaintenance[maintenanceID], raw)
	}
	if !objects.MaintenanceStatusPagesPresent && len(objects.Maintenance) > 0 {
		result.Warnings = append(result.Warnings, "Kuma maintenance status-page associations are unavailable; imported windows will not be displayed on status pages")
	}

	seenMaintenance := map[string]bool{}
	seenWindowSources := map[string]bool{}
	claimedLegacy := map[string]bool{}
	plans := []kumaMaintenancePlan{}
	for _, raw := range objects.Maintenance {
		maintenanceID := kumaIDString(raw["id"])
		title := strings.TrimSpace(kumaString(raw, "title"))
		name := title
		if name == "" {
			name = "maintenance:" + maintenanceID
		}
		if maintenanceID == "" || title == "" {
			sourceComplete = false
			kumaMaintenanceSkip(result, name, "Kuma maintenance requires an id and title")
			continue
		}
		if seenMaintenance[maintenanceID] {
			sourceComplete = false
			kumaMaintenanceSkip(result, title, "duplicate Kuma maintenance source id")
			continue
		}
		seenMaintenance[maintenanceID] = true
		kumaMaintenanceUnsupportedWarnings(result, title, raw)
		if !objects.MonitorMaintenancePresent {
			sourceComplete = false
			kumaMaintenanceSkip(result, title, "monitor_maintenance table is unavailable; maintenance window was skipped")
			continue
		}
		spans, reason := kumaMaintenanceSpans(raw, timeslotsByMaintenance[maintenanceID])
		if reason != "" || len(spans) == 0 {
			sourceComplete = false
			if reason == "" {
				reason = "maintenance has no concrete timeslot"
			}
			kumaMaintenanceSkip(result, title, reason)
			continue
		}
		active := true
		if raw["active"] != nil {
			active = kumaBool(raw, "active")
		}
		for _, span := range spans {
			plan := kumaMaintenancePlan{
				window: store.MaintenanceWindow{
					Title: title, StartsAt: span.startsAt, EndsAt: span.endsAt,
					Source: kumaImportSource, SourceID: span.sourceID, Active: active,
				},
				monitorComplete: true,
				pageComplete:    objects.MaintenanceStatusPagesPresent,
				action:          "created",
			}
			plan.monitorLinks, plan.monitorComplete = kumaMaintenanceMonitorLinks(span.sourceID, monitorLinksByMaintenance[maintenanceID], monitorIDs, result, title)
			if !plan.monitorComplete {
				sourceComplete = false
			}
			if len(monitorLinksByMaintenance[maintenanceID]) > 0 && len(plan.monitorLinks) == 0 {
				sourceComplete = false
				kumaMaintenanceSkip(result, title, "no monitor associations could be resolved; maintenance window was skipped")
				continue
			}
			if len(plan.monitorLinks) > 0 {
				monitorID := plan.monitorLinks[0].MonitorID
				plan.window.MonitorID = &monitorID
			}
			plan.statusPageLinks, plan.pageComplete = kumaMaintenanceStatusPageLinks(span.sourceID, pageLinksByMaintenance[maintenanceID], statusPageIDs, result, title)
			if !objects.MaintenanceStatusPagesPresent {
				plan.pageComplete = false
			}
			if !plan.pageComplete {
				sourceComplete = false
			}
			if len(plan.monitorLinks) == 0 && len(plan.statusPageLinks) > 0 {
				result.Warnings = append(result.Warnings, fmt.Sprintf("Kuma maintenance %q has status-page links but no monitor links; the existing per-monitor public shape cannot display it", title))
			}

			current, hasSource := windowsBySource[kumaSourceKey(kumaImportSource, span.sourceID)]
			if hasSource {
				plan.window.ID = current.ID
				if kumaMaintenanceWindowEqual(current, plan.window) {
					plan.action = "unchanged"
				} else {
					plan.action = "updated"
				}
			} else if candidate, ok := kumaMaintenanceLegacyCandidate(windows, plan, claimedLegacy); ok {
				plan.window.ID = candidate.ID
				plan.action = "adopted"
				claimedLegacy[candidate.ID] = true
			}
			if plan.action == "unchanged" {
				plan.window = current
			} else if dryRun {
				if plan.window.ID == "" {
					plan.window.ID = "dry-run:maintenance:" + span.sourceID
				}
				result.MaintenanceWindows++
			} else {
				saved, err := st.UpsertImportedMaintenanceWindow(ctx, plan.window)
				if err != nil {
					return fmt.Errorf("import Kuma maintenance %q: %w", title, err)
				}
				plan.window = saved
				result.MaintenanceWindows++
			}
			seenWindowSources[plan.window.SourceID] = true
			windowsBySource[kumaSourceKey(kumaImportSource, plan.window.SourceID)] = plan.window
			if err := saveKumaMaintenanceMonitorLinks(ctx, st, &plan, monitorLinksByKey, dryRun, result); err != nil {
				return err
			}
			if err := saveKumaMaintenanceStatusPageLinks(ctx, st, &plan, statusPageLinksByKey, dryRun, result); err != nil {
				return err
			}
			plans = append(plans, plan)
		}
	}

	if !dryRun && sourceComplete {
		for i := range plans {
			if err := reconcileKumaMaintenanceMonitorLinks(ctx, st, &plans[i], monitorLinks, result); err != nil {
				return err
			}
			if err := reconcileKumaMaintenanceStatusPageLinks(ctx, st, &plans[i], statusPageLinks, result); err != nil {
				return err
			}
		}
		for _, window := range windows {
			if window.Source != kumaImportSource || window.SourceID == "" || seenWindowSources[window.SourceID] {
				continue
			}
			for _, link := range monitorLinks {
				if link.WindowID == window.ID {
					result.MaintenanceAssociationsRemoved++
				}
			}
			for _, link := range statusPageLinks {
				if link.WindowID == window.ID {
					result.MaintenanceStatusPageAssociationsRemoved++
				}
			}
			if err := st.DeleteMaintenanceWindow(ctx, window.ID); err != nil {
				return fmt.Errorf("remove stale Kuma maintenance window: %w", err)
			}
			result.MaintenanceWindowsRemoved++
		}
	}
	return nil
}

func kumaMaintenanceSpans(raw map[string]any, slots []map[string]any) ([]kumaMaintenanceSpan, string) {
	maintenanceID := kumaIDString(raw["id"])
	strategy := kumaString(raw, "strategy")
	if strategy == "" {
		strategy = "single"
	}
	if len(slots) > 0 {
		spans := make([]kumaMaintenanceSpan, 0, len(slots))
		for _, slot := range slots {
			slotID := kumaIDString(slot["id"])
			if slotID == "" {
				return nil, "maintenance timeslot requires an id"
			}
			start, startOK := kumaMaintenanceTime(slot, "start_date")
			end, endOK := kumaMaintenanceTime(slot, "end_date")
			if !startOK || !endOK || !end.After(start) {
				return nil, "maintenance timeslot has an invalid or missing start/end"
			}
			spans = append(spans, kumaMaintenanceSpan{sourceID: maintenanceID + ":" + slotID, startsAt: start, endsAt: end})
		}
		return spans, ""
	}
	if strategy != "single" {
		return nil, fmt.Sprintf("strategy %q has no concrete timeslot; recurrence was not imported", strategy)
	}
	start, startOK := kumaMaintenanceTime(raw, "start_date")
	end, endOK := kumaMaintenanceTime(raw, "end_date")
	if !startOK || !endOK || !end.After(start) {
		return nil, "single maintenance requires valid start_date and end_date values"
	}
	return []kumaMaintenanceSpan{{sourceID: maintenanceID, startsAt: start, endsAt: end}}, ""
}

func kumaMaintenanceTime(raw map[string]any, key string) (time.Time, bool) {
	value, ok := raw[key]
	if !ok || value == nil {
		return time.Time{}, false
	}
	var text string
	switch v := value.(type) {
	case time.Time:
		return v, true
	case string:
		text = strings.TrimSpace(v)
	case []byte:
		text = strings.TrimSpace(string(v))
	default:
		return time.Time{}, false
	}
	if text == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return parsed, true
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02",
	} {
		if parsed, err := time.ParseInLocation(layout, text, time.UTC); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func kumaMaintenanceMonitorLinks(windowSourceID string, rows []map[string]any, monitorIDs map[string]string, result *KumaImportResult, title string) ([]store.MaintenanceWindowMonitorLink, bool) {
	complete := true
	seen := map[string]bool{}
	links := []store.MaintenanceWindowMonitorLink{}
	for _, raw := range rows {
		monitorSourceID := kumaIDString(raw["monitor_id"])
		monitorID := monitorIDs["source:"+monitorSourceID]
		if monitorID == "" {
			complete = false
			kumaMaintenanceSkip(result, title, "monitor_maintenance:"+kumaIDString(raw["id"])+" references an unknown monitor")
			continue
		}
		if seen[monitorID] {
			complete = false
			kumaMaintenanceSkip(result, title, "duplicate monitor association for "+monitorSourceID)
			continue
		}
		seen[monitorID] = true
		linkID := kumaIDString(raw["id"])
		if linkID == "" {
			linkID = monitorSourceID
		}
		links = append(links, store.MaintenanceWindowMonitorLink{
			MonitorID: monitorID, Source: kumaImportSource,
			SourceID: windowSourceID + ":monitor:" + linkID,
		})
	}
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].MonitorID != links[j].MonitorID {
			return links[i].MonitorID < links[j].MonitorID
		}
		return links[i].SourceID < links[j].SourceID
	})
	return links, complete
}

func kumaMaintenanceStatusPageLinks(windowSourceID string, rows []map[string]any, pageIDs map[string]string, result *KumaImportResult, title string) ([]store.MaintenanceWindowStatusPageLink, bool) {
	if len(rows) == 0 {
		return []store.MaintenanceWindowStatusPageLink{}, true
	}
	complete := true
	seen := map[string]bool{}
	links := []store.MaintenanceWindowStatusPageLink{}
	for _, raw := range rows {
		pageSourceID := kumaIDString(raw["status_page_id"])
		pageID := pageIDs[pageSourceID]
		if pageID == "" {
			complete = false
			kumaMaintenanceSkip(result, title, "maintenance_status_page:"+kumaIDString(raw["id"])+" references an unknown status page")
			continue
		}
		if seen[pageID] {
			complete = false
			kumaMaintenanceSkip(result, title, "duplicate status-page association for "+pageSourceID)
			continue
		}
		seen[pageID] = true
		linkID := kumaIDString(raw["id"])
		if linkID == "" {
			linkID = pageSourceID
		}
		links = append(links, store.MaintenanceWindowStatusPageLink{
			StatusPageID: pageID, Source: kumaImportSource,
			SourceID: windowSourceID + ":status-page:" + linkID,
		})
	}
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].StatusPageID != links[j].StatusPageID {
			return links[i].StatusPageID < links[j].StatusPageID
		}
		return links[i].SourceID < links[j].SourceID
	})
	return links, complete
}

func kumaMaintenanceLegacyCandidate(windows []store.MaintenanceWindow, plan kumaMaintenancePlan, claimed map[string]bool) (store.MaintenanceWindow, bool) {
	if len(plan.monitorLinks) != 1 || len(plan.statusPageLinks) != 0 || plan.window.MonitorID == nil || !plan.window.Active {
		return store.MaintenanceWindow{}, false
	}
	for _, candidate := range windows {
		if claimed[candidate.ID] || candidate.Source != "" || candidate.SourceID != "" || !candidate.Active || candidate.DomainID != nil || len(candidate.MonitorIDs) != 0 || len(candidate.StatusPageIDs) != 0 {
			continue
		}
		if candidate.RRule != nil && strings.TrimSpace(*candidate.RRule) != "" {
			continue
		}
		if candidate.Title == plan.window.Title && candidate.StartsAt.Equal(plan.window.StartsAt) && candidate.EndsAt.Equal(plan.window.EndsAt) && equalOptionalString(candidate.MonitorID, plan.window.MonitorID) {
			return candidate, true
		}
	}
	return store.MaintenanceWindow{}, false
}

func kumaMaintenanceWindowEqual(a, b store.MaintenanceWindow) bool {
	return a.Title == b.Title && equalOptionalString(a.DomainID, b.DomainID) && equalOptionalString(a.MonitorID, b.MonitorID) &&
		a.StartsAt.Equal(b.StartsAt) && a.EndsAt.Equal(b.EndsAt) && equalOptionalString(a.RRule, b.RRule) &&
		a.Active == b.Active && a.Source == b.Source && a.SourceID == b.SourceID
}

func saveKumaMaintenanceMonitorLinks(ctx context.Context, st *store.Store, plan *kumaMaintenancePlan, byKey map[string]store.MaintenanceWindowMonitorLink, dryRun bool, result *KumaImportResult) error {
	for _, link := range plan.monitorLinks {
		link.WindowID = plan.window.ID
		key := kumaMaintenanceMonitorLinkKey(link.WindowID, link.MonitorID)
		old, ok := byKey[key]
		if ok {
			link.ID = old.ID
			if kumaMaintenanceMonitorLinkEqual(old, link) {
				if plan.action != "unchanged" {
					result.MaintenanceAssociations++
				}
				continue
			}
		}
		if dryRun {
			result.MaintenanceAssociations++
			continue
		}
		saved, err := st.UpsertMaintenanceWindowMonitorLink(ctx, link)
		if err != nil {
			return fmt.Errorf("import Kuma maintenance monitor association: %w", err)
		}
		byKey[key] = saved
		result.MaintenanceAssociations++
	}
	return nil
}

func reconcileKumaMaintenanceMonitorLinks(ctx context.Context, st *store.Store, plan *kumaMaintenancePlan, existing []store.MaintenanceWindowMonitorLink, result *KumaImportResult) error {
	if !plan.monitorComplete {
		return nil
	}
	desired := map[string]bool{}
	for _, link := range plan.monitorLinks {
		desired[kumaMaintenanceMonitorLinkKey(plan.window.ID, link.MonitorID)] = true
	}
	for _, old := range existing {
		if old.WindowID != plan.window.ID || desired[kumaMaintenanceMonitorLinkKey(old.WindowID, old.MonitorID)] || (old.Source != "" && old.Source != kumaImportSource) {
			continue
		}
		if err := st.DeleteMaintenanceWindowMonitorLink(ctx, old.ID); err != nil {
			return fmt.Errorf("remove stale Kuma maintenance monitor association: %w", err)
		}
		result.MaintenanceAssociationsRemoved++
	}
	return nil
}

func saveKumaMaintenanceStatusPageLinks(ctx context.Context, st *store.Store, plan *kumaMaintenancePlan, byKey map[string]store.MaintenanceWindowStatusPageLink, dryRun bool, result *KumaImportResult) error {
	for _, link := range plan.statusPageLinks {
		link.WindowID = plan.window.ID
		key := kumaMaintenanceStatusPageLinkKey(link.WindowID, link.StatusPageID)
		old, ok := byKey[key]
		if ok {
			link.ID = old.ID
			if kumaMaintenanceStatusPageLinkEqual(old, link) {
				if plan.action != "unchanged" {
					result.MaintenanceStatusPageAssociations++
				}
				continue
			}
		}
		if dryRun {
			result.MaintenanceStatusPageAssociations++
			continue
		}
		saved, err := st.UpsertMaintenanceWindowStatusPageLink(ctx, link)
		if err != nil {
			return fmt.Errorf("import Kuma maintenance status-page association: %w", err)
		}
		byKey[key] = saved
		result.MaintenanceStatusPageAssociations++
	}
	return nil
}

func reconcileKumaMaintenanceStatusPageLinks(ctx context.Context, st *store.Store, plan *kumaMaintenancePlan, existing []store.MaintenanceWindowStatusPageLink, result *KumaImportResult) error {
	if !plan.pageComplete {
		return nil
	}
	desired := map[string]bool{}
	for _, link := range plan.statusPageLinks {
		desired[kumaMaintenanceStatusPageLinkKey(plan.window.ID, link.StatusPageID)] = true
	}
	for _, old := range existing {
		if old.WindowID != plan.window.ID || desired[kumaMaintenanceStatusPageLinkKey(old.WindowID, old.StatusPageID)] || (old.Source != "" && old.Source != kumaImportSource) {
			continue
		}
		if err := st.DeleteMaintenanceWindowStatusPageLink(ctx, old.ID); err != nil {
			return fmt.Errorf("remove stale Kuma maintenance status-page association: %w", err)
		}
		result.MaintenanceStatusPageAssociationsRemoved++
	}
	return nil
}

func kumaMaintenanceMonitorLinkEqual(a, b store.MaintenanceWindowMonitorLink) bool {
	return a.WindowID == b.WindowID && a.MonitorID == b.MonitorID && a.Source == b.Source && a.SourceID == b.SourceID
}

func kumaMaintenanceStatusPageLinkEqual(a, b store.MaintenanceWindowStatusPageLink) bool {
	return a.WindowID == b.WindowID && a.StatusPageID == b.StatusPageID && a.Source == b.Source && a.SourceID == b.SourceID
}

func kumaMaintenanceMonitorLinkKey(windowID, monitorID string) string {
	return windowID + "\x00" + monitorID
}

func kumaMaintenanceStatusPageLinkKey(windowID, statusPageID string) string {
	return windowID + "\x00" + statusPageID
}

func kumaMaintenanceStatusPageIDs(ctx context.Context, st *store.Store, objects *kumaSQLiteObjects, dryRun bool) (map[string]string, error) {
	pages, err := st.ListStatusPages(ctx)
	if err != nil {
		return nil, err
	}
	bySource := map[string]store.StatusPage{}
	bySlug := map[string]store.StatusPage{}
	for _, page := range pages {
		bySlug[page.Slug] = page
		if page.Source != "" && page.SourceID != "" {
			bySource[kumaSourceKey(page.Source, page.SourceID)] = page
		}
	}
	ids := map[string]string{}
	for _, raw := range objects.StatusPages {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			continue
		}
		if page, ok := bySource[kumaSourceKey(kumaImportSource, sourceID)]; ok {
			ids[sourceID] = page.ID
			continue
		}
		if !dryRun {
			continue
		}
		slug := strings.TrimSpace(kumaString(raw, "slug"))
		if slug == "" || strings.TrimSpace(kumaString(raw, "title")) == "" || kumaStatusPageFieldPresent(raw, "password") {
			continue
		}
		if page, ok := bySlug[slug]; ok && page.Source == "" && page.SourceID == "" {
			ids[sourceID] = page.ID
		} else {
			ids[sourceID] = "dry-run:status-page:" + sourceID
		}
	}
	return ids, nil
}

func kumaMaintenanceSkip(result *KumaImportResult, name, reason string) {
	result.Skipped = append(result.Skipped, KumaImportSkipped{Name: name, Reason: reason})
	result.Warnings = append(result.Warnings, "Kuma maintenance "+name+": "+reason)
}

func kumaMaintenanceUnsupportedWarnings(result *KumaImportResult, title string, raw map[string]any) {
	for _, item := range []struct {
		key   string
		label string
	}{
		{key: "description", label: "description"},
		{key: "user_id", label: "user ownership"},
		{key: "start_time", label: "start-time recurrence"},
		{key: "end_time", label: "end-time recurrence"},
		{key: "weekdays", label: "weekday recurrence"},
		{key: "days_of_month", label: "month-day recurrence"},
		{key: "interval_day", label: "interval recurrence"},
		{key: "cron", label: "cron recurrence"},
		{key: "duration", label: "cron duration"},
		{key: "timezone", label: "timezone recurrence"},
		{key: "last_start_date", label: "recurrence runtime state"},
	} {
		if kumaMaintenanceFieldPresent(raw, item.key) {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Kuma maintenance %q: unsupported %s was not imported", title, item.label))
		}
	}
}

func kumaMaintenanceFieldPresent(raw map[string]any, key string) bool {
	value, ok := raw[key]
	if !ok || value == nil {
		return false
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v) != ""
	case []byte:
		return strings.TrimSpace(string(v)) != ""
	case bool:
		return v
	case int:
		return v != 0
	case int64:
		return v != 0
	case float64:
		return v != 0
	default:
		return true
	}
}
