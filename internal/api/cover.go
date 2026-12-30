package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

type coverRequest struct {
	WatchSites    *bool `json:"watchSites"`
	HostRules     *bool `json:"hostRules"`
	Notifications *bool `json:"notifications"`
	Boards        *bool `json:"boards"`
}

type coverCounts struct {
	Checks            int `json:"checks"`
	HostAlertRules    int `json:"hostAlertRules"`
	NotificationRules int `json:"notificationRules"`
	Boards            int `json:"boards"`
}

type coverItem struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind,omitempty"`
	DomainName string `json:"domainName,omitempty"`
}

type coverResponse struct {
	OK                  bool        `json:"ok"`
	Created             coverCounts `json:"created"`
	Existing            coverCounts `json:"existing"`
	Checks              []coverItem `json:"checks"`
	HostAlertRules      []coverItem `json:"hostAlertRules"`
	NotificationRules   []coverItem `json:"notificationRules"`
	Boards              []coverItem `json:"boards"`
	Missing             []string    `json:"missing"`
	SMTPConfigured      bool        `json:"smtpConfigured"`
	NotificationChannel *string     `json:"notificationChannel"`
}

func boolOr(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

// monitorCoverageHost mirrors web/src/lib/site-list.ts checkHost: an explicit
// linked domain wins, otherwise a web check covers the exact hostname of its
// target URL. Non-web checks without a link cover nothing.
func monitorCoverageHost(m store.Monitor, domainNames map[string]string) string {
	if m.DomainID != nil && *m.DomainID != "" {
		if name, ok := domainNames[*m.DomainID]; ok {
			return strings.ToLower(strings.TrimSpace(name))
		}
	}
	switch m.Type {
	case "http", "keyword", "json", "websocket":
		u, err := url.Parse(strings.TrimSpace(m.Target))
		if err != nil {
			return ""
		}
		return strings.ToLower(u.Hostname())
	default:
		return ""
	}
}

func minuteCheckForDomain(d store.Domain, domainID string) store.Monitor {
	name := d.Name
	if utf8.RuneCountInString(name) > 120 {
		runes := []rune(name)
		name = string(runes[:120])
	}
	return store.Monitor{
		Name:            name,
		Type:            "http",
		Target:          "https://" + d.Name,
		DomainID:        &domainID,
		IntervalSeconds: 60,
		TimeoutSeconds:  10,
		Retries:         2,
		Config:          json.RawMessage(`{}`),
		MinRegions:      1,
		RequiredRegions: 1,
	}
}

func (h *handlers) enabledModules(ctx context.Context) (map[string]bool, error) {
	modules, err := h.store.ListProjectModules(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(modules))
	for _, m := range modules {
		out[m.Module] = m.Enabled
	}
	return out, nil
}

// ensureReadyBoards creates the Hosts, Sites and Containers ready boards when
// their data exists. Failures are logged and never fail the caller's request.
func (h *handlers) ensureReadyBoards(ctx context.Context, st *store.Store, enabled map[string]bool, hosts []*store.Host, monitors []store.Monitor) []store.Dashboard {
	if enabled == nil || !enabled["metrics"] {
		return nil
	}
	hasHosts := len(hosts) > 0
	hasSites := len(monitors) > 0
	hasLatency := false
	for _, m := range monitors {
		if m.Type != "push" {
			hasLatency = true
			break
		}
	}
	hasContainers := false
	if counts, err := st.HostContainerCounts(ctx); err == nil {
		for _, n := range counts {
			if n > 0 {
				hasContainers = true
				break
			}
		}
	}
	created, existing, err := work.EnsureReadyBoards(ctx, st, work.ReadyBoardInput{
		HasHosts: hasHosts, HasSites: hasSites, HasLatencySites: hasLatency, HasContainers: hasContainers,
	})
	if err != nil {
		if h.log != nil {
			h.log.Warn("ensure ready boards failed", "error", err)
		}
		return nil
	}
	return append(created, existing...)
}

// ensureProjectBoards loads the project's data and creates its missing ready
// boards. It is best-effort so creating a host or check never fails because a
// board could not be provisioned.
func (h *handlers) ensureProjectBoards(ctx context.Context) {
	enabled, err := h.enabledModules(ctx)
	if err != nil || !enabled["metrics"] {
		return
	}
	hosts, err := h.store.ListHosts(ctx, "")
	if err != nil {
		return
	}
	monitors, err := h.store.ListMonitors(ctx)
	if err != nil {
		return
	}
	h.ensureReadyBoards(ctx, h.store, enabled, hosts, monitors)
}

// setupCover is one idempotent press that installs the usual cover: minute
// checks for uncovered domains, the four default host alert rules when hosts
// exist, a down notification rule when an enabled channel exists, and ready
// boards when their data exists. It reports what is still missing in the
// operator setup instead of pretending it succeeded.
func (h *handlers) setupCover(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	ctx := c.Request.Context()
	var req coverRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the cover options as JSON.")
		return
	}
	watchSites := boolOr(req.WatchSites, true)
	installRules := boolOr(req.HostRules, true)
	wireNotifications := boolOr(req.Notifications, true)
	installBoards := boolOr(req.Boards, true)

	enabled, err := h.enabledModules(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check module enablement.")
		return
	}
	resp := coverResponse{
		OK:                true,
		Checks:            []coverItem{},
		HostAlertRules:    []coverItem{},
		NotificationRules: []coverItem{},
		Boards:            []coverItem{},
		Missing:           []string{},
		SMTPConfigured:    strings.TrimSpace(h.settingString("SMTP_URL", h.smtpURL)) != "",
	}

	monitors, err := h.store.ListMonitors(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list monitors.")
		return
	}
	domains, err := h.store.ListDomains(ctx, true)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list domains.")
		return
	}

	// 1. Minute checks for uncovered, non-archived domains.
	if watchSites && enabled["uptime"] {
		domainNames := make(map[string]string, len(domains))
		for _, d := range domains {
			domainNames[d.ID] = d.Name
		}
		covered := make(map[string]bool)
		for _, m := range monitors {
			// A paused check is not watching anything and must not count as coverage.
			if m.PausedAt != nil || m.Status == "paused" {
				continue
			}
			if host := monitorCoverageHost(m, domainNames); host != "" {
				covered[host] = true
			}
		}
		for _, d := range domains {
			if d.ArchivedAt != nil {
				continue
			}
			name := strings.ToLower(strings.TrimSpace(d.Name))
			if name == "" {
				continue
			}
			if covered[name] {
				resp.Existing.Checks++
				continue
			}
			m, err := h.store.CreateMonitor(ctx, minuteCheckForDomain(d, d.ID))
			if err != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create a minute check for "+d.Name+".")
				return
			}
			covered[name] = true
			resp.Created.Checks++
			resp.Checks = append(resp.Checks, coverItem{ID: m.ID, Name: m.Name, Kind: "check", DomainName: d.Name})
			if h.entities != nil {
				_, _ = h.entities.SyncMonitor(ctx, m)
			}
			if h.queue != nil {
				_ = h.enqueueProjectJob(c, "monitor.check", map[string]any{"monitor_id": m.ID}, 3)
			}
		}
	}

	// 2. Default host alert rules when hosts exist.
	hosts, err := h.store.ListHosts(ctx, "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list hosts.")
		return
	}
	if installRules && enabled["hosts"] && len(hosts) > 0 {
		created, existing, rules, err := h.ensureDefaultHostAlerts(ctx)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not install default host alert rules.")
			return
		}
		resp.Created.HostAlertRules = created
		resp.Existing.HostAlertRules = existing
		for _, rule := range rules {
			resp.HostAlertRules = append(resp.HostAlertRules, coverItem{ID: rule.ID, Name: rule.Name, Kind: "host_alert"})
		}
	}

	// 3. Notification wiring when an enabled channel exists.
	if wireNotifications {
		channels, err := h.store.ListNotificationChannels(ctx)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list notification channels.")
			return
		}
		var selected *store.NotificationChannel
		for i := range channels {
			ch := channels[i]
			if !ch.Enabled {
				continue
			}
			if selected == nil {
				selected = &ch
			}
			if ch.Kind == "email" {
				selected = &ch
				break
			}
		}
		if selected == nil {
			resp.Missing = append(resp.Missing, "notification_channel")
		} else {
			id := selected.ID
			resp.NotificationChannel = &id
			if workspaceRoleOf(c) == "owner" || workspaceRoleOf(c) == "admin" {
				rules, err := h.store.ListNotificationRules(ctx)
				if err != nil {
					fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list notification rules.")
					return
				}
				var matched *store.NotificationRule
				for i := range rules {
					r := rules[i]
					if r.Event == "down" && r.MatchType == "all" && r.ChannelID == selected.ID && r.MatchValue == "" {
						matched = &r
						break
					}
				}
				if matched == nil {
					rule, err := h.store.CreateNotificationRule(ctx, store.NotificationRule{
						Name: "All sites down", Event: "down", MatchType: "all", MatchValue: "",
						ChannelID: selected.ID, Enabled: true, EscalationMinutes: 0,
					})
					if err != nil {
						fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the down notification rule.")
						return
					}
					resp.Created.NotificationRules++
					matched = &rule
				} else {
					resp.Existing.NotificationRules++
				}
				resp.NotificationRules = append(resp.NotificationRules, coverItem{ID: matched.ID, Name: matched.Name, Kind: "notification_rule"})
			} else {
				resp.Missing = append(resp.Missing, "notification_rule_permission")
			}
		}
		if !resp.SMTPConfigured {
			resp.Missing = append(resp.Missing, "smtp")
		}
	}

	// 4. Ready boards when hosts, sites or containers have data.
	if installBoards && enabled["metrics"] {
		created, existing, err := work.EnsureReadyBoards(ctx, h.store, work.ReadyBoardInput{
			HasHosts:        len(hosts) > 0,
			HasSites:        len(monitors) > 0,
			HasLatencySites: anyLatencyMonitor(monitors),
			HasContainers:   h.projectHasContainers(ctx, h.store),
		})
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create ready boards.")
			return
		}
		resp.Created.Boards = len(created)
		resp.Existing.Boards = len(existing)
		for _, board := range created {
			resp.Boards = append(resp.Boards, coverItem{ID: board.ID, Name: board.Name, Kind: "board"})
		}
	}

	c.JSON(http.StatusOK, resp)
}

func anyLatencyMonitor(monitors []store.Monitor) bool {
	for _, m := range monitors {
		if m.Type != "push" {
			return true
		}
	}
	return false
}

// maybeEnsureContainersBoard creates the ready Containers board the first time
// container telemetry arrives for a project. It is best-effort and cached per
// handler so the hot agent ingest path does not query dashboards every frame.
func (h *handlers) maybeEnsureContainersBoard(ctx context.Context, st *store.Store, projectID string) {
	if h == nil || st == nil || strings.TrimSpace(projectID) == "" {
		return
	}
	if _, loaded := h.containerBoards.LoadOrStore(projectID, struct{}{}); loaded {
		return
	}
	if _, _, err := work.EnsureReadyBoards(ctx, st, work.ReadyBoardInput{HasContainers: true}); err != nil {
		h.containerBoards.Delete(projectID)
		if h.log != nil {
			h.log.Warn("ensure containers ready board failed", "project", projectID, "error", err)
		}
	}
}

func (h *handlers) projectHasContainers(ctx context.Context, st *store.Store) bool {
	counts, err := st.HostContainerCounts(ctx)
	if err != nil {
		return false
	}
	for _, n := range counts {
		if n > 0 {
			return true
		}
	}
	return false
}
