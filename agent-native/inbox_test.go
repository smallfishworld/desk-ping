package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"deskping/nativeagent/internal/provision"
	"github.com/coder/websocket"
)

func TestInboxCapacityReadAndReplay(t *testing.T) {
	var h inbox
	now := time.Now()
	for i := 0; i <= 105; i++ {
		h.add(notice{
			ID:        fmt.Sprint(i),
			Title:     "title",
			Body:      "body",
			Received:  now,
			URL:       "file:///blocked",
			Displayed: func() { t.Fatal("ACK in history") },
		})
	}
	if len(h) != 106 || h.unread() != 106 || h[0].Notice.ID != "105" || h.index("0") == -1 || h[0].Notice.URL != "" || h[0].Notice.Displayed != nil {
		t.Fatal("capacity, order or sanitization")
	}
	if !h.mark("105") || h.mark("105") {
		t.Fatal("read transition")
	}
	h.add(notice{ID: "105", Body: "replay"})
	if h.unread() != 105 || h[0].Notice.Body != "body" {
		t.Fatal("replayed notification overwrote read state")
	}

	h.add(notice{ID: "old-366d", Title: "stale", Received: now.Add(-366 * 24 * time.Hour)})
	h.add(notice{ID: "fresh-30d", Title: "fresh", Received: now.Add(-30 * 24 * time.Hour)})
	if !h.prune(defaultHistoryDays, now) {
		t.Fatal("expected 366d entry to be pruned under 365d retention")
	}
	if h.index("old-366d") != -1 || h.index("fresh-30d") == -1 {
		t.Fatal("prune removed wrong entries")
	}
	if !h.prune(10, now) || h.index("fresh-30d") != -1 || h.index("105") == -1 {
		t.Fatal("custom 10d retention prune failed")
	}
}

func TestPersonalSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	cfg := config{Host: "10.1.2.3", Port: 23456, Duration: 17, Sound: true}
	if err := savePreferences(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadConfigFile(path)
	if err != nil || loaded.Port != 23456 || !loaded.Sound || loaded.Duration != 17 || loaded.historyRetentionDays() != 365 {
		t.Fatal(loaded, err)
	}
	zero := 0
	cfg.HistoryDays = &zero
	if savePreferences(path, cfg) == nil {
		t.Fatal("accepted zero historyDays")
	}
	days := 180
	cfg.HistoryDays = &days
	cfg.Port = 0
	if savePreferences(path, cfg) == nil {
		t.Fatal("accepted invalid port")
	}
	loaded.Duration = 26
	loaded.HistoryDays = &days
	if err := savePreferences(path, loaded); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadConfigFile(path)
	if err != nil || reloaded.Duration != 26 || reloaded.historyRetentionDays() != 180 {
		t.Fatal(reloaded, err)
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
