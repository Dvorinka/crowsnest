package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// importKumaTagsGroups imports Kuma's tag/group definitions and their monitor
// associations after the monitor slice has established monitor identities.
func importKumaTagsGroups(ctx context.Context, st *store.Store, objects *kumaSQLiteObjects, result *KumaImportResult, dryRun bool) error {
	monitorIDs, activeMonitors, err := kumaMonitorImportIDs(ctx, st, objects.Monitors, result, dryRun)
	if err != nil {
		return err
	}

	tagIDs := map[string]string{}
	if objects.TagsPresent {
		tagIDs, err = importKumaTagDefinitions(ctx, st, objects.Tags, dryRun, result)
		if err != nil {
			return err
		}
	}
	groupIDs := map[string]string{}
	if objects.GroupsPresent {
		groupIDs, err = importKumaGroupDefinitions(ctx, st, objects.Groups, dryRun, result)
		if err != nil {
			return err
		}
	}

	tagLinksMatched := map[int64]bool{}
	tagLinksComplete := false
	if objects.MonitorTagsPresent {
		before := len(result.Skipped)
		tagLinksMatched, err = importKumaMonitorTagLinks(ctx, st, objects.MonitorTags, monitorIDs, tagIDs, dryRun, result)
		if err != nil {
			return err
		}
		tagLinksComplete = len(result.Skipped) == before
	}
	groupLinksMatched := map[int64]bool{}
	groupLinksComplete := false
	if objects.MonitorGroupsPresent {
		before := len(result.Skipped)
		groupLinksMatched, err = importKumaMonitorGroupLinks(ctx, st, objects.MonitorGroups, monitorIDs, groupIDs, dryRun, result)
		if err != nil {
			return err
		}
		groupLinksComplete = len(result.Skipped) == before
	}

	if dryRun {
		return nil
	}
	if objects.TagsPresent && objects.MonitorTagsPresent && tagLinksComplete {
		links, err := st.ListMonitorTagLinks(ctx)
		if err != nil {
			return err
		}
		for _, link := range links {
			if !activeMonitors[link.MonitorID] || tagLinksMatched[link.ID] || (link.Source != "" && link.Source != kumaImportSource) {
				continue
			}
			if err := st.DeleteMonitorTagLink(ctx, link.ID); err != nil {
				return err
			}
			result.AssociationsRemoved++
		}
	}
	if objects.GroupsPresent && objects.MonitorGroupsPresent && groupLinksComplete && !objects.StatusPagesPresent {
		links, err := st.ListMonitorGroupLinks(ctx)
		if err != nil {
			return err
		}
		for _, link := range links {
			if !activeMonitors[link.MonitorID] || groupLinksMatched[link.ID] || (link.Source != "" && link.Source != kumaImportSource) {
				continue
			}
			if err := st.DeleteMonitorGroupLink(ctx, link.ID); err != nil {
				return err
			}
			result.AssociationsRemoved++
		}
	}
	return nil
}

