// Package health is the single server-side truth about whether a project is
// watched and whether what it watches is fine. Home, the menu, Hosts, status
// page preview, CLI and MCP all read the same summary.
//
// The five states are deliberately separate:
//
//   - needs: something is failing now or already expired
//   - soon: something is degrading or expires within the warning window
//   - stale: a check or host last reported longer ago than its cadence allows
//   - unwatched: nothing is watching it yet (paused, waiting, unverified, unknown)
//   - calm: watched and currently fine
//
// Paused, pending, unverified and unknown entities are never placed in calm,
// and a project with no watched entities is unwatched rather than calm.
package health

import (
	"sort"
	"time"
)

const (
	StateNeeds     = "needs"
	StateSoon      = "soon"
	StateStale     = "stale"
	StateUnwatched = "unwatched"
	StateCalm      = "calm"
)

const (
	// A check whose last result is older than three cadences (at least three
	// minutes) is stale for this summary instead of being called fine.
	checkStaleFloor = 3 * time.Minute
	// A host still marked up but whose last heartbeat is older than this is
	// stale. MarkSilentHostsDown uses max(60s, 3*interval) for the transition
	// to down; a record that has not transitioned yet must not read as calm.
	hostStaleAfter = 3 * time.Minute
)

// Item is one thing the health summary talks about.
type Item struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Reason    string     `json:"reason"`
	Detail    string     `json:"detail,omitempty"`
	ProjectID string     `json:"projectId,omitempty"`
	Days      *int       `json:"days,omitempty"`
	At        *time.Time `json:"at,omitempty"`
}

// Counts summarizes the five buckets. Watched = needs + soon + stale + calm;
// Total includes unwatched entries as well.
type Counts struct {
	Needs     int `json:"needs"`
	Soon      int `json:"soon"`
	Stale     int `json:"stale"`
	Unwatched int `json:"unwatched"`
	Calm      int `json:"calm"`
	Watched   int `json:"watched"`
	Total     int `json:"total"`
}

// Summary is one project's health, computed by Summarize.
type Summary struct {
	ProjectID string `json:"projectId"`
	State     string `json:"state"`
	Counts    Counts `json:"counts"`
	Needs     []Item `json:"needs"`
	Soon      []Item `json:"soon"`
	Stale     []Item `json:"stale"`
	Unwatched []Item `json:"unwatched"`
	Calm      []Item `json:"calm"`
}

// Monitor is the health-relevant part of a stored monitor.
type Monitor struct {
	ID              string
	Name            string
	Status          string
	Paused          bool
	LastCheckAt     *time.Time
	IntervalSeconds int
	DomainName      string
}

// Domain is the health-relevant part of a tracked domain. Expiry and
// CertExpiry are the confirmed snapshot values, if any.
type Domain struct {
	Name       string
	Archived   bool
	Verified   bool
	Expiry     *time.Time
	CertExpiry *time.Time
}

// Incident is an open or resolved incident.
type Incident struct {
	ID          string
	MonitorID   string
	MonitorName string
	Title       string
	State       string
	StartedAt   time.Time
}

// Host is the health-relevant part of a host. Status is the stored liveness
// value (up, down, pending); LastSeenAt is nil before the first report.
type Host struct {
	ID         string
	Name       string
	Status     string
	LastSeenAt *time.Time
}

// Input is everything Summarize reads. Modules maps a module name (uptime,
// domains, hosts) to its enablement; a disabled module's entities are ignored
// so stale rows from before it was switched off never read as healthy or down.
type Input struct {
	ProjectID string
	Modules   map[string]bool
	Monitors  []Monitor
	Domains   []Domain
	Incidents []Incident
	Hosts     []Host
}

