package intel

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/safenet"
)

func TestScreenshotTunnelRejectsPrivateTarget(t *testing.T) {
	for _, target := range []string{"127.0.0.1:443", "[::ffff:127.0.0.1]:443"} {
		r := httptest.NewRequest(http.MethodConnect, target, nil)
		w := httptest.NewRecorder()
		screenshotTunnel(t.Context(), w, r, &safenet.Dialer{})
		if w.Code != http.StatusBadGateway {
			t.Fatalf("CONNECT %s: status %d", target, w.Code)
		}
	}
}
