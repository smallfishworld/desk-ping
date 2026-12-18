package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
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

// Gated real-process test uses only a synthetic localhost gateway and its repository fixture TLS key.
func TestRealDeskPingGatewayRedelivery(t *testing.T) {
	for _, scheme := range []string{"https", "http"} {
		t.Run(scheme, func(t *testing.T) { runRealDeskPingGatewayRedelivery(t, scheme) })
	}
}

func runRealDeskPingGatewayRedelivery(t *testing.T, scheme string) {
	entry := os.Getenv("DESKPING_GATEWAY_TEST_ENTRY")
	if entry == "" {
		t.Skip("build server and set DESKPING_GATEWAY_TEST_ENTRY for live gateway test")
	}
	dir := t.TempDir()
	fixture, err := filepath.Abs("../server/test")
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(fixture, "fixtures-cert.pem")
	key := filepath.Join(fixture, "fixtures-key.pem")
	certBytes, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certBytes)
	if block == nil {
		t.Fatal("missing fixture certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := sha256.Sum256(cert.Raw)
	path := filepath.Join(dir, "config.json")
	jsonConfig := map[string]any{"host": "127.0.0.1", "port": 0, "discoveryPort": 0, "transport": scheme,
		"apps": []map[string]string{{"id": "fixture", "key": "fixture-send-test-key"}}, "adminKey": "fixture-admin-test-key"}
	if scheme == "https" {
		jsonConfig["tls"] = map[string]string{"cert": certPath, "key": key}
	} else {
		jsonConfig["allowHttpLan"] = "trusted"
	}
	raw, _ := json.Marshal(jsonConfig)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", entry)
	cmd.Env = append(os.Environ(), "DESKPING_CONFIG="+path, "DESKPING_DATA_DIR="+dir, "DESKPING_PORT=0", "DESKPING_HOST=127.0.0.1")
	read, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	ports := make(chan int, 1)
	go func() {
		pattern := regexp.MustCompile("网关启动 127[.]0[.]0[.]1:([0-9]+)")
		scanner := bufio.NewScanner(read)
		for scanner.Scan() {
			if m := pattern.FindStringSubmatch(scanner.Text()); m != nil {
				p, _ := strconv.Atoi(m[1])
				select {
				case ports <- p:
				default:
				}
			}
		}
	}()
	var port int
	select {
	case port = <-ports:
	case <-ctx.Done():
		t.Fatal("gateway start timeout")
	}
	cfg := config{Host: "127.0.0.1", Port: port, TLS: scheme == "https", AllowHTTP: scheme == "http", Duration: 8}
	if cfg.TLS {
		cfg.Fingerprint = hex.EncodeToString(fingerprint[:])
	}
	httpc := httpClient(cfg)
	base := scheme + "://" + net.JoinHostPort(cfg.Host, strconv.Itoa(port))
	report := scheme + "://example.test/r/1"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/notify",
		strings.NewReader(`{"items":[{"receiverUid":"fixture","title":"已审阅","url":"`+report+`"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-api-key", "fixture-send-test-key")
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
	client := client{cfg: cfg, user: "fixture", ui: hooks{status: func(string) {}, prefs: func(settings) {}, notify: func(n notice) { popup <- n }}}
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
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/admin/history?receiver=fixture", nil)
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
