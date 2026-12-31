package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func syntheticUpgradeHTTPConfig(t *testing.T, s *httptest.Server) config {
	t.Helper()
	host, port, err := net.SplitHostPort(s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return config{Host: host, Port: n}
}

func TestUpgradeDownloadRetriesOnlyRateLimit(t *testing.T) {
	raw := []byte("signed binary fixture")
	sum := sha256.Sum256(raw)
	var count atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write(raw)
	}))
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, status := downloadUpgrade(ctx, syntheticUpgradeHTTPConfig(t, s), hex.EncodeToString(sum[:]), int64(len(raw)))
	if status != "" || string(got) != string(raw) || count.Load() != 2 {
		t.Fatalf("status=%q bytes=%q count=%d", status, got, count.Load())
	}
	for _, code := range []int{401, 403, 404, 500} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			var called atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called.Add(1); w.WriteHeader(code) }))
			defer srv.Close()
			_, status := downloadUpgrade(ctx, syntheticUpgradeHTTPConfig(t, srv), hex.EncodeToString(sum[:]), int64(len(raw)))
			if status != "download_failed" || called.Load() != 1 {
				t.Fatalf("status=%s calls=%d", status, called.Load())
			}
		})
	}
}

func TestUpgradeDownloadRetryIsCancelable(t *testing.T) {
	var count atomic.Int32
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(429)
	}))
	defer s.Close()
	start := time.Now()
	_, status := downloadUpgrade(ctx, syntheticUpgradeHTTPConfig(t, s), "unused", 1)
	if count.Load() != 1 || status != "download_failed" || time.Since(start) > 2*time.Second {
		t.Fatalf("retry did not honor canceled context: count=%d status=%q elapsed=%v", count.Load(), status, time.Since(start))
	}
}

func TestUpgradeRetryAfterBounded(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	for _, tc := range []struct {
		header string
		want   time.Duration
	}{{"5", 5 * time.Second}, {"99999999999999", time.Minute}, {"banana", 5 * time.Second}, {now.Add(8 * time.Second).UTC().Format(http.TimeFormat), 8 * time.Second}} {
		if got := upgradeRetryDelay(tc.header, now); got != tc.want {
			t.Fatalf("header %q: %v want %v", tc.header, got, tc.want)
		}
	}
}
