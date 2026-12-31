//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
)

var crashLogMu sync.Mutex

func writeCrashLog(where string, recovered any, stack []byte) {
	crashLogMu.Lock()
	defer crashLogMu.Unlock()
	root, err := os.UserCacheDir()
	if err != nil || root == "" {
		return
	}
	dir := filepath.Join(root, "DeskPing")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	path := filepath.Join(dir, "crash.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		_ = os.Remove(path + ".prev")
		_ = os.Rename(path, path+".prev")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "=== %s | DeskPing %s | panic in %s ===\n%v\n%s\n\n",
		time.Now().Format(time.RFC3339), agentVersion, where, recovered, string(stack))
}

func logPanic(where string, recovered any) {
	writeCrashLog(where, recovered, debug.Stack())
}

func recoverAndLog(where string) {
	if r := recover(); r != nil {
		logPanic(where, r)
	}
}