// Summarize computes the health summary for one project at now.
func Summarize(in Input, now time.Time) Summary {
	if now.IsZero() {
		now = time.Now()
	}
	s := Summary{
		ProjectID: in.ProjectID,
		Needs:     []Item{},
		Soon:      []Item{},
		Stale:     []Item{},
		Unwatched: []Item{},
		Calm:      []Item{},
	}
	moduleEnabled := func(module string) bool {
		if in.Modules == nil {
			return true
		}
		return in.Modules[module]
	}

	openIncidentMonitors := map[string]bool{}
	if moduleEnabled("uptime") {
		for _, inc := range in.Incidents {
			if inc.State != "open" {
				continue
			}
			openIncidentMonitors[inc.MonitorID] = true
			name := inc.MonitorName
			if name == "" {
				name = inc.Title
			}
			started := inc.StartedAt.UTC()
			s.add(Item{
				ID:        "incident:" + inc.ID,
				Kind:      "incident",
				Name:      name,
				Status:    "down",
				Reason:    "incident_open",
				Detail:    inc.Title,
				ProjectID: in.ProjectID,
				At:        &started,
			}, StateNeeds)
		}
	}

	if moduleEnabled("uptime") {
		for _, m := range in.Monitors {
			if openIncidentMonitors[m.ID] {
				continue
			}
			s.addMonitor(m, in.ProjectID, now)
		}
	}

	if moduleEnabled("domains") {
		for _, d := range in.Domains {
			s.addDomain(d, in.ProjectID, now)
		}
	}

	if moduleEnabled("hosts") {
		for _, h := range in.Hosts {
			s.addHost(h, in.ProjectID, now)
		}
	}

	sortItems(s.Needs, needsRank)
	sortItems(s.Soon, soonRank)
	sortItems(s.Stale, nameRank)
	sortItems(s.Unwatched, nameRank)
	sortItems(s.Calm, nameRank)

	s.Counts = Counts{
		Needs:     len(s.Needs),
		Soon:      len(s.Soon),
		Stale:     len(s.Stale),
		Unwatched: len(s.Unwatched),
		Calm:      len(s.Calm),
	}
	s.Counts.Watched = s.Counts.Needs + s.Counts.Soon + s.Counts.Stale + s.Counts.Calm
	s.Counts.Total = s.Counts.Watched + s.Counts.Unwatched
	switch {
	case s.Counts.Needs > 0:
		s.State = StateNeeds
	case s.Counts.Soon > 0:
		s.State = StateSoon
	case s.Counts.Stale > 0:
		s.State = StateStale
	case s.Counts.Unwatched > 0:
		s.State = StateUnwatched
	case s.Counts.Calm > 0:
		s.State = StateCalm
	default:
		// Nothing watched at all is never "calm".
		s.State = StateUnwatched
	}
	return s
}

func (s *Summary) add(item Item, bucket string) {
	switch bucket {
	case StateNeeds:
		s.Needs = append(s.Needs, item)
	case StateSoon:
		s.Soon = append(s.Soon, item)
	case StateStale:
		s.Stale = append(s.Stale, item)
	case StateUnwatched:
		s.Unwatched = append(s.Unwatched, item)
	default:
		s.Calm = append(s.Calm, item)
	}
}

func (s *Summary) addMonitor(m Monitor, projectID string, now time.Time) {
	item := Item{ID: "check:" + m.ID, Kind: "check", Name: m.Name, ProjectID: projectID}
	switch {
	case m.Paused:
		item.Status, item.Reason = "off", "check_paused"
		item.Detail = "This check is paused and is not watching anything."
		s.add(item, StateUnwatched)
		return
	case m.Status == "down":
		item.Status, item.Reason = "down", "check_down"
		if m.LastCheckAt != nil {
			at := m.LastCheckAt.UTC()
			item.At = &at
		}
		s.add(item, StateNeeds)
		return
	case m.LastCheckAt == nil:
		item.Status, item.Reason = "off", "check_waiting"
		item.Detail = "Waiting for the first check result."
		s.add(item, StateUnwatched)
		return
	}

	at := m.LastCheckAt.UTC()
	item.At = &at
	staleAfter := 3 * time.Duration(m.IntervalSeconds) * time.Second
	if staleAfter < checkStaleFloor {
		staleAfter = checkStaleFloor
	}
	if now.Sub(at) > staleAfter {
		item.Status, item.Reason = "stale", "check_stale"
		item.Detail = "No check result within the expected cadence."
		s.add(item, StateStale)
		return
	}
	switch m.Status {
	case "degraded", "warn":
		item.Status, item.Reason = "warn", "check_degraded"
		item.Detail = "The check is slower than its threshold or failing in some regions."
		s.add(item, StateSoon)
	case "up":
		item.Status, item.Reason = "up", "check_up"
		s.add(item, StateCalm)
	default:
		// An unknown status is not evidence of health.
		item.Status, item.Reason = "off", "check_unknown"
		item.Detail = "The last result has an unknown status."
		s.add(item, StateUnwatched)
	}
}

