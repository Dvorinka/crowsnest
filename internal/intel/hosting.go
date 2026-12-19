package intel

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/oschwald/maxminddb-golang"
)

type asnRecord struct {
	AutonomousSystemNumber       uint32 `maxminddb:"autonomous_system_number"`
	AutonomousSystemOrganization string `maxminddb:"autonomous_system_organization"`
}

type cityRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Location struct {
		Latitude  *float64 `maxminddb:"latitude"`
		Longitude *float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
}

type mmdbReader struct {
	asn  *maxminddb.Reader
	city *maxminddb.Reader
}

func openMMDB(asnPath, cityPath string) (*mmdbReader, error) {
	r := &mmdbReader{}
	var first error
	if asnPath != "" {
		db, err := maxminddb.Open(asnPath)
		if err != nil && first == nil {
			first = fmt.Errorf("asn mmdb: %w", err)
		} else {
			r.asn = db
		}
	}
	if cityPath != "" {
		db, err := maxminddb.Open(cityPath)
		if err != nil && first == nil {
			first = fmt.Errorf("city mmdb: %w", err)
		} else {
			r.city = db
		}
	}
	return r, first
}

func (r *mmdbReader) Close() {
	if r == nil {
		return
	}
	if r.asn != nil {
		_ = r.asn.Close()
	}
	if r.city != nil {
		_ = r.city.Close()
	}
}

func (r *mmdbReader) enrich(ip netip.Addr, out *HostIP) {
	if r == nil {
		return
	}
	if r.asn != nil {
		var rec asnRecord
		if err := r.asn.Lookup(ip.AsSlice(), &rec); err == nil && rec.AutonomousSystemNumber != 0 {
			out.ASN = fmt.Sprintf("AS%d", rec.AutonomousSystemNumber)
			out.ASOrg = rec.AutonomousSystemOrganization
		}
	}
	if r.city != nil {
		var rec cityRecord
		if err := r.city.Lookup(ip.AsSlice(), &rec); err == nil {
			out.Country = rec.Country.ISOCode
			out.City = rec.City.Names["en"]
			out.Lat = rec.Location.Latitude
			out.Lon = rec.Location.Longitude
		}
	}
}

// LookupHosting derives hosting intelligence from confirmed DNS answers and
// optional local mmdb files. Missing mmdb files are not an error: IPs still
// appear and enrichment remains empty rather than calling a hosted geo API.
func LookupHosting(dnsData DNSData, asnPath, cityPath string) (HostingData, error) {
	out := HostingData{IPs: []HostIP{}, Locations: []HostIP{}}
	seen := map[string]bool{}
	for _, rec := range dnsData.Records {
		if rec.Type != "A" && rec.Type != "AAAA" {
			continue
		}
		ip, err := netip.ParseAddr(rec.Value)
		if err != nil || seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		entry := HostIP{IP: ip.String()}
		out.IPs = append(out.IPs, entry)
	}
	reader, err := openMMDB(asnPath, cityPath)
	if err != nil {
		return out, err
	}
	defer reader.Close()
	for i := range out.IPs {
		ip, parseErr := netip.ParseAddr(out.IPs[i].IP)
		if parseErr != nil {
			continue
		}
		reader.enrich(ip, &out.IPs[i])
		if out.IPs[i].ASN != "" && out.ASN == "" {
			out.ASN = out.IPs[i].ASN
			out.ASOrg = out.IPs[i].ASOrg
			if out.ASOrg != "" {
				out.Provider = out.ASOrg
			}
		}
		parts := []string{}
		if out.IPs[i].City != "" {
			parts = append(parts, out.IPs[i].City)
		}
		if out.IPs[i].Country != "" {
			parts = append(parts, out.IPs[i].Country)
		}
		if len(parts) > 0 && out.Location == "" {
			out.Location = strings.Join(parts, ", ")
		}
		if out.IPs[i].Lat != nil && out.IPs[i].Lon != nil {
			out.Locations = append(out.Locations, out.IPs[i])
		}
	}
	return out, nil
}
