package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const maxInboxEntries = 5000

type entry struct {
	Notice   notice
	Read     bool
	ShellTag string `json:"shellTag,omitempty"`
}

type inbox []entry

func (h inbox) index(id string) int {
	for i, n := range h {
		if n.Notice.ID == id {
			return i
		}
	}
	return -1
}

func (h inbox) unread() int {
	count := 0
	for _, n := range h {
		if !n.Read {
			count++
		}
	}
	return count
}

func (h *inbox) add(n notice) {
	if n.ID == "" || h.index(n.ID) >= 0 {
		return
	}
	n.Displayed = nil
	n.URL = reportURL(n.URL)
	*h = append(inbox{{Notice: n}}, (*h)[:min(maxInboxEntries-1, len(*h))]...)
}

func (h *inbox) prune(retentionDays int, now time.Time) bool {
	if retentionDays <= 0 {
		retentionDays = defaultHistoryDays
	}
	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)
	kept := (*h)[:0]
	removed := false
	for _, item := range *h {
		if !item.Notice.Received.IsZero() && item.Notice.Received.Before(cutoff) {
			removed = true
			continue
		}
		kept = append(kept, item)
	}
	if removed {
		*h = append(inbox(nil), kept...)
	}
	return removed
}

func (h inbox) mark(id string) bool {
	if i := h.index(id); i >= 0 && !h[i].Read {
		h[i].Read = true
		return true
	}
	return false
}

func atomicWrite(path string, data []byte) error {
	if path == "" {
		return errors.New("用户目录不可用")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".deskping-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return replaceRouteFile(f.Name(), path)
}

func savePreferences(path string, cfg config) error {
	if !cfg.valid() {
		return errors.New("配置无效")
	}
	days := cfg.historyRetentionDays()
	if days < minHistoryDays || days > maxHistoryDays {
		return errors.New("通知记录保留天数必须是 1–3650 的整数")
	}
	prefs := map[string]any{
		"durationSec":  cfg.Duration,
		"sound":        cfg.Sound,
		"systemNotify": cfg.systemNotifyEnabled(),
		"historyDays":  days,
	}
	if cfg.PolicyDefault {
		prefs["policyDefault"] = true
	} else {
		prefs["host"], prefs["port"] = cfg.Host, cfg.Port
	}
	if cfg.PolicyRev > 0 {
		prefs["policyRev"] = cfg.PolicyRev
	}
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	return atomicWrite(path, data)
}

// A later read or clear wins over a failed older mirror batch.
func mergeFailedMirrorOps(later, failed map[string]*notice) map[string]*notice {
	if later == nil {
		later = make(map[string]*notice)
	}
	for tag, n := range failed {
		if _, exists := later[tag]; !exists {
			later[tag] = n
		}
	}
	return later
}
