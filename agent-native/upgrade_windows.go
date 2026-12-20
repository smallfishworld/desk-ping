//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func removeStaleNewFile(exePath string) {
	if exePath == "" {
		return
	}
	_ = os.Remove(exePath + ".new")
}

func removeStaleUpgradeFiles(exePath string, retryWindow time.Duration) {
	if exePath == "" {
		return
	}
	oldPath := exePath + ".old"
	if err := os.Remove(oldPath); err == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	if retryWindow <= 0 {
		return
	}
	deadline := time.Now().Add(retryWindow)
	for time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		if err := os.Remove(oldPath); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
	}
}

func isPermissionUpgradeError(err error) bool {
	return os.IsPermission(err) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

func stageAndLaunchUpgrade(exePath string, patched []byte, noAutostart bool) (string, error) {
	if exePath == "" {
		return "replace_failed", errors.New("无法定位当前程序路径")
	}
	newPath := exePath + ".new"
	oldPath := exePath + ".old"

	f, err := os.OpenFile(newPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0755)
	if err != nil {
		if isPermissionUpgradeError(err) {
			return "permission_denied", err
		}
		return "replace_failed", err
	}
	_, writeErr := f.Write(patched)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	if closeErr := f.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = os.Remove(newPath)
		if isPermissionUpgradeError(writeErr) {
			return "permission_denied", writeErr
		}
		return "replace_failed", writeErr
	}

	_ = os.Remove(oldPath)
	if err := replaceRouteFile(exePath, oldPath); err != nil {
		_ = os.Remove(newPath)
		if isPermissionUpgradeError(err) {
			return "permission_denied", err
		}
		return "replace_failed", err
	}
	if err := replaceRouteFile(newPath, exePath); err != nil {
		_ = replaceRouteFile(oldPath, exePath)
		_ = os.Remove(newPath)
		return "replace_failed", err
	}

	args := []string{"--upgraded"}
	if noAutostart {
		args = append(args, "--no-autostart")
	}
	cmd := exec.Command(exePath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		_ = replaceRouteFile(oldPath, exePath)
		return "replace_failed", err
	}
	_ = cmd.Process.Release()
	return "applied", nil
}
