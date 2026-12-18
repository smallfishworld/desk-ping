package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"deskping/nativeagent/internal/provision"
	"github.com/coder/websocket"
)

func localAddress(t *testing.T, address string) config {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return config{Host: u.Hostname(), Port: port, TLS: true, Duration: 8, AllowManagedNotifications: true}
}
func pinnedConfig(t *testing.T, server *httptest.Server) config {
	c := localAddress(t, server.URL)
	cert := sha256.Sum256(server.Certificate().Raw)
	c.Fingerprint = hex.EncodeToString(cert[:])
	return c
}
func until[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(4 * time.Second):
		t.Fatal("timed out")
	}
	var v T
	return v
}
func TestBundledAndLocalConfig(t *testing.T) {
	old := bundleDefaults
	t.Cleanup(func() { bundleDefaults = old })
	path := filepath.Join(t.TempDir(), "config.json")
	bundleDefaults = base64.StdEncoding.EncodeToString([]byte(`{"host":"example.test","port":18443,"useTls":true,"fingerprint":"` + strings.Repeat("a", 64) + `"}`))
	cfg, err := loadConfigFile(path)
	if err != nil || cfg.Host != "example.test" || cfg.Port != 18443 {
		t.Fatal(cfg, err)
	}
	if err := os.WriteFile(path, []byte("\uFEFF"+`{"sound":true,"allowManagedNotifications":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = loadConfigFile(path)
	if err != nil || !cfg.canManage() || !cfg.Sound {
		t.Fatal(cfg, err)
	}
	if err := os.WriteFile(path, []byte(`{"host":"dev.example","useTls":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfigFile(path); err == nil || c.Host != "example.test" || !c.TLS {
		t.Fatal(c, err)
	}
}

func TestPinnedTLSRejectsWrongCertAndRedirect(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://localhost:1/ws", http.StatusFound)
	}))
	defer server.Close()
	cfg := pinnedConfig(t, server)
	cfg.Fingerprint = strings.Repeat("e", 64)
	if conn, err := dial(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "pin") {
		t.Fatalf("%v %v", conn, err)
	}
	cfg = pinnedConfig(t, server)
	if conn, err := dial(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("%v %v", conn, err)
	}
}

func TestWSSRegistrationNotificationAndPolicy(t *testing.T) {
	released := make(chan struct{})
	displayed := make(chan notice, 1)
	policy := make(chan settings, 3)
	delivered := make(chan string, 2)
	send := func(ctx context.Context, conn *websocket.Conn, j string) bool {
		return conn.Write(ctx, websocket.MessageText, []byte(j)) == nil
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_, raw, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var reg struct {
			Type, Username     string
			NotificationPolicy bool
		}
		if json.Unmarshal(raw, &reg) != nil || reg.Type != "register" || reg.Username != "fixture" || !reg.NotificationPolicy {
			t.Errorf("registration invalid: %s", raw)
			return
		}
		if !send(ctx, conn, `{"type":"registered","v":1,"heartbeatSec":1}`) {
			return
		}
		if !send(ctx, conn, `{"type":"notificationPolicy","v":1,"revision":2,"durationSec":11,"sound":true}`) {
			return
		}
		_, raw, err = conn.Read(ctx)
		if err != nil {
			return
		}
		delivered <- string(raw)
		if !send(ctx, conn, `{"type":"notify","v":1,"id":"1","title":"代码审查完成","url":"https://localhost/report/1"}`) {
			return
		}
		if !send(ctx, conn, `{"type":"ping","v":1}`) {
			return
		}
		for i := 0; i < 2; i++ {
			_, raw, err = conn.Read(ctx)
			if err != nil {
				return
			}
			delivered <- string(raw)
		}
		<-released
	}))
	defer server.Close()
	defer close(released)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := client{cfg: pinnedConfig(t, server), user: "fixture", state: t.TempDir(),
		ui: hooks{status: func(string) {}, prefs: func(s settings) { policy <- s }, notify: func(n notice) { displayed <- n }}}
	done := make(chan error, 1)
	go func() { done <- c.session(ctx) }()
	if raw := until(t, delivered); !strings.Contains(raw, `"notificationPolicyAck"`) || !strings.Contains(raw, `"revision":2`) {
		t.Fatal(raw)
	}
	until(t, policy)
	if got := until(t, policy); got.Duration != 11 || !got.Sound {
		t.Fatal(got)
	}
	n := until(t, displayed)
	if n.Title != "代码审查完成" || n.URL != "https://localhost/report/1" {
		t.Fatalf("%#v", n)
	}
	if raw := until(t, delivered); !strings.Contains(raw, `"pong"`) {
		t.Fatal("ACK occurred before UI display", raw)
	}
	n.Displayed()
	if raw := until(t, delivered); !strings.Contains(raw, `"ack"`) || !strings.Contains(raw, `"id":"1"`) {
		t.Fatal(raw)
	}
	cancel()
	until(t, done)
}
func TestPolicyPersistenceAndReset(t *testing.T) {
	dir := t.TempDir()
	c := config{Host: "127.0.0.1", Port: 18443, TLS: true, Fingerprint: strings.Repeat("a", 64), Duration: 8, AllowManagedNotifications: true}
	if got, _, err := applyPolicy(c, dir, []byte(`{"type":"notificationPolicy","v":1,"revision":2,"durationSec":9,"sound":true}`)); err != nil || got.Duration != 9 {
		t.Fatal(got, err)
	}
	if got := effectivePolicy(c, dir); got.Duration != 9 || !got.Sound {
		t.Fatal(got)
	}
	if _, _, err := applyPolicy(c, dir, []byte(`{"type":"notificationPolicy","v":1,"revision":3,"durationSec":null,"sound":null,"host":"other"}`)); err == nil {
		t.Fatal("unexpected fields accepted")
	}
	if _, _, err := applyPolicy(c, dir, []byte(`{"type":"notificationPolicy","v":1,"revision":3,"durationSec":null,"sound":null}`)); err != nil {
		t.Fatal(err)
	}
	if got := effectivePolicy(c, dir); got.Duration != 8 || got.Sound {
		t.Fatal(got)
	}
	if reportURL("file:///example") != "" || reportURL("https://name:pass@example.test") != "" {
		t.Fatal("invalid URL allowed")
	}
}

