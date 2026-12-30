package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/cloudflare"
	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/track"
)

type cloudflareSyncPayload struct {
	ProjectID string `json:"project_id"`
	ZoneID    string `json:"zone_id,omitempty"`
}

// cloudflareSync fetches DNS records for each tracked Cloudflare zone and
// feeds them through the existing two-observation snapshot confirmation. A
// first differing observation stays pending; the second matching observation
// confirms the change, records the domain change and queues notifications.
func (d Deps) cloudflareSync(ctx context.Context, j jobs.Job) error {
	var p cloudflareSyncPayload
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
	projectID, _ := store.ProjectFromContext(ctx)
	cred, err := d.Store.GetCloudflareCredential(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	token, err := cloudflare.DecryptToken(d.SecretKey, cred.TokenCipher)
	if err != nil {
		now := time.Now().UTC()
		_ = d.Store.MarkCloudflareZoneSyncRun(ctx, projectID, now, "stored token could not be decrypted")
		return fmt.Errorf("cloudflare sync: %w", err)
	}
	cl, err := cloudflare.NewClientWithConfig(token, cred.APIBase, safenet.HTTPClient(d.AllowPrivate, 15*time.Second))
	if err != nil {
		return err
	}
	zones, err := d.Store.ListTrackedCloudflareZonesForProject(ctx, projectID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	lastErr := ""
	synced := 0
	for _, zone := range zones {
		if p.ZoneID != "" && zone.ZoneID != p.ZoneID {
			continue
		}
		if err := d.syncCloudflareZone(ctx, cl, zone); err != nil {
			lastErr = err.Error()
			_ = d.Store.MarkCloudflareZoneSynced(ctx, projectID, zone.ZoneID, now, lastErr)
			continue
		}
		_ = d.Store.MarkCloudflareZoneSynced(ctx, projectID, zone.ZoneID, now, "")
		synced++
	}
	_ = d.Store.MarkCloudflareZoneSyncRun(ctx, projectID, now, lastErr)
	if synced == 0 && lastErr != "" {
		return errors.New("cloudflare sync failed: " + lastErr)
	}
	return nil
}

func (d Deps) syncCloudflareZone(ctx context.Context, cl *cloudflare.Client, zone store.CloudflareZone) error {
	if zone.DomainID == "" {
		return fmt.Errorf("zone %s is not linked to a tracked domain", zone.ZoneName)
	}
	domain, err := d.Store.DomainByID(ctx, zone.DomainID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("tracked domain %s no longer exists", zone.DomainID)
	}
	if err != nil {
		return err
	}
	if domain.ArchivedAt != nil {
		return nil
	}
	records, err := cl.ListDNSRecords(ctx, zone.ZoneID)
	if err != nil {
		return fmt.Errorf("list dns records for %s: %w", zone.ZoneName, err)
	}
	dns := intel.DNSData{Nameservers: zone.NameServers, Resolver: "cloudflare"}
	for _, rec := range records {
		if strings.EqualFold(rec.Type, "SOA") {
			continue
		}
		ttl := uint32(0)
		if rec.TTL > 0 {
			ttl = uint32(rec.TTL)
		}
		dns.Records = append(dns.Records, intel.DNSRecord{
			Type: rec.Type, Name: rec.Name, Value: rec.Content, TTL: ttl, Priority: rec.Priority,
		})
	}
	data, err := json.Marshal(dns)
	if err != nil {
		return err
	}
	snap, changed, err := track.ConfirmSnapshot(ctx, d.Store, domain.ID, "dns", data)
	if err != nil {
		return err
	}
	_ = d.Store.QueueEvent(ctx, "domain.snapshot", "domain", domain.ID, map[string]any{
		"section": "dns", "state": snap.State, "hash": snap.Hash, "source": "cloudflare",
	})
	if changed {
		if err := recordDomainChange(ctx, d.Store, domain, "dns"); err != nil {
			return err
		}
		if err := d.notifyDomainChanges(ctx, domain); err != nil {
			return err
		}
	}
	return nil
}
