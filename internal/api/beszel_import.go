package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/track"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

const (
	beszelImportSource   = "beszel-fork"
	maxBeszelDomains     = 5000
	maxBeszelSQLiteBytes = 100 << 20
)

type BeszelImportedDomain struct {
	Domain store.Domain
	Action string
}

type BeszelImportSkipped struct {
	Name   string
	Reason string
}

type BeszelImportResult struct {
	Imported         []BeszelImportedDomain
	Skipped          []BeszelImportSkipped
	ImportedMonitors []BeszelImportedMonitor
	SkippedMonitors  []BeszelImportSkipped
	ImportedSystems  []BeszelImportedSystem
	ImportedAlerts   []BeszelImportedAlert
	SkippedUsers     []BeszelSkippedUser
	Warnings         []string
	Domains          int
	Snapshots        int
	Monitors         int
	Systems          int
	Alerts           int
}

type beszelSQLiteObjects struct {
	Domains         []map[string]any
	Monitors        []map[string]any
	MonitorsPresent bool
	Adoption        *beszelAdoptionObjects
	Warnings        []string
}

// ImportBeszelSQLite imports the supported PocketBase collections from a
// read-only SQLite snapshot. It intentionally takes no queue so importing can
// never enqueue checks or notification delivery.
func ImportBeszelSQLite(ctx context.Context, st *store.Store, path string, dryRun bool) (BeszelImportResult, error) {
	result := BeszelImportResult{
		Imported:         []BeszelImportedDomain{},
		Skipped:          []BeszelImportSkipped{},
		ImportedMonitors: []BeszelImportedMonitor{},
		SkippedMonitors:  []BeszelImportSkipped{},
		ImportedSystems:  []BeszelImportedSystem{},
		ImportedAlerts:   []BeszelImportedAlert{},
		SkippedUsers:     []BeszelSkippedUser{},
		Warnings:         []string{},
	}
	objects, err := readBeszelSQLiteObjects(ctx, path)
	if err != nil {
		return result, err
	}
	if len(objects.Domains) > maxBeszelDomains {
		return result, fmt.Errorf("import at most %d Beszel domains at once", maxBeszelDomains)
	}
	result.Warnings = append(result.Warnings, objects.Warnings...)

	existing, err := st.ListDomains(ctx, true)
	if err != nil {
		return result, err
	}
	bySource := map[string]store.Domain{}
	byName := map[string]store.Domain{}
	for _, domain := range existing {
		byName[domain.Name] = domain
		if domain.Source != "" && domain.SourceID != "" {
			bySource[beszelSourceKey(domain.Source, domain.SourceID)] = domain
		}
	}
	seenSources := map[string]bool{}
	seenNames := map[string]bool{}
	for _, raw := range objects.Domains {
		sourceID := kumaIDString(raw["id"])
		if sourceID == "" {
			beszelSkip(&result, "", "domain requires an id")
			continue
		}
		if seenSources[sourceID] {
			beszelSkip(&result, sourceID, "duplicate Beszel domain source id")
			continue
		}
		seenSources[sourceID] = true
		normalized, err := intel.NormalizeDomain(kumaString(raw, "domain_name"))
		if err != nil {
			beszelSkip(&result, sourceID, "domain_name is not a valid domain")
			continue
		}
		if seenNames[normalized.Name] {
			beszelSkip(&result, sourceID, "duplicate normalized domain name")
			continue
		}
		seenNames[normalized.Name] = true

		current, found := bySource[beszelSourceKey(beszelImportSource, sourceID)]
		action := "created"
		if found {
			action = "updated"
		} else if candidate, ok := byName[normalized.Name]; ok {
			if candidate.Source != "" || candidate.SourceID != "" {
				beszelSkip(&result, sourceID, "domain name belongs to another import source")
				continue
			}
			current, found, action = candidate, true, "adopted"
		}
		var currentState *store.Domain
		if found {
			currentState = &current
		}
		desired, snapshots, mappingWarnings := beszelDomainFromRowWithCurrent(raw, normalized, currentState)
		result.Warnings = append(result.Warnings, mappingWarnings...)
		desired.Source = beszelImportSource
		desired.SourceID = sourceID
		if found {
			desired.ID = current.ID
			desired.VerificationToken = current.VerificationToken
		} else {
			token, err := randomToken()
			if err != nil {
				return result, fmt.Errorf("create Beszel verification token: %w", err)
			}
			desired.VerificationToken = token
		}

		coreChanged, snapshotsToWrite, preservationWarnings, err := planBeszelDomain(ctx, st, current, found, desired, snapshots)
		if err != nil {
			return result, err
		}
		result.Warnings = append(result.Warnings, preservationWarnings...)
		if !coreChanged && len(snapshotsToWrite) == 0 {
			continue
		}
		if dryRun {
			result.Imported = append(result.Imported, BeszelImportedDomain{Domain: desired, Action: action})
			result.Domains++
			result.Snapshots += len(snapshotsToWrite)
			continue
		}
		imported, err := st.ImportDomain(ctx, desired, snapshotsToWrite)
		if errors.Is(err, store.ErrExists) {
			beszelSkip(&result, sourceID, "domain conflicts with an existing domain")
			continue
		}
		if err != nil {
			return result, fmt.Errorf("import Beszel domain %s: %w", sourceID, err)
		}
		if !imported.DomainChanged && imported.SnapshotsInserted == 0 {
			continue
		}
		result.Imported = append(result.Imported, BeszelImportedDomain{Domain: imported.Domain, Action: imported.Action})
		result.Domains++
		result.Snapshots += imported.SnapshotsInserted
		byName[imported.Domain.Name] = imported.Domain
		bySource[beszelSourceKey(imported.Domain.Source, imported.Domain.SourceID)] = imported.Domain
	}

	if len(objects.Monitors) > 0 {
		if err := importBeszelMonitors(ctx, st, objects.Monitors, dryRun, &result); err != nil {
			return result, err
		}
	}
	if objects.Adoption != nil {
		result.Warnings = append(result.Warnings, objects.Adoption.Warnings...)
		if err := importBeszelSystems(ctx, st, objects.Adoption, dryRun, &result); err != nil {
			return result, err
		}
		if err := importBeszelAlerts(ctx, st, objects.Adoption, dryRun, &result); err != nil {
			return result, err
		}
		if err := importBeszelUsers(ctx, st, objects.Adoption, dryRun, &result); err != nil {
			return result, err
		}
		if err := importBeszelNetworkMonitors(ctx, st, objects.Adoption, dryRun, &result); err != nil {
			return result, err
		}
	}
	return result, nil
}

