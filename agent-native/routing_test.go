package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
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

func makeMigration(key ed25519.PrivateKey, endpoint routeEndpoint, seq int64, issued time.Time) routeMigration {
	m := routeMigration{routeEndpoint: endpoint, Type: "routing_migration", V: 1, Sequence: seq,
		IssuedAt: issued.UnixMilli(), ExpiresAt: issued.Add(time.Hour).UnixMilli()}
	return signRouteMigration(key, m)
}

func signRouteMigration(key ed25519.PrivateKey, m routeMigration) routeMigration {
	m.Sig = base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(m.signatureText())))
	return m
}

func makeProof(key ed25519.PrivateKey, endpoint routeEndpoint, purpose, nonce string, now time.Time) routeProof {
	p := routeProof{routeEndpoint: endpoint, Type: "routing_proof", V: 1, Purpose: purpose, Nonce: nonce,
		IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(routeProofLife).UnixMilli()}
	p.Sig = base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(p.signatureText())))
	return p
}

func TestSignedRoutingValidationAndDurableState(t *testing.T) {
	key, priv, _ := ed25519.GenerateKey(rand.Reader)
	unrelated, _, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Now()
	cfg := routeEndpoint{"192.168.68.10", 18443}
	nonce, _ := routeNonce()
	proof := makeProof(priv, cfg, "discovery", nonce, now)
	if !proof.verify(key, "discovery", nonce, cfg, now) {
		t.Fatal("valid proof failed")
	}
	if proof.verify(unrelated, "discovery", nonce, cfg, now) ||
		proof.verify(key, "identity", nonce, cfg, now) ||
		proof.verify(key, "discovery", "unrelated", cfg, now) ||
		proof.verify(key, "discovery", nonce, routeEndpoint{"192.168.68.11", 18443}, now) ||
		proof.verify(key, "discovery", nonce, cfg, now.Add(11*time.Second)) {
		t.Fatal("invalid proof accepted")
	}
	migration := makeMigration(priv, cfg, now.UnixMilli(), now)
	migration.TargetUID = "fixture"
	migration.TargetMachine = "station-0"
	migration = signRouteMigration(priv, migration)
	if !migration.authentic(key) || !migration.forAgent("Fixture", "STATION-0") || migration.forAgent("Other", "station-0") ||
		migration.forAgent("Fixture", "station-1") {
		t.Fatal("scope validation")
	}
	edited := migration
	edited.Port++
	if edited.authentic(key) || migration.authentic(unrelated) {
		t.Fatal("unauthenticated change accepted")
	}
	if routeFresh(migration.IssuedAt, migration.ExpiresAt, now.Add(2*time.Hour)) {
		t.Fatal("expired plan reported fresh")
	}
	code := "DP1." + base64.RawURLEncoding.EncodeToString(key) + ".18841"
	path := filepath.Join(t.TempDir(), "routing", "state.json")
	r, err := loadTrustedRoutes(code, path, "fixture", "station-0")
	if err != nil || r.latest.Sequence != 0 || r.discoveryPort != 18841 {
		t.Fatal(r, err)
	}
	if err := r.persist(migration); err != nil {
		t.Fatal(err)
	}
	expired := makeMigration(priv, routeEndpoint{"192.168.68.11", 18443}, migration.Sequence+1, now.Add(-2*time.Hour))
	if err := r.persist(expired); err != nil {
		t.Fatal(err)
	}
	restarted, err := loadTrustedRoutes(code, path, "fixture", "station-0")
	if err != nil || restarted.latest != expired {
		t.Fatal("authenticated accepted route not restored", restarted, err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTrustedRoutes(code, path, "fixture", "station-0"); err == nil {
		t.Fatal("corrupt journal allowed automatic rollback")
	}
}

func TestTrustOnlyFromEmbeddedDefaults(t *testing.T) {
	key, _, _ := ed25519.GenerateKey(rand.Reader)
	trust := "DP1." + base64.RawURLEncoding.EncodeToString(key) + ".18841"
	old := offlineSlot
	t.Cleanup(func() { offlineSlot = old })
	var err error
	offlineSlot, err = provision.Encode(provision.Parameters{TrustCode: trust, Port: 8443, Duration: 8})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	c, err := loadConfigFile(path)
	if err != nil || c.Host != "" || !c.valid() || c.TrustCode != trust {
		t.Fatal(c, err)
	}
	writeConfig(t, path, `{"trustCode":"unverified","durationSec":12}`)
	if _, err := loadConfigFile(path); err == nil {
		t.Fatal("sidecar replaced original enrollment")
	}
}

type routeFixture struct {
	routeEndpoint
	command       chan routeMigration
	registrations chan string
	responses     chan string
	firstOnline   atomic.Bool
	hostFixture   net.Listener
}

func fixturePrivateAddress(t *testing.T) string {
	t.Helper()
	for _, i := range routeInterfaces() {
		if ip := i.ip.String(); net.ParseIP(ip).IsPrivate() {
			return ip
		}
	}
	t.Skip("no isolated private IPv4 interface for direct local fixture")
	return ""
}

func startRouteFixture(t *testing.T, context context.Context, host string, key ed25519.PrivateKey, title string, policy ...clientPolicy) *routeFixture {
	t.Helper()
	l, err := net.Listen("tcp4", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	f := &routeFixture{routeEndpoint: routeEndpoint{host, l.Addr().(*net.TCPAddr).Port},
		command: make(chan routeMigration, 8), registrations: make(chan string, 8), responses: make(chan string, 8), hostFixture: l}
	srv := &http.Server{ReadHeaderTimeout: 2 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, raw, err := conn.Read(context)
		if err != nil {
			return
		}
		var challenge struct {
			Type, Nonce string
			V           int
		}
		if json.Unmarshal(raw, &challenge) != nil || challenge.Type != "routing_verify" || challenge.V != 1 {
			return
		}
		proof := makeProof(key, f.routeEndpoint, "identity", challenge.Nonce, time.Now())
		b, _ := json.Marshal(proof)
		if err := conn.Write(context, websocket.MessageText, b); err != nil {
			return
		}
		_, raw, err = conn.Read(context)
		if err != nil {
			return
		}
		var reg struct {
			Type, Username string
			V              int
		}
		if json.Unmarshal(raw, &reg) != nil || reg.Type != "register" || reg.V != 1 {
			return
		}
		f.firstOnline.Store(true)
		f.registrations <- reg.Username
		registration := map[string]any{"type": "registered", "heartbeatSec": 30}
		if len(policy) > 0 {
			registration["clientPolicy"] = policy[0]
		}
		if err := writeFrame(context, conn, registration); err != nil {
			return
		}
		if err := writeFrame(context, conn, map[string]any{"type": "notify", "id": title, "title": title,
			"url": "http://example.test/authorized"}); err != nil {
			return
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				_, data, err := conn.Read(context)
				if err != nil {
					return
				}
				var result struct {
					Type, Status, ID string
					Sequence         int64
				}
				if json.Unmarshal(data, &result) != nil {
					return
				}
				select {
				case <-context.Done():
					return
				default:
				}
				if result.Type == "routing_result" {
					f.responses <- result.Status
				}
				if result.Type == "ack" {
					f.responses <- "ack:" + result.ID
				}
			}
		}()
		for {
			select {
			case plan := <-f.command:
				raw, _ := json.Marshal(plan)
				if err := conn.Write(context, websocket.MessageText, raw); err != nil {
					return
				}
			case <-context.Done():
				return
			case <-done:
				return
			}
		}
	})}
	t.Cleanup(func() { _ = srv.Close() })
	go func() { _ = srv.Serve(l) }()
	return f
}

