package intel

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

func startTXTServer(t *testing.T, values []string) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := dns.NewServeMux()
	mux.HandleFunc(".", func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		for _, q := range r.Question {
			if q.Qtype != dns.TypeTXT {
				continue
			}
			for _, value := range values {
				m.Answer = append(m.Answer, &dns.TXT{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 60}, Txt: []string{value}})
			}
		}
		_ = w.WriteMsg(m)
	})
	srv := &dns.Server{PacketConn: pc, Handler: mux}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func TestVerifyDNSTXT(t *testing.T) {
	resolver := startTXTServer(t, []string{"crowsnest-verify=secret-token"})
	ok, detail, err := VerifyDNSTXT(context.Background(), resolver, "example.com", "secret-token")
	if err != nil || !ok {
		t.Fatalf("VerifyDNSTXT ok=%v detail=%q err=%v", ok, detail, err)
	}
	ok, _, err = VerifyDNSTXT(context.Background(), resolver, "example.com", "other")
	if err != nil || ok {
		t.Fatalf("wrong token ok=%v err=%v", ok, err)
	}
}

func TestVerifyHTMLFileAndMetaTag(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/crowsnest.txt":
			fmt.Fprint(w, "secret-token")
		case "/":
			fmt.Fprint(w, `<html><head><meta name="crowsnest-verify" content="secret-token"></head></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := server.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// These helpers build https://name URLs in production; for the unit-level
	// parsing logic use the same body matching through a local client below.
	body, status, err := fetchText(ctx, client, server.URL+"/.well-known/crowsnest.txt", 64<<10)
	if err != nil || status != 200 || body != "secret-token" {
		t.Fatalf("fetch fixture body=%q status=%d err=%v", body, status, err)
	}
	body, status, err = fetchText(ctx, client, server.URL+"/", 64<<10)
	if err != nil || status != 200 {
		t.Fatalf("fetch root status=%d err=%v", status, err)
	}
	match := metaTokenPattern.FindStringSubmatch(body)
	if len(match) != 2 || match[1] != "secret-token" {
		t.Fatalf("meta token did not parse: %q", body)
	}
	_ = safenet.HTTPClient(true, time.Second) // keeps the production client construction compile-checked
}