func beszelSourceKey(source, sourceID string) string {
	return source + "\x00" + sourceID
}

func beszelSkip(result *BeszelImportResult, sourceID, reason string) {
	name := "domain"
	if sourceID != "" {
		name += ":" + sourceID
	}
	result.Skipped = append(result.Skipped, BeszelImportSkipped{Name: name, Reason: reason})
	result.Warnings = append(result.Warnings, "Beszel "+name+": "+reason)
}

func readBeszelSQLiteObjects(ctx context.Context, path string) (*beszelSQLiteObjects, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("open Beszel PocketBase database: %w", err)
	}
	if info.IsDir() || info.Size() == 0 || info.Size() > maxBeszelSQLiteBytes {
		return nil, fmt.Errorf("Beszel PocketBase database must be a non-empty file up to %d bytes", maxBeszelSQLiteBytes)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve Beszel PocketBase path: %w", err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, fmt.Errorf("open Beszel PocketBase database: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("open Beszel PocketBase database read-only: %w", err)
	}

	exists, err := kumaSQLiteTableExists(ctx, db, "domains")
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("Beszel PocketBase database has no domains collection")
	}
	columns, err := kumaSQLiteTableColumns(ctx, db, "domains")
	if err != nil {
		return nil, err
	}
	if !columns["id"] || !columns["domain_name"] {
		return nil, fmt.Errorf("Beszel domains collection is missing required id/domain_name fields")
	}
	domains, err := readSQLiteTable(ctx, db, "domains", maxBeszelDomains, "Beszel", false)
	if err != nil {
		return nil, err
	}
	objects := &beszelSQLiteObjects{Domains: domains, Warnings: []string{}}

	hasMonitors, err := kumaSQLiteTableExists(ctx, db, "monitors")
	if err != nil {
		return nil, err
	}
	if hasMonitors {
		monitorColumns, err := kumaSQLiteTableColumns(ctx, db, "monitors")
		if err != nil {
			return nil, err
		}
		if !monitorColumns["id"] || !monitorColumns["name"] || !monitorColumns["type"] {
			objects.Warnings = append(objects.Warnings, "Beszel monitors collection is missing required id/name/type fields; monitor rows were not imported")
		} else {
			monitorRows, err := readSQLiteTable(ctx, db, "monitors", maxBeszelMonitors, "Beszel", false)
			if err != nil {
				return nil, err
			}
			objects.Monitors = monitorRows
			objects.MonitorsPresent = true
		}
	}

	tables, err := beszelCollectionTables(ctx, db)
	if err != nil {
		return nil, err
	}
	for _, table := range tables {
		if table == "monitors" && objects.MonitorsPresent {
			continue
		}
		switch table {
		case "systems", "fingerprints", "alerts", "users", "network_monitors":
			continue
		}
		quoted := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
		var count int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM `+quoted).Scan(&count); err != nil {
			return nil, fmt.Errorf("inspect Beszel %s collection: %w", table, err)
		}
		if count > 0 {
			objects.Warnings = append(objects.Warnings, "Beszel "+table+" collection was found but is not imported by this domain slice")
		}
	}

	adoption, err := readBeszelAdoptionObjects(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("read Beszel adoption collections: %w", err)
	}
	objects.Adoption = adoption
	return objects, nil
}

func beszelCollectionTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name <> 'domains'
		AND name NOT GLOB '_*' AND name NOT GLOB 'sqlite_*' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("inspect Beszel collections: %w", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("inspect Beszel collection name: %w", err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("inspect Beszel collections: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close Beszel collection inventory: %w", err)
	}
	return tables, nil
}

func planBeszelDomain(ctx context.Context, st *store.Store, current store.Domain, found bool, desired store.Domain, snapshots []store.DomainImportSnapshot) (bool, []store.DomainImportSnapshot, []string, error) {
	coreChanged := !found || !beszelDomainCoreEqual(current, desired)
	var toWrite []store.DomainImportSnapshot
	var warnings []string
	for _, snapshot := range snapshots {
		if !found {
			toWrite = append(toWrite, snapshot)
			continue
		}
		latest, err := st.LatestSnapshot(ctx, current.ID, snapshot.Section)
		if errors.Is(err, store.ErrNotFound) {
			toWrite = append(toWrite, snapshot)
			continue
		}
		if err != nil {
			return false, nil, nil, err
		}
		if latest.Source == "" || latest.Source != desired.Source || latest.SourceID != desired.SourceID {
			warnings = append(warnings, "Beszel domain "+desired.SourceID+": existing user-managed "+snapshot.Section+" snapshot was preserved")
			continue
		}
		if latest.Hash != snapshot.Hash {
			toWrite = append(toWrite, snapshot)
		}
	}
	return coreChanged, toWrite, warnings, nil
}

func beszelDomainCoreEqual(a, b store.Domain) bool {
	return a.Name == b.Name && a.UnicodeName == b.UnicodeName && a.Registrable == b.Registrable &&
		slices.Equal(a.Tags, b.Tags) && slices.Equal(a.DomainThresholds, b.DomainThresholds) &&
		slices.Equal(a.CertThresholds, b.CertThresholds) && (a.ArchivedAt == nil) == (b.ArchivedAt == nil) &&
		a.Source == b.Source && a.SourceID == b.SourceID
}

func beszelDomainFromRow(raw map[string]any, normalized intel.NormalizedName) (store.Domain, []store.DomainImportSnapshot, []string) {
	return beszelDomainFromRowWithCurrent(raw, normalized, nil)
}

func beszelDomainFromRowWithCurrent(raw map[string]any, normalized intel.NormalizedName, current *store.Domain) (store.Domain, []store.DomainImportSnapshot, []string) {
	warnings := []string{}
	created := beszelTime(raw, "created")
	updated := beszelTime(raw, "updated")
	lastChecked := beszelTime(raw, "last_checked")
	for _, key := range []string{"created", "updated", "last_checked"} {
		if beszelFieldPresent(raw, key) && beszelTime(raw, key).IsZero() {
			warnings = append(warnings, "Beszel domain: invalid "+key+" timestamp was not imported")
		}
	}

	active, activeKnown := beszelBoolField(raw, "active")
	sslAlertsEnabled, sslAlertsKnown := beszelBoolField(raw, "ssl_alert_enabled")
	var archived *time.Time
	switch {
	case !activeKnown && current != nil:
		if current.ArchivedAt != nil {
			at := *current.ArchivedAt
			archived = &at
		}
		warnings = append(warnings, "Beszel domain: invalid or missing active value; existing archive state was preserved")
	case !activeKnown:
		warnings = append(warnings, "Beszel domain: invalid or missing active value; new domain was created active")
	case !active:
		at := updated
		if at.IsZero() {
			at = lastChecked
		}
		if at.IsZero() {
			at = created
		}
		if at.IsZero() {
			at = time.Now()
		}
		archived = &at
	}

	domainThresholds := []int32{30, 14, 7, 1}
	if value, ok := beszelInt(raw, "alert_days_before"); ok && value > 0 && value <= 365 {
		domainThresholds = []int32{int32(value)}
	} else if beszelFieldPresent(raw, "alert_days_before") {
		warnings = append(warnings, "Beszel domain: invalid alert_days_before; default thresholds were retained")
	}

	certThresholds := []int32{14, 7, 3, 1}
	if !sslAlertsKnown && current != nil {
		certThresholds = append([]int32{}, current.CertThresholds...)
		warnings = append(warnings, "Beszel domain: invalid or missing ssl_alert_enabled value; existing certificate thresholds were preserved")
	} else if !sslAlertsKnown {
		certThresholds = []int32{}
		warnings = append(warnings, "Beszel domain: invalid or missing ssl_alert_enabled value; certificate alerts were disabled for the new domain")
	} else if !sslAlertsEnabled {
		certThresholds = []int32{}
	} else if value, ok := beszelInt(raw, "ssl_alert_days"); ok && value > 0 && value <= 365 {
		certThresholds = []int32{int32(value)}
	} else {
		warnings = append(warnings, "Beszel domain: certificate alerts are enabled without a valid ssl_alert_days; default thresholds were retained")
	}

	tags, tagWarnings := beszelTags(raw)
	warnings = append(warnings, tagWarnings...)
	domain := store.Domain{
		Name:             normalized.Name,
		UnicodeName:      normalized.UnicodeName,
		Registrable:      normalized.Registrable,
		Tags:             tags,
		DomainThresholds: domainThresholds,
		CertThresholds:   certThresholds,
		ArchivedAt:       archived,
		CreatedAt:        created,
		UpdatedAt:        updated,
	}
	snapshots, snapshotWarnings := beszelSnapshots(raw, lastChecked)
	warnings = append(warnings, snapshotWarnings...)
	if fields := beszelUnsupportedFields(raw); len(fields) > 0 {
		warnings = append(warnings, "Beszel domain: unsupported fields were not imported: "+strings.Join(fields, ", "))
	}
	return domain, snapshots, warnings
}

func beszelTags(raw map[string]any) ([]string, []string) {
	values, warnings := beszelStringSliceWarnings(raw, "tags")
	out := []string{}
	for _, value := range values {
		valid, ok := validate.Tags([]string{value})
		if !ok {
			warnings = append(warnings, "Beszel domain: invalid tag was skipped")
			continue
		}
		out = append(out, valid...)
	}
	if normalized, ok := validate.Tags(out); ok {
		out = normalized
	}
	return out, warnings
}

func beszelSnapshots(raw map[string]any, fetchedAt time.Time) ([]store.DomainImportSnapshot, []string) {
	if fetchedAt.IsZero() {
		fetchedAt = time.Now()
	}
	out := []store.DomainImportSnapshot{}
	warnings := []string{}
	add := func(section string, value any) {
		data, err := json.Marshal(value)
		if err != nil {
			warnings = append(warnings, "Beszel domain: could not encode "+section+" snapshot")
			return
		}
		_, hash, err := track.Canonical(section, data)
		if err != nil {
			warnings = append(warnings, "Beszel domain: could not hash "+section+" snapshot")
			return
		}
		out = append(out, store.DomainImportSnapshot{Section: section, Data: data, Hash: hash, FetchedAt: fetchedAt})
	}

	nameservers, nameserverWarnings := beszelStringSliceWarnings(raw, "name_servers")
	statuses, statusWarnings := beszelStringSliceWarnings(raw, "domain_statuses")
	warnings = append(warnings, nameserverWarnings...)
	warnings = append(warnings, statusWarnings...)
	dnssec := beszelDNSSEC(raw)
	registeredAt := beszelTimePointer(raw, "creation_date")
	expiresAt := beszelTimePointer(raw, "expiry_date")
	registrationUpdatedAt := beszelTimePointer(raw, "updated_date")
	for _, item := range []struct {
		key   string
		value *time.Time
	}{
		{"creation_date", registeredAt},
		{"expiry_date", expiresAt},
		{"updated_date", registrationUpdatedAt},
	} {
		if beszelFieldPresent(raw, item.key) && item.value == nil {
			warnings = append(warnings, "Beszel domain: invalid "+item.key+" timestamp was not imported")
		}
	}

	registration := intel.Registration{
		Registrar:    kumaString(raw, "registrar_name"),
		RegisteredAt: registeredAt,
		ExpiresAt:    expiresAt,
		UpdatedAt:    registrationUpdatedAt,
		DNSSEC:       dnssec,
		Status:       statuses,
		Nameservers:  nameservers,
		Source:       beszelImportSource,
	}
	if value, ok := raw["auto_renew"]; ok && value != nil {
		autoRenew, known := beszelBoolField(raw, "auto_renew")
		if !known {
			warnings = append(warnings, "Beszel domain: invalid auto_renew value was not imported")
		} else {
			registration.AutoRenew = &autoRenew
		}
	}
	if registration.Registrar != "" || registration.RegisteredAt != nil || registration.ExpiresAt != nil ||
		registration.UpdatedAt != nil || registration.AutoRenew != nil || len(statuses) > 0 ||
		len(nameservers) > 0 || beszelFieldPresent(raw, "dnssec") {
		add("registration", registration)
	}
	if len(nameservers) > 0 || beszelFieldPresent(raw, "dnssec") {
		add("dns", intel.DNSData{
			Records:     []intel.DNSRecord{},
			Nameservers: nameservers,
			DNSSEC:      dnssec,
			Resolver:    beszelImportSource,
		})
	}

	notBefore := beszelTimePointer(raw, "ssl_valid_from")
	notAfter := beszelTimePointer(raw, "ssl_valid_to")
	for _, item := range []struct {
		key   string
		value *time.Time
	}{
		{"ssl_valid_from", notBefore},
		{"ssl_valid_to", notAfter},
	} {
		if beszelFieldPresent(raw, item.key) && item.value == nil {
			warnings = append(warnings, "Beszel domain: invalid "+item.key+" timestamp was not imported")
		}
	}
	issuer := kumaString(raw, "ssl_issuer")
	if issuer != "" || notBefore != nil || notAfter != nil {
		add("tls", intel.TLSData{
			Chain:     []intel.Certificate{},
			Issuer:    issuer,
			SANs:      []string{},
			NotBefore: notBefore,
			NotAfter:  notAfter,
			Verified:  false,
		})
	}

	ipv4, ipv4Warnings := beszelStringSliceWarnings(raw, "ipv4_addresses")
	ipv6, ipv6Warnings := beszelStringSliceWarnings(raw, "ipv6_addresses")
	warnings = append(warnings, ipv4Warnings...)
	warnings = append(warnings, ipv6Warnings...)
	if len(ipv4)+len(ipv6) > 0 {
		ips := make([]intel.HostIP, 0, len(ipv4)+len(ipv6))
		for _, address := range append(append([]string{}, ipv4...), ipv6...) {
			ips = append(ips, intel.HostIP{
				IP:      address,
				ASN:     kumaString(raw, "host_as"),
				ASOrg:   kumaString(raw, "host_org"),
				Country: kumaString(raw, "host_country"),
				City:    kumaString(raw, "host_city"),
				Lat:     beszelFloatPointer(raw, "host_lat"),
				Lon:     beszelFloatPointer(raw, "host_lon"),
			})
		}
		location := []string{kumaString(raw, "host_city"), kumaString(raw, "host_region"), kumaString(raw, "host_country")}
		location = slices.DeleteFunc(location, func(value string) bool { return value == "" })
		add("hosting", intel.HostingData{
			IPs:       ips,
			Locations: ips,
			ASN:       kumaString(raw, "host_as"),
			ASOrg:     kumaString(raw, "host_org"),
			Location:  strings.Join(location, ", "),
			Provider:  kumaString(raw, "host_isp"),
		})
	} else if beszelFieldPresent(raw, "host_country") || beszelFieldPresent(raw, "host_isp") || beszelFieldPresent(raw, "host_org") {
		warnings = append(warnings, "Beszel domain: host metadata has no IP addresses and was not imported")
	}
	return out, warnings
}

func beszelUnsupportedFields(raw map[string]any) []string {
	mapped := map[string]bool{
		"id": true, "domain_name": true, "active": true, "tags": true,
		"alert_days_before": true, "ssl_alert_enabled": true, "ssl_alert_days": true,
		"created": true, "updated": true, "last_checked": true,
		"registrar_name": true, "creation_date": true, "expiry_date": true, "updated_date": true,
		"auto_renew": true, "dnssec": true, "name_servers": true, "domain_statuses": true,
		"ssl_issuer": true, "ssl_valid_from": true, "ssl_valid_to": true,
		"ipv4_addresses": true, "ipv6_addresses": true, "host_as": true, "host_org": true,
		"host_country": true, "host_region": true, "host_city": true, "host_lat": true,
		"host_lon": true, "host_isp": true,
	}
	var fields []string
	for key, value := range raw {
		if !mapped[key] && beszelFieldPresent(map[string]any{key: value}, key) {
			fields = append(fields, key)
		}
	}
	sort.Strings(fields)
	return fields
}

func beszelTime(raw map[string]any, key string) time.Time {
	value, _ := kumaMaintenanceTime(raw, key)
	return value
}

func beszelTimePointer(raw map[string]any, key string) *time.Time {
	value := beszelTime(raw, key)
	if value.IsZero() {
		return nil
	}
	return &value
}

// beszelBoolField returns the boolean and whether the source contained a
// recognizable value. Callers use the second result to tell invalid input from
// an intentional false.
func beszelBoolField(raw map[string]any, key string) (bool, bool) {
	value, ok := raw[key]
	if !ok || value == nil {
		return false, false
	}
	switch v := value.(type) {
	case bool:
		return v, true
	case int:
		if v == 0 || v == 1 {
			return v == 1, true
		}
	case int64:
		if v == 0 || v == 1 {
			return v == 1, true
		}
	case float64:
		if v == 0 || v == 1 {
			return v == 1, true
		}
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "t", "yes", "on":
			return true, true
		case "0", "false", "f", "no", "off":
			return false, true
		}
	}
	return false, false
}

func beszelInt(raw map[string]any, key string) (int, bool) {
	value, ok := raw[key]
	if !ok || value == nil {
		return 0, false
	}
	text := kumaIDString(value)
	if text == "" {
		return 0, false
	}
	number, err := strconv.Atoi(text)
	return number, err == nil
}

func beszelFloatPointer(raw map[string]any, key string) *float64 {
	value, ok := raw[key]
	if !ok || value == nil {
		return nil
	}
	var number float64
	switch v := value.(type) {
	case float64:
		number = v
	case float32:
		number = float64(v)
	case int:
		number = float64(v)
	case int64:
		number = float64(v)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return nil
		}
		number = parsed
	default:
		return nil
	}
	if number == 0 {
		return nil
	}
	return &number
}

func beszelStringSliceWarnings(raw map[string]any, key string) ([]string, []string) {
	value, ok := raw[key]
	if !ok || value == nil {
		return []string{}, []string{}
	}
	warnings := []string{}
	if text, ok := value.(string); ok {
		if strings.TrimSpace(text) == "" || strings.TrimSpace(text) == "null" {
			return []string{}, warnings
		}
		var decoded any
		if json.Unmarshal([]byte(text), &decoded) != nil {
			return []string{}, append(warnings, "Beszel domain: "+key+" was not valid JSON and was not imported")
		}
		value = decoded
	}
	if bytes, ok := value.([]byte); ok {
		var decoded any
		if json.Unmarshal(bytes, &decoded) != nil {
			return []string{}, append(warnings, "Beszel domain: "+key+" was not valid JSON and was not imported")
		}
		value = decoded
	}
	if value == nil {
		return []string{}, warnings
	}
	if stringsList, ok := value.([]string); ok {
		out := make([]string, 0, len(stringsList))
		for _, item := range stringsList {
			if strings.TrimSpace(item) != "" {
				out = append(out, strings.TrimSpace(item))
			}
		}
		return out, warnings
	}
	items, ok := value.([]any)
	if !ok {
		return []string{}, append(warnings, "Beszel domain: "+key+" had an unsupported shape and was not imported")
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			warnings = append(warnings, "Beszel domain: "+key+" contained a non-string entry that was skipped")
			continue
		}
		if strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out, warnings
}

func beszelDNSSEC(raw map[string]any) bool {
	value := strings.ToLower(kumaString(raw, "dnssec"))
	if value == "" {
		return false
	}
	return strings.Contains(value, "signed") &&
		!strings.Contains(value, "unsigned") &&
		!strings.Contains(value, "not signed")
}

func beszelFieldPresent(raw map[string]any, key string) bool {
	value, ok := raw[key]
	if !ok || value == nil {
		return false
	}
	switch v := value.(type) {
	case string:
		text := strings.TrimSpace(v)
		if text == "" || text == "null" {
			return false
		}
		if strings.HasPrefix(text, "[") || strings.HasPrefix(text, "{") {
			var decoded any
			if json.Unmarshal([]byte(text), &decoded) == nil {
				switch decoded := decoded.(type) {
				case []any:
					return len(decoded) > 0
				case map[string]any:
					return len(decoded) > 0
				case nil:
					return false
				}
			}
		}
		return true
	case []byte:
		return beszelFieldPresent(map[string]any{key: string(v)}, key)
	case bool:
		return v
	case int:
		return v != 0
	case int64:
		return v != 0
	case float64:
		return v != 0
	case []string:
		return len(v) > 0
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	default:
		return true
	}
}