func TestClientSignedMigrationKeepsWorkingRouteAndRestart(t *testing.T) {
	host := fixturePrivateAddress(t)
	key, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, untrusted, _ := ed25519.GenerateKey(rand.Reader)
	ctx, done := context.WithTimeout(context.Background(), 12*time.Second)
	defer done()
	primary := startRouteFixture(t, ctx, host, priv, "primary")
	target := startRouteFixture(t, ctx, host, priv, "target")
	foreign := startRouteFixture(t, ctx, host, untrusted, "different")
	statePath := filepath.Join(t.TempDir(), "state.json")
	c := client{cfg: config{Host: host, Port: primary.Port, Duration: 8,
		TrustCode: "DP1." + base64.RawURLEncoding.EncodeToString(key) + ".0"}, user: "fixture", machine: "station", routeStatePath: statePath}
	popups := make(chan notice, 16)
	c.ui = hooks{status: func(string) {}, notify: func(n notice) { popups <- n }}
	run := func() (stop context.CancelFunc, finished <-chan struct{}) {
		active, stop := context.WithCancel(ctx)
		finishedCh := make(chan struct{})
		go func() { defer close(finishedCh); c.run(active) }()
		return stop, finishedCh
	}
	stop, finished := run()
	defer stop()
	checkPop := func(expected string) {
		t.Helper()
		n := until(t, popups)
		if n.Title != expected || n.URL != "http://example.test/authorized" {
			t.Fatal(n)
		}
		n.Displayed()
	}
	checkPop("primary")
	if got := until(t, primary.responses); got != "ack:primary" {
		t.Fatal(got)
	}
	now := time.Now()
	first := now.UnixMilli()
	primary.command <- makeMigration(priv, foreign.routeEndpoint, first, now)
	if got := until(t, primary.responses); got != "unavailable" {
		t.Fatal(got)
	}
	if foreign.firstOnline.Load() {
		t.Fatal("registered at unverified peer")
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatal("wrong identity changed durable state", err)
	}
	plan := makeMigration(priv, target.routeEndpoint, first+1, now)
	primary.command <- plan
	if got := until(t, primary.responses); got != "applied" {
		t.Fatal(got)
	}
	checkPop("target")
	if got := until(t, target.responses); got != "ack:target" {
		t.Fatal(got)
	}
	target.command <- makeMigration(priv, primary.routeEndpoint, first, now) // Accepted revision must never roll back.
	stop()
	until(t, finished)
	_ = primary.hostFixture.Close()
	stop, finished = run()
	defer stop()
	checkPop("target")
	if got := until(t, target.responses); got != "ack:target" {
		t.Fatal(got)
	}
	raw, err := os.ReadFile(statePath)
	if err != nil || !strings.Contains(string(raw), fmt.Sprintf(`"sequence":%s`, strconv.FormatInt(first+1, 10))) {
		t.Fatal("accepted sequence not durable", err)
	}
	stop()
	until(t, finished)
}

