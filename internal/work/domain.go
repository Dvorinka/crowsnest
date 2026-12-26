package work

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/track"
)

type domainRefreshPayload struct {
	DomainID  string `json:"domain_id"`
	Section   string `json:"section"`
	ProjectID string `json:"project_id"`
}

func (d Deps) domainRefresh(ctx context.Context, j jobs.Job) error {
	var p domainRefreshPayload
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
	domain, err := d.Store.DomainByID(ctx, p.DomainID)
	if errors.Is(err, store.ErrNotFound) {
		return nil // deleted or archived work is terminal, not a retry storm
	}
	if err != nil {
		return err
	}
	if domain.ArchivedAt != nil {
		return nil
	}
	data, err := d.lookupSection(ctx, domain, p.Section)
	if err != nil {
		msg := err.Error()
		sum := sha256.Sum256([]byte(msg))
		_, ierr := d.Store.InsertSnapshot(ctx, domain.ID, p.Section, "error", json.RawMessage(`{}`), hex.EncodeToString(sum[:]), msg)
		return ierr
	}
	snap, changed, err := track.ConfirmSnapshot(ctx, d.Store, domain.ID, p.Section, data)
	if err != nil {
		return err
	}
	_ = d.Store.QueueEvent(ctx, "domain.snapshot", "domain", domain.ID, map[string]any{"section": p.Section, "state": snap.State, "hash": snap.Hash})
	if changed {
		if p.Section == "dns" || p.Section == "tls" {
			if err := recordDomainChange(ctx, d.Store, domain, p.Section); err != nil {
				return err
			}
		}
		if err := d.notifyDomainChanges(ctx, domain); err != nil {
			return err
		}
	}
	if err := d.checkExpiry(ctx, domain, p.Section, data); err != nil {
		return err
	}
	return nil
}

// recordDomainChange syncs the domain's entity and records a confirmed DNS or
// TLS change so charts and entity detail show the marker. Failures surface to
// the job so the confirmation is retried rather than silently lost.
func recordDomainChange(ctx context.Context, st *store.Store, domain store.Domain, section string) error {
	if st == nil || st.DB() == nil {
		return fmt.Errorf("record %s change: store unavailable", section)
	}
	svc := entity.New(st.DB())
	ent, err := svc.SyncDomain(ctx, domain)
	if err != nil {
		return fmt.Errorf("record %s change: sync domain entity: %w", section, err)
	}
	if _, err := svc.RecordChangeEvent(ctx, entity.ChangeInput{
		EntityID: &ent.ID,
		Kind:     section,
		Title:    domain.Name + " " + section + " changed",
	}); err != nil {
		return fmt.Errorf("record %s change: %w", section, err)
	}
	return nil
}

type subdomainDiscoverPayload struct {
	DomainID  string `json:"domain_id"`
	ProjectID string `json:"project_id"`
}

