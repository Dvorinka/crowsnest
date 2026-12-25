package api

import (
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/oncall"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listSilences(c *gin.Context) {
	items, err := h.store.ListAlertSilences(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list alert silences.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"silences": items})
}

type silenceInput struct {
	Name            string            `json:"name"`
	Matchers        map[string]string `json:"matchers"`
	Comment         string            `json:"comment"`
	DurationMinutes int               `json:"durationMinutes"`
	EndsAt          *time.Time        `json:"endsAt"`
}

func (h *handlers) createSilence(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req silenceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send silence fields as JSON.")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a silence name up to 120 characters.")
		return
	}
	now := time.Now().UTC()
	var endsAt time.Time
	if req.EndsAt != nil && req.EndsAt.After(now) {
		endsAt = req.EndsAt.UTC()
	} else if req.DurationMinutes >= 5 && req.DurationMinutes <= 60*24*30 {
		endsAt = now.Add(time.Duration(req.DurationMinutes) * time.Minute)
	} else {
		endsAt = now.Add(2 * time.Hour)
	}
	actor := ""
	if u := userOf(c); u.Email != "" {
		actor = u.Email
	}
	item, err := h.store.CreateAlertSilence(c.Request.Context(), store.AlertSilence{
		Name:      req.Name,
		Matchers:  req.Matchers,
		Comment:   req.Comment,
		StartsAt:  now,
		EndsAt:    endsAt,
		CreatedBy: actor,
	})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create alert silence.")
		return
	}
	c.JSON(http.StatusCreated, item)
}

func (h *handlers) expireSilence(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.ExpireAlertSilence(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That alert silence does not exist or is already expired.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not expire alert silence.")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) listOnCallSchedules(c *gin.Context) {
	items, err := h.store.ListOnCallSchedules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list on-call schedules.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"schedules": items})
}

type onCallScheduleInput struct {
	Name        string         `json:"name"`
	Timezone    string         `json:"timezone"`
	Description string         `json:"description"`
	Layers      []oncall.Layer `json:"layers"`
}

func (h *handlers) createOnCallSchedule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req onCallScheduleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send schedule fields as JSON.")
		return
	}
	if strings.TrimSpace(req.Name) == "" || utf8.RuneCountInString(strings.TrimSpace(req.Name)) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a schedule name up to 120 characters.")
		return
	}
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}
	if _, err := time.LoadLocation(req.Timezone); err != nil {
		fail(c, http.StatusBadRequest, "invalid_timezone", "Use a valid IANA timezone such as UTC or Europe/Prague.")
		return
	}
	for _, layer := range req.Layers {
		switch layer.RotationType {
		case "", "daily", "weekly", "custom":
		default:
			fail(c, http.StatusBadRequest, "invalid_layer", "Use daily, weekly or custom as layer rotationType.")
			return
		}
		if layer.ShiftHours < 0 {
			fail(c, http.StatusBadRequest, "invalid_layer", "Layer shiftHours must be zero or positive.")
			return
		}
	}
	rec, err := h.store.CreateOnCallSchedule(c.Request.Context(), req.Name, req.Timezone, req.Description, req.Layers)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create on-call schedule.")
		return
	}
	c.JSON(http.StatusCreated, rec)
}

func (h *handlers) deleteOnCallSchedule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteOnCallSchedule(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That schedule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete on-call schedule.")
		return
	}
	c.Status(http.StatusNoContent)
}

