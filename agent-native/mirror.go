package main

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"
)

const mirrorGroup = "DeskPing"

func validMirrorTag(tag string) bool {
	if len(tag) != 16 {
		return false
	}
	for _, c := range tag {
		if !(c >= 'A' && c <= 'Z' || c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}

func newMirrorTag(h inbox) string {
	for range 8 {
		var b [10]byte
		if _, err := rand.Read(b[:]); err != nil {
			return ""
		}
		tag := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:])
		if h.mirrorIndex(tag) < 0 {
			return tag
		}
	}
	return ""
}

func (h inbox) mirrorIndex(tag string) int {
	if !validMirrorTag(tag) {
		return -1
	}
	for i := range h {
		if h[i].ShellTag == tag {
			return i
		}
	}
	return -1
}

// XML payload contains only a local opaque token, not a URL or a command line.
func mirrorXML(n notice, tag string) string {
	if !validMirrorTag(tag) {
		return ""
	}
	esc := func(s string, count int) string {
		var b strings.Builder
		chars := []rune(s)
		if len(chars) > count {
			chars = chars[:count]
		}
		for _, r := range chars {
			if r == 9 || r == 10 || r == 13 || r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF {
				b.WriteRune(r)
			}
		}
		var out strings.Builder
		_ = xml.EscapeText(&out, []byte(b.String()))
		return out.String()
	}
	title := strings.TrimSpace(n.Title)
	if title == "" {
		title = "DeskPing 通知"
	}
	return fmt.Sprintf("<toast launch=\"%s\"><visual><binding template=\"ToastGeneric\"><text>%s</text><text>%s</text></binding></visual><audio silent=\"true\"/></toast>", tag, esc(title, 120), esc(n.Body, 560))
}

// Build the unread set once, so each cleanup check is linear in history size.
func staleMirrorTags(h inbox, desired map[string]string, enabled bool) []string {
	unread := make(map[string]struct{}, len(h))
	if enabled {
		for _, item := range h {
			if !item.Read {
				unread[item.Notice.ID] = struct{}{}
			}
		}
	}
	var tags []string
	for tag, id := range desired {
		if _, ok := unread[id]; !ok {
			tags = append(tags, tag)
		}
	}
	return tags
}

// A successful deletion alone does not establish successful mirror posting.
func mirrorFeedback(showAttempted bool, operationErr error) (string, bool) {
	if operationErr != nil {
		return operationErr.Error(), true
	}
	return "", showAttempted
}

// Keep only the successfully saved tags still eligible for system mirroring.
func mirrorRetainedDesired(h inbox, desired map[string]struct{}) inbox {
	var retained inbox
	for _, item := range h {
		if _, ok := desired[item.ShellTag]; ok && !item.Read && validMirrorTag(item.ShellTag) {
			retained = append(retained, item)
		}
	}
	return retained
}

// A newer failed write invalidates the previous durable projection for cleanup.
// Never treat a reconciliation against an older snapshot as completed.
type mirrorReconcileState struct {
	retained inbox
	ready    bool
}

func (s *mirrorReconcileState) saved(retained inbox, desired map[string]struct{}, err error) {
	if err != nil {
		s.retained, s.ready = nil, false
		return
	}
	s.retained, s.ready = mirrorRetainedDesired(retained, desired), true
}

func (s *mirrorReconcileState) run(reconcile func(inbox) error) error {
	if !s.ready {
		return errors.New("尚无最新的已保存通知记录")
	}
	return reconcile(s.retained)
}

// Reconciliation must never delete another application's group or a still-unread entry.
func mirrorStaleTag(h inbox, group, tag string) bool {
	if group != mirrorGroup || !validMirrorTag(tag) {
		return false
	}
	i := h.mirrorIndex(tag)
	return i < 0 || h[i].Read
}

// Only the saver owns these tombstones. Retry deletions without replaying Show.
const (
	maxMirrorCleanupTags = 512
	mirrorCleanupBatch   = 32
)

var errMirrorReconcileMore = errors.New("仍有 Windows 通知待清理")

type mirrorCleanup struct {
	tags      map[string]struct{}
	reconcile bool
	next      time.Time
	delay     time.Duration
	err       error
}

func (c *mirrorCleanup) postpone(now time.Time, err error) {
	c.err = err
	if c.next.IsZero() {
		c.delay = time.Second
		c.next = now.Add(c.delay)
	}
}

func (c *mirrorCleanup) requireReconcile(now time.Time, err error) {
	c.tags = nil
	c.reconcile = true
	c.postpone(now, err)
}

func (c *mirrorCleanup) remove(now time.Time, tag string, remove func(string) error) {
	if c.reconcile {
		return
	}
	if _, pending := c.tags[tag]; pending {
		return
	}
	if len(c.tags) == 0 {
		err := remove(tag)
		if err == nil {
			return
		}
		c.postpone(now, err)
	}
	if len(c.tags) >= maxMirrorCleanupTags {
		c.requireReconcile(now, c.err)
		return
	}
	if c.tags == nil {
		c.tags = make(map[string]struct{})
	}
	c.tags[tag] = struct{}{}
}

func (c *mirrorCleanup) run(now time.Time, remove func(string) error, reconcile func() error) bool {
	if (!c.reconcile && len(c.tags) == 0) || now.Before(c.next) {
		return false
	}
	recovering := c.err != nil
	var retryErr error
	if c.reconcile {
		retryErr = reconcile()
		if retryErr == nil {
			c.reconcile = false
		}
	} else {
		n := 0
		for tag := range c.tags {
			if n >= mirrorCleanupBatch {
				break
			}
			n++
			if err := remove(tag); err != nil {
				retryErr = err
			} else {
				delete(c.tags, tag)
			}
		}
	}
	if !c.reconcile && len(c.tags) == 0 {
		*c = mirrorCleanup{}
		return recovering
	}
	if retryErr != nil && !errors.Is(retryErr, errMirrorReconcileMore) {
		c.err = retryErr
		c.delay = min(time.Minute, max(time.Second, 2*c.delay))
	} else {
		c.delay = time.Second
	}
	c.next = now.Add(c.delay)
	return false
}

type mirrorStatus struct{ operation error }

func (s *mirrorStatus) update(show bool, operation, cleanup error, recovered bool) (string, bool) {
	if show || operation != nil {
		s.operation = operation
	}
	if cleanup != nil {
		return cleanup.Error(), true
	}
	return mirrorFeedback(show || recovered, s.operation)
}

// Notification Center may cold-start an EXE first run with -no-autostart.
func initAutostartOnLaunch(disabled, embedding bool) bool { return !disabled && !embedding }
