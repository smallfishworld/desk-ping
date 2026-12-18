package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

type signedGatewayProcess struct {
	routeEndpoint
	adminPort int
	trustCode string
	sendKey   string
	stop      func()
}

func startSignedGatewayProcess(t *testing.T, ctx context.Context, entry, dir, host string, port, udp int, defaultListener bool) signedGatewayProcess {
	t.Helper()
	filename := filepath.Join(dir, "gateway.json")
	config := map[string]any{"host": host, "port": port, "adminPort": 0,
		"routing":  map[string]any{"advertiseHost": host, "discoveryPort": udp},
		"adminKey": "fixture-only-signed-admin-key"}
	listenHost := host
	if defaultListener {
		delete(config, "host")
		listenHost = "0.0.0.0"
	}
	raw, _ := json.Marshal(config)
	if err := os.WriteFile(filename, raw, 0600); err != nil {
		t.Fatal(err)
	}
	child, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(child, "node", entry)
	cmd.Env = []string{}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "DESKPING_HOST=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "DESKPING_TEST_EPHEMERAL=1", "DESKPING_CONFIG="+filename, "DESKPING_DATA_DIR="+dir, "DESKPING_PORT="+strconv.Itoa(port), "DESKPING_ADMIN_PORT=0")
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	finished := make(chan struct{})
	stop := func() { cancel(); <-finished }
	t.Cleanup(stop)
	ready := make(chan signedGatewayProcess, 1)
	go func() {
		defer close(finished)
		scanner := bufio.NewScanner(stdout)
		portPat := regexp.MustCompile("网关启动 API/WS=" + regexp.QuoteMeta(listenHost) + ":([0-9]+)，管理界面=" + regexp.QuoteMeta(listenHost) + ":([0-9]+)")
		trustPat := regexp.MustCompile("DP1\\.[A-Za-z0-9_-]{43}\\.[0-9]+")
		info := signedGatewayProcess{routeEndpoint: routeEndpoint{Host: host}, stop: stop}
		sent := false
		for scanner.Scan() {
			line := scanner.Text()
			if m := portPat.FindStringSubmatch(line); len(m) > 2 {
				info.Port, _ = strconv.Atoi(m[1])
				info.adminPort, _ = strconv.Atoi(m[2])
			}
			if m := trustPat.FindString(line); m != "" {
				info.trustCode = m
			}
			if !sent && info.Port > 0 && info.adminPort > 0 && info.trustCode != "" {
				ready <- info
				sent = true
			}
		}
		_ = cmd.Wait()
	}()
	select {
	case g := <-ready:
		g.sendKey = fixtureKey(t, ctx, "http://"+net.JoinHostPort(g.Host, strconv.Itoa(g.adminPort)), "fixture-only-signed-admin-key")
		return g
	case <-finished:
		t.Fatal("signed gateway exited before becoming ready")
	case <-ctx.Done():
		t.Fatal("timed out starting signed gateway")
	}
	return signedGatewayProcess{}
}

func (g signedGatewayProcess) request(ctx context.Context, t *testing.T, method, path, auth string, body any, want int) []byte {
	t.Helper()
	var payload io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		payload = bytes.NewReader(b)
	}
	targetPort := g.Port
	if auth == "admin" {
		targetPort = g.adminPort
	}
	addr := "http://" + net.JoinHostPort(g.Host, strconv.Itoa(targetPort)) + path
	req, err := http.NewRequestWithContext(ctx, method, addr, payload)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("content-type", "application/json")
	switch auth {
	case "admin":
		req.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
	case "notify":
		req.Header.Set("x-api-key", g.sendKey)
	}
	cli := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}}
	defer cli.CloseIdleConnections()
	res, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		t.Fatalf("%s %s: want HTTP %d got %d %s %v", method, path, want, res.StatusCode, raw, err)
	}
	return raw
}