func (s *Summary) addDomain(d Domain, projectID string, now time.Time) {
	if d.Archived {
		return
	}
	domainItem := Item{ID: "domain:" + d.Name, Kind: "domain", Name: d.Name, ProjectID: projectID}
	if d.Expiry != nil {
		days := daysUntil(*d.Expiry, now)
		domainItem.Days = &days
		switch {
		case days <= 0:
			domainItem.Status, domainItem.Reason = "down", "domain_expired"
			domainItem.Detail = "Registration has expired."
			s.add(domainItem, StateNeeds)
		case days <= 14:
			domainItem.Status, domainItem.Reason = "down", "domain_critical"
			domainItem.Detail = "Registration ends within 14 days."
			s.add(domainItem, StateNeeds)
		case days <= 45:
			domainItem.Status, domainItem.Reason = "warn", "domain_soon"
			domainItem.Detail = "Registration ends within 45 days."
			s.add(domainItem, StateSoon)
		case !d.Verified:
			domainItem.Status, domainItem.Reason = "off", "domain_unverified"
			domainItem.Detail = "Verify ownership to start full checks."
			s.add(domainItem, StateUnwatched)
		default:
			domainItem.Status, domainItem.Reason = "up", "domain_up"
			s.add(domainItem, StateCalm)
		}
	} else if !d.Verified {
		domainItem.Status, domainItem.Reason = "off", "domain_unverified"
		domainItem.Detail = "Verify ownership to start full checks."
		s.add(domainItem, StateUnwatched)
	} else {
		domainItem.Status, domainItem.Reason = "off", "domain_unknown"
		domainItem.Detail = "No registration expiry data has been confirmed."
		s.add(domainItem, StateUnwatched)
	}

	if d.CertExpiry == nil {
		return
	}
	certItem := Item{ID: "cert:" + d.Name, Kind: "cert", Name: d.Name, ProjectID: projectID}
	certDays := daysUntil(*d.CertExpiry, now)
	certItem.Days = &certDays
	switch {
	case certDays <= 0:
		certItem.Status, certItem.Reason = "down", "cert_expired"
		certItem.Detail = "The certificate has expired."
		s.add(certItem, StateNeeds)
	case certDays <= 14:
		certItem.Status, certItem.Reason = "down", "cert_critical"
		certItem.Detail = "The certificate ends within 14 days."
		s.add(certItem, StateNeeds)
	case certDays <= 45:
		certItem.Status, certItem.Reason = "warn", "cert_soon"
		certItem.Detail = "The certificate ends within 45 days."
		s.add(certItem, StateSoon)
	default:
		certItem.Status, certItem.Reason = "up", "cert_up"
		s.add(certItem, StateCalm)
	}
}

func (s *Summary) addHost(h Host, projectID string, now time.Time) {
	item := Item{ID: "host:" + h.ID, Kind: "host", Name: h.Name, ProjectID: projectID}
	if h.LastSeenAt != nil {
		at := h.LastSeenAt.UTC()
		item.At = &at
	}
	status := h.Status
	switch status {
	case "down":
		item.Status, item.Reason = "down", "host_down"
		item.Detail = "The agent has not checked in."
		s.add(item, StateNeeds)
	case "degraded", "warn":
		item.Status, item.Reason = "warn", "host_degraded"
		item.Detail = "The host is reporting pressure."
		s.add(item, StateSoon)
	case "up":
		if h.LastSeenAt == nil {
			item.Status, item.Reason = "off", "host_never_seen"
			item.Detail = "Waiting for the first host report."
			s.add(item, StateUnwatched)
			return
		}
		if now.Sub(h.LastSeenAt.UTC()) > hostStaleAfter {
			item.Status, item.Reason = "stale", "host_stale"
			item.Detail = "The host has not reported within its expected cadence."
			s.add(item, StateStale)
			return
		}
		item.Status, item.Reason = "up", "host_up"
		s.add(item, StateCalm)
	case "pending", "":
		item.Status, item.Reason = "off", "host_pending"
		item.Detail = "Waiting for the first host report."
		s.add(item, StateUnwatched)
	default:
		item.Status, item.Reason = "off", "host_unknown"
		item.Detail = "The host has an unknown status."
		s.add(item, StateUnwatched)
	}
}

// daysUntil matches the domain health rule: whole days rounded up so the 14
// and 45 day boundaries agree with the domain summary.
func daysUntil(at, now time.Time) int {
	hours := at.Sub(now).Hours() / 24
	days := int(hours)
	if float64(days) < hours {
		days++
	}
	return days
}

func sortItems(items []Item, rank func(Item) int) {
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := rank(items[i]), rank(items[j])
		if ri != rj {
			return ri < rj
		}
		if items[i].Days != nil && items[j].Days != nil && *items[i].Days != *items[j].Days {
			return *items[i].Days < *items[j].Days
		}
		if items[i].At != nil && items[j].At != nil && !items[i].At.Equal(*items[j].At) {
			return items[i].At.Before(*items[j].At)
		}
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		if items[i].Kind != items[j].Kind {
			return kindOrder(items[i].Kind) < kindOrder(items[j].Kind)
		}
		return items[i].ID < items[j].ID
	})
}

func kindOrder(kind string) int {
	switch kind {
	case "incident":
		return 0
	case "check":
		return 1
	case "host":
		return 2
	case "domain":
		return 3
	case "cert":
		return 4
	default:
		return 5
	}
}

func needsRank(it Item) int {
	switch {
	case it.Kind == "incident":
		return 0
	case it.Reason == "check_down":
		return 1
	case it.Reason == "host_down":
		return 2
	case it.Kind == "domain" || it.Kind == "cert":
		return 3
	default:
		return 4
	}
}

func soonRank(it Item) int {
	switch it.Kind {
	case "check":
		return 0
	case "host":
		return 1
	default:
		return 2
	}
}

func nameRank(it Item) int {
	return 0
}
