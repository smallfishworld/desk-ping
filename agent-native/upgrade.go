package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"deskping/nativeagent/internal/provision"
)

const (
	upgradePlanLife = 7 * 24 * time.Hour
	maxUpgradeBytes = 32 << 20
)

var errUpgradeRestart = errors.New("restarting for client upgrade")

type clientUpgrade struct {
	Type          string `json:"type"`
	V             int    `json:"v"`
	Version       string `json:"version"`
	Arch          string `json:"arch"`
	SHA256        string `json:"sha256"`
	Size          int64  `json:"size"`
	Sequence      int64  `json:"sequence"`
	IssuedAt      int64  `json:"issuedAt"`
	ExpiresAt     int64  `json:"expiresAt"`
	TargetUID     string `json:"targetUid"`
	TargetMachine string `json:"targetMachine"`
	Sig           string `json:"sig"`
}

func normalizeUpgradeVersion(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 1 && (v[0] == 'v' || v[0] == 'V') && v[1] >= '0' && v[1] <= '9' {
		v = v[1:]
	}
	return v
}

func validUpgradeVersion(v string) bool {
	if len(v) < 1 || len(v) > 64 || normalizeUpgradeVersion(v) != v {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		alnum := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		extra := c == '.' || c == '_' || c == '+' || c == '-'
		if i == 0 && !alnum {
			return false
		}
		if !alnum && !extra {
			return false
		}
	}
	return true
}

func validUpgradeArch(arch string) bool {
	return arch == "amd64" || arch == "386"
}