// Real Node/Go interoperability using the current machine's authorized LAN
// interface and a fresh UDP port. Enabled separately from local unit tests.
func TestRealDeskPingSignedRouting(t *testing.T) {
	entry := os.Getenv("DESKPING_GATEWAY_TEST_ENTRY")
	if entry == "" || os.Getenv("DESKPING_SIGNED_GATEWAY_TEST") != "1" {
		t.Skip("explicit isolated real signed-LAN test not requested")
	}
	host := fixturePrivateAddress(t)
	allocate, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(host)})
	if err != nil {
		t.Fatal(err)
	}
	discovery := allocate.LocalAddr().(*net.UDPAddr).Port
	_ = allocate.Close()
	ctx, done := context.WithTimeout(context.Background(), 35*time.Second)
	defer done()
	dirA, dirB := t.TempDir(), t.TempDir()
	a := startSignedGatewayProcess(t, ctx, entry, dirA, host, 0, discovery, true)
	b := func() signedGatewayProcess {
		private, err := os.ReadFile(filepath.Join(dirA, "routing-ed25519.pem"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dirB, "routing-ed25519.pem"), private, 0600); err != nil {
			t.Fatal(err)
		}
		return startSignedGatewayProcess(t, ctx, entry, dirB, host, 0, 0, false)
	}()
	if strings.Split(a.trustCode, ".")[1] != strings.Split(b.trustCode, ".")[1] {
		t.Fatal("different gateway identities")
	}
	routeStatePath := filepath.Join(t.TempDir(), "route.json")
	c := client{cfg: config{Port: 8443, Duration: 8, TrustCode: a.trustCode},
		user: "route-fixture", machine: "station-a", routeStatePath: routeStatePath}
	popups := make(chan notice, 16)
	c.ui = hooks{status: func(string) {}, notify: func(n notice) { popups <- n }}
	run := func() func() {
		active, stop := context.WithCancel(ctx)
		stopped := make(chan struct{})
		go func() { defer close(stopped); c.run(active) }()
		return func() { stop(); <-stopped }
	}
	stop := run()
	defer stop()
	poll := func(g signedGatewayProcess, accept func([]byte) bool, path string) {
		t.Helper()
		expires := time.Now().Add(8 * time.Second)
		for time.Now().Before(expires) {
			if accept(g.request(ctx, t, http.MethodGet, path, "admin", nil, 200)) {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("condition not reached for %s:%d%s", g.Host, g.Port, path)
	}
	online := func(g signedGatewayProcess) {
		t.Helper()
		poll(g, func(raw []byte) bool {
			var s struct{ Eligible int }
			return json.Unmarshal(raw, &s) == nil && s.Eligible == 1
		}, "/api/v1/admin/routing")
	}
	send := func(g signedGatewayProcess, title string) {
		t.Helper()
		report := "http://example.test/authorized/" + title
		raw := g.request(ctx, t, http.MethodPost, "/api/v1/notify", "notify",
			map[string]any{"items": []map[string]string{{"receiverUid": c.user, "title": title, "url": report}}}, 200)
		if !bytes.Contains(raw, []byte(`"rejected":[]`)) {
			t.Fatal(string(raw))
		}
		n := until(t, popups)
		if n.Title != title || n.URL != report {
			t.Fatalf("wrong notification: %#v", n)
		}
		n.Displayed()
		poll(g, func(raw []byte) bool {
			return bytes.Contains(raw, []byte(title)) && bytes.Contains(raw, []byte(`"status":"delivered"`))
		},
			"/api/v1/admin/history?receiver="+c.user+"&limit=1")
	}
	move := func(source, target signedGatewayProcess) int64 {
		t.Helper()
		raw := source.request(ctx, t, http.MethodPost, "/api/v1/admin/migrate", "admin", map[string]any{
			"host": target.Host, "port": target.Port, "targetUid": c.user, "targetMachine": c.machine,
		}, 200)
		var response struct {
			Eligible int
			Sequence int64
		}
		if json.Unmarshal(raw, &response) != nil || response.Eligible != 1 || response.Sequence < 1 {
			t.Fatalf("bad migration: %s", raw)
		}
		poll(source, func(raw []byte) bool { return bytes.Contains(raw, []byte(`"status":"applied"`)) }, "/api/v1/admin/routing")
		return response.Sequence
	}
	online(a) // No configured host; the Go client found the Node gateway via actual UDP broadcast.
	send(a, "first")
	first := move(a, b)
	online(b)
	send(b, "second")
	oldPort := a.Port
	a.stop()
	stop()
	stop = run()
	defer stop()
	online(b) // UDP is disabled on B; A is offline. Only the stored route could connect.
	send(b, "restart")
	a = startSignedGatewayProcess(t, ctx, entry, dirA, host, oldPort, discovery, true)
	second := move(b, a)
	if second <= first {
		t.Fatalf("rollback did not produce next signed sequence: %d -> %d", first, second)
	}
	online(a)
	send(a, "rollback")
	raw, err := os.ReadFile(routeStatePath)
	if err != nil || !bytes.Contains(raw, []byte(fmt.Sprintf(`"sequence":%d`, second))) {
		t.Fatal("rollback state", err)
	}
}
