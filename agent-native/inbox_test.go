package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"deskping/nativeagent/internal/provision"
	"github.com/coder/websocket"
)

func TestInboxCapacityReadAndReplay(t *testing.T) {
	var h inbox
	for i := 0; i <= 100; i++ {
		h.add(notice{ID: fmt.Sprint(i), Title: "title", Body: "body", URL: "file:///blocked", Displayed: func() { t.Fatal("ACK in history") }})
	}
	if len(h) != 100 || h.unread() != 100 || h[0].Notice.ID != "100" || h.index("0") != -1 || h[0].Notice.URL != "" || h[0].Notice.Displayed != nil {
		t.Fatal("capacity, order or sanitization")
	}
	if !h.mark("100") || h.mark("100") {
		t.Fatal("read transition")
	}
	h.add(notice{ID: "100", Body: "replay"})
	if h.unread() != 99 || h[0].Notice.Body != "body" {
		t.Fatal("replayed notification overwrote read state")
	}
}

func TestPersonalSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	cfg := config{Host: "10.1.2.3", Port: 23456, Duration: 17, Sound: true}
	if err := savePreferences(path, cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Port = 0
	if savePreferences(path, cfg) == nil {
		t.Fatal("accepted invalid port")
	}
	loaded, err := loadConfigFile(path)
	if err != nil || loaded.Port != 23456 || !loaded.Sound || loaded.Duration != 17 {
		t.Fatal(loaded, err)
	}
	loaded.Duration = 26
	if err := savePreferences(path, loaded); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
		t.Fatal("temporary settings leaked")
	}
}

func TestProbeNeverRegistersOrAcceptsWrongProtocol(t *testing.T) {
	for _, version := range []int{1, 2} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			_, data, err := conn.Read(r.Context())
			if err != nil || string(data) != `{"type":"probe","v":1}` {
				t.Errorf("unexpected probe %s", data)
				return
			}
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(fmt.Sprintf(`{"type":"deskping_ready","v":%d}`, version)))
		}))
		cfg := localAddress(t, server.URL)
		err := provision.Probe(context.Background(), provision.Parameters{Host: cfg.Host, Port: cfg.Port, Duration: 8})
		server.Close()
		if (err == nil) != (version == 1) {
			t.Fatal(version, err)
		}
	}
}