// kumaMonitorImportIDs resolves source ids after both real and dry-run monitor
// imports. Dry-run creations use synthetic ids only inside the plan; no store
// row is created for them.
func kumaMonitorImportIDs(ctx context.Context, st *store.Store, rawMonitors []map[string]any, result *KumaImportResult, dryRun bool) (map[string]string, map[string]bool, error) {
	imported := result.Imported
	existing, err := st.ListMonitors(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids := map[string]string{}
	active := map[string]bool{}
	importedSources := map[string]bool{}
	for _, monitor := range existing {
		if monitor.Source == kumaImportSource && monitor.SourceID != "" {
			ids["source:"+monitor.SourceID] = monitor.ID
		}
	}
	for _, item := range imported {
		if item.Monitor.SourceID == "" {
			continue
		}
		importedSources[item.Monitor.SourceID] = true
		monitorID := item.Monitor.ID
		if monitorID == "" && dryRun {
			monitorID = "dry-run:monitor:" + item.Monitor.SourceID
		}
		ids["source:"+item.Monitor.SourceID] = monitorID
	}
	for _, raw := range rawMonitors {
		src := mapKumaMonitor(raw)
		if src.Reason != "" {
			continue
		}
		if sourceID := kumaSourceID(raw); sourceID != "" {
			if monitorID := ids["source:"+sourceID]; monitorID != "" {
				if !importedSources[sourceID] && kumaMonitorImportFailed(result.Skipped, src.Name) {
					continue
				}
				active[monitorID] = true
			}
			continue
		}
		// Rows without a source id retain the old name+target behavior. Only
		// rows accepted by this import are eligible for association planning.
		key := kumaMonitorKey(src.Monitor.Name, src.Monitor.Target)
		for _, item := range imported {
			if item.Monitor.SourceID != "" || kumaMonitorKey(item.Monitor.Name, item.Monitor.Target) != key {
				continue
			}
			monitorID := item.Monitor.ID
			if monitorID == "" && dryRun {
				monitorID = "dry-run:monitor:name:" + key
			}
			ids["name:"+key] = monitorID
			active[monitorID] = true
		}
	}
	return ids, active, nil
}

func kumaMonitorImportFailed(skipped []KumaImportSkipped, name string) bool {
	for _, item := range skipped {
		if item.Name != name || item.Reason == "a monitor with this source id already exists" {
			continue
		}
		switch item.Reason {
		case "database error", "a monitor with this name and target already exists", "could not generate a push token":
			return true
		}
	}
	return false
}

func importKumaTagDefinitions(ctx context.Context, st *store.Store, rows []map[string]any, dryRun bool, result *KumaImportResult) (map[string]string, error) {
	existing, err := st.ListMonitorTags(ctx)
	if err != nil {
		return nil, err
	}
	bySource := map[string]store.MonitorTag{}
	byName := map[string]store.MonitorTag{}
	for _, tag := range existing {
		if tag.Source != "" && tag.SourceID != "" {
			bySource[kumaSourceKey(tag.Source, tag.SourceID)] = tag
		}
		byName[strings.ToLower(tag.Name)] = tag
	}
	ids := map[string]string{}
	for _, raw := range rows {
		sourceID := kumaIDString(raw["id"])
		name := kumaString(raw, "name")
		if sourceID == "" || name == "" {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: name, Reason: "Kuma tag requires an id and name"})
			continue
		}
		desired := store.MonitorTag{Source: kumaImportSource, SourceID: sourceID, Name: name, Color: kumaString(raw, "color")}
		action := "created"
		current, found := bySource[kumaSourceKey(kumaImportSource, sourceID)]
		if found {
			desired.ID = current.ID
			if kumaMonitorTagEqual(current, desired) {
				ids[sourceID] = current.ID
				continue
			}
			action = "updated"
		} else if candidate, ok := byName[strings.ToLower(name)]; ok {
			if candidate.SourceID != "" || (candidate.Source != "" && candidate.Source != kumaImportSource) {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: name, Reason: "a tag with this name already exists"})
				continue
			}
			desired.ID = candidate.ID
			action = "adopted"
		}
		if dryRun {
			if desired.ID == "" {
				desired.ID = "dry-run:tag:" + sourceID
			}
			ids[sourceID] = desired.ID
			bySource[kumaSourceKey(kumaImportSource, sourceID)] = desired
			byName[strings.ToLower(name)] = desired
			result.Tags++
			continue
		}
		var saved store.MonitorTag
		if action == "created" {
			saved, err = st.CreateMonitorTag(ctx, desired)
		} else {
			saved, err = st.UpdateMonitorTag(ctx, desired)
		}
		if err != nil {
			return nil, fmt.Errorf("import Kuma tag %q: %w", name, err)
		}
		ids[sourceID] = saved.ID
		bySource[kumaSourceKey(kumaImportSource, sourceID)] = saved
		byName[strings.ToLower(name)] = saved
		result.Tags++
	}
	return ids, nil
}

func kumaMonitorTagEqual(a, b store.MonitorTag) bool {
	return a.Source == b.Source && a.SourceID == b.SourceID && a.Name == b.Name && a.Color == b.Color
}

