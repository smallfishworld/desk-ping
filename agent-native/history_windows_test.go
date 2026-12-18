package main

import (
	"bytes"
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
