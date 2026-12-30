package work

import (
	"context"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/statuspage"
)

type statusPageMaintenancePayload struct {
	WorkspaceID     string `json:"workspace_id"`
	ProjectID       string `json:"project_id"`
	WindowID        string `json:"window_id"`
	Event           string `json:"event"`
	OccurrenceStart string `json:"occurrence_start"`
	OccurrenceEnd   string `json:"occurrence_end"`
}

// statusPageMaintenance emails confirmed subscribers when a maintenance window
// occurrence starts or ends. Idempotency is owned by the scheduler job check
// and the per-page audit row in status_page_notifications.
func (d Deps) statusPageMaintenance(ctx context.Context, j jobs.Job) error {
	var p statusPageMaintenancePayload
	if err := payloadOf(j, &p); err != nil {
		return err
	}
	projectID := p.ProjectID
	workspaceID := p.WorkspaceID
	if workspaceID == "" {
		workspaceID = j.WorkspaceID
	}
	if projectID == "" || p.WindowID == "" {
		return nil
	}
	st := d.Store.ForProject(projectID).ForWorkspace(workspaceID)
	w, err := st.MaintenanceWindowByID(ctx, p.WindowID)
	if err != nil {
		return nil
	}
	start, err1 := time.Parse(time.RFC3339Nano, p.OccurrenceStart)
	end, err2 := time.Parse(time.RFC3339Nano, p.OccurrenceEnd)
	if err1 != nil || err2 != nil {
		return nil
	}
	n := &statuspage.Notifier{
		Store: st, SMTPURL: d.SMTPURL, SecretKey: d.SecretKey,
		PublicURL: d.PublicURL, Log: d.Log,
	}
	return n.NotifyMaintenance(ctx, w, p.Event, start, end)
}