func importKumaGroupDefinitions(ctx context.Context, st *store.Store, rows []map[string]any, dryRun bool, result *KumaImportResult) (map[string]string, error) {
	existing, err := st.ListMonitorGroups(ctx)
	if err != nil {
		return nil, err
	}
	bySource := map[string]store.MonitorGroup{}
	byName := map[string]store.MonitorGroup{}
	for _, group := range existing {
		if group.Source != "" && group.SourceID != "" {
			bySource[kumaSourceKey(group.Source, group.SourceID)] = group
		}
		byName[strings.ToLower(group.Name)] = group
	}
	ids := map[string]string{}
	for _, raw := range rows {
		sourceID := kumaIDString(raw["id"])
		name := kumaString(raw, "name")
		if sourceID == "" || name == "" {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: name, Reason: "Kuma group requires an id and name"})
			continue
		}
		active := true
		if raw["active"] != nil {
			active = kumaBool(raw, "active")
		}
		weight := 1000
		if raw["weight"] != nil {
			weight = kumaInt(raw, "weight")
		}
		desired := store.MonitorGroup{Source: kumaImportSource, SourceID: sourceID, Name: name, Public: kumaBool(raw, "public"), Active: active, Weight: weight}
		action := "created"
		current, found := bySource[kumaSourceKey(kumaImportSource, sourceID)]
		if found {
			desired.ID = current.ID
			// Status-page membership is reconciled by the status-page slice.
			// A tags/groups re-import must not erase it, especially when an
			// older SQLite file does not contain status_page_id.
			desired.StatusPageID = current.StatusPageID
			if kumaMonitorGroupEqual(current, desired) {
				ids[sourceID] = current.ID
				continue
			}
			action = "updated"
		} else if candidate, ok := byName[strings.ToLower(name)]; ok {
			if candidate.SourceID != "" || (candidate.Source != "" && candidate.Source != kumaImportSource) {
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: name, Reason: "a group with this name already exists"})
				continue
			}
			desired.ID = candidate.ID
			desired.StatusPageID = candidate.StatusPageID
			action = "adopted"
		}
		if dryRun {
			if desired.ID == "" {
				desired.ID = "dry-run:group:" + sourceID
			}
			ids[sourceID] = desired.ID
			bySource[kumaSourceKey(kumaImportSource, sourceID)] = desired
			byName[strings.ToLower(name)] = desired
			result.Groups++
			continue
		}
		var saved store.MonitorGroup
		if action == "created" {
			saved, err = st.CreateMonitorGroup(ctx, desired)
		} else {
			saved, err = st.UpdateMonitorGroup(ctx, desired)
		}
		if err != nil {
			return nil, fmt.Errorf("import Kuma group %q: %w", name, err)
		}
		ids[sourceID] = saved.ID
		bySource[kumaSourceKey(kumaImportSource, sourceID)] = saved
		byName[strings.ToLower(name)] = saved
		result.Groups++
	}
	return ids, nil
}

func kumaMonitorGroupEqual(a, b store.MonitorGroup) bool {
	return a.Source == b.Source && a.SourceID == b.SourceID && a.Name == b.Name && a.Public == b.Public && a.Active == b.Active && a.Weight == b.Weight && equalOptionalString(a.StatusPageID, b.StatusPageID)
}

func importKumaMonitorTagLinks(ctx context.Context, st *store.Store, rows []map[string]any, monitorIDs, tagIDs map[string]string, dryRun bool, result *KumaImportResult) (map[int64]bool, error) {
	existing, err := st.ListMonitorTagLinks(ctx)
	if err != nil {
		return nil, err
	}
	bySource := map[string]store.MonitorTagLink{}
	byKey := map[string]store.MonitorTagLink{}
	for _, link := range existing {
		if link.Source != "" && link.SourceID != "" {
			bySource[kumaSourceKey(link.Source, link.SourceID)] = link
		}
		byKey[kumaTagLinkKey(link.MonitorID, link.TagID, link.Value)] = link
	}
	matched := map[int64]bool{}
	for _, raw := range rows {
		monitorSourceID := kumaIDString(raw["monitor_id"])
		tagSourceID := kumaIDString(raw["tag_id"])
		monitorID := monitorIDs["source:"+monitorSourceID]
		tagID := tagIDs[tagSourceID]
		if monitorID == "" || tagID == "" {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: "monitor_tag:" + kumaIDString(raw["id"]), Reason: "monitor or tag was not imported"})
			continue
		}
		value := kumaString(raw, "value")
		if value == "" {
			value = kumaIDString(raw["value"])
		}
		desired := store.MonitorTagLink{MonitorID: monitorID, TagID: tagID, Value: value, Source: kumaImportSource, SourceID: kumaIDString(raw["id"])}
		key := kumaTagLinkKey(monitorID, tagID, value)
		current, found := byKey[key]
		if sourceID := desired.SourceID; sourceID != "" {
			if candidate, ok := bySource[kumaSourceKey(kumaImportSource, sourceID)]; ok {
				if other, ok := byKey[key]; ok && other.ID != candidate.ID {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: "monitor_tag:" + sourceID, Reason: "tag association conflicts with an existing row"})
					continue
				}
				current, found = candidate, true
			}
		}
		action := "created"
		if found {
			desired.ID = current.ID
			matched[current.ID] = true
			if kumaMonitorTagLinkEqual(current, desired) {
				continue
			}
			action = "updated"
		}
		saved := desired
		if !dryRun {
			if action == "created" {
				saved, err = st.UpsertMonitorTagLink(ctx, desired)
			} else {
				saved, err = st.UpdateMonitorTagLink(ctx, desired)
			}
			if err != nil {
				return nil, fmt.Errorf("import Kuma monitor tag association: %w", err)
			}
		}
		if !dryRun && saved.ID != 0 {
			matched[saved.ID] = true
		}
		byKey[key] = saved
		if saved.SourceID != "" {
			bySource[kumaSourceKey(saved.Source, saved.SourceID)] = saved
		}
		result.Associations++
	}
	return matched, nil
}