type onCallOverrideInput struct {
	UserName  string    `json:"userName"`
	UserEmail string    `json:"userEmail"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
	Reason    string    `json:"reason"`
}

func (h *handlers) createOnCallOverride(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req onCallOverrideInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send override fields as JSON.")
		return
	}
	if strings.TrimSpace(req.UserName) == "" {
		fail(c, http.StatusBadRequest, "invalid_user", "Enter the responder name.")
		return
	}
	now := time.Now().UTC()
	if req.StartsAt.IsZero() {
		req.StartsAt = now
	}
	if !req.EndsAt.After(req.StartsAt) {
		req.EndsAt = req.StartsAt.Add(4 * time.Hour)
	}
	ov, err := h.store.CreateOnCallOverride(c.Request.Context(), c.Param("id"), oncall.Override{
		UserName: req.UserName, UserEmail: req.UserEmail,
		StartsAt: req.StartsAt.UTC(), EndsAt: req.EndsAt.UTC(), Reason: req.Reason,
	})
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That schedule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create override.")
		return
	}
	c.JSON(http.StatusCreated, ov)
}

func (h *handlers) deleteOnCallOverride(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteOnCallOverride(c.Request.Context(), c.Param("id"), c.Param("overrideId"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That override does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete override.")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) getOnCallCurrent(c *gin.Context) {
	items, err := h.store.ListOnCallSchedules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not resolve on-call schedules.")
		return
	}
	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour)
	to := now.Add(6 * 24 * time.Hour)
	out := make([]gin.H, 0, len(items))
	for _, rec := range items {
		sched := oncall.Schedule{ID: rec.ID, Name: rec.Name, Timezone: rec.Timezone}
		res := oncall.Resolve(sched, rec.Layers, rec.Overrides, now)
		shifts := oncall.Timeline(sched, rec.Layers, rec.Overrides, from, to)
		if shifts == nil {
			shifts = []oncall.Shift{}
		}
		activeShifts := res.Shifts
		if activeShifts == nil {
			activeShifts = []oncall.Shift{}
		}
		out = append(out, gin.H{
			"scheduleId":   res.ScheduleID,
			"scheduleName": res.ScheduleName,
			"timezone":     res.Timezone,
			"primary":      res.Primary,
			"secondary":    res.Secondary,
			"shifts":       activeShifts,
			"timeline":     shifts,
		})
	}
	c.JSON(http.StatusOK, gin.H{"now": now, "from": from, "to": to, "schedules": out})
}

func (h *handlers) getOnCallICal(c *gin.Context) {
	items, err := h.store.ListOnCallSchedules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not render on-call calendar.")
		return
	}
	filterEmail := c.Query("email")
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour)
	to := now.Add(90 * 24 * time.Hour)
	if len(items) == 0 {
		c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//crowsnest//oncall//EN\r\nEND:VCALENDAR\r\n"))
		return
	}
	target := items[0]
	if schedID := strings.TrimSpace(c.Query("scheduleId")); schedID != "" {
		for _, it := range items {
			if it.ID == schedID {
				target = it
				break
			}
		}
	}
	sched := oncall.Schedule{ID: target.ID, Name: target.Name, Timezone: target.Timezone}
	shifts := oncall.Timeline(sched, target.Layers, target.Overrides, from, to)
	ics := oncall.RenderICal(sched, shifts, filterEmail)
	c.Header("Cache-Control", "private, max-age=300")
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(ics))
}

type onCallImportInput struct {
	Provider string          `json:"provider"`
	Payload  json.RawMessage `json:"payload"`
}

func (h *handlers) importOnCallSchedule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req onCallImportInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send provider and schedule payload as JSON.")
		return
	}
	if len(req.Payload) == 0 {
		fail(c, http.StatusBadRequest, "invalid_payload", "Include the PagerDuty or Opsgenie schedule JSON object in payload.")
		return
	}
	sched, layers, err := oncall.ImportScheduleJSON(req.Provider, req.Payload)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_schedule", err.Error())
		return
	}
	rec, err := h.store.CreateOnCallSchedule(c.Request.Context(), sched.Name, sched.Timezone, "Imported schedule", layers)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save imported schedule.")
		return
	}
	c.JSON(http.StatusCreated, rec)
}

func (h *handlers) listEscalationPolicies(c *gin.Context) {
	items, err := h.store.ListEscalationPolicies(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list escalation policies.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"policies": items})
}

type escalationPolicyInput struct {
	Name        string                 `json:"name"`
	RepeatCount int                    `json:"repeatCount"`
	Steps       []store.EscalationStep `json:"steps"`
}

func (h *handlers) createEscalationPolicy(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req escalationPolicyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send escalation policy fields as JSON.")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a policy name.")
		return
	}
	if req.RepeatCount < 0 || req.RepeatCount > 20 {
		fail(c, http.StatusBadRequest, "invalid_repeat", "Use a repeat count between 0 and 20.")
		return
	}
	for _, st := range req.Steps {
		if st.TargetType != "schedule" && st.TargetType != "channel" && st.TargetType != "email" {
			fail(c, http.StatusBadRequest, "invalid_step", "Use schedule, channel or email as step targetType.")
			return
		}
		if strings.TrimSpace(st.TargetID) == "" {
			fail(c, http.StatusBadRequest, "invalid_step", "Every step requires a targetId.")
			return
		}
		if st.DelayMinutes < 0 || st.DelayMinutes > 1440 {
			fail(c, http.StatusBadRequest, "invalid_step", "Step delayMinutes must be between 0 and 1440.")
			return
		}
	}
	pol, err := h.store.CreateEscalationPolicy(c.Request.Context(), req.Name, req.RepeatCount, req.Steps)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create escalation policy.")
		return
	}
	c.JSON(http.StatusCreated, pol)
}

func (h *handlers) deleteEscalationPolicy(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteEscalationPolicy(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That escalation policy does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete escalation policy.")
		return
	}
	c.Status(http.StatusNoContent)
}

// Public single-use incident acknowledgement pages. GET never mutates state so
// automated email link scanners cannot accidentally silence an escalation.
func (h *handlers) ackPageGET(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	res, err := h.store.LookupAckToken(c.Request.Context(), token)
	if err != nil {
		c.Data(http.StatusNotFound, "text/html; charset=utf-8", []byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Link expired</title></head><body><h1>Acknowledgement link invalid or already used</h1><p>Open the dashboard to check incident state.</p></body></html>`))
		return
	}
	page := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Acknowledge incident</title></head><body>` +
		`<h1>Acknowledge incident ` + html.EscapeString(res.IncidentID) + `</h1>` +
		`<p>Confirm below to acknowledge this incident and pause further escalation.</p>` +
		`<form method="POST" action="/ack/` + html.EscapeString(token) + `"><button type="submit">Acknowledge incident</button></form>` +
		`</body></html>`
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}

func (h *handlers) ackPagePOST(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	res, err := h.store.ConsumeAckToken(c.Request.Context(), token)
	if err != nil {
		c.Data(http.StatusNotFound, "text/html; charset=utf-8", []byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Link expired</title></head><body><h1>Acknowledgement link invalid or already used</h1></body></html>`))
		return
	}
	page := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Incident acknowledged</title></head><body>` +
		`<h1>Incident ` + html.EscapeString(res.IncidentID) + ` acknowledged</h1>` +
		`<p>Further escalations have been paused.</p></body></html>`
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
}
