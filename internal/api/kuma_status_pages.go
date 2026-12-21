package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

type kumaStatusPageGroupJSON struct {
	Name       string   `json:"name"`
	MonitorIDs []string `json:"monitorIds"`
}

type kumaStatusPageGroupPlan struct {
	Group store.MonitorGroup
	Links []store.MonitorGroupLink
}

// importKumaStatusPages imports the public page projection while retaining
// Kuma's private/inactive groups and link metadata in the shared monitor group
// tables. The HTTP response shape remains the existing status-page shape.
func importKumaStatusPages(ctx context.Context, st *store.Store, objects *kumaSQLiteObjects, result *KumaImportResult, dryRun bool) error {
	if !objects.StatusPagesPresent {
		return nil
	}
	monitorIDs, activeMonitors, err := kumaMonitorImportIDs(ctx, st, objects.Monitors, result, dryRun)
	if err != nil {
		return err
	}
	pages, err := st.ListStatusPages(ctx)
	if err != nil {
		return err
	}
	groups, err := st.ListMonitorGroups(ctx)
	if err != nil {
		return err
	}
	links, err := st.ListMonitorGroupLinks(ctx)
	if err != nil {
		return err
	}

	pagesBySource := map[string]store.StatusPage{}
	pagesBySlug := map[string]store.StatusPage{}
	for _, page := range pages {
		pagesBySlug[page.Slug] = page
		if page.Source != "" && page.SourceID != "" {
			pagesBySource[kumaSourceKey(page.Source, page.SourceID)] = page
		}
	}
	groupsBySource := map[string]store.MonitorGroup{}
	for _, group := range groups {
		if group.Source == kumaImportSource && group.SourceID != "" {
			groupsBySource[group.SourceID] = group
		}
	}
	// Dry-run creations need stable synthetic identities for the same planning
	// path used by real imports. They are never written to the store.
	for _, raw := range objects.Groups {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			continue
		}
		if _, ok := groupsBySource[sourceID]; !ok && dryRun {
			groupsBySource[sourceID] = kumaStatusPageGroupFromRaw(raw, store.MonitorGroup{ID: "dry-run:group:" + sourceID})
		}
	}

	linksByKey := map[string]store.MonitorGroupLink{}
	for _, link := range links {
		linksByKey[kumaStatusPageLinkKey(link.GroupID, link.MonitorID)] = link
	}
	rawGroups := map[string]map[string]any{}
	for _, raw := range objects.Groups {
		if sourceID := kumaIDString(raw["id"]); sourceID != "" {
			rawGroups[sourceID] = raw
		}
	}
	rawLinksByGroup := map[string][]map[string]any{}
	for _, raw := range objects.MonitorGroups {
		if sourceID := kumaIDString(raw["group_id"]); sourceID != "" {
			rawLinksByGroup[sourceID] = append(rawLinksByGroup[sourceID], raw)
		}
	}

	desiredGroupPage := map[string]string{}
	allDesiredLinkKeys := map[string]bool{}
	allLinksComplete := objects.GroupsPresent && objects.MonitorGroupsPresent
	for _, raw := range objects.MonitorGroups {
		if kumaIDString(raw["group_id"]) == "" {
			allLinksComplete = false
		}
	}
	for groupSourceID, rawLinks := range rawLinksByGroup {
		group, groupOK := groupsBySource[groupSourceID]
		_, groupInSource := rawGroups[groupSourceID]
		if !groupOK || !groupInSource || group.Name == "" {
			allLinksComplete = false
			continue
		}
		for _, rawLink := range rawLinks {
			monitorID := monitorIDs["source:"+kumaIDString(rawLink["monitor_id"])]
			if monitorID == "" {
				allLinksComplete = false
				continue
			}
			allDesiredLinkKeys[kumaStatusPageLinkKey(group.ID, monitorID)] = true
		}
	}
	completePages := map[string]bool{}
	seenPages := map[string]bool{}
	for _, raw := range objects.StatusPages {
		sourceID := kumaIDString(raw["id"])
		slug := strings.TrimSpace(kumaString(raw, "slug"))
		title := strings.TrimSpace(kumaString(raw, "title"))
		name := slug
		if name == "" {
			name = "status_page:" + sourceID
		}
		if sourceID == "" || slug == "" || title == "" {
			kumaStatusPageSkip(result, name, "Kuma status page requires an id, slug, and title")
			continue
		}
		if seenPages[sourceID] {
			kumaStatusPageSkip(result, slug, "duplicate Kuma status page source id")
			continue
		}
		seenPages[sourceID] = true
		if !validate.StatusSlug(slug) {
			kumaStatusPageSkip(result, slug, "slug is not valid for Crowsnest")
			continue
		}
		if utf8.RuneCountInString(title) > 160 {
			kumaStatusPageSkip(result, slug, "title exceeds the Crowsnest status-page limit")
			continue
		}
		if kumaStatusPageFieldPresent(raw, "password") {
			kumaStatusPageSkip(result, slug, "password protection is unsupported; page was skipped and its credential value was not printed")
			continue
		}
		kumaStatusPageUnsupportedWarnings(result, slug, raw)
		published := true
		if raw["published"] != nil {
			published = kumaBool(raw, "published")
		}

		pageGroups := []kumaStatusPageGroupPlan{}
		complete := objects.GroupsPresent && objects.MonitorGroupsPresent
		for groupSourceID, rawGroup := range rawGroups {
			if kumaIDString(rawGroup["status_page_id"]) != sourceID {
				continue
			}
			currentGroup, ok := groupsBySource[groupSourceID]
			if !ok {
				kumaStatusPageSkip(result, slug, "Kuma group "+groupSourceID+" was not imported")
				complete = false
				continue
			}
			desiredGroup := kumaStatusPageGroupFromRaw(rawGroup, currentGroup)
			if desiredGroup.Name == "" {
				kumaStatusPageSkip(result, slug, "Kuma group "+groupSourceID+" requires a name")
				complete = false
				continue
			}
			desiredLinks := []store.MonitorGroupLink{}
			for _, rawLink := range rawLinksByGroup[groupSourceID] {
				monitorSourceID := kumaIDString(rawLink["monitor_id"])
				monitorID := monitorIDs["source:"+monitorSourceID]
				if monitorID == "" {
					kumaStatusPageSkip(result, slug, "monitor_group:"+kumaIDString(rawLink["id"])+" references a monitor that was not imported")
					complete = false
					continue
				}
				desiredLink := store.MonitorGroupLink{
					MonitorID: monitorID,
					GroupID:   desiredGroup.ID,
					Weight:    1000,
					SendURL:   kumaBool(rawLink, "send_url"),
					CustomURL: kumaString(rawLink, "custom_url"),
					Source:    kumaImportSource,
					SourceID:  kumaIDString(rawLink["id"]),
				}
				if rawLink["weight"] != nil {
					desiredLink.Weight = kumaInt(rawLink, "weight")
				}
				key := kumaStatusPageLinkKey(desiredGroup.ID, monitorID)
				if old, ok := linksByKey[key]; ok {
					desiredLink.ID = old.ID
					if rawLink["custom_url"] == nil {
						desiredLink.CustomURL = old.CustomURL
					}
				}
				desiredLinks = append(desiredLinks, desiredLink)
			}
			sort.SliceStable(desiredLinks, func(i, j int) bool {
				if desiredLinks[i].Weight != desiredLinks[j].Weight {
					return desiredLinks[i].Weight < desiredLinks[j].Weight
				}
				if desiredLinks[i].MonitorID != desiredLinks[j].MonitorID {
					return desiredLinks[i].MonitorID < desiredLinks[j].MonitorID
				}
				return desiredLinks[i].SourceID < desiredLinks[j].SourceID
			})
			pageGroups = append(pageGroups, kumaStatusPageGroupPlan{Group: desiredGroup, Links: desiredLinks})
		}
		sort.SliceStable(pageGroups, func(i, j int) bool {
			if pageGroups[i].Group.Weight != pageGroups[j].Group.Weight {
				return pageGroups[i].Group.Weight < pageGroups[j].Group.Weight
			}
			if pageGroups[i].Group.Name != pageGroups[j].Group.Name {
				return pageGroups[i].Group.Name < pageGroups[j].Group.Name
			}
			return pageGroups[i].Group.SourceID < pageGroups[j].Group.SourceID
		})
		projection := make([]kumaStatusPageGroupJSON, 0, len(pageGroups))
		for _, plan := range pageGroups {
			if !plan.Group.Public || !plan.Group.Active {
				continue
			}
			monitorIDsForGroup := make([]string, 0, len(plan.Links))
			seenMonitors := map[string]bool{}
			for _, link := range plan.Links {
				if seenMonitors[link.MonitorID] {
					continue
				}
				seenMonitors[link.MonitorID] = true
				monitorIDsForGroup = append(monitorIDsForGroup, link.MonitorID)
			}
			projection = append(projection, kumaStatusPageGroupJSON{Name: plan.Group.Name, MonitorIDs: monitorIDsForGroup})
		}
		rawProjection, err := json.Marshal(projection)
		if err != nil {
			return fmt.Errorf("encode Kuma status page %s: %w", slug, err)
		}
		desiredPage := store.StatusPage{
			Slug: slug, Title: title, Groups: rawProjection,
			Source: kumaImportSource, SourceID: sourceID, Published: published,
		}
		currentBySource, hasSource := pagesBySource[kumaSourceKey(kumaImportSource, sourceID)]
		currentBySlug, hasSlug := pagesBySlug[slug]
		action := "created"
		conflict := ""
		switch {
		case hasSource:
			if hasSlug && currentBySlug.ID != currentBySource.ID {
				conflict = "slug belongs to a different status page"
			}
			desiredPage.ID = currentBySource.ID
			action = "updated"
		case hasSlug:
			if currentBySlug.Source != "" || currentBySlug.SourceID != "" {
				conflict = "slug belongs to an imported page with a different source id"
			} else if currentBySlug.Title != title || currentBySlug.Published != published || !kumaJSONEqual(currentBySlug.Groups, rawProjection) {
				// A pre-existing user-managed page is adopted only when its
				// complete public semantics already match. Otherwise the
				// operator's page wins and the import records a conflict.
				conflict = "a different user-managed status page already uses this slug"
			} else {
				desiredPage.ID = currentBySlug.ID
				action = "adopted"
			}
		}
		if conflict != "" {
			kumaStatusPageSkip(result, slug, conflict)
			continue
		}
		if hasSource && currentBySource.Slug == slug && currentBySource.Title == title && currentBySource.Published == published && kumaJSONEqual(currentBySource.Groups, rawProjection) {
			action = "unchanged"
		}
		pageChanged := action != "unchanged"
		if action == "unchanged" {
			desiredPage = currentBySource
		} else if dryRun {
			if desiredPage.ID == "" {
				desiredPage.ID = "dry-run:status-page:" + sourceID
			}
			result.StatusPages++
		} else {
			saved, err := st.UpsertImportedStatusPage(ctx, desiredPage)
			if err != nil {
				return fmt.Errorf("import Kuma status page %q: %w", slug, err)
			}
			desiredPage = saved
			result.StatusPages++
		}
		pageID := desiredPage.ID
		if pageID == "" {
			return fmt.Errorf("import Kuma status page %q: empty page id", slug)
		}

		for i := range pageGroups {
			plan := &pageGroups[i]
			if plan.Group.StatusPageID == nil || *plan.Group.StatusPageID != pageID {
				if !dryRun {
					updated := plan.Group
					updated.StatusPageID = &pageID
					saved, err := st.UpdateMonitorGroup(ctx, updated)
					if err != nil {
						return fmt.Errorf("assign Kuma status page group %q: %w", plan.Group.Name, err)
					}
					plan.Group = saved
				}
				result.StatusPageGroups++
			}
			desiredGroupPage[plan.Group.ID] = pageID
			for _, link := range plan.Links {
				key := kumaStatusPageLinkKey(link.GroupID, link.MonitorID)
				old, exists := linksByKey[key]
				if exists {
					link.ID = old.ID
					if kumaMonitorGroupLinkEqual(old, link) {
						if pageChanged {
							result.StatusPageAssociations++
						}
						continue
					}
				}
				if dryRun {
					result.StatusPageAssociations++
					continue
				}
				var saved store.MonitorGroupLink
				if exists {
					saved, err = st.UpdateMonitorGroupLink(ctx, link)
				} else {
					saved, err = st.UpsertMonitorGroupLink(ctx, link)
				}
				if err != nil {
					return fmt.Errorf("import Kuma status page association: %w", err)
				}
				linksByKey[key] = saved
				result.StatusPageAssociations++
			}
		}
		completePages[pageID] = complete
		if hasSource && currentBySource.Slug != desiredPage.Slug {
			delete(pagesBySlug, currentBySource.Slug)
		}
		pagesBySlug[desiredPage.Slug] = desiredPage
		pagesBySource[kumaSourceKey(kumaImportSource, sourceID)] = desiredPage
	}

	if !dryRun && objects.GroupsPresent && objects.MonitorGroupsPresent {
		// Detach imported groups that disappeared from the source page, but
		// never touch user-managed pages or incomplete import plans.
		for _, group := range groups {
			if group.Source != kumaImportSource || group.StatusPageID == nil || !completePages[*group.StatusPageID] {
				continue
			}
			if _, ok := desiredGroupPage[group.ID]; ok {
				continue
			}
			updated := group
			updated.StatusPageID = nil
			if _, err := st.UpdateMonitorGroup(ctx, updated); err != nil {
				return fmt.Errorf("detach stale Kuma status page group: %w", err)
			}
			result.StatusPageGroups++
		}
		// When status pages are present, this slice owns group-link
		// reconciliation (the earlier tags/groups pass deliberately leaves it
		// for here). A partial snapshot disables deletion, just as it does for
		// the standalone tags/groups importer.
		if allLinksComplete {
			for _, link := range links {
				if !activeMonitors[link.MonitorID] || allDesiredLinkKeys[kumaStatusPageLinkKey(link.GroupID, link.MonitorID)] || (link.Source != "" && link.Source != kumaImportSource) {
					continue
				}
				if err := st.DeleteMonitorGroupLink(ctx, link.ID); err != nil {
					return fmt.Errorf("remove stale Kuma status page association: %w", err)
				}
				result.StatusPageAssociationsRemoved++
			}
		}
	}
	return nil
}

