package check

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestWebSocketUsesSafeDialer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		if conn, err := upgrader.Upgrade(w, r, nil); err == nil {
			_ = conn.Close()
		}
	}))
	defer srv.Close()
	m := store.Monitor{Type: "websocket", Target: strings.Replace(srv.URL, "http://", "ws://", 1), TimeoutSeconds: 2}
	if got := Run(t.Context(), m, Deps{}); got.Status != "down" || !strings.Contains(got.Error, "blocked") {
		t.Fatalf("private target should be blocked: %+v", got)
	}
	if got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}); got.Status != "up" {
		t.Fatalf("permitted WebSocket handshake: %+v", got)
	}
}

func TestSMTPValidatesReplies(t *testing.T) {
	for _, tc := range []struct {
		reply string
		want  string
	}{
		{"250-test.local\r\n250 SIZE 1024\r\n", "up"},
		{"550 EHLO rejected\r\n", "down"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			done := make(chan error, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					done <- err
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				if _, err := io.WriteString(conn, "220 test.local ESMTP\r\n"); err != nil {
					done <- err
					return
				}
				line, err := bufio.NewReader(conn).ReadString('\n')
				if err != nil || !strings.HasPrefix(line, "EHLO ") {
					done <- fmt.Errorf("expected EHLO, got %q: %v", line, err)
					return
				}
				_, err = io.WriteString(conn, tc.reply)
				done <- err
			}()
			m := store.Monitor{Type: "smtp", Target: listener.Addr().String(), TimeoutSeconds: 2}
			got := Run(t.Context(), m, Deps{Dialer: &safenet.Dialer{AllowPrivate: true}})
			if got.Status != tc.want {
				t.Errorf("got %+v, want %s", got, tc.want)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
