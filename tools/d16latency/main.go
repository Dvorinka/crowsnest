// Command d16latency measures local notification delivery latency per channel
// kind against in-process fake HTTP/SMTP endpoints. Provider network latency is
// not measured: every target is loopback.
package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Dvorinka/crowsnest/internal/notify"
)

type sample struct {
	Name  string  `json:"name"`
	N     int     `json:"n"`
	P50MS float64 `json:"p50_ms"`
	P95MS float64 `json:"p95_ms"`
	P99MS float64 `json:"p99_ms"`
	AvgMS float64 `json:"avg_ms"`
	MaxMS float64 `json:"max_ms"`
}

func summarize(name string, nums []float64) sample {
	sort.Float64s(nums)
	pct := func(p float64) float64 {
		if len(nums) == 0 {
			return 0
		}
		return nums[int(float64(len(nums)-1)*p)]
	}
	sum := 0.0
	for _, v := range nums {
		sum += v
	}
	return sample{
		Name: name, N: len(nums),
		P50MS: round(pct(0.50)), P95MS: round(pct(0.95)), P99MS: round(pct(0.99)),
		AvgMS: round(sum / float64(len(nums))), MaxMS: round(nums[len(nums)-1]),
	}
}

func round(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }

func fakeSMTP() (addr string, closeFn func()) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte("220 localhost ESMTP\r\n"))
				buf := make([]byte, 4096)
				var line strings.Builder
				inData := false
				for {
					n, err := c.Read(buf)
					if err != nil {
						return
					}
					for _, b := range buf[:n] {
						if b == '\n' {
							s := strings.ToUpper(strings.TrimRight(line.String(), "\r"))
							line.Reset()
							if inData {
								if s == "." {
									inData = false
									_, _ = c.Write([]byte("250 OK queued\r\n"))
								}
								continue
							}
							switch {
							case strings.HasPrefix(s, "EHLO"), strings.HasPrefix(s, "HELO"):
								_, _ = c.Write([]byte("250 localhost\r\n"))
							case strings.HasPrefix(s, "MAIL FROM"), strings.HasPrefix(s, "RCPT TO"):
								_, _ = c.Write([]byte("250 OK\r\n"))
							case s == "DATA":
								inData = true
								_, _ = c.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
							case s == "QUIT":
								_, _ = c.Write([]byte("221 Bye\r\n"))
								return
							default:
								_, _ = c.Write([]byte("250 OK\r\n"))
							}
						} else {
							line.WriteByte(b)
						}
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func main() {
	iterations := flag.Int("iterations", 100, "sends per channel kind")
	flag.Parse()

	var hits atomic.Int64
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"id":"em_1","event_id":"$ev"}`))
	}))
	defer sink.Close()
	smtpAddr, closeSMTP := fakeSMTP()
	defer closeSMTP()

	ctx := context.Background()
	httpClient := sink.Client()
	smtpSender := notify.New("smtp://"+smtpAddr, "d16-secret-key-0123456789abcdef", httpClient)

	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	authSecret := make([]byte, 16)
	if _, err := rand.Read(authSecret); err != nil {
		panic(err)
	}
	vapid, err := notify.GenerateVAPIDKeys()
	if err != nil {
		panic(err)
	}
	webpushSub := notify.WebPushSubscription{
		Endpoint: sink.URL,
		P256DH:   base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(authSecret),
	}
	webpushPayload := []byte(`{"title":"API down","body":"local"}`)

	type caseDef struct {
		name string
		run  func() error
	}
	webhookConfig := func(provider string) json.RawMessage {
		cfg := map[string]any{"provider": provider}
		if provider == "telegram" {
			cfg["chatId"] = "123"
		}
		if provider == "pushover" {
			cfg["token"] = "tok"
			cfg["user"] = "usr"
		}
		b, _ := json.Marshal(cfg)
		return b
	}
	sendWebhook := func(provider string) func() error {
		return func() error {
			return smtpSender.Send(ctx, notify.Channel{
				Kind: "webhook", Target: sink.URL, Config: webhookConfig(provider), IdempotencyKey: "d16",
			}, "Monitor down", "example.com is down", json.RawMessage(`{"alert":"test"}`))
		}
	}
	cases := []caseDef{
		{"email", func() error {
			return smtpSender.Send(ctx, notify.Channel{Kind: "email", Target: "ops@example.test"}, "Monitor down", "example.com is down", nil)
		}},
		{"webhook", sendWebhook("")},
		{"webhook:slack", sendWebhook("slack")},
		{"webhook:discord", sendWebhook("discord")},
		{"webhook:teams", sendWebhook("teams")},
		{"webhook:telegram", sendWebhook("telegram")},
		{"webhook:ntfy", sendWebhook("ntfy")},
		{"webhook:gotify", sendWebhook("gotify")},
		{"webhook:pushover", sendWebhook("pushover")},
		{"matrix", func() error {
			return smtpSender.Send(ctx, notify.Channel{
				Kind: "matrix", Target: sink.URL, Config: json.RawMessage(`{"roomId":"!room:example.org","accessToken":"token"}`),
			}, "Monitor down", "example.com is down", json.RawMessage(`{}`))
		}},
		{"herald", func() error {
			return smtpSender.Send(ctx, notify.Channel{
				Kind: "herald", Target: sink.URL, IdempotencyKey: "d16",
				Config: json.RawMessage(`{"apiKey":"hk_test_12345","from":"Crowsnest <alerts@example.test>","to":["ops@example.test"]}`),
			}, "Monitor down", "example.com is down", json.RawMessage(`{}`))
		}},
		{"mattermost", func() error {
			return smtpSender.Send(ctx, notify.Channel{Kind: "mattermost", Target: sink.URL}, "Monitor down", "example.com is down", nil)
		}},
		{"googlechat", func() error {
			return smtpSender.Send(ctx, notify.Channel{Kind: "googlechat", Target: sink.URL}, "Monitor down", "example.com is down", nil)
		}},
		{"webpush", func() error {
			return notify.SendWebPush(ctx, httpClient, webpushSub, vapid, "https://push.example.test", "", webpushPayload)
		}},
	}

	out := []sample{}
	for _, tc := range cases {
		before := hits.Load()
		for i := 0; i < 5; i++ {
			if err := tc.run(); err != nil {
				fmt.Fprintf(os.Stderr, "%s warmup: %v\n", tc.name, err)
				os.Exit(1)
			}
		}
		if tc.name == "email" {
			before = 0 // email goes to the fake SMTP server, not the HTTP sink
		}
		nums := make([]float64, 0, *iterations)
		for i := 0; i < *iterations; i++ {
			t0 := time.Now()
			if err := tc.run(); err != nil {
				fmt.Fprintf(os.Stderr, "%s send: %v\n", tc.name, err)
				os.Exit(1)
			}
			nums = append(nums, float64(time.Since(t0).Microseconds())/1000.0)
		}
		if tc.name != "email" && hits.Load()-before < int64(*iterations) {
			fmt.Fprintf(os.Stderr, "%s: sink hits %d, want %d\n", tc.name, hits.Load()-before, *iterations)
			os.Exit(1)
		}
		out = append(out, summarize(tc.name, nums))
	}
	result := map[string]any{
		"method":     "in-process loopback fake HTTP/SMTP endpoints; notify.Sender.Send / SendWebPush per channel kind",
		"iterations": *iterations,
		"caveats": []string{
			"Loopback only; provider network latency, TLS, retries and provider rate limits are not measured.",
			"webhook:* are the webhook channel providers (payload shapes) sharing one local HTTP request.",
		},
		"channels": out,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(result)
}
