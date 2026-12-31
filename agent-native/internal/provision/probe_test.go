package provision

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestProbeChecksSignedIdentity(t *testing.T) {
	key, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, raw, err := conn.Read(r.Context())
		var msg struct{ Nonce string }
		if err != nil || json.Unmarshal(raw, &msg) != nil || msg.Nonce == "" {
			t.Error("missing challenge")
			return
		}
		addr, _ := url.Parse("http://" + r.Host)
		port, _ := strconv.Atoi(addr.Port())
		now := time.Now().UnixMilli()
		line := fmt.Sprintf("DeskPing/route-proof/v1\nidentity\n%s\n127.0.0.1\n%d\n%d\n%d", msg.Nonce, port, now, now+10000)
		body, _ := json.Marshal(map[string]any{"v": 1, "type": "routing_proof", "purpose": "identity",
			"nonce": msg.Nonce, "host": "127.0.0.1", "port": port, "issuedAt": now, "expiresAt": now + 10000,
			"sig": base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, []byte(line)))})
		_ = conn.Write(r.Context(), websocket.MessageText, body)
	}))
	defer server.Close()
	addr, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(addr.Port())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !probeIP(ctx, "127.0.0.1", port, key) {
		t.Fatal("signed proof rejected")
	}
	key[0] ^= 1
	if probeIP(ctx, "127.0.0.1", port, key) {
		t.Fatal("wrong identity accepted")
	}
}

func TestProbeCandidatesSkipsBlackholeWithoutLosingSecondService(t *testing.T) {
	firstRead := make(chan struct{})
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		close(firstRead)
		// Never reply; the candidate cancellation must release the connection.
		_, _, _ = conn.Read(r.Context())
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		select {
		case <-firstRead:
		case <-r.Context().Done():
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"v":1,"type":"deskping_ready"}`))
	}))
	defer second.Close()
	target := func(server *httptest.Server) probeTarget {
		parsed, _ := url.Parse(server.URL)
		port, _ := strconv.Atoi(parsed.Port())
		return probeTarget{parsed.Hostname(), port}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	started := time.Now()
	if !probeCandidates(ctx, []probeTarget{target(first), target(second)}, nil) {
		t.Fatal("blackhole prevented valid second probe")
	}
	if elapsed := time.Since(started); elapsed >= 3*time.Second {
		t.Fatalf("blackhole delayed valid peer: %v", elapsed)
	}
}
