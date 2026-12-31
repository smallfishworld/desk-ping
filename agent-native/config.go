package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"deskping/nativeagent/internal/provision"
)

// bundleDefaults optionally contains an operator-authorized, compile-time HTTP configuration.
var bundleDefaults string

// Only the matching offline configurator can initialize this reserved region.
var offlineSlot = provision.DefaultSlot

const (
	defaultHistoryDays = 365
	minHistoryDays     = 1
	maxHistoryDays     = 3650
)

type config struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Duration      int    `json:"durationSec"`
	Sound         bool   `json:"sound"`
	SystemNotify  *bool  `json:"systemNotify,omitempty"`
	HistoryDays   *int   `json:"historyDays,omitempty"`
	PolicyRev     int64  `json:"policyRev,omitempty"`
	PolicyDefault bool   `json:"policyDefault,omitempty"`
	TrustCode     string `json:"-"`
}

func (c config) systemNotifyEnabled() bool {
	return c.SystemNotify == nil || *c.SystemNotify
}

func (c config) historyRetentionDays() int {
	if c.HistoryDays == nil {
		return defaultHistoryDays
	}
	return *c.HistoryDays
}

type settings struct {
	Duration     int
	Sound        bool
	SystemNotify bool
	HistoryDays  int
}

func (c config) valid() bool {
	p := provision.Parameters{Host: c.Host, Port: c.Port, Duration: c.Duration, Sound: c.Sound, TrustCode: c.TrustCode}
	_, err := p.Validate()
	return err == nil
}

func (c config) wsURL() string {
	return (&url.URL{Scheme: "ws", Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/ws"}).String()
}

func configFromProvision(p provision.Parameters) config {
	return config{Host: p.Host, Port: p.Port, Duration: p.Duration, Sound: p.Sound, TrustCode: p.TrustCode}
}

func strictJSON(raw []byte, to any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(to); err != nil {
		return err
	}
	var surplus any
	if d.Decode(&surplus) != io.EOF {
		return errors.New("额外的配置内容")
	}
	return nil
}

func loadConfigFile(path string) (config, error) {
	base := config{Port: 3303, Duration: 60}
	if bundleDefaults != "" {
		raw, err := base64.StdEncoding.DecodeString(bundleDefaults)
		var defaults provision.Parameters
		if err != nil || strictJSON(raw, &defaults) != nil {
			return config{}, errors.New("内嵌旧版配置不兼容，请使用新版工具重新生成客户端")
		}
		defaults, err = defaults.Validate()
		if err != nil {
			return config{}, err
		}
		base = configFromProvision(defaults)
	}
	embedded, present, err := provision.Decode(offlineSlot)
	if err != nil {
		return config{}, err
	}
	if present {
		if bundleDefaults != "" {
			return config{}, errors.New("发现多个内嵌配置，请使用匹配的新模板")
		}
		base = configFromProvision(embedded)
	}
	if path == "" {
		return base, nil
	}
	raw, err := readLimited(path)
	if errors.Is(err, os.ErrNotExist) {
		return base, nil
	}
	if err != nil {
		return base, err
	}
	var keys map[string]json.RawMessage
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	if err := json.Unmarshal(raw, &keys); err != nil || keys == nil {
		return base, errors.New("config.json 不是有效的对象")
	}
	seen := map[string]bool{}
	for key, value := range keys {
		key = strings.ToLower(key)
		switch key {
		case "usetls", "fingerprint", "tls", "transport", "discoveryport", "allowmanagednotifications":
			return base, errors.New("检测到旧版 TLS 或远程设置；没有自动改用明文。请按部署说明更新 config.json，或用新版同批工具重新生成 EXE")
		case "allowhttplan":
			return base, errors.New("检测到旧版 allowHttpLan；请从 config.json 删除该字段。客户端只连接本机或可信的 IPv4 私网")
		case "host", "port", "durationsec", "sound", "systemnotify", "historydays", "policyrev", "policydefault":
			if bytes.Equal(value, []byte("null")) || seen[key] {
				return base, errors.New("配置字段不能重复或为 null")
			}
		default:
			return base, errors.New("config.json 包含未知字段")
		}
		seen[key] = true
	}
	if (seen["host"] || seen["port"]) && !(seen["host"] && seen["port"]) {
		return base, errors.New("设置或覆盖网关时请同时提供 host 和 port")
	}
	local := base
	if err := strictJSON(raw, &local); err != nil {
		return base, errors.New("本地配置的字段类型不正确")
	}
	local.Host = strings.TrimSpace(local.Host)
	if local.HistoryDays != nil && (*local.HistoryDays < minHistoryDays || *local.HistoryDays > maxHistoryDays) {
		return base, errors.New("通知记录保留天数必须是 1–3650 的整数")
	}
	if local.PolicyRev < 0 {
		return base, errors.New("策略版本号无效")
	}
	if !local.valid() {
		return base, errors.New("网关配置无效；只支持本机或可信的 IPv4 私网地址")
	}
	return local, nil
}

func httpClient() *http.Client { return provision.HTTPClient() }

// Report URLs are external links, not a DeskPing transport switch.
func reportURL(value string) string {
	u, err := url.Parse(value)
	if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Hostname() == "" || u.User != nil ||
		strings.Contains(value, "\x00") {
		return ""
	}
	u.Scheme = strings.ToLower(u.Scheme)
	return u.String()
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if len(raw) > 64<<10 {
		return nil, errors.New("配置文件太大")
	}
	return raw, err
}

// Commit effective policy before changing the revision or pruning local history.
func commitClientPolicy(current config, personal bool, p clientPolicy, persist func(config) error) (config, bool, error) {
	if !p.valid() || personal && (!p.Force || p.Rev <= current.PolicyRev) {
		return current, false, nil
	}
	next := current
	next.Duration, next.Sound = p.DurationSec, p.Sound
	next.SystemNotify, next.HistoryDays = &p.SystemNotify, &p.HistoryDays
	next.PolicyRev = p.Rev
	next.PolicyDefault = !personal
	if samePolicySnapshot(current, next) {
		return current, false, nil
	}
	if err := persist(next); err != nil {
		return current, false, err
	}
	return next, true, nil
}
func samePolicySnapshot(a, b config) bool {
	return a.PolicyRev == b.PolicyRev && a.PolicyDefault == b.PolicyDefault &&
		a.Duration == b.Duration && a.Sound == b.Sound && a.systemNotifyEnabled() == b.systemNotifyEnabled() &&
		a.historyRetentionDays() == b.historyRetentionDays()
}