// subdomainDiscover enumerates subdomains for a domain via CT logs and DNS
// and persists them to the subdomains table.
func (d Deps) subdomainDiscover(ctx context.Context, j jobs.Job) error {
	var p subdomainDiscoverPayload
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
	domain, err := d.Store.DomainByID(ctx, p.DomainID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if domain.ArchivedAt != nil {
		return nil
	}
	discovered, unavailable, err := intel.DiscoverSubdomainsWithOptions(ctx, domain.Name, d.DNSResolver, intel.DiscoveryOptions{DisableCRTSH: d.DisableCRTSH})
	if err != nil {
		return err
	}
	for _, s := range discovered {
		var ip string
		if s.Source == "dns" {
			ip = s.IP
		} else {
			ips, err := intel.CheckHost(ctx, s.Name, d.DNSResolver)
			if err == nil && len(ips) > 0 {
				ip = ips[0]
			}
		}
		if _, err := d.Store.UpsertSubdomain(ctx, domain.ID, s.Name, s.Source, ip); err != nil {
			d.Log.WarnContext(ctx, "upsert subdomain", "domain", domain.Name, "subdomain", s.Name, "error", err)
		}
	}
	if len(unavailable) > 0 {
		msg := "subdomain source unavailable: " + stringsJoin(unavailable, "; ")
		sum := sha256.Sum256([]byte(msg))
		if _, serr := d.Store.InsertSnapshot(ctx, domain.ID, "subdomains", "error", json.RawMessage(`{}`), hex.EncodeToString(sum[:]), msg); serr != nil {
			d.Log.WarnContext(ctx, "record subdomain source status", "domain", domain.Name, "error", serr)
		}
	} else {
		data, _ := json.Marshal(map[string]any{"sources": []string{"ct", "dns"}, "count": len(discovered)})
		sum := sha256.Sum256(data)
		if _, serr := d.Store.InsertSnapshot(ctx, domain.ID, "subdomains", "confirmed", data, hex.EncodeToString(sum[:]), ""); serr != nil {
			d.Log.WarnContext(ctx, "record subdomain source status", "domain", domain.Name, "error", serr)
		}
	}
	return nil
}

func (d Deps) lookupSection(ctx context.Context, domain store.Domain, section string) (json.RawMessage, error) {
	timeout := 15 * time.Second
	client := safenet.HTTPClient(d.AllowPrivate, timeout)
	dialer := &safenet.Dialer{AllowPrivate: d.AllowPrivate, Timeout: timeout}
	var value any
	var err error
	switch section {
	case "registration":
		value, err = intel.LookupRegistrationWithOptions(ctx, client, dialer, domain.Registrable, d.DisableRDAP)
	case "dns":
		value, err = intel.LookupDNS(ctx, d.DNSResolver, domain.Name)
	case "tls":
		value, err = intel.LookupTLS(ctx, dialer, domain.Name)
	case "hosting":
		var dnsData intel.DNSData
		if snap, snapErr := d.Store.LatestSnapshotState(ctx, domain.ID, "dns", "confirmed"); snapErr == nil {
			_ = json.Unmarshal(snap.Data, &dnsData)
		}
		if len(dnsData.Records) == 0 {
			dnsData, err = intel.LookupDNS(ctx, d.DNSResolver, domain.Name)
			if err != nil {
				break
			}
		}
		value, err = intel.LookupHosting(dnsData, d.MMDBASN, d.MMDBCity)
	case "seo":
		value, err = intel.LookupSEO(ctx, client, domain.Name)
	case "headers":
		value, err = intel.LookupHeaders(ctx, client, domain.Name)
		if err == nil && d.DataDir != "" {
			if _, faviconErr := intel.FetchFavicon(ctx, client, d.DataDir, domain.Name); faviconErr != nil {
				d.Log.DebugContext(ctx, "fetch favicon", "domain", domain.Name, "error", faviconErr)
			}
		}
	default:
		return nil, fmt.Errorf("unknown domain intelligence section %q", section)
	}
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (d Deps) notifyDomainChanges(ctx context.Context, domain store.Domain) error {
	if domain.VerifiedAt == nil {
		return nil
	}
	changes, err := d.Store.UnnotifiedDomainChanges(ctx, domain.ID)
	if err != nil || len(changes) == 0 {
		return err
	}
	lines := make([]string, 0, len(changes))
	ids := make([]int64, 0, len(changes))
	for _, c := range changes {
		ids = append(ids, c.ID)
		lines = append(lines, fmt.Sprintf("%s: %s changed", c.Section, c.Path))
	}
	payload, _ := json.Marshal(map[string]any{"domain": domain.Name, "changes": lines})
	if err := d.queueEventNotifications(ctx, "change", domain.Name+" changed", stringsJoin(lines, "\n"), payload, domainNotificationTarget(domain)); err != nil {
		return err
	}
	return d.Store.MarkDomainChangesNotified(ctx, ids)
}

func stringsJoin(in []string, sep string) string {
	if len(in) == 0 {
		return ""
	}
	out := in[0]
	for _, s := range in[1:] {
		out += sep + s
	}
	return out
}

func sortedAscending(in []int32) []int {
	out := make([]int, 0, len(in))
	for _, n := range in {
		out = append(out, int(n))
	}
	sort.Ints(out)
	return out
}

func timeField(data json.RawMessage, path ...string) *time.Time {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil
	}
	for _, part := range path {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[part]
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}

func (d Deps) checkExpiry(ctx context.Context, domain store.Domain, section string, data json.RawMessage) error {
	if domain.VerifiedAt == nil {
		return nil
	}
	var expires *time.Time
	var thresholds []int32
	kind := ""
	switch section {
	case "registration":
		expires = timeField(data, "expiresAt")
		thresholds = domain.DomainThresholds
		kind = "domain"
	case "tls":
		expires = timeField(data, "notAfter")
		thresholds = domain.CertThresholds
		kind = "certificate"
	default:
		return nil
	}
	if expires == nil {
		return nil
	}
	days := int(time.Until(*expires).Hours() / 24)
	label := "expired"
	threshold := 0
	if days >= 0 {
		for _, t := range sortedAscending(thresholds) {
			if days <= t {
				threshold = t
				break
			}
		}
		if threshold == 0 {
			return nil
		}
		label = fmt.Sprintf("%d", threshold)
	}
	eventType := fmt.Sprintf("expiry.%s.%s", kind, label)
	exists, err := d.Store.EventExists(ctx, eventType, "domain", domain.ID)
	if err != nil || exists {
		return err
	}
	if err := d.Store.QueueEvent(ctx, eventType, "domain", domain.ID, map[string]any{"expiresAt": expires, "days": days}); err != nil {
		return err
	}
	subject := fmt.Sprintf("%s %s expires in %d days", domain.Name, kind, days)
	if days < 0 {
		subject = fmt.Sprintf("%s %s has expired", domain.Name, kind)
	}
	body := fmt.Sprintf("%s %s expires at %s.\n\n%s", domain.Name, kind, expires.Format(time.RFC1123), d.PublicURL)
	payload, _ := json.Marshal(map[string]any{"domain": domain.Name, "kind": kind, "expiresAt": expires, "days": days, "threshold": label})
	return d.queueEventNotifications(ctx, "expiry", subject, body, payload, domainNotificationTarget(domain))
}
