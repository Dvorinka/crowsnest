package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// settingString returns the live value for a hot-reloadable setting when an
// override or ENV value exists, and otherwise the startup fallback.
func (h *handlers) settingString(key, fallback string) string {
	if h.runtimeSettings == nil || !h.runtimeSettings.IsRuntimeProvided(key) {
		return fallback
	}
	return h.runtimeSettings.Effective(key)
}

func (h *handlers) settingBool(key string, fallback bool) bool {
	if h.runtimeSettings == nil || !h.runtimeSettings.IsRuntimeProvided(key) {
		return fallback
	}
	return h.runtimeSettings.Bool(key)
}

func runtimeActor(c *gin.Context) settings.Actor {
	u := userOf(c)
	actor := settings.Actor{Type: "user", ID: u.ID, Email: u.Email}
	if key, ok := apiKeyOf(c); ok {
		actor.Type = "api_key"
		actor.ID = key.ID
	}
	return actor
}

func (h *handlers) recordRuntimeAudit(ctx context.Context, c *gin.Context, actor settings.Actor, payload map[string]any) {
	if h.store == nil {
		return
	}
	if payload == nil {
		payload = map[string]any{}
	}
	payload["actorType"] = actor.Type
	payload["actorId"] = actor.ID
	payload["actorUserId"] = actor.ID
	payload["actorEmail"] = actor.Email
	payload["projectId"] = projectOf(c)
	if err := h.store.QueueEvent(ctx, "settings.update", "project", projectOf(c), payload); err != nil && h.log != nil {
		h.log.ErrorContext(ctx, "audit runtime settings", "error", err)
	}
}

func (h *handlers) runtimeSettingsOrFail(c *gin.Context) (*settings.Service, bool) {
	if h.runtimeSettings == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Runtime settings are unavailable.")
		return nil, false
	}
	return h.runtimeSettings, true
}

func (h *handlers) getRuntimeSettingsSchema(c *gin.Context) {
	rt, ok := h.runtimeSettingsOrFail(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, rt.Schema())
}

func (h *handlers) listRuntimeSettings(c *gin.Context) {
	rt, ok := h.runtimeSettingsOrFail(c)
	if !ok {
		return
	}
	snap, err := rt.Snapshot(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load runtime settings: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, snap)
}

func (h *handlers) getRuntimeSetting(c *gin.Context) {
	rt, ok := h.runtimeSettingsOrFail(c)
	if !ok {
		return
	}
	entry, err := rt.Get(c.Request.Context(), c.Param("key"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That runtime setting does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the runtime setting: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, entry)
}

func decodeRuntimeValues(raw map[string]any) (map[string]string, error) {
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		switch v := value.(type) {
		case string:
			out[key] = v
		case bool:
			out[key] = strconv.FormatBool(v)
		case float64:
			out[key] = strconv.FormatFloat(v, 'f', -1, 64)
		case json.Number:
			out[key] = v.String()
		case nil:
			return nil, fmt.Errorf("%s: send a value or DELETE the override to unset it", key)
		default:
			return nil, fmt.Errorf("%s: use a string, number or boolean value", key)
		}
	}
	return out, nil
}

type runtimeSettingsUpdate struct {
	Values map[string]any `json:"values"`
	DryRun bool           `json:"dryRun"`
}

func (h *handlers) updateRuntimeSettings(c *gin.Context) {
	rt, ok := h.runtimeSettingsOrFail(c)
	if !ok {
		return
	}
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req runtimeSettingsUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send {\"values\":{\"KEY\":\"value\"}}.")
		return
	}
	values, err := decodeRuntimeValues(req.Values)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_settings", err.Error())
		return
	}
	actor := runtimeActor(c)
	if req.DryRun {
		res, err := rt.Preview(c.Request.Context(), values)
		if err != nil {
			var invalid *settings.InvalidError
			if errors.As(err, &invalid) {
				fail(c, http.StatusBadRequest, "invalid_settings", invalid.Error())
				return
			}
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not preview the settings: "+err.Error())
			return
		}
		c.JSON(http.StatusOK, res)
		return
	}
	res, err := rt.Set(c.Request.Context(), values, actor)
	if err != nil {
		var invalid *settings.InvalidError
		if errors.As(err, &invalid) {
			fail(c, http.StatusBadRequest, "invalid_settings", invalid.Error())
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save runtime settings: "+err.Error())
		return
	}
	for _, change := range res.Applied {
		payload := map[string]any{
			"runtimeKey": change.Key, "source": change.Source, "changed": change.Changed,
			"restartRequired": change.RestartRequired, "secret": change.Secret,
		}
		h.recordRuntimeAudit(c.Request.Context(), c, actor, payload)
	}
	if res.EnvSync.Status == "error" {
		h.recordRuntimeAudit(c.Request.Context(), c, actor, map[string]any{"runtimeEnvSync": "error", "error": res.EnvSync.LastError})
	}
	c.JSON(http.StatusOK, res)
}

func (h *handlers) unsetRuntimeSetting(c *gin.Context) {
	rt, ok := h.runtimeSettingsOrFail(c)
	if !ok {
		return
	}
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	actor := runtimeActor(c)
	res, err := rt.Unset(c.Request.Context(), c.Param("key"), actor)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That runtime setting does not exist.")
		return
	}
	var invalid *settings.InvalidError
	if errors.As(err, &invalid) {
		fail(c, http.StatusBadRequest, "invalid_settings", invalid.Error())
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not reset the runtime setting: "+err.Error())
		return
	}
	h.recordRuntimeAudit(c.Request.Context(), c, actor, map[string]any{"runtimeKey": res.Key, "runtimeUnset": true, "removed": res.Removed})
	c.JSON(http.StatusOK, res)
}

func (h *handlers) syncRuntimeSettings(c *gin.Context) {
	rt, ok := h.runtimeSettingsOrFail(c)
	if !ok {
		return
	}
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req struct {
		DryRun bool `json:"dryRun"`
	}
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			fail(c, http.StatusBadRequest, "invalid_json", "Send {\"dryRun\":true} or an empty body.")
			return
		}
	}
	if c.Query("dryRun") == "true" || c.Query("dryRun") == "1" {
		req.DryRun = true
	}
	res, err := rt.Sync(c.Request.Context(), req.DryRun)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not sync the managed ENV file: "+err.Error())
		return
	}
	if !req.DryRun {
		actor := runtimeActor(c)
		h.recordRuntimeAudit(c.Request.Context(), c, actor, map[string]any{
			"runtimeEnvSync": res.EnvSync.Status, "repaired": append([]string(nil), res.Repaired...),
		})
	}
	c.JSON(http.StatusOK, res)
}

func (h *handlers) diffRuntimeSettings(c *gin.Context) {
	rt, ok := h.runtimeSettingsOrFail(c)
	if !ok {
		return
	}
	res, err := rt.Diff(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read the managed ENV file: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, res)
}
