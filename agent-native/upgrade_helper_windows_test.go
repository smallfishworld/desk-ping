package main

import "testing"

func TestUpgradeHelperPathReserved(t *testing.T) {
	for _, path := range []string{"C:\\temp\\DeskPing.exe.upgrade-helper.exe", "C:\\temp\\DeskPing.exe.UPGRADE-HELPER.EXE"} {
		if !isUpgradeHelperPath(path) {
			t.Fatalf("temporary helper may launch as normal client: %s", path)
		}
	}
	for _, path := range []string{"C:\\temp\\DeskPing.exe", "C:\\temp\\upgrade-helper.exe"} {
		if isUpgradeHelperPath(path) {
			t.Fatalf("incorrectly reserved normal executable: %s", path)
		}
	}
}
