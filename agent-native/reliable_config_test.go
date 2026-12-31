package main

import (
	"context"
	"deskping/nativeagent/internal/provision"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/coder/websocket"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"
)

func TestNonforcedPolicyRetainedAcrossRestartAndProbeSnapshot(t *testing.T) {
	old := offlineSlot
	t.Cleanup(func() { offlineSlot = old })
	var err error
	offlineSlot, err = provision.Encode(provision.Parameters{Host: "192.168.1.7", Port: 3303, Duration: 60})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg, err := loadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	next, changed, err := commitClientPolicy(cfg, false, clientPolicy{Rev: 1, DurationSec: 5, Sound: true, HistoryDays: 3650, SystemNotify: true}, func(next config) error { return savePreferences(path, next) })
	if err != nil || !changed || !next.PolicyDefault {
		t.Fatalf("%+v %v %v", next, changed, err)
	}
	reloaded, err := loadConfigFile(path)
	if err != nil || !samePolicySnapshot(next, reloaded) || samePolicySnapshot(cfg, reloaded) {
		t.Fatalf("%+v %v", reloaded, err)
	}
	now := time.Now()
	h := inbox{{Notice: notice{ID: "older", Received: now.Add(-400 * 24 * time.Hour)}}}
	if h.prune(reloaded.historyRetentionDays(), now) {
		t.Fatal("startup lost server-retained history")
	}
}

func TestForcedPolicyFailureRetryDoesNotAdvanceRevision(t *testing.T) {
	current := config{Host: "192.168.1.7", Port: 3303, Duration: 60, PolicyRev: 1}
	p := clientPolicy{Rev: 2, DurationSec: 5, HistoryDays: 1, Force: true}
	next, changed, err := commitClientPolicy(current, true, p, func(config) error { return errors.New("disk locked") })
	if err == nil || changed || !samePolicySnapshot(current, next) {
		t.Fatal("failed policy modified current config")
	}
	next, changed, err = commitClientPolicy(current, true, p, func(config) error { return nil })
	if err != nil || !changed || next.PolicyRev != 2 || next.PolicyDefault {
		t.Fatal("retry failed")
	}
}

func TestDP1OnlyOverrideSurvivesRestart(t *testing.T) {
	old := offlineSlot
	t.Cleanup(func() { offlineSlot = old })
	trust := "DP1." + base64.RawURLEncoding.EncodeToString(make([]byte, 32)) + ".38443"
	var err error
	offlineSlot, err = provision.Encode(provision.Parameters{Host: "192.168.1.7", Port: 3303, Duration: 60, TrustCode: trust})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFile("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Host = ""
	path := filepath.Join(t.TempDir(), "settings.json")
	if err = savePreferences(path, cfg); err != nil {
		t.Fatal(err)
	}
	cfg, err = loadConfigFile(path)
	if err != nil || cfg.Host != "" || cfg.TrustCode != trust {
		t.Fatalf("%+v %v", cfg, err)
	}
}

func TestDNSSelectionRotatesAndPreservesTrustedBoundary(t *testing.T) {
	ips := []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("192.168.1.2"), netip.MustParseAddr("192.168.1.3"), netip.MustParseAddr("192.168.1.4")}
	endpoints := dnsEndpoints(ips, 3303, true)
	if len(endpoints) != 4 {
		t.Fatal(endpoints)
	}
	cursor := 0
	if got := rotateEndpoints(endpoints, &cursor); len(got) != 3 || got[0].Host != "192.168.1.1" {
		t.Fatal(got)
	}
	if got := rotateEndpoints(endpoints, &cursor); len(got) != 3 || got[0].Host != "192.168.1.4" {
		t.Fatal(got)
	}
	if got := dnsEndpoints(ips, 3303, false); len(got) != 5 || got[0].Host != "127.0.0.1" {
		t.Fatal(got)
	}
}
func TestFailedMirrorBatchPreservesNewerRead(t *testing.T) {
	failed := map[string]*notice{"A": {ID: "A"}, "B": {ID: "B"}}
	later := map[string]*notice{"A": nil, "C": {ID: "C"}}
	result := mergeFailedMirrorOps(later, failed)
	if result["A"] != nil || result["B"].ID != "B" || result["C"].ID != "C" {
		t.Fatal(result)
	}
}

