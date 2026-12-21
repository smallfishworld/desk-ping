package provision

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestDiscoverGatewaysFindsLocalDeskPingServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		_, raw, err := c.Read(r.Context())
		if err != nil {
			return
		}
		var req struct {
			Type string `json:"type"`
			V    int    `json:"v"`
		}
		if json.Unmarshal(raw, &req) == nil && req.Type == "probe" && req.V == 1 {
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"deskping_ready","v":1}`))
		}
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().(*net.TCPAddr)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	gws, err := DiscoverGateways(ctx, addr.Port, "")
	if err != nil {
		t.Fatalf("DiscoverGateways failed: %v", err)
	}
	found := false
	for _, gw := range gws {
		if gw.IP == "127.0.0.1" && gw.Port == addr.Port {
			found = true
			if gw.Hostname == "" {
				t.Fatalf("expected non-empty resolved hostname for local gateway: %+v", gw)
			}
		}
	}
	if !found {
		t.Fatalf("expected to discover local gateway on 127.0.0.1:%d, got %+v", addr.Port, gws)
	}
}
