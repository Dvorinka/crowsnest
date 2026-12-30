package check

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func validBrowserURL(target string) bool {
	u, err := url.Parse(strings.TrimSpace(target))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// ValidBrowserTarget reports whether target is an http(s) URL for a real-browser check.
func ValidBrowserTarget(target string) bool { return validBrowserURL(target) }

func probeBrowser(ctx context.Context, m store.Monitor, cfg Config, deps Deps) Outcome {
	started := time.Now()
	if !validBrowserURL(m.Target) {
		return down(errors.New("browser target must be an absolute http(s) URL"), nil, started)
	}
	details := map[string]any{"url": m.Target}
	if strings.TrimSpace(deps.ChromiumPath) == "" {
		return down(errors.New("browser monitor needs CROWSNEST_CHROMIUM_PATH on the worker"), details, started)
	}
	dialer := deps.Dialer
	if dialer == nil {
		dialer = &safenet.Dialer{}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return down(fmt.Errorf("browser proxy listener: %w", err), details, started)
	}
	proxyCtx, cancelProxy := context.WithCancel(ctx)
	defer cancelProxy()
	proxy := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler:           browserProxyHandler(proxyCtx, dialer),
	}
	go func() { _ = proxy.Serve(listener) }()
	defer proxy.Close()

	opts := append(chromedp.DefaultExecAllocatorOptions[:len(chromedp.DefaultExecAllocatorOptions):len(chromedp.DefaultExecAllocatorOptions)],
		chromedp.ExecPath(deps.ChromiumPath),
		chromedp.Flag("no-sandbox", false),
		chromedp.Flag("proxy-server", "http://"+listener.Addr().String()),
		chromedp.Flag("proxy-bypass-list", "<-loopback>"),
		chromedp.Flag("host-resolver-rules", "MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"),
		chromedp.Flag("disable-quic", true),
		chromedp.Flag("force-webrtc-ip-handling-policy", "disable_non_proxied_udp"),
	)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()

	response, err := chromedp.RunResponse(browserCtx, chromedp.Navigate(m.Target))
	if err != nil {
		return down(fmt.Errorf("browser navigation failed: %w", err), details, started)
	}
	if response == nil {
		return down(errors.New("browser navigation returned no HTTP response"), details, started)
	}
	statusCode := int(response.Status)
	details["statusCode"] = statusCode
	details["finalUrl"] = response.URL
	title, titleErr := chromedp.Run(browserCtx, chromedp.Title())
	if titleErr == nil {
		details["title"] = title
	}
	if !statusMatches(statusCode, cfg.AcceptedStatuses) {
		return down(fmt.Errorf("browser page returned HTTP %d", statusCode), details, started)
	}
	if strings.TrimSpace(cfg.Keyword) != "" {
		html, err := chromedp.Run(browserCtx, chromedp.OuterHTML("html"))
		if err != nil {
			return down(fmt.Errorf("browser DOM read failed: %w", err), details, started)
		}
		found := strings.Contains(html, cfg.Keyword)
		details["keywordPresent"] = found
		if cfg.KeywordType == "absent" {
			if found {
				return down(errors.New("forbidden keyword is present"), details, started)
			}
		} else if !found {
			return down(errors.New("keyword is missing in rendered DOM"), details, started)
		}
	}
	return up(details, started)
}

func browserProxyHandler(ctx context.Context, dialer *safenet.Dialer) http.Handler {
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(dctx context.Context, network, address string) (net.Conn, error) {
			return dialer.DialContext(dctx, "tcp", address)
		},
		DisableKeepAlives: true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			upstream, err := dialer.DialContext(ctx, "tcp", r.Host)
			if err != nil {
				http.Error(w, "Target unavailable", http.StatusBadGateway)
				return
			}
			defer upstream.Close()
			client, rw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer client.Close()
			stop := context.AfterFunc(ctx, func() {
				_ = client.Close()
				_ = upstream.Close()
			})
			defer stop()
			if _, err := rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
				return
			}
			if err := rw.Flush(); err != nil {
				return
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = io.Copy(upstream, rw)
				_ = upstream.Close()
			}()
			_, _ = io.Copy(client, upstream)
			_ = client.Close()
			<-done
			return
		}
		if r.URL == nil || (r.URL.Scheme != "http" && r.URL.Scheme != "https") || r.URL.Hostname() == "" {
			http.Error(w, "Only http(s) is allowed", http.StatusBadRequest)
			return
		}
		outReq := r.Clone(ctx)
		outReq.RequestURI = ""
		outReq.Header.Del("Proxy-Connection")
		if outReq.URL.Scheme == "https" {
			// Plain HTTP proxy requests to https are uncommon; CONNECT handles TLS.
			http.Error(w, "Use CONNECT for HTTPS", http.StatusBadRequest)
			return
		}
		resp, err := transport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, "Target unavailable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, values := range resp.Header {
			for _, v := range values {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}
