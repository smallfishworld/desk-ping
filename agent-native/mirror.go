package main

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/xml"
	"fmt"
	"strings"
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
