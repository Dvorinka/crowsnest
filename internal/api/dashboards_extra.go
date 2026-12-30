package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/configfile"
	"github.com/Dvorinka/crowsnest/internal/dashboard"
	"github.com/Dvorinka/crowsnest/internal/importer/grafana"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listBuiltinDashboards(c *gin.Context) {
	builtins, err := configfile.BuiltinDashboardList()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load built-in dashboards.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"builtins": builtins})
}

func (h *handlers) applyBuiltinDashboard(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	f, err := configfile.BuiltinFile(c.Param("id"))
	if err != nil {
		fail(c, http.StatusNotFound, "not_found", "That built-in dashboard does not exist.")
		return
	}
	projectID := projectOf(c)
	workspaceID := workspaceOf(c)
	scoped := h.store.ForWorkspace(workspaceID).ForProject(projectID)
	scopedCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), workspaceID), projectID)
	summary, err := configfile.Apply(scopedCtx, scoped, f, false)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_dashboard", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"created": summary.Created, "updated": summary.Updated,
		"unchanged": summary.Unchanged, "lines": summary.Lines,
	})
}

type grafanaImportInput struct {
	JSON   string `json:"json"`
	URL    string `json:"url"`
	Token  string `json:"token"`
	DryRun bool   `json:"dryRun"`
}

func (h *handlers) fetchGrafanaDashboard(ctx context.Context, rawURL, token string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("use an absolute http(s) Grafana dashboard URL without user info")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dialer := &safenet.Dialer{AllowPrivate: h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate), Timeout: 15 * time.Second}
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			ResponseHeaderTimeout: 15 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
		},
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirects are not allowed")
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if token = strings.TrimSpace(token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch Grafana dashboard: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("Grafana returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil {
		return nil, fmt.Errorf("read Grafana dashboard: %w", err)
	}
	if len(raw) > 8<<20 {
		return nil, errors.New("Grafana dashboard exceeds 8 MiB")
	}
	return raw, nil
}

func (h *handlers) importGrafanaDashboard(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in grafanaImportInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send Grafana dashboard JSON or a dashboard URL.")
		return
	}
	raw := []byte(in.JSON)
	if strings.TrimSpace(in.URL) != "" {
		if strings.TrimSpace(in.JSON) != "" {
			fail(c, http.StatusBadRequest, "invalid_request", "Send either JSON or a URL, not both.")
			return
		}
		fetched, err := h.fetchGrafanaDashboard(c.Request.Context(), in.URL, in.Token)
		if err != nil {
			fail(c, http.StatusBadRequest, "grafana_fetch_failed", err.Error())
			return
		}
		raw = fetched
	}
	if len(raw) == 0 {
		fail(c, http.StatusBadRequest, "invalid_grafana", "Send Grafana dashboard JSON or a dashboard URL.")
		return
	}
	if len(raw) > 8<<20 {
		fail(c, http.StatusBadRequest, "invalid_grafana", "Grafana dashboard JSON exceeds 8 MiB.")
		return
	}
	inputs, notes, err := grafana.Parse(raw)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_grafana", err.Error())
		return
	}
	projectID := projectOf(c)
	scoped := h.store.ForProject(projectID)
	if in.DryRun {
		existing, err := scoped.ListDashboards(c.Request.Context())
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not compare imported dashboards.")
			return
		}
		existingNames := map[string]bool{}
		for _, d := range existing {
			existingNames[d.Name] = true
		}
		created, updated := 0, 0
		names := make([]string, 0, len(inputs))
		for _, in := range inputs {
			names = append(names, in.Name)
			if existingNames[in.Name] {
				updated++
			} else {
				created++
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"created": created, "updated": updated, "notes": notes,
			"dryRun": true, "names": names, "dashboards": []store.Dashboard{},
		})
		return
	}
	existing, err := scoped.ListDashboards(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load existing dashboards.")
		return
	}
	existingByName := map[string]store.Dashboard{}
	for _, d := range existing {
		existingByName[d.Name] = d
	}
	created, updated := 0, 0
	out := make([]store.Dashboard, 0, len(inputs))
	for _, input := range inputs {
		if cur, ok := existingByName[input.Name]; ok {
			saved, err := scoped.ReplaceDashboardConfig(c.Request.Context(), cur.ID, input)
			if err != nil {
				dashboardWriteError(c, err)
				return
			}
			updated++
			out = append(out, saved)
		} else {
			saved, err := scoped.CreateDashboard(c.Request.Context(), input)
			if err != nil {
				dashboardWriteError(c, err)
				return
			}
			created++
			out = append(out, saved)
			existingByName[input.Name] = saved
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"created": created, "updated": updated, "notes": notes,
		"dryRun": false, "names": []string{}, "dashboards": out,
	})
}

func (h *handlers) listDashboardShares(c *gin.Context) {
	ctx := c.Request.Context()
	if _, err := h.store.GetDashboard(ctx, c.Param("id")); err != nil {
		dashboardWriteError(c, err)
		return
	}
	shares, err := h.store.ListDashboardShares(ctx, c.Param("id"))
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list dashboard shares.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"shares": shares})
}

type dashboardShareInput struct {
	Label     string            `json:"label"`
	Variables map[string]string `json:"variables"`
}

