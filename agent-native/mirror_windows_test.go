package main

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestReadBeforeMirrorWorkerConsumesSnapshot(t *testing.T) {
	tr := &tray{mirrorReady: true, mirrorDesired: map[string]string{}, saveSig: make(chan struct{}, 1), pref: settings{SystemNotify: true}}
	tr.history.add(notice{ID: "a", Title: "A", URL: "http://example.invalid/a"})
	tr.offerMirror("a")
	tr.scheduleHistorySave()
	a := tr.history[0].ShellTag
	if tr.pendingMirror[a] == nil || tr.pendingSave.mirrorIndex(a) < 0 {
		t.Fatal("publication not paired with history snapshot")
	}
	tr.history.add(notice{ID: "b", Title: "B", URL: "http://example.invalid/b"})
	tr.offerMirror("b")
	if !tr.history.mark("a") {
		t.Fatal("unable to mark a")
	}
	tr.scheduleHistorySave()
	b := tr.history[0].ShellTag
	if tr.pendingMirror[a] != nil || tr.pendingMirror[b] == nil {
		t.Fatal("read before worker consumption resurrected or removed peer")
	}
	tr.history[tr.history.index("a")].Read = false
	tr.scheduleHistorySave()
	if tr.pendingMirror[a] != nil {
		t.Fatal("marking unread must not republish")
	}
	tr.pref.SystemNotify = false
	tr.scheduleHistorySave()
	if tr.pendingMirror[b] != nil {
		t.Fatal("disabled policy must remove outstanding mirror")
	}
}
func TestCenterSplitFitsNarrowViewport(t *testing.T) {
	for _, w := range []int32{600, 700, 720, 880, 1080, 1440, 1920, 2560} {
		left := centerSplit(w)
		if left < 230 || left > 520 || w-left < 370 {
			t.Fatalf("unsafe split for %d: %d", w, left)
		}
	}
}

func TestMirrorSettingPermission(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hr      uintptr
		setting int32
		allowed bool
	}{
		{"enabled", 0, 0, true},
		{"success-status", 1, 0, true},
		{"app-disabled", 0, 1, false},
		{"user-disabled", 0, 2, false},
		{"policy-disabled", 0, 3, false},
		{"manifest-disabled", 0, 4, false},
		{"unknown-setting", 0, 5, false},
		{"no-setting-entry", 0x80070490, 0, true},
		{"access-denied", 0x80070005, 0, false},
		{"generic-failure", 0x80004005, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mirrorSettingPermission(tc.hr, tc.setting) == nil; got != tc.allowed {
				t.Fatalf("allowed=%v want %v", got, tc.allowed)
			}
		})
	}
}

func TestHistoryRetryRestoresMatchingMirrorKeepAndLatestProjection(t *testing.T) {
	const a = "AAAAAAAAAAAAAAAA"
	const b = "BBBBBBBBBBBBBBBB"
	failed := inbox{{Notice: notice{ID: "a"}, ShellTag: a}}
	oldKeep := map[string]struct{}{a: {}}
	ops := map[string]*notice{a: {ID: "a"}}
	tr := &tray{}
	tr.requeueHistorySave(&failed, oldKeep, ops, true)
	if tr.pendingSave != &failed || len(tr.pendingMirrorKeep) != 1 || !tr.mirrorReconcilePending {
		t.Fatal("failed snapshot/keep not paired")
	}
	if _, ok := tr.pendingMirrorKeep[a]; !ok {
		t.Fatal("keep omitted during retry")
	}
	var durable mirrorReconcileState
	durable.saved(failed, oldKeep, errors.New("disk failure"))
	if err := durable.run(func(inbox) error { t.Fatal("reconcile against failed snapshot"); return nil }); err == nil {
		t.Fatal("failed write did not block reconciliation")
	}
	durable.saved(*tr.pendingSave, tr.pendingMirrorKeep, nil)
	if err := durable.run(func(h inbox) error {
		if mirrorStaleTag(h, mirrorGroup, a) {
			t.Fatal("retry would remove A")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A newer read and newly arrived B must take precedence over the failed snapshot.
	newer := inbox{{Notice: notice{ID: "b"}, ShellTag: b}, {Notice: notice{ID: "a"}, ShellTag: a, Read: true}}
	tr.pendingSave = &newer
	tr.pendingMirrorKeep = map[string]struct{}{b: {}}
	tr.pendingMirror = map[string]*notice{a: nil, b: {ID: "b"}}
	tr.requeueHistorySave(&failed, oldKeep, ops, false)
	if tr.pendingSave != &newer || tr.pendingMirror[a] != nil {
		t.Fatal("older retry replaced newer state")
	}
	durable.saved(*tr.pendingSave, tr.pendingMirrorKeep, nil)
	if err := durable.run(func(h inbox) error {
		if !mirrorStaleTag(h, mirrorGroup, a) || mirrorStaleTag(h, mirrorGroup, b) {
			t.Fatal("newest state not used")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tr.historyPath = filepath.Join(t.TempDir(), "history")
	if err := tr.clearHistoryFile(); err != nil {
		t.Fatal(err)
	}
	tr.requeueHistorySave(&failed, oldKeep, ops, true)
	if tr.pendingSave != nil || tr.pendingMirrorKeep != nil || tr.pendingMirror != nil {
		t.Fatal("retry resurrected cleared history")
	}
	tr.mirrorClearPending = false
	tr.pendingMirrorKeep = oldKeep
	tr.historyLoadBlocked = true
	tr.scheduleHistorySave()
	if tr.pendingSave != nil || tr.pendingMirrorKeep != nil {
		t.Fatal("blocked history published stale keep")
	}
}
