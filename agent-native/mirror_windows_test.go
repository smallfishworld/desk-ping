package main

import "testing"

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
	for _, w := range []int32{600, 700, 880, 1000, 1920} {
		left := centerSplit(w)
		if left < 230 || left > 386 || w-left < 250 {
			t.Fatalf("unsafe split for %d: %d", w, left)
		}
	}
}
