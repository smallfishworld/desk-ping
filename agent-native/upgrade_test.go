package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"deskping/nativeagent/internal/provision"
)

func buildSyntheticPEFixture(t *testing.T, arch string, signed, omitSlot bool) []byte {
	t.Helper()
	const peOffset = 0x80
	directories := 112
	if arch == "386" {
		directories = 96
	}
	optSize := directories + 128
	headerEnd := peOffset + 24 + optSize
	tail := []byte(provision.DefaultSlot)
	if omitSlot {
		tail = []byte("MISSING_V3_SLOT")
	}
	buf := make([]byte, headerEnd+len(tail)+64)
	copy(buf[0:2], "MZ")
	binary.LittleEndian.PutUint32(buf[60:64], peOffset)
	copy(buf[peOffset:peOffset+4], "PE\x00\x00")
	if arch == "386" {
		binary.LittleEndian.PutUint16(buf[peOffset+4:], 0x014c)
	} else {
		binary.LittleEndian.PutUint16(buf[peOffset+4:], 0x8664)
	}
	binary.LittleEndian.PutUint16(buf[peOffset+20:], uint16(optSize))
	start := peOffset + 24
	if arch == "386" {
		binary.LittleEndian.PutUint16(buf[start:], 0x010b)
	} else {
		binary.LittleEndian.PutUint16(buf[start:], 0x020b)
	}
	binary.LittleEndian.PutUint32(buf[start+directories-4:], 16)
	if signed {
		binary.LittleEndian.PutUint32(buf[start+directories+32:], 0x2000)
		binary.LittleEndian.PutUint32(buf[start+directories+36:], 0x100)
	}
	copy(buf[headerEnd+16:], tail)
	return buf
}

func signUpgradePlan(t *testing.T, priv ed25519.PrivateKey, version, arch, shaHex string, size int64, seq int64, uid, machine string) clientUpgrade {
	t.Helper()
	now := time.Now().UnixMilli()
	up := clientUpgrade{
		Type:          "client_upgrade",
		V:             1,
		Version:       version,
		Arch:          arch,
		SHA256:        shaHex,
		Size:          size,
		Sequence:      seq,
		IssuedAt:      now,
		ExpiresAt:     now + upgradePlanLife.Milliseconds(),
		TargetUID:     uid,
		TargetMachine: machine,
	}
	sig := ed25519.Sign(priv, []byte(up.signatureText()))
	up.Sig = base64.RawURLEncoding.EncodeToString(sig)
	return up
}

