package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/cloudflare"
	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func cfCommand(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New(cfUsage)
	}
	switch args[0] {
	case "zones":
		if len(args) != 1 {
			return errors.New(cfUsage)
		}
		return cfZones(stdout)
	case "records":
		if len(args) != 2 {
			return errors.New(cfUsage)
		}
		return cfRecords(args[1], stdout)
	case "sync":
		if len(args) < 2 || len(args) > 3 || (len(args) == 3 && args[2] != "--dry-run") {
			return errors.New(cfUsage)
		}
		return cfSync(ctx, getenv, args[1], stdout, false, len(args) == 3)
	case "sync-all":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--dry-run") {
			return errors.New(cfUsage)
		}
		return cfSync(ctx, getenv, "", stdout, true, len(args) == 2)
	case "setup":
		if len(args) < 2 || len(args) > 3 || (len(args) == 3 && args[2] != "--dry-run") {
			return errors.New(cfUsage)
		}
		return cfSetup(ctx, getenv, args[1], stdout, len(args) == 3)
	default:
		return fmt.Errorf("unknown cf command %q\n%s", args[0], cfUsage)
	}
}

const cfUsage = `usage:
  crowsnest cf zones                                  list Cloudflare zones
  crowsnest cf records <zone-id-or-name>              list DNS records in a zone
  crowsnest cf sync <domain> [--dry-run]             sync a domain's detected DNS to Cloudflare
  crowsnest cf sync-all [--dry-run]                  sync all domains' detected DNS to Cloudflare
  crowsnest cf setup <domain> [--dry-run]            ensure a Cloudflare zone exists, then sync DNS

Configuration comes from the environment: CLOUDFLARE_API_TOKEN (API token with
DNS edit permissions), optional CLOUDFLARE_API_URL (API base override for a
local fake), plus DATABASE_URL for sync commands.`

func cfZones(stdout io.Writer) error {
	cl, err := cloudflare.NewClient()
	if err != nil {
		return err
	}
	zones, err := cl.ListZones(context.Background())
	if err != nil {
		return err
	}
	if len(zones) == 0 {
		fmt.Fprintln(stdout, "no zones")
		return nil
	}
	fmt.Fprintln(stdout, "ID\tNAME\tSTATUS\tNAMESERVERS")
	for _, z := range zones {
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", z.ID, z.Name, z.Status, strings.Join(z.NameServers, ", "))
	}
	return nil
}

func cfRecords(zone string, stdout io.Writer) error {
	cl, err := cloudflare.NewClient()
	if err != nil {
		return err
	}
	zoneID := zone
	if strings.Contains(zoneID, ".") && !strings.Contains(zoneID, "-") {
		z, err := cl.FindZone(context.Background(), zoneID)
		if err != nil {
			return err
		}
		if z == nil {
			return fmt.Errorf("zone %q not found (run `crowsnest cf zones` to list)", zone)
		}
		zoneID = z.ID
	}
	recs, err := cl.ListDNSRecords(context.Background(), zoneID)
	if err != nil {
		return err
	}
	if len(recs) == 0 {
		fmt.Fprintln(stdout, "no dns records")
		return nil
	}
	fmt.Fprintln(stdout, "ID\tTYPE\tNAME\tCONTENT\tTTL\tPROXIED")
	for _, r := range recs {
		proxied := "-"
		if r.Proxied != nil {
			if *r.Proxied {
				proxied = "on"
			} else {
				proxied = "off"
			}
		}
		ttl := strconv.Itoa(r.TTL)
		if ttl == "0" {
			ttl = "auto"
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Type, r.Name, r.Content, ttl, proxied)
	}
	return nil
}

