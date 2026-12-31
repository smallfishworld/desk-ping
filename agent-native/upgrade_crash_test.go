package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Same transaction used by the Windows helper; real files but injected boundary failures.
func TestPreparedUpgradeKeepsCanonicalPath(t *testing.T) {
	interrupted := errors.New("injected failure")
	for _, tc := range []struct {
		name, fail, want string
		backup           bool
	}{
		{"backup-failure", "backup", "old", false},
		{"replace-failure", "replace", "old", true},
		{"launch-failure", "launch", "old", false},
		{"rollback-failure", "rollback", "new", true},
		{"success", "", "new", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exe := filepath.Join(t.TempDir(), "DeskPingNative.exe")
			if err := os.WriteFile(exe, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(exe+".new", []byte("new"), 0600); err != nil {
				t.Fatal(err)
			}
			expect := func(want string) {
				t.Helper()
				b, err := os.ReadFile(exe)
				if err != nil || string(b) != want {
					t.Fatalf("canonical=%q err=%v want=%q", b, err, want)
				}
			}
			err := installPreparedUpgrade(upgradeInstallOps{
				writeBackup: func() error {
					expect("old")
					if tc.fail == "backup" {
						return interrupted
					}
					return atomicWrite(exe+".old", []byte("old"))
				},
				replace: func() error {
					expect("old")
					if tc.fail == "replace" {
						return interrupted
					}
					return replaceRouteFile(exe+".new", exe)
				},
				rollback: func() error {
					expect("new")
					if tc.fail == "rollback" {
						return interrupted
					}
					return replaceRouteFile(exe+".old", exe)
				},
				launch: func() error {
					expect("new")
					if tc.fail == "launch" || tc.fail == "rollback" {
						return interrupted
					}
					return nil
				},
			})
			if (err != nil) != (tc.fail != "") {
				t.Fatalf("unexpected transaction result: %v", err)
			}
			expect(tc.want)
			_, err = os.Stat(exe + ".old")
			if (err == nil) != tc.backup {
				t.Fatalf("backup state %v want %v", err, tc.backup)
			}
		})
	}
}

func TestStagedUpgradeRechecksSignatureAndDigest(t *testing.T) {
	key, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw := buildSyntheticPEFixture(t, "amd64", false, false)
	sum := sha256.Sum256(raw)
	now := time.Now()
	plan := signUpgradePlan(t, priv, "2.0.0", "amd64", hex.EncodeToString(sum[:]), int64(len(raw)), now.Add(time.Second).UnixMilli(), "alice", "pc")
	if err := verifyStagedUpgrade(raw, plan, key, "alice", "pc", "amd64", now); err != nil {
		t.Fatal(err)
	}
	changed := append([]byte(nil), raw...)
	changed[0] ^= 1
	if err := verifyStagedUpgrade(changed, plan, key, "alice", "pc", "amd64", now); err == nil {
		t.Fatal("changed raw package accepted")
	}
	if err := verifyStagedUpgrade(raw, plan, key, "bob", "pc", "amd64", now); err == nil {
		t.Fatal("wrong target accepted")
	}
	if err := verifyStagedUpgrade(raw, plan, key, "alice", "pc", "386", now); err == nil {
		t.Fatal("wrong architecture accepted")
	}
	if err := verifyStagedUpgrade(raw, plan, key, "alice", "pc", "amd64", now.Add(8*24*time.Hour)); err == nil {
		t.Fatal("expired plan accepted")
	}
	plan.Version = "tampered"
	if err := verifyStagedUpgrade(raw, plan, key, "alice", "pc", "amd64", now); err == nil {
		t.Fatal("tampered signed plan accepted")
	}
}

// Abrupt process exit at transaction boundaries, without allowing normal defer cleanup.
func TestPreparedUpgradeAbruptExit(t *testing.T) {
	const exitCode = 77
	if exe := os.Getenv("DESKPING_TEST_UPGRADE_EXIT_EXE"); exe != "" {
		cut := os.Getenv("DESKPING_TEST_UPGRADE_EXIT_CUT")
		checkpoint := func(at string) {
			if cut == at {
				os.Exit(exitCode)
			}
		}
		_ = installPreparedUpgrade(upgradeInstallOps{
			writeBackup: func() error {
				checkpoint("before-backup")
				err := atomicWrite(exe+".old", []byte("old"))
				checkpoint("after-backup")
				return err
			},
			replace: func() error {
				checkpoint("before-replace")
				err := replaceRouteFile(exe+".new", exe)
				checkpoint("after-replace")
				return err
			},
			launch: func() error { checkpoint("before-launch"); return errors.New("failed launch") },
			rollback: func() error {
				checkpoint("before-rollback")
				err := replaceRouteFile(exe+".old", exe)
				checkpoint("after-rollback")
				return err
			},
		})
		t.Fatal("child missed interruption checkpoint")
		return
	}
	for _, tc := range []struct{ cut, want string }{
		{"before-backup", "old"}, {"after-backup", "old"}, {"before-replace", "old"},
		{"after-replace", "new"}, {"before-launch", "new"}, {"before-rollback", "new"}, {"after-rollback", "old"},
	} {
		t.Run(tc.cut, func(t *testing.T) {
			exe := filepath.Join(t.TempDir(), "DeskPingNative.exe")
			if err := os.WriteFile(exe, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(exe+".new", []byte("new"), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestPreparedUpgradeAbruptExit$")
			cmd.Env = append(os.Environ(), "DESKPING_TEST_UPGRADE_EXIT_EXE="+exe, "DESKPING_TEST_UPGRADE_EXIT_CUT="+tc.cut)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != exitCode {
				t.Fatalf("unexpected interruption exit: %v %s", err, out)
			}
			b, err := os.ReadFile(exe)
			if err != nil || string(b) != tc.want {
				t.Fatalf("canonical after interruption=%q err=%v want=%q", b, err, tc.want)
			}
		})
	}
}