func TestOfflineSlotAndSecureOverride(t *testing.T) {
	slot := offlineSlot
	t.Cleanup(func() { offlineSlot = slot })
	path := filepath.Join(t.TempDir(), "no sidecar.json")
	p := provision.Parameters{Host: "127.0.0.1", Port: 18443, Fingerprint: strings.Repeat("A", 64), Duration: 11, Managed: true}
	var err error
	offlineSlot, err = provision.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfigFile(path); err != nil || c.Host != p.Host || c.Port != p.Port || !c.TLS || !c.canManage() || c.Duration != 11 {
		t.Fatalf("%+v %v", c, err)
	}
	if err := os.WriteFile(path, []byte("{\"durationSec\":9,\"allowManagedNotifications\":false}"), 0600); err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfigFile(path); err != nil || c.canManage() || !c.TLS || c.Duration != 9 {
		t.Fatalf("%+v %v", c, err)
	}
	if err := os.WriteFile(path, []byte("{\"host\":\"other.test\",\"useTls\":false}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfigFile(path); err == nil {
		t.Fatal("allowed weaker local overrides")
	}
	offlineSlot = "bad"
	if _, err := loadConfigFile(path); err == nil {
		t.Fatal("corrupt slot was accepted")
	}
}

func TestExplicitHTTPProvisioningSupportsPrivateGatewayNotRemoteManagement(t *testing.T) {
	prior := offlineSlot
	t.Cleanup(func() { offlineSlot = prior })
	params := provision.Parameters{Host: "192.168.1.7", Port: 18443, Transport: "http", Duration: 8}
	var err error
	offlineSlot, err = provision.Encode(params)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadConfigFile(filepath.Join(t.TempDir(), "config.json"))
	if err != nil || got.TLS || !got.AllowHTTP || got.canManage() || got.wsURL() != "ws://192.168.1.7:18443/ws" {
		t.Fatalf("%+v %v", got, err)
	}
	params.Host = "8.8.8.8"
	if _, err := provision.Encode(params); err == nil {
		t.Fatal("HTTP accepted public target")
	}
	params.Host = "192.168.1.7"
	params.Managed = true
	if _, err := provision.Encode(params); err == nil {
		t.Fatal("HTTP accepted TLS-only feature flags")
	}
}