func TestConnectBootstrapSkipsWrongHTTPServiceOnFirstDNSAddress(t *testing.T) {
	good, err := net.Listen("tcp4", "127.0.0.2:0")
	if err != nil {
		t.Skipf("second loopback unavailable: %v", err)
	}
	defer good.Close()
	port := good.Addr().(*net.TCPAddr).Port
	bad, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
	if err != nil {
		t.Skipf("second loopback unavailable: %v", err)
	}
	defer bad.Close()
	badRequests := make(chan struct{}, 1)
	badSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { badRequests <- struct{}{}; http.NotFound(w, r) })}
	defer badSrv.Close()
	go badSrv.Serve(bad)
	goodSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		_ = writeFrame(r.Context(), conn, map[string]any{"type": "registered", "heartbeatSec": 30})
		_, _, _ = conn.Read(r.Context())
	})}
	defer goodSrv.Close()
	go goodSrv.Serve(good)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := client{cfg: config{Host: "gateway.fixture.test", Port: port, Duration: 60}, user: "fixture", ui: hooks{status: func(string) {}}, lookupIP: func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.2"), netip.MustParseAddr("127.0.0.1")}, nil
	}}
	active, err := c.connectBootstrap(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer active.conn.CloseNow()
	if active.cfg.Host != "127.0.0.2" {
		t.Fatal(active.cfg)
	}
	select {
	case <-badRequests:
	default:
		t.Fatal("first address was not attempted")
	}
}

func TestRegistrationPolicyHasNoEffectUntilSessionServed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		_ = writeFrame(r.Context(), conn, map[string]any{"type": "registered", "heartbeatSec": 30, "clientPolicy": clientPolicy{Rev: 9, Force: true, DurationSec: 5, HistoryDays: 1}})
		_, _, _ = conn.Read(r.Context())
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	published := make(chan clientPolicy, 1)
	c := client{cfg: localAddress(t, srv.URL), ui: hooks{status: func(string) {}, policy: func(p clientPolicy) { published <- p }}}
	candidate, err := c.openSession(ctx, c.cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer candidate.conn.CloseNow()
	select {
	case p := <-published:
		t.Fatalf("premature policy: %+v", p)
	default:
	}
	done := make(chan struct{})
	go func() { defer close(done); _, _ = c.serveConnection(ctx, candidate, nil) }()
	p := until(t, published)
	if p.Rev != 9 {
		t.Fatal(p)
	}
	cancel()
	until(t, done)
}

func TestForceDoesNotChangePreferenceOwnership(t *testing.T) {
	save := func(config) error { return nil }
	original := config{Host: "192.168.1.7", Port: 3303, Duration: 60}
	forced := clientPolicy{Rev: 2, DurationSec: 5, HistoryDays: 100, Force: true}
	ordinary := clientPolicy{Rev: 3, DurationSec: 8, HistoryDays: 200}
	for _, personal := range []bool{false, true} {
		next, applied, err := commitClientPolicy(original, personal, forced, save)
		if err != nil || !applied || next.PolicyDefault == personal {
			t.Fatal(next, applied, err)
		}
		next, applied, err = commitClientPolicy(next, !next.PolicyDefault, ordinary, save)
		if err != nil || (applied == personal) {
			t.Fatal(next, applied, err)
		}
		if personal && next.Duration != 5 || !personal && next.Duration != 8 {
			t.Fatal(next)
		}
	}
}

func TestRotatingDNSAnswerOrderDoesNotStarveFourthEndpoint(t *testing.T) {
	ips := []netip.Addr{netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("192.168.1.2"), netip.MustParseAddr("192.168.1.3"), netip.MustParseAddr("192.168.1.4")}
	cursor := 0
	seen := map[string]bool{}
	for range 4 {
		for _, target := range rotateEndpoints(dnsEndpoints(ips, 3303, true), &cursor) {
			seen[target.Host] = true
		}
		ips = append(ips[1:], ips[0])
	}
	if len(seen) != 4 || !seen["192.168.1.4"] {
		t.Fatal(seen)
	}
}
