//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"deskping/nativeagent/internal/provision"
	"golang.org/x/sys/windows"
)

const upgradeHelperSuffix = ".upgrade-helper.exe"

func isUpgradeHelperPath(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), upgradeHelperSuffix)
}

const upgradeRawSuffix = ".upgrade-raw"
const upgradePlanSuffix = ".upgrade-plan"

// A cancelled connection may race a second upgrade while its helper is alive.
var upgradeStageMu sync.Mutex

func removeStaleNewFile(exePath string) {
	if exePath == "" {
		return
	}
	for _, suffix := range []string{".new", upgradeRawSuffix, upgradePlanSuffix} {
		_ = os.Remove(exePath + suffix)
	}
}

func removeStaleUpgradeFiles(exePath string, retryWindow time.Duration) {
	if exePath == "" {
		return
	}
	deadline := time.Now().Add(retryWindow)
	for {
		allRemoved := true
		for _, suffix := range []string{".old", upgradeHelperSuffix} {
			if err := os.Remove(exePath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				allRemoved = false
			}
		}
		if allRemoved || !time.Now().Before(deadline) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func isPermissionUpgradeError(err error) bool {
	return os.IsPermission(err) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

func replaceUpgradeFile(from, to string) error {
	return retryTransientOp(4*time.Second, isTransientWindowsLockError, func() error {
		return replaceRouteFile(from, to)
	})
}

func atomicWriteUpgrade(path string, data []byte) error {
	return retryTransientOp(4*time.Second, isTransientWindowsLockError, func() error {
		return atomicWrite(path, data)
	})
}

func readUpgradeFile(path string, limit int64) ([]byte, error) {
	var data []byte
	err := retryTransientOp(2*time.Second, func(e error) bool {
		return errors.Is(e, windows.ERROR_SHARING_VIOLATION) || errors.Is(e, windows.ERROR_LOCK_VIOLATION)
	}, func() error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		buf, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return err
		}
		if len(buf) == 0 || int64(len(buf)) > limit {
			return errors.New("invalid upgrade file size")
		}
		data = buf
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func startUpgradeProcess(exe string, args ...string) error {
	return retryTransientOp(4*time.Second, isTransientWindowsLockError, func() error {
		cmd := exec.Command(exe, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
		if err := cmd.Start(); err != nil {
			return err
		}
		_ = cmd.Process.Release()
		return nil
	})
}

func stageAndLaunchUpgrade(exePath string, raw []byte, plan clientUpgrade, noAutostart bool) (string, error) {
	if exePath == "" || !strings.HasSuffix(strings.ToLower(exePath), ".exe") || isUpgradeHelperPath(exePath) {
		err := errors.New("无法定位当前程序路径")
		writeCrashLog("stage upgrade: path", err, nil)
		return "replace_failed", err
	}
	if !upgradeStageMu.TryLock() {
		err := errors.New("another upgrade handoff is in progress")
		writeCrashLog("stage upgrade: lock", err, nil)
		return "replace_failed", err
	}
	started := false
	defer func() {
		if !started {
			upgradeStageMu.Unlock()
		}
	}()
	fail := func(step string, err error) (string, error) {
		writeCrashLog("stage upgrade: "+step, err, nil)
		removeStaleNewFile(exePath)
		if isPermissionUpgradeError(err) {
			return "permission_denied", err
		}
		return "replace_failed", err
	}
	removeStaleUpgradeFiles(exePath, 1500*time.Millisecond)
	current, err := readUpgradeFile(exePath, maxUpgradeBytes)
	if err != nil {
		return fail("read current exe", err)
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		return fail("encode plan", err)
	}
	if err = atomicWriteUpgrade(exePath+upgradeRawSuffix, raw); err != nil {
		return fail("write raw package", err)
	}
	if err = atomicWriteUpgrade(exePath+upgradePlanSuffix, encoded); err != nil {
		return fail("write plan", err)
	}
	helper := exePath + upgradeHelperSuffix
	if err = atomicWriteUpgrade(helper, current); err != nil {
		return fail("write helper exe", err)
	}
	args := []string{"--upgrade-helper"}
	if noAutostart {
		args = append(args, "--no-autostart")
	}
	var startedCmd *exec.Cmd
	if err = retryTransientOp(4*time.Second, isTransientWindowsLockError, func() error {
		cmd := exec.Command(helper, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
		if startErr := cmd.Start(); startErr != nil {
			return startErr
		}
		startedCmd = cmd
		return nil
	}); err != nil {
		_ = os.Remove(helper)
		return fail("start helper", err)
	}
	started = true
	go func() {
		_ = startedCmd.Wait()
		upgradeStageMu.Unlock()
	}()
	// The old process now exits and the helper takes the single-instance lock.
	return "staged", nil
}

// A helper's target is derived exclusively from the helper image's own pathname.
// Before touching it, require an exact byte-for-byte match with this original image.
func runUpgradeHelper(helper string, noAutostart bool) {
	if !isUpgradeHelperPath(helper) {
		return
	}
	exe := helper[:len(helper)-len(upgradeHelperSuffix)]
	if !strings.HasSuffix(strings.ToLower(exe), ".exe") {
		return
	}
	args := []string{"--upgraded"}
	if noAutostart {
		args = append(args, "--no-autostart")
	}
	launch := func() error { return startUpgradeProcess(exe, args...) }
	mutex := acquireSingleInstanceMutex(true)
	if mutex == 0 {
		writeCrashLog("upgrade helper mutex timeout", errors.New("could not acquire single-instance mutex"), nil)
		return
	}
	defer call(kernel, "CloseHandle", mutex)
	own, err := readUpgradeFile(helper, maxUpgradeBytes)
	if err != nil {
		writeCrashLog("upgrade helper read own", err, nil)
		if restartErr := launch(); restartErr != nil {
			writeCrashLog("upgrade helper restart", restartErr, nil)
		}
		return
	}
	original, err := readUpgradeFile(exe, maxUpgradeBytes)
	if err != nil || !bytes.Equal(own, original) {
		if err == nil {
			err = errors.New("helper image does not match target executable")
		}
		writeCrashLog("upgrade helper verify image", err, nil)
		if restartErr := launch(); restartErr != nil {
			writeCrashLog("upgrade helper restart", restartErr, nil)
		}
		return
	}
	if err := finishUpgrade(exe, original, launch); err != nil {
		writeCrashLog("upgrade helper", err, nil)
		// A prepared install that failed before replacement or rolled back must restart the original.
		// If rollback failed, the canonical path and backup still exist; try the canonical executable.
		if restartErr := launch(); restartErr != nil {
			writeCrashLog("upgrade helper restart", restartErr, nil)
		}
	}
}

func finishUpgrade(exe string, original []byte, launch func() error) error {
	encoded, err := readUpgradeFile(exe+upgradePlanSuffix, routeFrameLimit)
	if err != nil {
		return err
	}
	var plan clientUpgrade
	if err = strictJSON(encoded, &plan); err != nil {
		return err
	}
	raw, err := readUpgradeFile(exe+upgradeRawSuffix, maxUpgradeBytes)
	if err != nil {
		return err
	}
	defaults, err := loadConfigFile("")
	if err != nil {
		return err
	}
	key, _, err := provision.ParseTrustCode(defaults.TrustCode)
	if err != nil {
		return err
	}
	user := windowsUsername()
	machine, err := os.Hostname()
	if err != nil || user == "" {
		return errors.New("unknown upgrade target identity")
	}
	if err = verifyStagedUpgrade(raw, plan, key, user, machine, runtime.GOARCH, time.Now()); err != nil {
		return err
	}
	if compareUpgradeVersions(plan.Version, normalizeUpgradeVersion(agentVersion)) < 0 {
		return errors.New("refusing upgrade downgrade")
	}
	patched, _, err := transplantConfigSlot(raw, offlineSlot, bundleDefaults, runtime.GOARCH)
	if err != nil {
		return err
	}
	if err = atomicWriteUpgrade(exe+".new", patched); err != nil {
		return err
	}
	// The old process is gone; keep the canonical path present for all steps.
	// Backup is a copy, and both replacement/rollback are one same-volume rename.
	defer removeStaleNewFile(exe)
	err = installPreparedUpgrade(upgradeInstallOps{
		writeBackup: func() error { return atomicWriteUpgrade(exe+".old", original) },
		replace:     func() error { return replaceUpgradeFile(exe+".new", exe) },
		rollback:    func() error { return replaceUpgradeFile(exe+".old", exe) },
		launch:      launch,
	})
	if err != nil {
		return fmt.Errorf("install staged upgrade: %w", err)
	}
	return nil
}
