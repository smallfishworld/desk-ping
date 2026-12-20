package main

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"strings"
	"syscall"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsEncryptedInboxRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.dat")
	var h inbox
	h.add(notice{ID: "1", Body: "private-test-notice", URL: "https://example.test/report"})
	h.mark("1")
	if err := h.save(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("private-test-notice")) {
		t.Fatal("plaintext history or missing file")
	}
	restored, err := loadHistory(path)
	if err != nil || len(restored) != 1 || !restored[0].Read || restored[0].Notice.Body != "private-test-notice" || restored[0].Notice.URL != "https://example.test/report" {
		t.Fatal(restored, err)
	}
	raw[len(raw)-1] ^= 1
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadHistory(path); err == nil {
		t.Fatal("corrupt history accepted")
	}
}

func TestNativePanelsAndPreferences(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	inst := call(kernel, "GetModuleHandleW", 0)
	if err := register("DeskPingPanel", inst, syscall.NewCallback(windowProc), 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	defer call(user32, "UnregisterClassW", ptr(utf16("DeskPingPanel")), inst)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{ctx: ctx, dpi: 96, cfg: config{Host: "127.0.0.1", Port: 8443, Duration: 8},
		historyPath: filepath.Join(dir, "test.dat"), prefsPath: filepath.Join(dir, "prefs.json")}
	active = ui
	defer func() { active = nil }()
	ui.history.add(notice{ID: "a", Title: "first", Body: "message body", URL: "https://example.test"})
	ui.showCenter()
	defer call(user32, "DestroyWindow", ui.center.hwnd)
	if ui.center.hwnd == 0 || send(ui.center.list, 0x18b, 0, 0) != 1 {
		t.Fatal("inbox missing")
	}
	send(ui.center.list, 0x186, 0, 0)
	send(ui.center.hwnd, wmCommand, 1<<16|10, ui.center.list)
	if ui.history.unread() != 0 || !strings.Contains(value(ui.center.body), "message body") ||
		call(user32, "IsWindowEnabled", ui.center.open) == 0 {
		t.Fatal("selection failed")
	}
	send(ui.center.hwnd, wmCommand, 14, 0)
	if ui.history.unread() != 1 {
		t.Fatal("mark unread failed")
	}
	send(ui.center.hwnd, wmCommand, 12, 0)
	if ui.history.unread() != 0 {
		t.Fatal("mark all read failed")
	}
	ui.showSettings()
	defer call(user32, "DestroyWindow", ui.options.hwnd)
	if ui.options.hwnd == 0 || value(ui.options.port) != "8443" || value(ui.options.historyDays) != "365" {
		t.Fatal("missing endpoint or default historyDays")
	}
	put(ui.options.duration, "25")
	put(ui.options.historyDays, "180")
	send(ui.options.hwnd, wmCommand, 22, ui.options.save)
	cfg, err := loadConfigFile(ui.prefsPath)
	if err != nil || cfg.Duration != 25 || ui.pref.Duration != 25 || cfg.historyRetentionDays() != 180 || ui.pref.HistoryDays != 180 {
		t.Fatal("preference update failed", err)
	}
	cfg.Port = 9999
	out := &probeOutcome{cfg: cfg, save: true, err: errors.New("test failure")}
	ui.options.pending = out
	ui.applyProbe(out)
	saved, err := loadConfigFile(ui.prefsPath)
	if err != nil || saved.Port != 8443 || ui.cfg.Port != 8443 {
		t.Fatal("failed endpoint replaced previous settings")
	}
	// Verify clearHistoryFile removes disk file cleanly even after async save
	ui.scheduleHistorySave()
	ui.flushHistory()
	if _, err := os.Stat(ui.historyPath); err != nil {
		t.Fatalf("expected history file after flush: %v", err)
	}
	ui.clearHistoryFile()
	if _, err := os.Stat(ui.historyPath); !os.IsNotExist(err) {
		t.Fatalf("expected history file removed after clearHistoryFile, got err=%v", err)
	}
}

func TestWindowsInboxTrimUnderDPAPILimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big-notifications.dat")
	payload := strings.Repeat("x", 64*1024)
	var h inbox
	// 256 * 64 KiB = ~16 MiB (> 12 MiB maxHistoryRawBytes), should trim oldest tail cleanly
	for i := 0; i < 256; i++ {
		h.add(notice{ID: string(rune('a' + (i % 26))) + strings.Repeat("0", 4) + string(rune('0'+(i/26))), Body: payload})
	}
	if err := h.save(path); err != nil {
		t.Fatalf("oversized inbox save failed: %v", err)
	}
	restored, err := loadHistory(path)
	if err != nil {
		t.Fatalf("loadHistory after trim failed: %v", err)
	}
	if len(restored) == 0 || len(restored) >= 256 {
		t.Fatalf("expected trimmed non-empty inbox (<256), got %d", len(restored))
	}
}
