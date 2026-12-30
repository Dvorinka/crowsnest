package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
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
	httpClient := safenet.HTTPClient(d.AllowPrivate, 15*time.Second)
	sender := notify.New(d.SMTPURL, d.SecretKey, httpClient)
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
		if ch.Kind == "webpush" {
			err = d.deliverWebPush(ctx, httpClient, settings.PublicURL, ch, item.Subject, item.Body)
		} else {
			err = sender.Send(ctx, notify.Channel{
				Kind:           ch.Kind,
				Target:         ch.Target,
				Config:         ch.Config,
				IdempotencyKey: fmt.Sprintf("crowsnest-notif-%d", item.ID),
			}, item.Subject, item.Body, item.Payload)
		}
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

func (d Deps) deliverWebPush(ctx context.Context, client *http.Client, publicURL string, ch store.NotificationChannel, subject, body string) error {
	subs, err := d.Store.ActiveWebPushSubscriptions(ctx, ch.Target)
	if err != nil {
		return err
	}
	if len(subs) == 0 {
		return fmt.Errorf("no active web push subscriptions")
	}
	pub, priv, err := d.Store.GetOrCreateVAPIDKeys(ctx)
	if err != nil {
		return err
	}
	var cfg struct {
		Urgency string `json:"urgency"`
	}
	if len(ch.Config) > 0 {
		_ = json.Unmarshal(ch.Config, &cfg)
	}
	targetURL := strings.TrimRight(publicURL, "/") + "/incidents"
	if publicURL == "" {
		targetURL = "/"
	}
	msg, err := json.Marshal(map[string]string{"title": subject, "body": body, "url": targetURL})
	if err != nil {
		return err
	}
	keys := notify.VAPIDKeys{PublicKey: pub, PrivateKey: priv}
	delivered := 0
	var lastErr error
	for _, sub := range subs {
		err := notify.SendWebPush(ctx, client, notify.WebPushSubscription{
			Endpoint: sub.Endpoint, P256DH: sub.P256DH, Auth: sub.Auth,
		}, keys, publicURL, cfg.Urgency, msg)
		if err == nil {
			delivered++
			_ = d.Store.TouchWebPushSubscription(ctx, sub.ID)
			continue
		}
		if errors.Is(err, notify.ErrSubscriptionExpired) {
			_ = d.Store.RevokeWebPushSubscription(ctx, sub.ID, "")
			continue
		}
		lastErr = err
	}
	if delivered == 0 && lastErr != nil {
		return lastErr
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
	if err := d.Store.PruneEventsByModule(ctx, settings.RetentionDays); err != nil {
		return err
	}
	if err := d.Store.PruneErrorEventsByModule(ctx, settings.RetentionDays); err != nil {
		return err
	}
	if err := d.Store.EnsureErrorEventPartitions(ctx, 3); err != nil {
		return err
	}
	if d.Telemetry != nil && d.Telemetry.Enabled() && d.Telemetry.Available(ctx) {
		if settings.RetentionDays > 0 {
			cutoff := time.Now().UTC().AddDate(0, 0, -settings.RetentionDays)
			if _, err := d.Telemetry.DropBefore(ctx, cutoff); err != nil {
				return err
			}
		}
		// Disk ceiling (default 5 GiB): drop the oldest day when the store
		// footprint crosses it, before waiting for the retention window.
		const telemetryDiskCeiling = 5 << 30
		if usage, err := d.Telemetry.DiskUsage(ctx); err == nil && usage.TotalBytes > telemetryDiskCeiling {
			cutoff := time.Now().UTC().Add(-24 * time.Hour)
			if _, err := d.Telemetry.DropBefore(ctx, cutoff); err != nil {
				return err
			}
			if d.Log != nil {
				d.Log.WarnContext(ctx, "telemetry disk ceiling exceeded; dropped oldest day", "bytes", usage.TotalBytes, "ceiling", int64(telemetryDiskCeiling))
			}
		}
	}
	return d.Store.PruneCompletedJobs(ctx)
}

var _ = store.Notification{}