func kumaStatusPageGroupFromRaw(raw map[string]any, current store.MonitorGroup) store.MonitorGroup {
	desired := current
	desired.Source = kumaImportSource
	desired.SourceID = kumaIDString(raw["id"])
	desired.Name = kumaString(raw, "name")
	desired.Public = kumaBool(raw, "public")
	desired.Active = true
	if raw["active"] != nil {
		desired.Active = kumaBool(raw, "active")
	}
	desired.Weight = 1000
	if raw["weight"] != nil {
		desired.Weight = kumaInt(raw, "weight")
	}
	return desired
}

func kumaStatusPageLinkKey(groupID, monitorID string) string {
	return groupID + "\x00" + monitorID
}

func kumaStatusPageSkip(result *KumaImportResult, name, reason string) {
	result.Skipped = append(result.Skipped, KumaImportSkipped{Name: name, Reason: reason})
	result.Warnings = append(result.Warnings, "Kuma status page "+name+": "+reason)
}

func kumaStatusPageFieldPresent(raw map[string]any, key string) bool {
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

func kumaStatusPageUnsupportedWarnings(result *KumaImportResult, slug string, raw map[string]any) {
	for _, item := range []struct {
		key   string
		label string
	}{
		{key: "description", label: "description"},
		{key: "icon", label: "icon"},
		{key: "theme", label: "theme"},
		{key: "search_engine_index", label: "search-engine indexing"},
		{key: "show_tags", label: "tag display"},
		{key: "footer_text", label: "footer text"},
		{key: "custom_css", label: "custom CSS"},
		{key: "show_powered_by", label: "powered-by setting"},
		{key: "google_analytics_tag_id", label: "analytics"},
		{key: "analytics_id", label: "analytics"},
		{key: "analytics_script_url", label: "analytics"},
		{key: "analytics_type", label: "analytics"},
		{key: "analytics_consent_required", label: "analytics consent"},
		{key: "show_certificate_expiry", label: "certificate-expiry display"},
		{key: "show_only_last_heartbeat", label: "heartbeat display"},
		{key: "rss_title", label: "RSS title"},
		{key: "auto_refresh_interval", label: "automatic refresh"},
	} {
		if kumaStatusPageFieldPresent(raw, item.key) {
			result.Warnings = append(result.Warnings, fmt.Sprintf("Kuma status page %q: unsupported %s was not imported", slug, item.label))
		}
	}
}
