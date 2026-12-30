package health

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

var domainExpirySections = []string{"registration", "tls"}

// Collect gathers the project-scoped inputs and returns its health summary.
// The store must be scoped to projectID (for example st.ForProject(projectID)).
// Disabled modules are skipped entirely so rows left behind never count as
// watched or calm.
func Collect(ctx context.Context, st *store.Store, projectID string, now time.Time) (Summary, error) {
	if now.IsZero() {
		now = time.Now()
	}
	if projectID == "" {
		return Summary{}, store.ErrInvalid
	}
	scoped := st.ForProject(projectID)
	modules, err := scoped.ListProjectModules(ctx)
	if err != nil {
		return Summary{}, err
	}
	enabled := make(map[string]bool, len(modules))
	for _, m := range modules {
		enabled[m.Module] = m.Enabled
	}
	in := Input{ProjectID: projectID, Modules: enabled}

	if enabled["uptime"] {
		monitors, err := scoped.ListMonitors(ctx)
		if err != nil {
			return Summary{}, err
		}
		for _, m := range monitors {
			in.Monitors = append(in.Monitors, Monitor{
				ID:              m.ID,
				Name:            m.Name,
				Status:          m.Status,
				Paused:          m.PausedAt != nil || m.Status == "paused",
				LastCheckAt:     m.LastCheckAt,
				IntervalSeconds: m.IntervalSeconds,
			})
		}
		incidents, err := scoped.ListIncidents(ctx)
		if err != nil {
			return Summary{}, err
		}
		names := make(map[string]string, len(monitors))
		for _, m := range monitors {
			names[m.ID] = m.Name
		}
		for _, inc := range incidents {
			in.Incidents = append(in.Incidents, Incident{
				ID:          inc.ID,
				MonitorID:   inc.MonitorID,
				MonitorName: names[inc.MonitorID],
				Title:       inc.Title,
				State:       inc.State,
				StartedAt:   inc.StartedAt,
			})
		}
	}

	if enabled["domains"] {
		domains, err := scoped.ListDomains(ctx, false)
		if err != nil {
			return Summary{}, err
		}
		ids := make([]string, 0, len(domains))
		for _, d := range domains {
			ids = append(ids, d.ID)
		}
		confirmed, _, err := scoped.LatestSnapshotsForDomains(ctx, ids, domainExpirySections)
		if err != nil {
			return Summary{}, err
		}
		for _, d := range domains {
			item := Domain{
				Name:     d.Name,
				Archived: d.ArchivedAt != nil,
				Verified: d.VerifiedAt != nil,
			}
			if snaps := confirmed[d.ID]; snaps != nil {
				if snap, ok := snaps["registration"]; ok {
					item.Expiry = snapshotTime(snap.Data, "expiresAt")
				}
				if snap, ok := snaps["tls"]; ok {
					item.CertExpiry = snapshotTime(snap.Data, "notAfter")
				}
			}
			in.Domains = append(in.Domains, item)
		}
	}

	if enabled["hosts"] {
		hosts, err := scoped.ListHosts(ctx, "")
		if err != nil {
			return Summary{}, err
		}
		for _, h := range hosts {
			var lastSeen *time.Time
			if h.LastSeenAt.Valid {
				t := h.LastSeenAt.Time
				lastSeen = &t
			}
			in.Hosts = append(in.Hosts, Host{
				ID:         h.ID,
				Name:       h.Name,
				Status:     h.Status,
				LastSeenAt: lastSeen,
			})
		}
	}

	return Summarize(in, now), nil
}

func snapshotTime(raw json.RawMessage, keys ...string) *time.Time {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	for _, key := range keys {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[key]
	}
	s, ok := v.(string)
	if !ok {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}