func TestNormalizeAndVerifyUpgradePlan(t *testing.T) {
	if got := normalizeUpgradeVersion(" v0.1.0-preview.11 "); got != "0.1.0-preview.11" {
		t.Fatalf("unexpected normalized version: %q", got)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	seq := time.Now().UnixMilli() + 100
	shaHex := strings.Repeat("a", 64)
	up := signUpgradePlan(t, priv, "0.1.0-preview.11", "amd64", shaHex, 1024, seq, "alice", "alice-pc")
	if !up.authentic(pub) {
		t.Fatal("expected authentic upgrade plan")
	}
	if !up.forAgent("ALICE", "alice-pc", "amd64") {
		t.Fatal("expected case-insensitive uid/machine match")
	}
	if up.forAgent("ALICE", "alice-pc", "386") {
		t.Fatal("mismatched arch should not match")
	}
	tampered := up
	tampered.SHA256 = strings.Repeat("b", 64)
	if tampered.authentic(pub) {
		t.Fatal("tampered sha256 must fail verification")
	}
}

func TestTransplantConfigSlot(t *testing.T) {
	if !bytes.Equal(blankSlotMarker(), []byte(provision.DefaultSlot)) {
		t.Fatal("blankSlotMarker does not match provision.DefaultSlot")
	}
	generic := buildSyntheticPEFixture(t, "amd64", false, false)
	encodedSlot, err := provision.Encode(provision.Parameters{
		Host:      "192.168.10.20",
		Port:      8443,
		Duration:  8,
		Sound:     false,
		TrustCode: "DP1." + base64.RawURLEncoding.EncodeToString(make([]byte, 32)) + ".38443",
	})
	if err != nil {
		t.Fatal(err)
	}
	patched, errStatus, err := transplantConfigSlot(generic, encodedSlot, "", "amd64")
	if err != nil || errStatus != "" {
		t.Fatalf("transplant failed: status=%q err=%v", errStatus, err)
	}
	if len(patched) != len(generic) {
		t.Fatalf("size mismatch: %d != %d", len(patched), len(generic))
	}
	marker := []byte(provision.DefaultSlot)
	idx := bytes.Index(generic, marker)
	if !bytes.Equal(generic[:idx], patched[:idx]) || !bytes.Equal(generic[idx+len(marker):], patched[idx+len(marker):]) {
		t.Fatal("bytes outside reserved config slot changed")
	}
	decoded, present, err := provision.Decode(string(patched[idx : idx+len(marker)]))
	if err != nil || !present || decoded.Host != "192.168.10.20" {
		t.Fatalf("unexpected decoded config: %+v present=%v err=%v", decoded, present, err)
	}

	if _, status, err := transplantConfigSlot(generic, encodedSlot, "", "386"); err == nil || status != "verify_failed" {
		t.Fatalf("expected arch mismatch verify_failed, got status=%q err=%v", status, err)
	}
	if _, status, err := transplantConfigSlot(buildSyntheticPEFixture(t, "amd64", true, false), encodedSlot, "", "amd64"); err == nil || status != "verify_failed" {
		t.Fatalf("expected signed PE verify_failed, got status=%q err=%v", status, err)
	}
	if _, status, err := transplantConfigSlot(buildSyntheticPEFixture(t, "amd64", false, true), encodedSlot, "", "amd64"); err == nil || status != "slot_failed" {
		t.Fatalf("expected missing v3 slot slot_failed, got status=%q err=%v", status, err)
	}
}

func TestSignedGatewaySilentUpgradeIntegration(t *testing.T) {
	entry := os.Getenv("DESKPING_GATEWAY_TEST_ENTRY")
	if entry == "" {
		t.Skip("set DESKPING_GATEWAY_TEST_ENTRY to server/dist/src/index.js")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	host := fixturePrivateAddress(t)
	gw := startSignedGatewayProcess(t, ctx, entry, t.TempDir(), host, 0, 0, false)
	pe := buildSyntheticPEFixture(t, "amd64", false, false)
	sum := sha256.Sum256(pe)
	peSha := hex.EncodeToString(sum[:])

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("http://%s:%d/api/v1/admin/upgrades/upload?version=0.1.0-preview.11", gw.Host, gw.adminPort),
		bytes.NewReader(pe))
	req.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
	req.Header.Set("content-type", "application/octet-stream")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("upload failed with %d", resp.StatusCode)
	}

	// Stage embedded v3 config slot temporarily so transplantConfigSlot copies real enrolled TrustCode.
	prevSlot := offlineSlot
	encodedSlot, err := provision.Encode(provision.Parameters{
		Host:      gw.Host,
		Port:      gw.Port,
		Duration:  8,
		Sound:     false,
		TrustCode: gw.trustCode,
	})
	if err != nil {
		t.Fatal(err)
	}
	offlineSlot = encodedSlot
	defer func() { offlineSlot = prevSlot }()

	staged := make(chan []byte, 1)
	restarted := make(chan struct{}, 1)
	done := make(chan struct{})
	c := &client{
		cfg:            config{Host: gw.Host, Port: gw.Port, Duration: 8, TrustCode: gw.trustCode},
		user:           "upuser",
		machine:        "UP-PC",
		arch:           "amd64",
		version:        "0.1.0-preview.10",
		routeStatePath: t.TempDir() + "/route.json",
		applyUpgradeFn: func(patched []byte) (string, error) {
			staged <- patched
			return "staged", nil
		},
		ui: hooks{
			status:  func(string) {},
			notify:  func(notice) {},
			restart: func() { close(restarted) },
		},
	}
	go func() {
		defer close(done)
		c.run(ctx)
	}()

	// Wait for agent registration before publishing upgrade
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ovReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s:%d/api/v1/admin/overview", gw.Host, gw.adminPort), nil)
		ovReq.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
		ovResp, err := (&http.Client{}).Do(ovReq)
		if err == nil {
			var ov struct {
				Agents []struct{ Username string }
			}
			_ = json.NewDecoder(ovResp.Body).Decode(&ov)
			ovResp.Body.Close()
			if len(ov.Agents) > 0 {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}

	pubBody, _ := json.Marshal(map[string]any{
		"version":       "0.1.0-preview.11",
		"targetUid":     "upuser",
		"targetMachine": "UP-PC",
	})
	pubReq, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("http://%s:%d/api/v1/admin/upgrades/publish", gw.Host, gw.adminPort),
		bytes.NewReader(pubBody))
	pubReq.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
	pubReq.Header.Set("content-type", "application/json")
	pubResp, err := (&http.Client{}).Do(pubReq)
	if err != nil {
		t.Fatal(err)
	}
	pubResp.Body.Close()
	if pubResp.StatusCode != 200 {
		t.Fatalf("publish failed with %d", pubResp.StatusCode)
	}

	var upgradedCfg config
	select {
	case patched := <-staged:
		if len(patched) != len(pe) || peSha == "" {
			t.Fatal("unexpected patched length")
		}
		idx := bytes.Index(pe, []byte(provision.DefaultSlot))
		decoded, present, err := provision.Decode(string(patched[idx : idx+len(provision.DefaultSlot)]))
		if err != nil || !present || decoded.TrustCode != gw.trustCode || decoded.Host != gw.Host || decoded.Port != gw.Port || decoded.Duration != 8 {
			t.Fatalf("patched exe did not preserve configuration: present=%v err=%v", present, err)
		}
		upgradedCfg = configFromProvision(decoded)
	case <-ctx.Done():
		t.Fatal("timed out waiting for client upgrade apply")
	}

	select {
	case <-restarted:
	case <-ctx.Done():
		t.Fatal("timed out waiting for restart hook")
	}

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("client.run did not exit after upgrade restart")
	}

	// An accepted helper handoff is not evidence that installation completed.
	type report struct {
		Sequence int64
		Username string
		Machine  string
		Arch     string
		Version  string
		Status   string
	}
	readReports := func() []report {
		t.Helper()
		stReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s:%d/api/v1/admin/upgrades", gw.Host, gw.adminPort), nil)
		if err != nil {
			t.Fatal(err)
		}
		stReq.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
		stResp, err := (&http.Client{}).Do(stReq)
		if err != nil {
			t.Fatal(err)
		}
		defer stResp.Body.Close()
		if stResp.StatusCode != 200 {
			t.Fatalf("upgrade status HTTP %d", stResp.StatusCode)
		}
		var st struct{ Reports []report }
		if err := json.NewDecoder(stResp.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st.Reports
	}
	var handedOff report
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		reports := readReports()
		if len(reports) != 0 {
			if len(reports) != 1 || reports[0].Status != "staged" || reports[0].Username != "upuser" || reports[0].Machine != "up-pc" || reports[0].Arch != "amd64" || reports[0].Version != "0.1.0-preview.11" || reports[0].Sequence <= 0 {
				t.Fatalf("handoff must not be reported as completed: %+v", reports)
			}
			handedOff = reports[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if handedOff.Sequence == 0 {
		t.Fatal("gateway did not record staged handoff")
	}

	// Model the restarted EXE by a fresh native protocol client with the config
	// decoded from the staged binary and the actual target version. It must perform
	// the normal signed registration; calling store confirmation directly would
	// not test the trust and identity boundary on the wire.
	restartCtx, stopRestarted := context.WithCancel(ctx)
	restartDone := make(chan struct{})
	upgraded := &client{
		cfg: upgradedCfg, user: c.user, machine: c.machine, arch: c.arch,
		version: "0.1.0-preview.11", routeStatePath: c.routeStatePath,
		applyUpgradeFn: func([]byte) (string, error) {
			t.Error("already-current client must not install the same version again")
			return "replace_failed", errors.New("unexpected upgrade")
		},
		ui: hooks{status: func(string) {}, notify: func(notice) {}},
	}
	go func() { defer close(restartDone); upgraded.run(restartCtx) }()
	defer func() { stopRestarted(); <-restartDone }()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		reports := readReports()
		if len(reports) != 1 || reports[0].Sequence != handedOff.Sequence || reports[0].Username != handedOff.Username || reports[0].Machine != handedOff.Machine || reports[0].Arch != handedOff.Arch || reports[0].Version != handedOff.Version {
			t.Fatalf("registration must confirm the same handoff: %+v", reports)
		}
		switch reports[0].Status {
		case "applied":
			return
		case "staged": // Still waiting for the restarted client registration.
		default:
			t.Fatalf("unexpected confirmation report: %+v", reports)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("trusted registration with target identity and version did not confirm the staged upgrade")
}

func TestSignedGatewayUpgradeFailureRestoresConnectedStatus(t *testing.T) {
	entry := os.Getenv("DESKPING_GATEWAY_TEST_ENTRY")
	if entry == "" {
		t.Skip("set DESKPING_GATEWAY_TEST_ENTRY to server/dist/src/index.js")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	host := fixturePrivateAddress(t)
	gw := startSignedGatewayProcess(t, ctx, entry, t.TempDir(), host, 0, 0, false)
	pe := buildSyntheticPEFixture(t, "amd64", false, false)

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("http://%s:%d/api/v1/admin/upgrades/upload?version=0.1.0-preview.12", gw.Host, gw.adminPort),
		bytes.NewReader(pe))
	req.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
	req.Header.Set("content-type", "application/octet-stream")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("upload failed with %d", resp.StatusCode)
	}

	prevSlot := offlineSlot
	encodedSlot, err := provision.Encode(provision.Parameters{
		Host:      gw.Host,
		Port:      gw.Port,
		Duration:  8,
		Sound:     false,
		TrustCode: gw.trustCode,
	})
	if err != nil {
		t.Fatal(err)
	}
	offlineSlot = encodedSlot
	defer func() { offlineSlot = prevSlot }()

	var mu sync.Mutex
	var statuses []string
	restoredCh := make(chan struct{}, 1)
	wantConnected := fmt.Sprintf("已连接 %s:%d", gw.Host, gw.Port)
	sawUpgrading := false
	c := &client{
		cfg:            config{Host: gw.Host, Port: gw.Port, Duration: 8, TrustCode: gw.trustCode},
		user:           "failuser",
		machine:        "FAIL-PC",
		arch:           "amd64",
		version:        "0.1.0-preview.11",
		routeStatePath: t.TempDir() + "/route.json",
		applyUpgradeFn: func([]byte) (string, error) {
			return "replace_failed", errors.New("simulated replace failure")
		},
		ui: hooks{
			status: func(s string) {
				mu.Lock()
				statuses = append(statuses, s)
				if strings.Contains(s, "正在静默下载客户端更新") {
					sawUpgrading = true
				}
				if sawUpgrading && s == wantConnected {
					select {
					case restoredCh <- struct{}{}:
					default:
					}
				}
				mu.Unlock()
			},
			notify:  func(notice) {},
			restart: func() { t.Error("unexpected restart on failed upgrade") },
		},
	}
	clientCtx, stopClient := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.run(clientCtx)
	}()
	defer func() {
		stopClient()
		<-done
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ovReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s:%d/api/v1/admin/overview", gw.Host, gw.adminPort), nil)
		ovReq.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
		ovResp, err := (&http.Client{}).Do(ovReq)
		if err == nil {
			var ov struct {
				Agents []struct{ Username string }
			}
			_ = json.NewDecoder(ovResp.Body).Decode(&ov)
			ovResp.Body.Close()
			if len(ov.Agents) > 0 {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}

	pubBody, _ := json.Marshal(map[string]any{
		"version":       "0.1.0-preview.12",
		"targetUid":     "failuser",
		"targetMachine": "FAIL-PC",
	})
	pubReq, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("http://%s:%d/api/v1/admin/upgrades/publish", gw.Host, gw.adminPort),
		bytes.NewReader(pubBody))
	pubReq.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
	pubReq.Header.Set("content-type", "application/json")
	pubResp, err := (&http.Client{}).Do(pubReq)
	if err != nil {
		t.Fatal(err)
	}
	pubResp.Body.Close()
	if pubResp.StatusCode != 200 {
		t.Fatalf("publish failed with %d", pubResp.StatusCode)
	}

	select {
	case <-restoredCh:
	case <-ctx.Done():
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("timed out waiting for connected status restore; statuses=%q", statuses)
	}

	// Verify gateway recorded replace_failed
	waitReport := time.Now().Add(3 * time.Second)
	for time.Now().Before(waitReport) {
		stReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s:%d/api/v1/admin/upgrades", gw.Host, gw.adminPort), nil)
		stReq.Header.Set("x-admin-key", "fixture-only-signed-admin-key")
		stResp, err := (&http.Client{}).Do(stReq)
		if err == nil {
			var st struct {
				Reports []struct {
					Username string
					Status   string
				}
			}
			_ = json.NewDecoder(stResp.Body).Decode(&st)
			stResp.Body.Close()
			if len(st.Reports) == 1 && st.Reports[0].Status == "replace_failed" && st.Reports[0].Username == "failuser" {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("gateway did not record replace_failed report")
}

func TestLegacyConfigAndSlotUpgradeCompatibility(t *testing.T) {
	// 1. Legacy base64 JSON bundleDefaults migrates cleanly into a fresh v3 PE template.
	legacyBundleJSON := `{"host":"192.168.10.30","port":3303,"durationSec":12,"sound":true}`
	legacyBundle := base64.StdEncoding.EncodeToString([]byte(legacyBundleJSON))
	generic := buildSyntheticPEFixture(t, "amd64", false, false)
	patched, errStatus, err := transplantConfigSlot(generic, "", legacyBundle, "amd64")
	if err != nil || errStatus != "" {
		t.Fatalf("legacy bundle transplant failed: status=%q err=%v", errStatus, err)
	}
	marker := []byte(provision.DefaultSlot)
	idx := bytes.Index(generic, marker)
	decoded, present, err := provision.Decode(string(patched[idx : idx+len(marker)]))
	if err != nil || !present {
		t.Fatalf("decode migrated v3 slot failed: present=%v err=%v", present, err)
	}
	if decoded.Host != "192.168.10.30" || decoded.Port != 3303 || decoded.Duration != 12 || !decoded.Sound {
		t.Fatalf("unexpected migrated config: %+v", decoded)
	}

	// 2. Legacy minimal settings JSON without newer fields loads with safe defaults.
	dir := t.TempDir()
	cfgPath := dir + "/settings-legacy.json"
	if err := os.WriteFile(cfgPath, []byte(`{"host":"192.168.1.9","port":3303,"durationSec":10,"sound":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfigFile(cfgPath)
	if err != nil {
		t.Fatalf("loadConfigFile legacy settings failed: %v", err)
	}
	if cfg.Host != "192.168.1.9" || cfg.Port != 3303 || cfg.Duration != 10 || !cfg.Sound {
		t.Fatalf("unexpected legacy settings values: %+v", cfg)
	}
	if !cfg.systemNotifyEnabled() {
		t.Fatal("expected legacy settings to default systemNotifyEnabled=true")
	}
	if cfg.historyRetentionDays() != 365 {
		t.Fatalf("expected legacy settings historyRetentionDays=365, got %d", cfg.historyRetentionDays())
	}
}

func TestCompareUpgradeVersionsTemplateHashAndRetry(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.0.10", "1.0.5", 1},
		{"1.0.5", "1.0.10", -1},
		{"v1.0.5", "1.0.5", 0},
		{"1.0.5", "1.0.5-preview.1", 1},
		{"1.0.5-preview.10", "1.0.5-preview.2", 1},
		{"1.0.5", "dev", 1},
		{"1.0.4", "1.0.5", -1},
	} {
		if got := compareUpgradeVersions(tc.a, tc.b); got != tc.want {
			t.Fatalf("compareUpgradeVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

	generic := buildSyntheticPEFixture(t, "amd64", false, false)
	wantSum := sha256.Sum256(generic)
	wantHex := hex.EncodeToString(wantSum[:])
	slot, err := provision.Encode(provision.Parameters{
		Host:      "192.168.10.20",
		Port:      3303,
		Duration:  10,
		Sound:     true,
		TrustCode: "DP1." + base64.RawURLEncoding.EncodeToString(make([]byte, 32)) + ".38443",
	})
	if err != nil {
		t.Fatal(err)
	}
	patched, errStatus, err := transplantConfigSlot(generic, slot, "", "amd64")
	if err != nil || errStatus != "" {
		t.Fatalf("transplantConfigSlot failed: %s %v", errStatus, err)
	}
	exePath := t.TempDir() + "/DeskPing.exe"
	if err := os.WriteFile(exePath, patched, 0600); err != nil {
		t.Fatal(err)
	}
	if got := templateBinarySHA256(exePath, slot); got != wantHex {
		t.Fatalf("templateBinarySHA256 = %s, want %s", got, wantHex)
	}

	transient := errors.New("sharing violation")
	permanent := errors.New("invalid argument")
	attempts := 0
	if err := retryTransientOp(2*time.Second, func(e error) bool { return errors.Is(e, transient) }, func() error {
		attempts++
		if attempts < 3 {
			return transient
		}
		return nil
	}); err != nil || attempts != 3 {
		t.Fatalf("retryTransientOp transient: err=%v attempts=%d", err, attempts)
	}
	attempts = 0
	if err := retryTransientOp(2*time.Second, func(e error) bool { return errors.Is(e, transient) }, func() error {
		attempts++
		return permanent
	}); !errors.Is(err, permanent) || attempts != 1 {
		t.Fatalf("retryTransientOp permanent: err=%v attempts=%d", err, attempts)
	}
}