func kumaTagLinkKey(monitorID, tagID, value string) string {
	return monitorID + "\x00" + tagID + "\x00" + value
}

func kumaMonitorTagLinkEqual(a, b store.MonitorTagLink) bool {
	return a.MonitorID == b.MonitorID && a.TagID == b.TagID && a.Value == b.Value && a.Source == b.Source && a.SourceID == b.SourceID
}

func importKumaMonitorGroupLinks(ctx context.Context, st *store.Store, rows []map[string]any, monitorIDs, groupIDs map[string]string, dryRun bool, result *KumaImportResult) (map[int64]bool, error) {
	existing, err := st.ListMonitorGroupLinks(ctx)
	if err != nil {
		return nil, err
	}
	bySource := map[string]store.MonitorGroupLink{}
	byKey := map[string]store.MonitorGroupLink{}
	for _, link := range existing {
		if link.Source != "" && link.SourceID != "" {
			bySource[kumaSourceKey(link.Source, link.SourceID)] = link
		}
		byKey[link.MonitorID+"\x00"+link.GroupID] = link
	}
	matched := map[int64]bool{}
	for _, raw := range rows {
		monitorSourceID := kumaIDString(raw["monitor_id"])
		groupSourceID := kumaIDString(raw["group_id"])
		monitorID := monitorIDs["source:"+monitorSourceID]
		groupID := groupIDs[groupSourceID]
		if monitorID == "" || groupID == "" {
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: "monitor_group:" + kumaIDString(raw["id"]), Reason: "monitor or group was not imported"})
			continue
		}
		weight := 1000
		if raw["weight"] != nil {
			weight = kumaInt(raw, "weight")
		}
		desired := store.MonitorGroupLink{MonitorID: monitorID, GroupID: groupID, Weight: weight, SendURL: kumaBool(raw, "send_url"), CustomURL: kumaString(raw, "custom_url"), Source: kumaImportSource, SourceID: kumaIDString(raw["id"])}
		key := monitorID + "\x00" + groupID
		current, found := byKey[key]
		if sourceID := desired.SourceID; sourceID != "" {
			if candidate, ok := bySource[kumaSourceKey(kumaImportSource, sourceID)]; ok {
				if other, ok := byKey[key]; ok && other.ID != candidate.ID {
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: "monitor_group:" + sourceID, Reason: "group association conflicts with an existing row"})
					continue
				}
				current, found = candidate, true
			}
		}
		action := "created"
		if found {
			desired.ID = current.ID
			matched[current.ID] = true
			if raw["custom_url"] == nil {
				// custom_url was added to Kuma after the original schema. An
				// older SQLite file must not clear a value from a prior import.
				desired.CustomURL = current.CustomURL
			}
			if kumaMonitorGroupLinkEqual(current, desired) {
				continue
			}
			action = "updated"
		}
		saved := desired
		if !dryRun {
			if action == "created" {
				saved, err = st.UpsertMonitorGroupLink(ctx, desired)
			} else {
				saved, err = st.UpdateMonitorGroupLink(ctx, desired)
			}
			if err != nil {
				return nil, fmt.Errorf("import Kuma monitor group association: %w", err)
			}
		}
		if !dryRun && saved.ID != 0 {
			matched[saved.ID] = true
		}
		byKey[key] = saved
		if saved.SourceID != "" {
			bySource[kumaSourceKey(saved.Source, saved.SourceID)] = saved
		}
		result.Associations++
	}
	return matched, nil
}

func kumaMonitorGroupLinkEqual(a, b store.MonitorGroupLink) bool {
	return a.MonitorID == b.MonitorID && a.GroupID == b.GroupID && a.Weight == b.Weight && a.SendURL == b.SendURL && a.CustomURL == b.CustomURL && a.Source == b.Source && a.SourceID == b.SourceID
}
