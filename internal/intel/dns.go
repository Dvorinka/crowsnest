package intel

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/miekg/dns"
)

func fqdn(name string) string { return strings.TrimSuffix(strings.ToLower(name), ".") + "." }

func exchange(ctx context.Context, resolver, name string, typ uint16, dnssec bool) (*dns.Msg, error) {
	if resolver == "" {
		resolver = "1.1.1.1:53"
	}
	if _, _, err := net.SplitHostPort(resolver); err != nil {
		resolver = net.JoinHostPort(resolver, "53")
	}
	m := new(dns.Msg)
	m.SetQuestion(fqdn(name), typ)
	m.RecursionDesired = true
	if dnssec {
		m.SetEdns0(4096, true)
	}
	c := &dns.Client{Net: "udp", Timeout: 4 * time.Second}
	resp, _, err := c.ExchangeContext(ctx, m, resolver)
	if err == nil && resp != nil && resp.Truncated {
		c.Net = "tcp"
		resp, _, err = c.ExchangeContext(ctx, m, resolver)
	}
	if err != nil {
		return nil, err
	}
	if resp.Rcode != dns.RcodeSuccess && resp.Rcode != dns.RcodeNameError {
		return resp, fmt.Errorf("DNS %s returned %s", dns.TypeToString[typ], dns.RcodeToString[resp.Rcode])
	}
	return resp, nil
}

func dnsTarget(value string) string {
	trimmed := strings.TrimSuffix(strings.ToLower(value), ".")
	if trimmed == "" {
		return "."
	}
	return trimmed
}

func appendRecord(out *[]DNSRecord, rr dns.RR, value string, priority int) {
	h := rr.Header()
	*out = append(*out, DNSRecord{
		Type:     dns.TypeToString[h.Rrtype],
		Name:     strings.TrimSuffix(strings.ToLower(h.Name), "."),
		Value:    value,
		TTL:      h.Ttl,
		Priority: priority,
	})
}

// LookupDNS queries the configured resolver directly. It does not use the OS
// resolver, so every probe sees the same answers and DNSSEC validation bit.
func LookupDNS(ctx context.Context, resolver, name string) (DNSData, error) {
	out := DNSData{Resolver: resolver, Records: []DNSRecord{}, Nameservers: []string{}}
	types := []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeCNAME, dns.TypeMX, dns.TypeTXT, dns.TypeNS, dns.TypeSOA, dns.TypeCAA, dns.TypeSRV}
	var firstErr error
	for _, typ := range types {
		resp, err := exchange(ctx, resolver, name, typ, false)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, rr := range resp.Answer {
			switch r := rr.(type) {
			case *dns.A:
				appendRecord(&out.Records, rr, r.A.String(), 0)
			case *dns.AAAA:
				appendRecord(&out.Records, rr, r.AAAA.String(), 0)
			case *dns.CNAME:
				appendRecord(&out.Records, rr, dnsTarget(r.Target), 0)
			case *dns.MX:
				appendRecord(&out.Records, rr, dnsTarget(r.Mx), int(r.Preference))
			case *dns.TXT:
				appendRecord(&out.Records, rr, strings.Join(r.Txt, ""), 0)
			case *dns.NS:
				ns := dnsTarget(r.Ns)
				appendRecord(&out.Records, rr, ns, 0)
				out.Nameservers = append(out.Nameservers, ns)
			case *dns.SOA:
				appendRecord(&out.Records, rr, dnsTarget(r.Ns)+" "+dnsTarget(r.Mbox), 0)
			case *dns.CAA:
				appendRecord(&out.Records, rr, fmt.Sprintf("%d %s %q", r.Flag, r.Tag, r.Value), 0)
			case *dns.SRV:
				appendRecord(&out.Records, rr, fmt.Sprintf("%s:%d", dnsTarget(r.Target), r.Port), int(r.Priority))
			}
		}
	}
	if len(out.Records) == 0 && firstErr != nil {
		return out, firstErr
	}
	sort.SliceStable(out.Records, func(i, j int) bool {
		if out.Records[i].Type == out.Records[j].Type {
			if out.Records[i].Name == out.Records[j].Name {
				return out.Records[i].Value < out.Records[j].Value
			}
			return out.Records[i].Name < out.Records[j].Name
		}
		return out.Records[i].Type < out.Records[j].Type
	})
	out.Nameservers = uniqueStrings(out.Nameservers)
	if resp, err := exchange(ctx, resolver, name, dns.TypeDNSKEY, true); err == nil && resp != nil {
		out.DNSSEC = resp.AuthenticatedData
	}
	return out, nil
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// LookupTXT returns TXT strings for verification and monitor checks.
func LookupTXT(ctx context.Context, resolver, name string) ([]string, error) {
	resp, err := exchange(ctx, resolver, name, dns.TypeTXT, false)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, rr := range resp.Answer {
		if txt, ok := rr.(*dns.TXT); ok {
			out = append(out, strings.Join(txt.Txt, ""))
		}
	}
	return out, nil
}
