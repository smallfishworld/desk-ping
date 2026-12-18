package main

import (
	"bufio"
	"context"
	"encoding/json"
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

	"deskping/nativeagent/internal/provision"
)

// Gated real-process test uses only a synthetic localhost HTTP gateway.
func TestRealDeskPingGatewayRedelivery(t *testing.T) {
	entry := os.Getenv("DESKPING_GATEWAY_TEST_ENTRY")
	if entry == "" {
		t.Skip("build server and set DESKPING_GATEWAY_TEST_ENTRY for live gateway test")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	jsonConfig := map[string]any{"host": "127.0.0.1", "port": 0, "adminPort": 0,
		"adminKey": "fixture-admin-test-key"}
	raw, _ := json.Marshal(jsonConfig)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", entry)
	cmd.Env = append(os.Environ(), "DESKPING_TEST_EPHEMERAL=1", "DESKPING_CONFIG="+path, "DESKPING_DATA_DIR="+dir, "DESKPING_PORT=0", "DESKPING_ADMIN_PORT=0", "DESKPING_HOST=127.0.0.1")
	read, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	type gatewayPorts struct {
		apiPort   int
		adminPort int
	}
	ports := make(chan gatewayPorts, 1)
	go func() {
		pattern := regexp.MustCompile("网关启动 API/WS=127[.]0[.]0[.]1:([0-9]+)，管理界面=127[.]0[.]0[.]1:([0-9]+)")
		scanner := bufio.NewScanner(read)
		for scanner.Scan() {
			if m := pattern.FindStringSubmatch(scanner.Text()); m != nil {
				ap, _ := strconv.Atoi(m[1])
				adm, _ := strconv.Atoi(m[2])
				select {
				case ports <- gatewayPorts{apiPort: ap, adminPort: adm}:
				default:
				}
			}
		}
	}()
	var gp gatewayPorts
	select {
	case gp = <-ports:
	case <-ctx.Done():
		t.Fatal("gateway start timeout")
	}
	port := gp.apiPort
	cfg := config{Host: "127.0.0.1", Port: port, Duration: 8}
	if err := provision.Probe(ctx, provision.Parameters{Host: cfg.Host, Port: cfg.Port, Duration: cfg.Duration}); err != nil {
		t.Fatal(err)
	}
	httpc := httpClient()
	base := "http://" + net.JoinHostPort(cfg.Host, strconv.Itoa(port))
	adminBase := "http://" + net.JoinHostPort(cfg.Host, strconv.Itoa(gp.adminPort))
	report := "http://example.test/r/1"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/notify",
		strings.NewReader(`{"items":[{"receiverUid":"fixture","title":"已审阅","url":"`+report+`"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-api-key", fixtureKey(t, ctx, adminBase, "fixture-admin-test-key"))
	res, err := httpc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 200 || !strings.Contains(string(body), `"rejected":[]`) {
		t.Fatalf("notify response: %s %v", body, err)
	}

	popup := make(chan notice, 1)
	client := client{cfg: cfg, user: "fixture", ui: hooks{status: func(string) {}, notify: func(n notice) { popup <- n }}}
	first, stop := context.WithCancel(ctx)
	old := make(chan error, 1)
	go func() { old <- client.session(first) }()
	n := until(t, popup)
	if n.Title != "已审阅" || n.URL != report {
		t.Fatalf("%#v", n)
	}
	stop()
	until(t, old)

	active, done := context.WithCancel(ctx)
	defer done()
	next := make(chan error, 1)
	go func() { next <- client.session(active) }()
	replayed := until(t, popup)
	if replayed.ID != n.ID {
		t.Fatalf("got %s instead of %s", replayed.ID, n.ID)
	}
	replayed.Displayed()
	for attempts := 0; attempts < 50; attempts++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, adminBase+"/api/v1/admin/history?receiver=fixture", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("x-admin-key", "fixture-admin-test-key")
		res, err := httpc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		result, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(result), `"status":"delivered"`) {
			done()
			until(t, next)
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("actual gateway did not record delivered")
}

func fixtureKey(t *testing.T, ctx context.Context, base, admin string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/admin/apps",
		strings.NewReader(`{"id":"fixture-`+strconv.FormatInt(time.Now().UnixNano(), 10)+`","action":"create"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-admin-key", admin)
	res, err := httpClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var reply struct{ Key string }
	if json.NewDecoder(res.Body).Decode(&reply) != nil || reply.Key == "" {
		t.Fatal("missing generated key")
	}
	return reply.Key
}
