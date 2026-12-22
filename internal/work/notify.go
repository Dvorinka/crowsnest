package work

import (
	"context"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (d Deps) notifyDrain(ctx context.Context, j jobs.Job) error {
	workspaceID := j.WorkspaceID
	if len(j.Payload) > 0 {
		var p struct {
			WorkspaceID string `json:"workspace_id"`
		}
		if err := payloadOf(j, &p); err != nil {
			return err
		}
		if p.WorkspaceID != "" {
			workspaceID = p.WorkspaceID
		}
	}
	d, ctx, err := d.forWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	settings, err := d.Store.Settings(ctx)
	if err != nil {
		return err
	}
	if delay := notify.QuietDelay(settings.QuietHours, time.Now()); delay > 0 {
		if err := d.Store.PostponeDueNotifications(ctx, delay); err != nil {
			return err
		}
		return nil
	}
	items, err := d.Store.DueNotifications(ctx, 20)
	if err != nil {
		return err
	}
	sender := notify.New(d.SMTPURL, d.SecretKey, safenet.HTTPClient(d.AllowPrivate, 15*time.Second))
	for _, item := range items {
		ch, err := d.Store.NotificationChannelByID(ctx, item.ChannelID)
		if err != nil {
			_ = d.Store.MarkNotificationFailed(ctx, item.ID, err, true)
			continue
		}
		if !ch.Enabled {
			_ = d.Store.MarkNotificationFailed(ctx, item.ID, errDisabledChannel{}, true)
			continue
		}
		err = sender.Send(ctx, notify.Channel{Kind: ch.Kind, Target: ch.Target, Config: ch.Config}, item.Subject, item.Body, item.Payload)
		if err == nil {
			if err := d.Store.MarkNotificationSent(ctx, item.ID); err != nil {
				return err
			}
			continue
		}
		if err := d.Store.MarkNotificationFailed(ctx, item.ID, err, item.Attempts+1 >= 5); err != nil {
			return err
		}
	}
	return nil
}

type errDisabledChannel struct{}

func (errDisabledChannel) Error() string { return "notification channel is disabled" }

func (d Deps) retentionSweep(ctx context.Context, j jobs.Job) error {
	settings, err := d.Store.Settings(ctx)
	if err != nil {
		return err
	}
	if err := d.Store.PruneCheckResultsByModule(ctx, settings.RetentionDays); err != nil {
		return err
	}
	if err := d.Store.PruneEvents(ctx, settings.RetentionDays); err != nil {
		return err
	}
	return d.Store.PruneCompletedJobs(ctx, settings.RetentionDays)
}

var _ = store.Notification{}
