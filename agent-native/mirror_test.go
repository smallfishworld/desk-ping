package main

import (
	"encoding/base32"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestMirrorTagAndXML(t *testing.T) {
	var h inbox
	for i := 0; i < 100; i++ {
		tag := newMirrorTag(h)
		if !validMirrorTag(tag) || h.mirrorIndex(tag) >= 0 {
			t.Fatalf("invalid/duplicate tag %q", tag)
		}
		h = append(h, entry{ShellTag: tag})
	}
	n := notice{Title: "<hello>&\x00", Body: "\"带文本\"\n测试", URL: "http://secret.invalid/private"}
	raw := mirrorXML(n, h[0].ShellTag)
	var v struct {
		XMLName xml.Name
		Launch  string `xml:"launch,attr"`
	}
	if err := xml.Unmarshal([]byte(raw), &v); err != nil || v.Launch != h[0].ShellTag {
		t.Fatalf("bad xml %q %v", raw, err)
	}
	if strings.Contains(raw, "secret.invalid") || !strings.Contains(raw, `silent="true"`) {
		t.Fatal(raw)
	}
	if mirrorXML(n, "bad tag") != "" {
		t.Fatal("invalid token accepted")
	}
}

func TestMirrorIdentitySurvivesHistoryAndReadChanges(t *testing.T) {
	var h inbox
	h.add(notice{ID: "first", URL: "http://invalid.example/a"})
	h[0].ShellTag = newMirrorTag(h)
	a := h[0].ShellTag
	h.add(notice{ID: "second", URL: "http://invalid.example/b"})
	h[0].ShellTag = newMirrorTag(h)
	b := h[0].ShellTag
	if a == b || h[h.mirrorIndex(a)].Notice.ID != "first" || h[h.mirrorIndex(b)].Notice.ID != "second" {
		t.Fatal("tag is not unique per message")
	}
	if !h.mark("second") || h[h.mirrorIndex(a)].Read || !h[h.mirrorIndex(b)].Read {
		t.Fatal("read state changed wrong message")
	}
	if h.mirrorIndex("BAD") != -1 {
		t.Fatal("invalid tag accepted")
	}
}

func TestSweep5000HistoryEntries(t *testing.T) {
	h, desired := largeMirrorFixture()
	stale := staleMirrorTags(h, desired, true)
	if len(stale) != 2500 {
		t.Fatalf("stale count = %d", len(stale))
	}
	for _, tag := range stale {
		idx := h.index(desired[tag])
		if idx < 0 || !h[idx].Read {
			t.Fatal("removed unread peer")
		}
	}
	if n := len(staleMirrorTags(h, desired, false)); n != 5000 {
		t.Fatalf("disabled count = %d", n)
	}
}

func largeMirrorFixture() (inbox, map[string]string) {
	h := make(inbox, 5000)
	desired := make(map[string]string, len(h))
	for i := range h {
		id := fmt.Sprint(i)
		h[i] = entry{Notice: notice{ID: id}, Read: i%2 == 0}
		desired["tag"+id] = id
	}
	return h, desired
}
func BenchmarkSweep5000HistoryEntries(b *testing.B) {
	h, desired := largeMirrorFixture()
	for b.Loop() {
		_ = staleMirrorTags(h, desired, true)
	}
}

func TestMirrorFeedbackOnlyPostingSuccessClearsFailure(t *testing.T) {
	msg, report := mirrorFeedback(true, errors.New("failed"))
	if !report || msg != "failed" {
		t.Fatal("failure not surfaced")
	}
	msg, report = mirrorFeedback(false, nil)
	if report {
		t.Fatal("unrelated successful cleanup must not clear failure")
	}
	msg, report = mirrorFeedback(true, nil)
	if !report || msg != "" {
		t.Fatal("successful posting must clear prior failure")
	}
}

func TestColdClickNeverInitializesAutostart(t *testing.T) {
	for _, tt := range []struct{ disabled, embedding, want bool }{
		{true, false, false}, {false, true, false}, {true, true, false}, {false, false, true},
	} {
		if got := initAutostartOnLaunch(tt.disabled, tt.embedding); got != tt.want {
			t.Fatalf("disabled=%v embedding=%v init=%v", tt.disabled, tt.embedding, got)
		}
	}
}

func TestRemovalFailureSurvivesNewShowAndRetriesOnlyReadTag(t *testing.T) {
	shell := map[string]bool{"A": true}
	n := 0
	remove := func(tag string) error {
		if tag != "A" {
			t.Fatalf("removed peer %s", tag)
		}
		n++
		if n == 1 {
			return errors.New("shell unavailable")
		}
		delete(shell, tag)
		return nil
	}
	now := time.Unix(0, 0)
	var cleanup mirrorCleanup
	var status mirrorStatus
	cleanup.remove(now, "A", remove)
	shell["B"] = true
	if msg, ok := status.update(true, nil, cleanup.err, false); !ok || msg == "" {
		t.Fatal("show hid deletion failure")
	}
	cleanup.remove(now, "A", remove)
	if cleanup.run(now, remove, nil) || n != 1 {
		t.Fatal("retried early")
	}
	recovered := cleanup.run(now.Add(time.Second), remove, nil)
	if !recovered || n != 2 || shell["A"] || !shell["B"] || len(cleanup.tags) != 0 || !cleanup.next.IsZero() {
		t.Fatalf("retry state: %v %d %v", recovered, n, shell)
	}
	if msg, ok := status.update(false, nil, cleanup.err, recovered); !ok || msg != "" {
		t.Fatal("recovery not reported")
	}
	if cleanup.run(now.Add(time.Hour), remove, nil) || n != 2 {
		t.Fatal("retried completed cleanup")
	}
}
func TestMirrorCleanupBackoffAndIndependentPostingError(t *testing.T) {
	now := time.Unix(0, 0)
	fail := func(string) error { return errors.New("remove") }
	var c mirrorCleanup
	var status mirrorStatus
	c.remove(now, "A", fail)
	status.update(true, errors.New("post"), c.err, false)
	for range 10 {
		now = c.next
		c.run(now, fail, nil)
		if c.next.Sub(now) > time.Minute {
			t.Fatal("unbounded backoff")
		}
	}
	ok := c.run(c.next, func(string) error { return nil }, nil)
	if msg, report := status.update(false, nil, c.err, ok); !report || msg != "post" {
		t.Fatal("deletion hid failed post")
	}
}

func TestMirrorCleanupOverflowReconcilesOnlyStaleOwnTags(t *testing.T) {
	now := time.Unix(0, 0)
	var cleanup mirrorCleanup
	const unread = "AAAAAAAAAAAAAAAA"
	const foreign = "BBBBBBBBBBBBBBBB"
	history := inbox{{Notice: notice{ID: "unread"}, ShellTag: unread}}
	shell := map[string]string{unread: mirrorGroup, foreign: "Other"}
	removeCalls := 0
	fail := func(string) error { removeCalls++; return errors.New("shell unavailable") }
	for i := uint64(1); i <= 10000; i++ {
		var raw [10]byte
		binary.LittleEndian.PutUint64(raw[:], i)
		tag := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])
		shell[tag] = mirrorGroup
		cleanup.remove(now, tag, fail)
		if len(cleanup.tags) > maxMirrorCleanupTags {
			t.Fatal("tombstones exceeded cap")
		}
	}
	if !cleanup.reconcile || len(cleanup.tags) != 0 || removeCalls != 1 {
		t.Fatalf("overflow state: %+v calls=%d", cleanup, removeCalls)
	}
	for range 10 {
		now = cleanup.next
		cleanup.run(now, fail, func() error { return errors.New("still offline") })
		if cleanup.next.Sub(now) > time.Minute {
			t.Fatal("unbounded backoff")
		}
	}
	reconcile := func() error {
		n := 0
		for tag, group := range shell {
			if !mirrorStaleTag(history, group, tag) {
				continue
			}
			if n == mirrorCleanupBatch {
				return errMirrorReconcileMore
			}
			delete(shell, tag)
			n++
		}
		return nil
	}
	for i := 0; i < 10000/mirrorCleanupBatch+2; i++ {
		if cleanup.run(cleanup.next, fail, reconcile) {
			break
		}
	}
	if len(shell) != 2 || shell[unread] != mirrorGroup || shell[foreign] != "Other" || cleanup.reconcile || len(cleanup.tags) != 0 || cleanup.err != nil || !cleanup.next.IsZero() {
		t.Fatalf("unexpected recovery shell=%d cleanup=%+v", len(shell), cleanup)
	}
}

