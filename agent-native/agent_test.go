package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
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
	return config{Host: u.Hostname(), Port: port, Duration: 8}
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

func writeConfig(t *testing.T, path, source string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestBundledAndLocalConfig(t *testing.T) {
	old := bundleDefaults
	t.Cleanup(func() { bundleDefaults = old })
	path := filepath.Join(t.TempDir(), "config.json")
	bundleDefaults = base64.StdEncoding.EncodeToString([]byte(`{"host":"gateway.example.test","port":18443,"durationSec":8,"sound":false}`))
	cfg, err := loadConfigFile(path)
	if err != nil || cfg.wsURL() != "ws://gateway.example.test:18443/ws" || !cfg.AllowHTTP {
		t.Fatal(cfg, err)
	}
	writeConfig(t, path, "\uFEFF"+`{"sound":true,"durationSec":11}`)
	cfg, err = loadConfigFile(path)
	if err != nil || !cfg.Sound || cfg.Duration != 11 {
		t.Fatal(cfg, err)
	}
	for _, oldConfig := range []string{
		`{"host":"dev.example.test","useTls":true,"fingerprint":"old"}`,
		`{"host":"dev.example.test","transport":"https"}`,
		`{"host":"dev.example.test","tls":{"cert":"old.pem"}}`,
		`{"host":"dev.example.test","UseTLS":false}`,
		`{"allowManagedNotifications":true}`,
	} {
		writeConfig(t, path, oldConfig)
		if cfg, err := loadConfigFile(path); err == nil || !strings.Contains(err.Error(), "旧版") || cfg.Host != "gateway.example.test" {
			t.Fatal(cfg, err)
		}
	}
	bundleDefaults = base64.StdEncoding.EncodeToString([]byte(`{"host":"old.example.test","port":18443,"durationSec":8,"fingerprint":"old"}`))
	if _, err := loadConfigFile(path); err == nil || !strings.Contains(err.Error(), "重新生成") {
		t.Fatal(err)
	}
}

func TestWSRejectsPublicIPAndEndpointRedirect(t *testing.T) {
	var targetRequests atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetRequests.Add(1)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/ws", http.StatusFound)
	}))
	defer server.Close()
	cfg := localAddress(t, server.URL)
	if conn, err := dial(context.Background(), cfg); err == nil || targetRequests.Load() != 0 {
		t.Fatalf("redirect followed: %v %v", conn, err)
	}
	cfg.Host = "192.0.2.24"
	cfg.AllowHTTP = true
	if cfg.valid() {
		t.Fatal("public destination accepted")
	}
	transport := httpClient(cfg).Transport.(*http.Transport)
	if conn, err := transport.DialContext(context.Background(), "tcp", "192.0.2.24:18443"); err == nil || conn != nil {
		t.Fatal("dialer accepted a non-private IP", err)
	}
}

func TestWSRegistrationNotificationAndACK(t *testing.T) {
	released := make(chan struct{})
	displayed := make(chan notice, 2)
	delivered := make(chan string, 3)
	send := func(ctx context.Context, conn *websocket.Conn, j string) bool {
		return conn.Write(ctx, websocket.MessageText, []byte(j)) == nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		var reg map[string]any
		if json.Unmarshal(raw, &reg) != nil || reg["type"] != "register" || reg["username"] != "fixture" || reg["notificationPolicy"] != nil {
			t.Errorf("registration invalid: %s", raw)
			return
		}
		for _, frame := range []string{
			`{"type":"registered","v":1,"heartbeatSec":2}`,
			`{"type":"notificationPolicy","v":1,"revision":2,"durationSec":11,"sound":true}`,
			`{"type":"migrate","v":1,"host":"fixture.invalid","port":18888}`,
			`{"type":"notify","v":1,"id":"1","title":"代码审查完成","url":"https://localhost/report/1"}`,
			`{"type":"notify","v":1,"id":"2","title":"错误报告地址","url":"file:///example"}`,
			`{"type":"ping","v":1}`,
		} {
			if !send(ctx, conn, frame) {
				return
			}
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
	c := client{cfg: localAddress(t, server.URL), user: "fixture",
		ui: hooks{status: func(string) {}, notify: func(n notice) { displayed <- n }}}
	expected := c.cfg
	done := make(chan error, 1)
	go func() { done <- c.session(ctx) }()
	n := until(t, displayed)
	unsafeLink := until(t, displayed)
	if n.Title != "代码审查完成" || n.URL != "https://localhost/report/1" || unsafeLink.URL != "" {
		t.Fatalf("%#v %#v", n, unsafeLink)
	}
	if raw := until(t, delivered); !strings.Contains(raw, `"pong"`) {
		t.Fatal("ack or remote controls before display", raw)
	}
	n.Displayed()
	if raw := until(t, delivered); !strings.Contains(raw, `"ack"`) || !strings.Contains(raw, `"id":"1"`) {
		t.Fatal(raw)
	}
	cancel()
	until(t, done)
	if c.cfg != expected {
		t.Fatalf("remote controls changed local state: %+v", c.cfg)
	}
}

func TestReportURLAllowsOnlyOrdinaryHTTP(t *testing.T) {
	for _, allowed := range []string{"http://192.168.20.5:3000/report", "https://reports.example.test/r/1"} {
		if reportURL(allowed) != allowed {
			t.Fatal("changed report target", allowed)
		}
	}
	for _, invalid := range []string{"file:///example", "https://name:pass@example.test", "https:/path", "ftp://example.test", "javascript:bad"} {
		if reportURL(invalid) != "" {
			t.Fatal("invalid URL allowed", invalid)
		}
	}
}

func TestOfflineSlotV3AndExplicitOverride(t *testing.T) {
	slot := offlineSlot
	t.Cleanup(func() { offlineSlot = slot })
	path := filepath.Join(t.TempDir(), "config.json")
	p := provision.Parameters{Host: "192.168.1.7", Port: 18443, Duration: 11, Sound: true}
	var err error
	offlineSlot, err = provision.Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfigFile(path); err != nil || c.wsURL() != "ws://192.168.1.7:18443/ws" || !c.AllowHTTP || c.Duration != 11 || !c.Sound {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []string{
		`{"Host":"other.example.test","port":8443}`,
		`{"port":1234}`,
		`{"host":"other.example.test","port":8443,"allowHttpLan":false}`,
		`{"host":null}`,
	} {
		writeConfig(t, path, bad)
		if _, err := loadConfigFile(path); err == nil {
			t.Fatal("allowed incomplete or unapproved gateway override", bad)
		}
	}
	writeConfig(t, path, `{"host":"other.example.test","port":8443,"allowHttpLan":true}`)
	if c, err := loadConfigFile(path); err != nil || c.Host != "other.example.test" {
		t.Fatal(c, err)
	}
	offlineSlot = strings.Replace(provision.DefaultSlot, "OfflineDefaults:3:", "OfflineDefaults:2:", 1)
	if _, err := loadConfigFile(path); err == nil || !strings.Contains(err.Error(), "重新生成") {
		t.Fatal("legacy slot accepted", err)
	}
}
