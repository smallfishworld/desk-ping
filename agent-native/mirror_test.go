package main

import (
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
	if cleanup.run(now, remove) || n != 1 {
		t.Fatal("retried early")
	}
	recovered := cleanup.run(now.Add(time.Second), remove)
	if !recovered || n != 2 || shell["A"] || !shell["B"] || len(cleanup.tags) != 0 || !cleanup.next.IsZero() {
		t.Fatalf("retry state: %v %d %v", recovered, n, shell)
	}
	if msg, ok := status.update(false, nil, cleanup.err, recovered); !ok || msg != "" {
		t.Fatal("recovery not reported")
	}
	if cleanup.run(now.Add(time.Hour), remove) || n != 2 {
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
		c.run(now, fail)
		if c.next.Sub(now) > time.Minute {
			t.Fatal("unbounded backoff")
		}
	}
	ok := c.run(c.next, func(string) error { return nil })
	if msg, report := status.update(false, nil, c.err, ok); !report || msg != "post" {
		t.Fatal("deletion hid failed post")
	}
}
