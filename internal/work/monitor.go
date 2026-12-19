package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// ProbeResult is a check outcome reported by a remote probe over WebSocket.
type ProbeResult struct {
	MonitorID   string         `json:"monitorId"`
	Status      string         `json:"status"`
	LatencyMS   *int           `json:"latencyMs"`
	Error       string         `json:"error,omitempty"`
	Details     map[string]any `json:"details"`
	ProbeID     string         `json:"probeId"`
	ProbeRegion string         `json:"probeRegion"`
}

type monitorCheckPayload struct {
	MonitorID string `json:"monitor_id"`
}

func waitRetry(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (d Deps) monitorCheck(ctx context.Context, j jobs.Job) error {
	var p monitorCheckPayload
	if err := payloadOf(j, &p); err != nil {
		return err
	}
	m, err := d.Store.MonitorByID(ctx, p.MonitorID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.PausedAt != nil {
		return nil
	}
	timeout := time.Duration(m.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	deps := check.Deps{
		HTTPClient: safenet.HTTPClient(d.AllowPrivate, timeout+2*time.Second),
		Dialer:     &safenet.Dialer{AllowPrivate: d.AllowPrivate, Timeout: timeout},
		Resolver:   d.DNSResolver,
	}
	var out check.Outcome
	attempts := 1 + m.Retries
	for attempt := 1; attempt <= attempts; attempt++ {
		out = check.Run(ctx, m, deps)
		if out.Details == nil {
			out.Details = map[string]any{}
		}
		out.Details["attempt"] = attempt
		out.Details["attempts"] = attempts
		if out.Status != "down" || attempt == attempts {
			break
		}
		if !waitRetry(ctx, time.Duration(attempt)*time.Second) {
			return ctx.Err()
		}
	}
	details, err := json.Marshal(out.Details)
	if err != nil {
		return err
	}
	result := store.CheckResult{MonitorID: m.ID, Status: out.Status, LatencyMS: out.LatencyMS, Details: details, ProbeRegion: ""}
	if out.Error != "" {
		result.Error = &out.Error
	}
	result, err = d.Store.InsertCheckResult(ctx, result)
	if err != nil {
		return err
	}
	if err := d.Store.AddCheckRollup(ctx, result); err != nil {
		return err
	}
	if err := d.Store.UpdateMonitorStatus(ctx, m.ID, out.Status, result.CreatedAt); err != nil {
		return err
	}
	return d.transitionIncident(ctx, m, out)
}

// ProbeCheckResult stores a check result reported by a remote probe, then
// updates the monitor status and transitions incidents. It mirrors
// monitorCheck but accepts an externally produced outcome instead of
// running the check locally.
func (d Deps) ProbeCheckResult(ctx context.Context, probeID, probeRegion string, r *ProbeResult) error {
	m, err := d.Store.MonitorByID(ctx, r.MonitorID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.PausedAt != nil {
		return nil
	}
	out := check.Outcome{
		Status:    r.Status,
		LatencyMS: r.LatencyMS,
		Error:     r.Error,
		Details:   r.Details,
	}
	if out.Details == nil {
		out.Details = map[string]any{}
	}
	out.Details["probe"] = probeID
	out.Details["probeRegion"] = probeRegion
	details, err := json.Marshal(out.Details)
	if err != nil {
		return err
	}
	result := store.CheckResult{MonitorID: m.ID, Status: out.Status, LatencyMS: out.LatencyMS, Details: details, ProbeRegion: probeRegion}
	if out.Error != "" {
		result.Error = &out.Error
	}
	result, err = d.Store.InsertCheckResult(ctx, result)
	if err != nil {
		return err
	}
	if err := d.Store.AddCheckRollup(ctx, result); err != nil {
		return err
	}
	if err := d.Store.UpdateMonitorStatus(ctx, m.ID, out.Status, result.CreatedAt); err != nil {
		return err
	}
	return d.transitionIncident(ctx, m, out)
}

func (d Deps) transitionIncident(ctx context.Context, m store.Monitor, out check.Outcome) error {
	incidents, err := d.Store.IncidentsByMonitor(ctx, m.ID, 1)
	if err != nil {
		return err
	}
	open := false
	if len(incidents) > 0 && incidents[0].State == "open" {
		open = true
	}
	// Maintenance windows suppress alerts, not state: checks and incidents
	// still record, only the notifications are skipped.
	inMaintenance, _ := d.Store.MonitorInMaintenance(ctx, m.ID, time.Now())
	queue := func(event, subject, body string, payload []byte) error {
		if inMaintenance {
			return nil
		}
		return d.queueEventNotifications(ctx, event, subject, body, payload)
	}
	// Quorum: when required_regions > 1, a monitor is down only when that many
	// distinct regions agree. Recent down results are looked back over twice
	// the check interval so transient single-region blips don't open incidents.
	if m.RequiredRegions > 1 {
		lookback := time.Duration(m.IntervalSeconds*2) * time.Second
		downRegions, err := d.Store.DownRegions(ctx, m.ID, time.Now().Add(-lookback))
		if err != nil {
			return err
		}
		downEnough := downRegions >= m.RequiredRegions
		if out.Status == "down" {
			if !open && !downEnough {
				return nil // not enough regions agree yet
			}
			if open && !downEnough {
				// Incident exists but regions no longer agree: resolve.
				if err := d.Store.ResolveIncident(ctx, m.ID, fmt.Sprintf("quorum lost (%d regions)", downRegions)); err != nil {
					return err
				}
				payload, _ := json.Marshal(map[string]any{"monitor": m.Name, "monitorId": m.ID, "status": out.Status})
				return queue("down", m.Name+" recovered", fmt.Sprintf("quorum lost (%d regions)", downRegions)+"\n\n"+d.PublicURL, payload)
			}
		}
		if open && out.Status != "down" && downRegions < m.MinRegions {
			text := "Recovered"
			if out.LatencyMS != nil {
				text += fmt.Sprintf(" in %d ms", *out.LatencyMS)
			}
			if err := d.Store.ResolveIncident(ctx, m.ID, text); err != nil {
				return err
			}
			payload, _ := json.Marshal(map[string]any{"monitor": m.Name, "monitorId": m.ID, "status": out.Status})
			return queue("down", m.Name+" recovered", text+"\n\n"+d.PublicURL, payload)
		}
	}
	if out.Status == "down" {
		title := m.Name + " is down"
		text := "Check failed"
		if out.Error != "" {
			text += ": " + out.Error
		}
		if !open {
			inc, err := d.Store.OpenIncident(ctx, m.ID, title, text)
			if err != nil {
				return err
			}
			payload, _ := json.Marshal(map[string]any{"monitor": m.Name, "monitorId": m.ID, "incidentId": inc.ID, "error": out.Error})
			return queue("down", title, text+"\n\n"+d.PublicURL, payload)
		}
		return d.Store.AddIncidentEvent(ctx, incidents[0].ID, "Still down. "+text)
	}
	if open {
		text := "Recovered"
		if out.LatencyMS != nil {
			text += fmt.Sprintf(" in %d ms", *out.LatencyMS)
		}
		if out.Status == "degraded" {
			text += ", still degraded"
		}
		if err := d.Store.ResolveIncident(ctx, m.ID, text); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"monitor": m.Name, "monitorId": m.ID, "status": out.Status})
		return queue("down", m.Name+" recovered", text+"\n\n"+d.PublicURL, payload)
	}
	return nil
}
