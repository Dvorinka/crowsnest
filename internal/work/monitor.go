package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/statuspage"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type monitorCheckPayload struct {
	MonitorID string `json:"monitor_id"`
	ProjectID string `json:"project_id"`
}

func (d Deps) monitorCheck(ctx context.Context, j jobs.Job) error {
	var p monitorCheckPayload
	if err := payloadOf(j, &p); err != nil {
		return err
	}
	d, ctx, err := d.forJobProject(ctx, p.ProjectID, j.WorkspaceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	m, err := d.Store.MonitorByID(ctx, p.MonitorID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.PausedAt != nil || m.Region != "" {
		return nil
	}
	timeout := time.Duration(m.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	deps := check.Deps{
		HTTPClient:   safenet.HTTPClient(d.AllowPrivate, timeout+2*time.Second),
		Dialer:       &safenet.Dialer{AllowPrivate: d.AllowPrivate, Timeout: timeout},
		Resolver:     d.DNSResolver,
		ChromiumPath: d.ChromiumPath,
	}
	out, err := check.RunWithRetries(ctx, m, deps)
	if err != nil {
		return err
	}
	return d.recordMonitorOutcome(ctx, m, out)
}

func (d Deps) recordMonitorOutcome(ctx context.Context, m store.Monitor, out check.Outcome) error {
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
	if d.Metrics != nil {
		upVal := 0.0
		if out.Status == "up" {
			upVal = 1.0
		}
		tsMS := result.CreatedAt.UnixMilli()
		samples := []metrics.Sample{{
			Labels:      []metrics.Label{{Name: "__name__", Value: "crowsnest_uptime_up"}, {Name: "monitor", Value: m.Name}, {Name: "monitor_id", Value: m.ID}, {Name: "type", Value: m.Type}},
			TimestampMS: tsMS,
			Value:       upVal,
		}}
		if out.LatencyMS != nil {
			samples = append(samples, metrics.Sample{
				Labels:      []metrics.Label{{Name: "__name__", Value: "crowsnest_check_duration_seconds"}, {Name: "monitor", Value: m.Name}, {Name: "monitor_id", Value: m.ID}, {Name: "type", Value: m.Type}},
				TimestampMS: tsMS,
				Value:       float64(*out.LatencyMS) / 1000.0,
			})
		}
		_, _ = d.Metrics.WriteSamples(ctx, m.ProjectID, samples, nil)
	}
	return d.transitionIncident(ctx, m, out)
}

// RecordProbeRound records individual evidence and, if the round is decisive,
// one aggregate sample for uptime, monitor status and incident transitions.
func (d Deps) RecordProbeRound(ctx context.Context, dispatched store.Monitor, votes map[string]check.Outcome) error {
	d, ctx, err := d.forJobProject(ctx, dispatched.ProjectID, "")
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	m, err := d.Store.MonitorByID(ctx, dispatched.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if m.PausedAt != nil || !m.UpdatedAt.Equal(dispatched.UpdatedAt) {
		return nil
	}
	regions := strings.Split(m.Region, ",")
	status, count, downVotes := regionalStatus(regions, m.MinRegions, m.RequiredRegions, votes)
	for _, region := range regions {
		vote, ok := votes[region]
		if !ok {
			continue
		}
		details, err := json.Marshal(vote.Details)
		if err != nil {
			return err
		}
		r := store.CheckResult{MonitorID: m.ID, Status: vote.Status, LatencyMS: vote.LatencyMS, Details: details, ProbeRegion: region}
		if vote.Error != "" {
			r.Error = &vote.Error
		}
		if _, err := d.Store.InsertCheckResult(ctx, r); err != nil {
			return err
		}
	}
	if status == "" {
		return nil
	}
	out := check.Outcome{Status: status, Details: map[string]any{
		"regions": votes, "reportingRegions": count, "downRegions": downVotes,
	}}
	latencies, sum := 0, 0
	for _, vote := range votes {
		if vote.LatencyMS != nil {
			latencies++
			sum += *vote.LatencyMS
		}
	}
	if latencies > 0 {
		ms := sum / latencies
		out.LatencyMS = &ms
	}
	if status == "down" {
		out.Error = fmt.Sprintf("%d of %d regions reported a failure", downVotes, len(regions))
	}
	return d.recordMonitorOutcome(ctx, m, out)
}

func regionalStatus(regions []string, minRegions, required int, votes map[string]check.Outcome) (status string, count, down int) {
	degraded := false
	for _, region := range regions {
		switch votes[region].Status {
		case "down":
			count++
			down++
		case "degraded":
			count++
			degraded = true
		case "up":
			count++
		}
	}
	if count < minRegions {
		return "", count, down
	}
	if down >= required {
		return "down", count, down
	}
	if count-down < len(regions)-required+1 {
		return "", count, down
	}
	if down > 0 || degraded {
		return "degraded", count, down
	}
	return "up", count, down
}

func (d Deps) notifyStatusPageIncident(ctx context.Context, monitorID, incidentID, kind, title, text string) {
	n := &statuspage.Notifier{
		Store: d.Store, SMTPURL: d.SMTPURL, SecretKey: d.SecretKey,
		PublicURL: d.PublicURL, Log: d.Log,
	}
	if err := n.NotifyIncident(ctx, monitorID, incidentID, kind, title, text); err != nil && d.Log != nil {
		d.Log.WarnContext(ctx, "status page incident notification failed", "incident", incidentID, "kind", kind, "error", err)
	}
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
		target, err := d.monitorNotificationTarget(ctx, m)
		if err != nil {
			return err
		}
		return d.queueEventNotifications(ctx, event, subject, body, payload, target)
	}
	if out.Status == "down" {
		title := m.Name + " is down"
		text := "Check failed"
		if out.Error != "" {
			text += ": " + out.Error
		}
		if !open {
			inc, created, err := d.Store.OpenIncidentCreated(ctx, m.ID, title, text)
			if err != nil {
				return err
			}
			if !created {
				// Correlated monitor folded into an existing incident; the
				// incident already paged and owns escalation.
				return nil
			}
			payloadMap := map[string]any{"monitor": m.Name, "monitorId": m.ID, "incidentId": inc.ID, "error": out.Error}
			body := text + "\n\n" + d.PublicURL
			if d.PublicURL != "" && d.Store != nil {
				if tok, err := d.Store.CreateAckToken(ctx, inc.ID, "", 24*time.Hour); err == nil && tok != "" {
					ackURL := strings.TrimRight(d.PublicURL, "/") + "/ack/" + tok
					payloadMap["ackUrl"] = ackURL
					body += "\n\nAcknowledge: " + ackURL
				}
			}
			payload, _ := json.Marshal(payloadMap)
			d.notifyStatusPageIncident(ctx, m.ID, inc.ID, "incident_open", inc.Title, text)
			return queue("down", title, body, payload)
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
		d.notifyStatusPageIncident(ctx, m.ID, incidents[0].ID, "incident_resolve", incidents[0].Title, text)
		payload, _ := json.Marshal(map[string]any{"monitor": m.Name, "monitorId": m.ID, "status": out.Status})
		return queue("down", m.Name+" recovered", text+"\n\n"+d.PublicURL, payload)
	}
	return nil
}
