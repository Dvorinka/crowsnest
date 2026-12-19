package intel

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

// CaptureScreenshot loads an HTTPS page in a fresh, sandboxed browser.
func CaptureScreenshot(ctx context.Context, executable, url string, allowPrivate bool, width, height int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	dialer := &safenet.Dialer{AllowPrivate: allowPrivate}
	proxy := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			screenshotTunnel(ctx, w, r, dialer)
		}),
	}
	go proxy.Serve(listener)
	defer proxy.Close()

	opts := append(chromedp.DefaultExecAllocatorOptions[:len(chromedp.DefaultExecAllocatorOptions):len(chromedp.DefaultExecAllocatorOptions)],
		chromedp.ExecPath(executable),
		chromedp.Flag("no-sandbox", false),
		chromedp.Flag("proxy-server", "http://"+listener.Addr().String()),
		chromedp.Flag("proxy-bypass-list", "<-loopback>"),
		chromedp.Flag("host-resolver-rules", "MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"),
		chromedp.Flag("disable-quic", true),
		chromedp.Flag("force-webrtc-ip-handling-policy", "disable_non_proxied_udp"),
	)
	allocator, stopAllocator := chromedp.NewExecAllocator(ctx, opts...)
	defer stopAllocator()
	browser, stopBrowser := chromedp.NewContext(allocator)
	defer stopBrowser()
	if _, err := chromedp.Run(browser, chromedp.EmulateViewport(int64(width), int64(height))); err != nil {
		return nil, err
	}
	response, err := chromedp.Run(browser, chromedp.NavigateResponse(url))
	if err != nil {
		return nil, err
	}
	if response == nil || response.Status < 200 || response.Status >= 300 {
		return nil, fmt.Errorf("homepage did not return a successful HTTP response")
	}
	return chromedp.Run(browser, chromedp.CaptureScreenshot())
}

func screenshotTunnel(ctx context.Context, w http.ResponseWriter, r *http.Request, dialer *safenet.Dialer) {
	// ponytail: HTTPS on its standard port only, extend if captures need HTTP or custom ports.
	_, port, err := net.SplitHostPort(r.Host)
	if r.Method != http.MethodConnect || err != nil || port != "443" {
		http.Error(w, "HTTPS required", http.StatusForbidden)
		return
	}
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
}
