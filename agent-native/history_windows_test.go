package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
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
	ui.history.add(notice{ID: "b", App: "ops-monitor", Title: "gateway healthy", Body: "all green", Level: "info"})
	ui.history.add(notice{ID: "a", App: "codereview-hub", Title: "first alert", Body: "message body", Level: "error", URL: "https://example.test"})
	ui.showCenter()
	defer call(user32, "DestroyWindow", ui.center.hwnd)
	if ui.center.hwnd == 0 || send(ui.center.list, 0x18b, 0, 0) != 2 {
		t.Fatal("inbox missing")
	}
	send(ui.center.list, 0x186, 0, 0)
	send(ui.center.hwnd, wmCommand, 1<<16|10, ui.center.list)
	if ui.history.unread() != 1 || !strings.Contains(value(ui.center.body), "message body") ||
		call(user32, "IsWindowEnabled", ui.center.open) == 0 {
		t.Fatal("selection failed")
	}
	// Filter tabs: unread (only "b"), alert (only "a"), all (both)
	send(ui.center.hwnd, wmCommand, centerTabUnreadID, 0)
	if send(ui.center.list, 0x18b, 0, 0) != 1 {
		t.Fatal("unread filter failed")
	}
	send(ui.center.hwnd, wmCommand, centerTabAlertID, 0)
	if send(ui.center.list, 0x18b, 0, 0) != 1 {
		t.Fatal("alert filter failed")
	}
	send(ui.center.hwnd, wmCommand, centerTabAllID, 0)
	if send(ui.center.list, 0x18b, 0, 0) != 2 {
		t.Fatal("all filter restore failed")
	}
	// Search box filter
	put(ui.center.search, "ops-monitor")
	send(ui.center.hwnd, wmCommand, 0x0300<<16|centerSearchID, ui.center.search)
	if send(ui.center.list, 0x18b, 0, 0) != 1 {
		t.Fatal("search filter failed")
	}
	put(ui.center.search, "")
	send(ui.center.hwnd, wmCommand, 0x0300<<16|centerSearchID, ui.center.search)
	send(ui.center.list, 0x186, 0, 0)
	send(ui.center.hwnd, wmCommand, 1<<16|10, ui.center.list)

	send(ui.center.hwnd, wmCommand, 14, 0)
	if ui.history.unread() != 2 {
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
	// Verify applyClientPolicy respects local customization unless forced with higher rev
	ui.source = "EXE 初始配置"
	ui.applyClientPolicy(clientPolicy{Rev: 10, DurationSec: 45, Sound: true, SystemNotify: false, HistoryDays: 120, Force: false})
	if ui.pref.Duration != 45 || !ui.pref.Sound || ui.pref.SystemNotify || ui.pref.HistoryDays != 120 {
		t.Fatalf("default client did not adopt server policy: %+v", ui.pref)
	}
	ui.source = "个人设置"
	ui.applyClientPolicy(clientPolicy{Rev: 11, DurationSec: 30, Sound: false, SystemNotify: true, HistoryDays: 90, Force: false})
	if ui.pref.Duration != 45 {
		t.Fatalf("customized client should ignore non-forced policy, got duration=%d", ui.pref.Duration)
	}
	ui.applyClientPolicy(clientPolicy{Rev: 12, DurationSec: 60, Sound: false, SystemNotify: true, HistoryDays: 365, Force: true})
	if ui.pref.Duration != 60 || ui.pref.HistoryDays != 365 || ui.cfg.PolicyRev != 12 {
		t.Fatalf("forced policy did not override: pref=%+v rev=%d", ui.pref, ui.cfg.PolicyRev)
	}
	reloaded, err := loadConfigFile(ui.prefsPath)
	if err != nil || reloaded.PolicyRev != 12 || reloaded.Duration != 60 || reloaded.historyRetentionDays() != 365 {
		t.Fatalf("loadConfigFile failed to reload persisted policyRev: cfg=%+v err=%v", reloaded, err)
	}
	ui.pref.Duration = 20
	ui.applyClientPolicy(clientPolicy{Rev: 12, DurationSec: 50, Sound: true, SystemNotify: false, HistoryDays: 30, Force: true})
	if ui.pref.Duration != 20 {
		t.Fatalf("duplicate forced rev should not re-override: %+v", ui.pref)
	}
	oldPath := ui.prefsPath
	ui.prefsPath = t.TempDir()
	ui.applyClientPolicy(clientPolicy{Rev: 13, DurationSec: 15, HistoryDays: 60, Force: true})
	if ui.cfg.PolicyRev != 12 || ui.pendingPolicy == nil {
		t.Fatal("failed write advanced policy or did not schedule retry")
	}
	ui.prefsPath = oldPath
	ui.applyClientPolicy(*ui.pendingPolicy)
	if ui.cfg.PolicyRev != 13 || ui.pref.Duration != 15 || ui.pendingPolicy != nil {
		t.Fatal("retry failed to apply persisted policy")
	}
}

func TestWindowsInboxTrimUnderDPAPILimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big-notifications.dat")
	payload := strings.Repeat("x", 64*1024)
	var h inbox
	// 256 * 64 KiB = ~16 MiB (> 12 MiB maxHistoryRawBytes), should trim oldest tail cleanly
	for i := 0; i < 256; i++ {
		h.add(notice{ID: string(rune('a'+(i%26))) + strings.Repeat("0", 4) + string(rune('0'+(i/26))), Body: payload})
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

func TestHistorySaveRetryAfterTemporaryFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.dat")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{ctx: ctx, historyPath: path, events: make(chan uiEvent, 8), history: inbox{{Notice: notice{ID: "A"}}}}
	ui.startHistorySaver()
	defer ui.flushHistory()
	ui.scheduleHistorySave()
	select {
	case event := <-ui.events:
		if event.historyErr == nil || !*event.historyErr {
			t.Fatal(event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no write failure")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// No notification or UI action is needed to recover.
	select {
	case event := <-ui.events:
		if event.historyErr == nil || *event.historyErr {
			t.Fatal(event)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("automatic write recovery timed out")
	}
	h, err := loadHistory(path)
	if err != nil || len(h) != 1 || h[0].Notice.ID != "A" {
		t.Fatal(h, err)
	}
}
