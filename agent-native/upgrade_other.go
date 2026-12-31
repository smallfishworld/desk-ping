//go:build !windows

package main

import (
	"errors"
	"time"
)

func removeStaleNewFile(string) {}

func removeStaleUpgradeFiles(string, time.Duration) {}

func stageAndLaunchUpgrade(string, []byte, clientUpgrade, bool) (string, error) {
	return "replace_failed", errors.New("仅 Windows 客户端支持自升级替换")
}