func cfSync(ctx context.Context, getenv func(string) string, domain string, stdout io.Writer, all, dryRun bool) error {
	cfg, err := loadConfig(getenv)
	if err != nil {
		return err
	}
	poolCfg, err := pgxpool.ParseConfig(cfg.databaseURL)
	if err != nil {
		return fmt.Errorf("database config: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()
	pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := pool.Ping(pingCtx); err != nil {
		pingCancel()
		return fmt.Errorf("database ping: %w", err)
	}
	pingCancel()

	cl, err := cloudflare.NewClient()
	if err != nil {
		return err
	}

	st := store.New(pool)
	var domains []store.Domain
	if all {
		domains, err = st.ListDomains(ctx, false)
		if err != nil {
			return err
		}
	} else {
		d, err := st.DomainByName(ctx, domain)
		if err != nil {
			return err
		}
		domains = []store.Domain{d}
	}

	if len(domains) == 0 {
		fmt.Fprintln(stdout, "no domains to sync")
		return nil
	}

	total := 0
	failed := []string{}
	for _, d := range domains {
		n, err := syncDomain(ctx, cl, st, d.Name, dryRun, stdout)
		total += n
		if err != nil {
			fmt.Fprintf(os.Stderr, "sync %s: %v\n", d.Name, err)
			failed = append(failed, fmt.Sprintf("%s: %v", d.Name, err))
			continue
		}
	}
	if dryRun {
		fmt.Fprintf(stdout, "dry run: would change %d dns record(s) across %d domain(s)\n", total, len(domains))
	} else {
		fmt.Fprintf(stdout, "synced %d dns record(s) across %d domain(s)\n", total, len(domains))
	}
	if len(failed) > 0 {
		return fmt.Errorf("one or more domains failed to sync: %s", strings.Join(failed, "; "))
	}
	return nil
}

func syncDomain(ctx context.Context, cl *cloudflare.Client, st *store.Store, domain string, dryRun bool, stdout io.Writer) (int, error) {
	d, err := st.DomainByName(ctx, domain)
	if err != nil {
		return 0, err
	}
	snap, err := st.LatestSnapshot(ctx, d.ID, "dns")
	if err != nil {
		return 0, err
	}
	var dns intel.DNSData
	if err := json.Unmarshal(snap.Data, &dns); err != nil {
		return 0, fmt.Errorf("parse dns snapshot: %w", err)
	}
	if len(dns.Records) == 0 {
		fmt.Fprintf(stdout, "%s: no dns records detected\n", domain)
		return 0, nil
	}

	zone, err := cl.FindZoneForRecord(ctx, dns.Records[0].Name)
	if err != nil {
		return 0, err
	}
	if zone == nil {
		zone, err = cl.FindZone(ctx, d.Registrable)
		if err != nil {
			return 0, err
		}
		if zone == nil {
			return 0, fmt.Errorf("no cloudflare zone found for %s (run `crowsnest cf zones` to list, or `crowsnest cf setup %s` to create)", domain, domain)
		}
	}
	if strings.EqualFold(zone.Status, "active") {
		return 0, fmt.Errorf("zone %s is active on Cloudflare; detected DNS answers come from Cloudflare, so refusing to write them back (manage records in Cloudflare instead)", zone.Name)
	}

	existing, err := cl.ListDNSRecords(ctx, zone.ID)
	if err != nil {
		return 0, err
	}
	changed := 0
	failed := 0
	considered := 0
	for _, rec := range dns.Records {
		if rec.Type == "SOA" || rec.Type == "NS" {
			continue
		}
		considered++
		name := cloudflare.RelativeName(zone.Name, rec.Name)
		crec := cloudflare.DNSRecord{
			Type:     rec.Type,
			Name:     name,
			Content:  rec.Value,
			TTL:      cloudflare.ClampTTL(rec.TTL),
			Priority: rec.Priority,
		}
		action, _ := cloudflare.DNSAction(existing, zone.Name, crec)
		if action == "unchanged" {
			fmt.Fprintf(stdout, "  %s %s -> %s unchanged\n", rec.Type, name, rec.Value)
			continue
		}
		if dryRun {
			fmt.Fprintf(stdout, "  would %s %s %s -> %s\n", action, rec.Type, name, rec.Value)
			changed++
			continue
		}
		updated, err := cl.UpsertDNSRecord(ctx, zone.ID, zone.Name, crec)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  %s %s %s: %v\n", rec.Type, name, rec.Value, err)
			failed++
			continue
		}
		if updated != nil {
			if action == "update" {
				for i := range existing {
					if existing[i].ID == updated.ID {
						existing[i] = *updated
					}
				}
			} else {
				existing = append(existing, *updated)
			}
		}
		fmt.Fprintf(stdout, "  %s %s -> %s\n", rec.Type, name, rec.Value)
		changed++
	}
	if dryRun {
		return changed, nil
	}
	if failed > 0 {
		return changed, fmt.Errorf("%d of %d dns record(s) failed", failed, considered)
	}
	return changed, nil
}

func cfSetup(ctx context.Context, getenv func(string) string, domain string, stdout io.Writer, dryRun bool) error {
	cfg, err := loadConfig(getenv)
	if err != nil {
		return err
	}
	poolCfg, err := pgxpool.ParseConfig(cfg.databaseURL)
	if err != nil {
		return fmt.Errorf("database config: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()
	pingCtx, pingCancel := context.WithTimeout(ctx, 10*time.Second)
	if err := pool.Ping(pingCtx); err != nil {
		pingCancel()
		return fmt.Errorf("database ping: %w", err)
	}
	pingCancel()

	cl, err := cloudflare.NewClient()
	if err != nil {
		return err
	}

	zone, err := cl.FindZone(ctx, domain)
	if err != nil {
		return err
	}
	if zone == nil {
		if dryRun {
			fmt.Fprintf(stdout, "dry run: would create zone %s\n", domain)
			return nil
		}
		zone, err = cl.CreateZone(ctx, domain)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "created zone %s (%s)\n", zone.Name, zone.ID)
		if len(zone.NameServers) > 0 {
			fmt.Fprintf(stdout, "set nameservers for %s to: %s\n", domain, strings.Join(zone.NameServers, ", "))
		}
	} else {
		fmt.Fprintf(stdout, "using existing zone %s (%s)\n", zone.Name, zone.ID)
	}

	n, err := syncDomain(ctx, cl, store.New(pool), domain, dryRun, stdout)
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Fprintf(stdout, "dry run: setup for %s -> %s would change %d record(s)\n", domain, zone.Name, n)
		return nil
	}
	fmt.Fprintf(stdout, "setup complete: %s -> %s, %d record(s)\n", domain, zone.Name, n)
	return nil
}