func TestMirrorCleanupDirectRetryBatches(t *testing.T) {
	now := time.Unix(0, 0)
	var c mirrorCleanup
	fail := func(string) error { return errors.New("offline") }
	for range 100 {
		c.remove(now, newMirrorTag(nil), fail)
	}
	for !c.next.IsZero() {
		calls := 0
		c.run(c.next, func(string) error { calls++; return nil }, nil)
		if calls > mirrorCleanupBatch {
			t.Fatalf("batch exceeded cap %d", calls)
		}
	}
	if c.err != nil || len(c.tags) != 0 {
		t.Fatalf("retry not drained %+v", c)
	}
}

func TestMirrorReconciliationRetainsOnlyPersistedDesiredUnread(t *testing.T) {
	const unread = "AAAAAAAAAAAAAAAA"
	const read = "BBBBBBBBBBBBBBBB"
	const disabled = "CCCCCCCCCCCCCCCC"
	h := inbox{
		{Notice: notice{ID: "a"}, ShellTag: unread},
		{Notice: notice{ID: "b"}, ShellTag: read, Read: true},
		{Notice: notice{ID: "c"}, ShellTag: disabled},
	}
	keep := map[string]struct{}{unread: {}, read: {}}
	retained := mirrorRetainedDesired(h, keep)
	if len(retained) != 1 || mirrorStaleTag(retained, mirrorGroup, unread) ||
		!mirrorStaleTag(retained, mirrorGroup, read) || !mirrorStaleTag(retained, mirrorGroup, disabled) ||
		mirrorStaleTag(retained, "AnotherApp", read) {
		t.Fatalf("incorrect desired projection: %+v", retained)
	}
	if !mirrorStaleTag(mirrorRetainedDesired(h, nil), mirrorGroup, unread) {
		t.Fatal("disabling mirroring must remove existing mirrors")
	}
}