func TestCandidatePolicyWaitsForDurableMigration(t *testing.T) {
	host := fixturePrivateAddress(t)
	key, priv, _ := ed25519.GenerateKey(rand.Reader)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	primary := startRouteFixture(t, ctx, host, priv, "primary")
	target := startRouteFixture(t, ctx, host, priv, "target", clientPolicy{Rev: 9, Force: true, DurationSec: 5, HistoryDays: 1})
	path := filepath.Join(t.TempDir(), "state.json")
	c := client{cfg: config{Host: host, Port: primary.Port, Duration: 8, TrustCode: "DP1." + base64.RawURLEncoding.EncodeToString(key) + ".0"}, user: "fixture", machine: "station", routeStatePath: path}
	policies := make(chan clientPolicy, 1)
	local := make(chan notice, 2)
	c.ui = hooks{status: func(string) {}, notify: func(n notice) { local <- n }, policy: func(p clientPolicy) { policies <- p }}
	finished := make(chan struct{})
	go func() { defer close(finished); c.run(ctx) }()
	defer func() { cancel(); until(t, finished) }()
	initial := until(t, local)
	if initial.Title != "primary" {
		t.Fatal(initial)
	}
	// A directory at the target path forces atomic route replacement to fail.
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	primary.command <- makeMigration(priv, target.routeEndpoint, now.UnixMilli(), now)
	if got := until(t, primary.responses); got != "save_failed" {
		t.Fatal(got)
	}
	select {
	case p := <-policies:
		t.Fatalf("uncommitted policy: %+v", p)
	default:
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	issued := time.Now()
	// A newly signed plan needs a sequence at least as recent as its issue time.
	second := makeMigration(priv, target.routeEndpoint, max(now.UnixMilli()+1, issued.UnixMilli()), issued)
	if !second.authentic(key) || second.Sequence <= now.UnixMilli() {
		t.Fatal("retry migration must have a valid signature and newer sequence")
	}
	primary.command <- second
	if got := until(t, primary.responses); got != "applied" {
		t.Fatal(got)
	}
	if got := until(t, policies); got.Rev != 9 {
		t.Fatal(got)
	}
	routes, err := loadTrustedRoutes(c.cfg.TrustCode, path, c.user, c.machine)
	if err != nil || routes.latest.Sequence != second.Sequence {
		t.Fatalf("accepted target policy without durable route: %+v, %v", routes, err)
	}
}
