package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
)

var discoveryLabelRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

type scrapeDiscoveryInput struct {
	Name            string            `json:"name"`
	Kind            string            `json:"kind"`
	Job             string            `json:"job"`
	Config          json.RawMessage   `json:"config"`
	IntervalSeconds int               `json:"intervalSeconds"`
	TimeoutSeconds  int               `json:"timeoutSeconds"`
	Labels          map[string]string `json:"labels"`
	Relabel         json.RawMessage   `json:"relabel"`
	Enabled         *bool             `json:"enabled"`
}

func validateDiscoveryLabels(labels map[string]string) error {
	if len(labels) > 32 {
		return errors.New("use at most 32 labels")
	}
	for k, v := range labels {
		if strings.HasPrefix(k, "__") || !discoveryLabelRE.MatchString(k) || len(k) > 128 {
			return errors.New("labels must use Prometheus label names and not reserved __ labels")
		}
		if len(v) > 256 {
			return errors.New("label values are limited to 256 characters")
		}
	}
	return nil
}

func validateDiscoveryRelabel(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var rules []metrics.RelabelRule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return errors.New("relabel must be an array of relabel rules")
	}
	if len(rules) > 32 {
		return errors.New("use at most 32 relabel rules")
	}
	for _, r := range rules {
		action := strings.ToLower(strings.TrimSpace(r.Action))
		if action == "" {
			action = "replace"
		}
		switch action {
		case "replace", "keep", "drop", "labeldrop", "labelkeep":
		default:
			return errors.New("relabel action must be replace, keep, drop, labeldrop or labelkeep")
		}
		if r.TargetLabel == metrics.ProjectLabel {
			return errors.New("relabel cannot change the reserved project label")
		}
		if len(r.TargetLabel) > 128 || len(r.Replacement) > 256 || len(r.Separator) > 8 {
			return errors.New("relabel fields are too long")
		}
		pat := r.Regex
		if pat == "" {
			pat = "(.*)"
		}
		if len(pat) > 512 {
			return errors.New("relabel regex is too long")
		}
		if _, err := regexp.Compile("^(?:" + pat + ")$"); err != nil {
			return errors.New("relabel regex is invalid")
		}
	}
	return nil
}

func validateDiscoveryConfig(kind string, raw json.RawMessage) error {
	if len(raw) == 0 || len(raw) > 64*1024 {
		return errors.New("config must be a JSON object up to 64 KiB")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return errors.New("config must be a JSON object")
	}
	var scheme, metricsPath string
	if v, ok := obj["scheme"]; ok {
		_ = json.Unmarshal(v, &scheme)
	}
	if v, ok := obj["metricsPath"]; ok {
		_ = json.Unmarshal(v, &metricsPath)
	}
	if scheme = strings.ToLower(strings.TrimSpace(scheme)); scheme != "" && scheme != "http" && scheme != "https" {
		return errors.New("config scheme must be http or https")
	}
	if metricsPath = strings.TrimSpace(metricsPath); metricsPath != "" && !strings.HasPrefix(metricsPath, "/") {
		return errors.New("config metricsPath must start with /")
	}
	switch kind {
	case "file":
		var cfg struct {
			Paths []string `json:"paths"`
		}
		if err := json.Unmarshal(raw, &cfg); err != nil || len(cfg.Paths) == 0 || len(cfg.Paths) > 32 {
			return errors.New("file discovery requires 1 to 32 absolute paths")
		}
		for _, p := range cfg.Paths {
			if p = strings.TrimSpace(p); p == "" || len(p) > 1024 || !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
				return errors.New("file discovery paths must be absolute paths up to 1024 characters")
			}
		}
	case "dns":
		var cfg struct {
			Names      []string `json:"names"`
			Name       string   `json:"name"`
			RecordType string   `json:"recordType"`
			Port       int      `json:"port"`
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return errors.New("invalid DNS discovery config")
		}
		names := cfg.Names
		if strings.TrimSpace(cfg.Name) != "" {
			names = append(names, cfg.Name)
		}
		if len(names) == 0 || len(names) > 32 {
			return errors.New("DNS discovery requires 1 to 32 names")
		}
		for _, n := range names {
			if n = strings.TrimSpace(n); n == "" || len(n) > 253 || strings.ContainsAny(n, " \t\r\n/") {
				return errors.New("DNS discovery names must be hostnames up to 253 characters")
			}
		}
		switch strings.ToUpper(strings.TrimSpace(cfg.RecordType)) {
		case "", "A", "AAAA", "SRV":
		default:
			return errors.New("DNS discovery recordType must be A, AAAA or SRV")
		}
		if cfg.Port < 0 || cfg.Port > 65535 {
			return errors.New("DNS discovery port must be between 1 and 65535")
		}
	case "docker":
		var cfg struct {
			Socket string `json:"socket"`
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return errors.New("invalid Docker discovery config")
		}
		if socket := strings.TrimSpace(cfg.Socket); socket != "" {
			if len(socket) > 1024 || strings.ContainsRune(socket, 0) || !filepath.IsAbs(socket) {
				return errors.New("Docker discovery socket must be an absolute path")
			}
		}
	default:
		return errors.New("discovery kind must be file, dns or docker")
	}
	return nil
}