func validSha256Hex(h string) bool {
	if len(h) != 64 {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

type semverParts struct {
	nums [3]uint64
	pre  []string
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseSemver(raw string) (semverParts, bool) {
	v := normalizeUpgradeVersion(raw)
	if v == "" {
		return semverParts{}, false
	}
	if plus := strings.IndexByte(v, '+'); plus >= 0 {
		v = v[:plus]
	}
	var pre []string
	if dash := strings.IndexByte(v, '-'); dash >= 0 {
		preStr := v[dash+1:]
		if preStr == "" {
			return semverParts{}, false
		}
		pre = strings.Split(preStr, ".")
		v = v[:dash]
	}
	core := strings.Split(v, ".")
	if len(core) != 3 {
		return semverParts{}, false
	}
	var p semverParts
	for i := 0; i < 3; i++ {
		if !isAllDigits(core[i]) {
			return semverParts{}, false
		}
		n, err := strconv.ParseUint(core[i], 10, 64)
		if err != nil {
			return semverParts{}, false
		}
		p.nums[i] = n
	}
	p.pre = pre
	return p, true
}

// compareUpgradeVersions follows SemVer 2.0.0 ordering after stripping an
// optional leading "v"/"V". A non-semver current version (e.g. "dev") is
// treated as older than any valid semver target.
func compareUpgradeVersions(a, b string) int {
	na, nb := normalizeUpgradeVersion(a), normalizeUpgradeVersion(b)
	if na == nb {
		return 0
	}
	pa, oka := parseSemver(na)
	pb, okb := parseSemver(nb)
	if oka != okb {
		if oka {
			return 1
		}
		return -1
	}
	if !oka {
		return strings.Compare(na, nb)
	}
	for i := 0; i < 3; i++ {
		if pa.nums[i] < pb.nums[i] {
			return -1
		}
		if pa.nums[i] > pb.nums[i] {
			return 1
		}
	}
	if len(pa.pre) == 0 && len(pb.pre) == 0 {
		return 0
	}
	if len(pa.pre) == 0 {
		return 1
	}
	if len(pb.pre) == 0 {
		return -1
	}
	limit := min(len(pa.pre), len(pb.pre))
	for i := 0; i < limit; i++ {
		ia, ib := pa.pre[i], pb.pre[i]
		if ia == ib {
			continue
		}
		da, db := isAllDigits(ia), isAllDigits(ib)
		if da && db {
			naVal, errA := strconv.ParseUint(ia, 10, 64)
			nbVal, errB := strconv.ParseUint(ib, 10, 64)
			if errA == nil && errB == nil {
				if naVal < nbVal {
					return -1
				}
				return 1
			}
		}
		if da != db {
			if da {
				return -1
			}
			return 1
		}
		return strings.Compare(ia, ib)
	}
	if len(pa.pre) < len(pb.pre) {
		return -1
	}
	if len(pa.pre) > len(pb.pre) {
		return 1
	}
	return 0
}

// templateBinarySHA256 hashes the running executable with any populated v3
// offline config slot restored to the blank marker so the digest matches the
// generic DeskPingNative.exe uploaded to the gateway.
func templateBinarySHA256(exePath, currentSlot string) string {
	if exePath == "" {
		return ""
	}
	f, err := os.Open(exePath)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUpgradeBytes+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxUpgradeBytes {
		return ""
	}
	if currentSlot != "" {
		if _, present, err := provision.Decode(currentSlot); err == nil && present {
			slotBytes := []byte(currentSlot)
			empty := blankSlotMarker()
			if len(slotBytes) == len(empty) {
				if idx := bytes.Index(data, slotBytes); idx >= 0 && bytes.Index(data[idx+len(slotBytes):], slotBytes) < 0 {
					copy(data[idx:idx+len(empty)], empty)
				}
			}
		}
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func retryTransientOp(timeout time.Duration, isTransient func(error) bool, op func() error) error {
	deadline := time.Now().Add(timeout)
	delay := 100 * time.Millisecond
	for {
		err := op()
		if err == nil || isTransient == nil || !isTransient(err) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 300*time.Millisecond {
			delay += 50 * time.Millisecond
		}
	}
}

func (u clientUpgrade) signatureText() string {
	return fmt.Sprintf(
		"DeskPing/client-upgrade/v1\n%s\n%s\n%s\n%d\n%d\n%d\n%d\n%s\n%s",
		u.Version, u.Arch, u.SHA256, u.Size, u.Sequence, u.IssuedAt, u.ExpiresAt, u.TargetUID, u.TargetMachine,
	)
}

func (u clientUpgrade) authentic(key ed25519.PublicKey) bool {
	sig, ok := rawURL(u.Sig, ed25519.SignatureSize)
	return ok && u.Type == "client_upgrade" && u.V == 1 &&
		validUpgradeVersion(u.Version) && validUpgradeArch(u.Arch) && validSha256Hex(u.SHA256) &&
		u.Size > 0 && u.Size <= maxUpgradeBytes &&
		u.Sequence >= u.IssuedAt && u.Sequence <= maxWireInteger &&
		routeLabel(u.TargetUID) && routeLabel(u.TargetMachine) &&
		routeWindow(u.IssuedAt, u.ExpiresAt, upgradePlanLife) &&
		ed25519.Verify(key, []byte(u.signatureText()), sig)
}

func (u clientUpgrade) forAgent(user, machine, arch string) bool {
	return validUpgradeArch(arch) && u.Arch == arch &&
		(u.TargetUID == "" || strings.EqualFold(u.TargetUID, strings.TrimSpace(user))) &&
		(u.TargetMachine == "" || strings.EqualFold(u.TargetMachine, strings.TrimSpace(machine)))
}

func validateUpgradePE(data []byte, expectedArch string, requireUnsigned bool) error {
	if len(data) < 64 || len(data) > maxUpgradeBytes || !bytes.Equal(data[:2], []byte("MZ")) {
		return errors.New("无效的客户端 EXE 文件")
	}
	offset := uint64(binary.LittleEndian.Uint32(data[60:64]))
	if offset+24 > uint64(len(data)) || !bytes.Equal(data[offset:offset+4], []byte("PE\x00\x00")) {
		return errors.New("无效的 PE 文件头")
	}
	machine := binary.LittleEndian.Uint16(data[offset+4:])
	size := uint64(binary.LittleEndian.Uint16(data[offset+20:]))
	start := offset + 24
	if size < 2 || start+size > uint64(len(data)) {
		return errors.New("无效的 PE 可选头")
	}
	magic := binary.LittleEndian.Uint16(data[start:])
	var arch string
	var directories uint64
	switch {
	case machine == 0x014c && magic == 0x010b:
		arch, directories = "386", 96
	case machine == 0x8664 && magic == 0x020b:
		arch, directories = "amd64", 112
	default:
		return errors.New("不支持的 PE CPU 架构")
	}
	if arch != expectedArch {
		return errors.New("安装包 CPU 架构与当前客户端不匹配")
	}
	if size < directories+40 || binary.LittleEndian.Uint32(data[start+directories-4:]) < 5 {
		return errors.New("PE 数据目录不完整")
	}
	if requireUnsigned {
		signature := data[start+directories+32 : start+directories+40]
		if binary.LittleEndian.Uint64(signature) != 0 {
			return errors.New("升级包已携带 Authenticode 签名，无法迁移内嵌配置")
		}
	}
	return nil
}

// blankSlotMarker builds the blank v3 slot marker dynamically at runtime so it cannot
// share .rdata storage with offlineSlot (which configurators patch in-place).
func blankSlotMarker() []byte {
	prefix := provision.Header + "////////"
	out := make([]byte, 0, len(prefix)+1024)
	out = append(out, prefix...)
	out = append(out, bytes.Repeat([]byte{'.'}, 1024)...)
	return out
}

func resolveCurrentConfigSlot(currentSlot, currentBundle string) (string, bool, error) {
	if currentSlot != "" {
		_, present, err := provision.Decode(currentSlot)
		if err != nil {
			return "", false, errors.New("当前客户端内嵌 v3 配置无法校验")
		}
		if present {
			return currentSlot, true, nil
		}
	}
	if currentBundle != "" {
		raw, err := base64.StdEncoding.DecodeString(currentBundle)
		var params provision.Parameters
		if err != nil || strictJSON(raw, &params) != nil {
			return "", false, errors.New("当前客户端旧版内嵌配置无法解析")
		}
		encoded, err := provision.Encode(params)
		if err != nil {
			return "", false, err
		}
		return encoded, true, nil
	}
	return "", false, nil
}

func transplantConfigSlot(template []byte, currentSlot, currentBundle, expectedArch string) ([]byte, string, error) {
	desiredSlot, needsWrite, err := resolveCurrentConfigSlot(currentSlot, currentBundle)
	if err != nil {
		return nil, "slot_failed", err
	}
	if err := validateUpgradePE(template, expectedArch, needsWrite); err != nil {
		return nil, "verify_failed", err
	}
	empty := blankSlotMarker()
	offset := bytes.Index(template, empty)
	if offset < 0 || bytes.Index(template[offset+len(empty):], empty) >= 0 {
		return nil, "slot_failed", errors.New("升级包中未找到唯一的空白 v3 配置槽")
	}
	result := bytes.Clone(template)
	if needsWrite {
		if len(desiredSlot) != len(empty) {
			return nil, "slot_failed", errors.New("内嵌配置长度不符")
		}
		copy(result[offset:offset+len(empty)], desiredSlot)
		if _, present, err := provision.Decode(string(result[offset : offset+len(empty)])); err != nil || !present {
			return nil, "slot_failed", errors.New("配置槽写入校验失败")
		}
	}
	return result, "", nil
}

func downloadUpgrade(ctx context.Context, base config, sha256Hex string, expectedSize int64) ([]byte, string) {
	dlCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	target := (&url.URL{
		Scheme:   "http",
		Host:     net.JoinHostPort(base.Host, strconv.Itoa(base.Port)),
		Path:     "/api/v1/upgrade/download",
		RawQuery: "sha256=" + url.QueryEscape(sha256Hex),
	}).String()
	client := httpClient()
	defer client.CloseIdleConnections()
	var resp *http.Response
	for {
		req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, target, nil)
		if err != nil {
			return nil, "download_failed"
		}
		resp, err = client.Do(req)
		if err != nil {
			return nil, "download_failed"
		}
		if resp.StatusCode != http.StatusTooManyRequests {
			break
		}
		wait := upgradeRetryDelay(resp.Header.Get("Retry-After"), time.Now())
		resp.Body.Close()
		// Spread a fleet retry while preserving the server's Retry-After minimum.
		select {
		case <-dlCtx.Done():
			return nil, "download_failed"
		case <-time.After(wait + time.Duration(rand.IntN(500))*time.Millisecond):
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "download_failed"
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, expectedSize+1))
	if err != nil {
		return nil, "download_failed"
	}
	if int64(len(data)) != expectedSize {
		return nil, "verify_failed"
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != sha256Hex {
		return nil, "verify_failed"
	}
	return data, ""
}

// The download's existing 60-second context bounds even an extreme Retry-After.
func upgradeRetryDelay(header string, now time.Time) time.Duration {
	if n, err := strconv.ParseInt(strings.TrimSpace(header), 10, 64); err == nil && n >= 0 {
		return time.Duration(min(n, 60)) * time.Second
	}
	if date, err := http.ParseTime(header); err == nil {
		return min(60*time.Second, max(0, date.Sub(now)))
	}
	return 5 * time.Second
}

// All paths stay on the same volume; replacement must never unlink the target first.
type upgradeInstallOps struct {
	writeBackup func() error
	replace     func() error
	rollback    func() error
	launch      func() error
}

func installPreparedUpgrade(ops upgradeInstallOps) error {
	if err := ops.writeBackup(); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := ops.replace(); err != nil {
		return fmt.Errorf("replace: %w", err)
	}
	if err := ops.launch(); err != nil {
		if rollback := ops.rollback(); rollback != nil {
			return errors.Join(fmt.Errorf("launch: %w", err), fmt.Errorf("rollback: %w", rollback))
		}
		return fmt.Errorf("launch: %w", err)
	}
	return nil
}

// Recheck the signed original package after the asynchronous helper handoff.
func verifyStagedUpgrade(raw []byte, plan clientUpgrade, key ed25519.PublicKey, user, machine, arch string, now time.Time) error {
	if !plan.authentic(key) || !plan.forAgent(user, machine, arch) || !routeFresh(plan.IssuedAt, plan.ExpiresAt, now) || int64(len(raw)) != plan.Size {
		return errors.New("invalid staged upgrade")
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != plan.SHA256 {
		return errors.New("staged upgrade digest mismatch")
	}
	return nil
}