func TestOverflowReconciliationWaitsForLatestDurableDesiredSnapshot(t *testing.T) {
	now := time.Unix(0, 0)
	var c mirrorCleanup
	var state mirrorReconcileState
	var h inbox
	keep := make(map[string]struct{})
	shell := make(map[string]bool)
	for i := uint64(1); i <= maxMirrorCleanupTags+1; i++ {
		var raw [10]byte
		binary.LittleEndian.PutUint64(raw[:], i)
		tag := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])
		h = append(h, entry{Notice: notice{ID: tag}, ShellTag: tag})
		keep[tag] = struct{}{}
		shell[tag] = true
	}
	other := newMirrorTag(h)
	h = append(h, entry{Notice: notice{ID: "untouched"}, ShellTag: other})
	keep[other] = struct{}{}
	shell[other] = true
	state.saved(h, keep, nil)
	// The user reads every previous notification except the untouched one,
	// but persisting the new desired state fails.
	for i := range h[:len(h)-1] {
		h[i].Read = true
		delete(keep, h[i].ShellTag)
	}
	state.saved(nil, keep, errors.New("disk unavailable"))
	fail := func(string) error { return errors.New("Windows unavailable") }
	for _, item := range h[:len(h)-1] {
		c.remove(now, item.ShellTag, fail)
	}
	if !c.reconcile {
		t.Fatal("expected overflow")
	}
	called := 0
	reconcile := func(snapshot inbox) error {
		called++
		for tag := range shell {
			if mirrorStaleTag(snapshot, mirrorGroup, tag) {
				delete(shell, tag)
			}
		}
		return nil
	}
	for range 3 {
		if c.run(c.next, fail, func() error { return state.run(reconcile) }) || !c.reconcile || c.err == nil || called != 0 {
			t.Fatal("stale snapshot falsely marked cleanup complete")
		}
	}
	// History requeue succeeds with the latest paired snapshot and desired set.
	state.saved(h, keep, nil)
	if !c.run(c.next, fail, func() error { return state.run(reconcile) }) || c.err != nil || c.reconcile || called != 1 ||
		len(shell) != 1 || !shell[other] {
		t.Fatalf("cleanup did not recover precisely; shell=%d calls=%d cleanup=%+v", len(shell), called, c)
	}
}