func validateDiscovery(name, kind, job string, config json.RawMessage, labels map[string]string, relabel json.RawMessage) error {
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return errors.New("enter a discovery name up to 120 characters")
	}
	if job == "" || utf8.RuneCountInString(job) > 80 {
		return errors.New("enter a job name up to 80 characters")
	}
	if err := validateDiscoveryConfig(kind, config); err != nil {
		return err
	}
	if err := validateDiscoveryLabels(labels); err != nil {
		return err
	}
	return validateDiscoveryRelabel(relabel)
}

func (h *handlers) listScrapeDiscoveries(c *gin.Context) {
	items, err := h.store.ListScrapeDiscoveries(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list scrape discoveries.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"discoveries": items})
}

func (h *handlers) createScrapeDiscovery(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req scrapeDiscoveryInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name, kind, job and config.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	req.Job = strings.TrimSpace(req.Job)
	if req.IntervalSeconds == 0 {
		req.IntervalSeconds = 30
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 10
	}
	if req.IntervalSeconds < 5 || req.IntervalSeconds > 3600 {
		fail(c, http.StatusBadRequest, "invalid_interval", "Use an interval between 5 and 3600 seconds.")
		return
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > 120 {
		fail(c, http.StatusBadRequest, "invalid_timeout", "Use a timeout between 1 and 120 seconds.")
		return
	}
	if err := validateDiscovery(req.Name, req.Kind, req.Job, req.Config, req.Labels, req.Relabel); err != nil {
		fail(c, http.StatusBadRequest, "invalid_discovery", err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if len(req.Relabel) == 0 {
		req.Relabel = json.RawMessage(`[]`)
	}
	if req.Labels == nil {
		req.Labels = map[string]string{}
	}
	item, err := h.store.CreateScrapeDiscovery(c.Request.Context(), store.ScrapeDiscovery{
		Name: req.Name, Kind: req.Kind, Job: req.Job, Config: req.Config,
		IntervalSeconds: req.IntervalSeconds, TimeoutSeconds: req.TimeoutSeconds,
		Labels: req.Labels, Relabel: req.Relabel, Enabled: enabled,
	})
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "already_exists", "That discovery name is already used in this project.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the scrape discovery.")
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *handlers) updateScrapeDiscovery(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	existing, err := h.store.ScrapeDiscoveryByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That scrape discovery does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the scrape discovery.")
		return
	}
	var req struct {
		Name            *string            `json:"name"`
		Kind            *string            `json:"kind"`
		Job             *string            `json:"job"`
		Config          *json.RawMessage   `json:"config"`
		IntervalSeconds *int               `json:"intervalSeconds"`
		TimeoutSeconds  *int               `json:"timeoutSeconds"`
		Labels          *map[string]string `json:"labels"`
		Relabel         *json.RawMessage   `json:"relabel"`
		Enabled         *bool              `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send valid scrape discovery fields.")
		return
	}
	name, kind, job, config, relabel := existing.Name, existing.Kind, existing.Job, existing.Config, existing.Relabel
	labels := existing.Labels
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
	}
	if req.Kind != nil {
		kind = strings.ToLower(strings.TrimSpace(*req.Kind))
	}
	if req.Job != nil {
		job = strings.TrimSpace(*req.Job)
	}
	if req.Config != nil {
		config = *req.Config
	}
	if req.Relabel != nil {
		relabel = *req.Relabel
	}
	if req.Labels != nil {
		labels = *req.Labels
	}
	if err := validateDiscovery(name, kind, job, config, labels, relabel); err != nil {
		fail(c, http.StatusBadRequest, "invalid_discovery", err.Error())
		return
	}
	if req.IntervalSeconds != nil && (*req.IntervalSeconds < 5 || *req.IntervalSeconds > 3600) {
		fail(c, http.StatusBadRequest, "invalid_interval", "Use an interval between 5 and 3600 seconds.")
		return
	}
	if req.TimeoutSeconds != nil && (*req.TimeoutSeconds < 1 || *req.TimeoutSeconds > 120) {
		fail(c, http.StatusBadRequest, "invalid_timeout", "Use a timeout between 1 and 120 seconds.")
		return
	}
	// Validate URL-ish scheme/path fields already done; store patch.
	patch := store.ScrapeDiscoveryPatch{
		IntervalSeconds: req.IntervalSeconds,
		TimeoutSeconds:  req.TimeoutSeconds,
		Enabled:         req.Enabled,
	}
	if req.Name != nil {
		patch.Name = &name
	}
	if req.Kind != nil {
		patch.Kind = &kind
	}
	if req.Job != nil {
		patch.Job = &job
	}
	if req.Config != nil {
		patch.Config = config
		patch.HasConfig = true
	}
	if req.Relabel != nil {
		patch.Relabel = relabel
		patch.HasRelabel = true
	}
	if req.Labels != nil {
		patch.Labels = labels
		patch.HasLabels = true
	}
	item, err := h.store.UpdateScrapeDiscovery(c.Request.Context(), existing.ID, patch)
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "already_exists", "That discovery name is already used in this project.")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That scrape discovery does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the scrape discovery.")
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *handlers) deleteScrapeDiscovery(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteScrapeDiscovery(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That scrape discovery does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the scrape discovery.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
