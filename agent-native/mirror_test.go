package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"testing"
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