func (h *handlers) createDashboardShare(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var in dashboardShareInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send share label and fixed variable values.")
		return
	}
	ctx := c.Request.Context()
	dash, err := h.store.GetDashboard(ctx, c.Param("id"))
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	if _, err := dashboard.ResolveShareVariables(dash.Variables, in.Variables); err != nil {
		fail(c, http.StatusBadRequest, "invalid_variables", err.Error())
		return
	}
	share, token, err := h.store.CreateDashboardShare(ctx, dash.ID, in.Label, in.Variables, userOf(c).Email)
	if err != nil {
		dashboardWriteError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"share": share, "token": token})
}

func (h *handlers) revokeDashboardShare(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if err := h.store.RevokeDashboardShare(c.Request.Context(), c.Param("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusNotFound, "not_found", "That active dashboard share does not exist.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not revoke the dashboard share.")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) publicDashboardShare(c *gin.Context) (store.DashboardShare, store.Dashboard, map[string]string, bool) {
	ctx := c.Request.Context()
	share, dash, err := h.store.ResolveDashboardShare(ctx, c.Param("token"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			c.Header("Cache-Control", "no-store")
			fail(c, http.StatusNotFound, "not_found", "This dashboard share link is invalid or has been revoked.")
			return store.DashboardShare{}, store.Dashboard{}, nil, false
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the shared dashboard.")
		return store.DashboardShare{}, store.Dashboard{}, nil, false
	}
	pm, err := h.store.ForProject(share.ProjectID).ProjectModuleByModule(ctx, "metrics")
	if err != nil || !pm.Enabled {
		fail(c, http.StatusForbidden, "module_disabled", "The metrics module is not enabled for this dashboard.")
		return store.DashboardShare{}, store.Dashboard{}, nil, false
	}
	vars, err := dashboard.ResolveShareVariables(dash.Variables, share.Variables)
	if err != nil {
		fail(c, http.StatusInternalServerError, "unavailable", "Could not resolve the shared dashboard variables.")
		return store.DashboardShare{}, store.Dashboard{}, nil, false
	}
	return share, dash, vars, true
}

func (h *handlers) getPublicDashboardShare(c *gin.Context) {
	_, dash, vars, ok := h.publicDashboardShare(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"dashboard": dash, "variables": vars})
}

func promDurationSeconds(seconds int64) string {
	if seconds < 1 {
		seconds = 1
	}
	return fmt.Sprintf("%ds", seconds)
}

func (h *handlers) getPublicDashboardShareData(c *gin.Context) {
	share, dash, vars, ok := h.publicDashboardShare(c)
	if !ok {
		return
	}
	rangeSel := strings.TrimSpace(c.DefaultQuery("range", "6h"))
	rangeSeconds, valid := dashboard.RangeSeconds(rangeSel)
	if !valid {
		fail(c, http.StatusBadRequest, "invalid_range", "Use 1h, 6h, 24h, 7d or 30d.")
		return
	}
	if h.metrics == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Metrics store is not configured on this process.")
		return
	}
	const maxPoints = 300
	stepSeconds := dashboard.StepSeconds(rangeSeconds, maxPoints)
	end := time.Now().UTC().Truncate(time.Second)
	start := end.Add(-time.Duration(rangeSeconds) * time.Second)
	rateStep := stepSeconds * 4
	if rateStep < 60 {
		rateStep = 60
	}
	queryVars := map[string]string{}
	for k, v := range vars {
		queryVars[k] = v
	}
	queryVars["__interval"] = promDurationSeconds(stepSeconds)
	queryVars["__rate_interval"] = promDurationSeconds(rateStep)
	queryVars["__range"] = rangeSel

	// Query panels concurrently with bounded parallelism so a shared board
	// with many panels does not pay their latency one after another. Results
	// keep the dashboard's panel order.
	type panelSlot struct {
		panel store.Panel
		index int
	}
	slots := make([]panelSlot, 0, len(dash.Panels))
	for _, panel := range dash.Panels {
		switch panel.Kind {
		case "text", "note", "section":
			continue
		}
		slots = append(slots, panelSlot{panel: panel, index: len(slots)})
	}
	panels := make([]gin.H, len(slots))
	steps := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, slot := range slots {
		slot := slot
		wg.Add(1)
		go func() {
			defer wg.Done()
			steps <- struct{}{}
			defer func() { <-steps }()
			panel := slot.panel
			item := gin.H{"panelId": panel.ID}
			if strings.TrimSpace(panel.Query) == "" {
				item["error"] = "Panel has no query."
				panels[slot.index] = item
				return
			}
			query, err := dashboard.Substitute(panel.Query, queryVars)
			if err != nil {
				item["error"] = err.Error()
				panels[slot.index] = item
				return
			}
			payload, err := h.metrics.RangeQueryPayload(c.Request.Context(), share.ProjectID, query, start, end, time.Duration(stepSeconds)*time.Second)
			if err != nil {
				msg := err.Error()
				if errors.Is(err, metrics.ErrBadQuery) {
					msg = "Query failed: " + msg
				}
				if len(msg) > 300 {
					msg = msg[:300]
				}
				item["error"] = msg
				panels[slot.index] = item
				return
			}
			item["payload"] = payload
			panels[slot.index] = item
		}()
	}
	wg.Wait()
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"dashboard": dash, "variables": vars, "range": rangeSel,
		"stepSeconds": stepSeconds, "start": start.Unix(), "end": end.Unix(),
		"panels": panels,
	})
}
