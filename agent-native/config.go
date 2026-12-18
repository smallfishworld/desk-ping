package main

import (
	"bytes"
	"context"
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

type config struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Duration  int    `json:"durationSec"`
	Sound     bool   `json:"sound"`
	AllowHTTP bool   `json:"allowHttpLan,omitempty"`
	TrustCode string `json:"-"`
}

type settings struct {
	Duration int
	Sound    bool
}

func (c config) valid() bool {
	p := provision.Parameters{Host: c.Host, Port: c.Port, Duration: c.Duration, Sound: c.Sound, TrustCode: c.TrustCode}
	if _, err := p.Validate(); err != nil {
		return false
	}
	return c.AllowHTTP || strings.EqualFold(strings.TrimSuffix(c.Host, "."), "localhost") ||
		net.ParseIP(c.Host).IsLoopback()
}

func (c config) wsURL() string {
	return (&url.URL{Scheme: "ws", Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/ws"}).String()
}

func configFromProvision(p provision.Parameters) config {
	return config{Host: p.Host, Port: p.Port, Duration: p.Duration, Sound: p.Sound, AllowHTTP: true, TrustCode: p.TrustCode}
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
	base := config{Port: 8443, Duration: 8}
	bundled := bundleDefaults != ""
	if bundled {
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
		if bundled {
			return config{}, errors.New("发现多个内嵌配置，请使用匹配的新模板")
		}
		base = configFromProvision(embedded)
		bundled = true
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
		case "host", "port", "durationsec", "sound", "allowhttplan":
			if bytes.Equal(value, []byte("null")) || seen[key] {
				return base, errors.New("配置字段不能重复或为 null")
			}
		default:
			return base, errors.New("config.json 包含未知字段")
		}
		seen[key] = true
	}
	if bundled && (seen["host"] || seen["port"] || seen["allowhttplan"]) &&
		!(seen["host"] && seen["port"] && seen["allowhttplan"]) {
		return base, errors.New("覆盖网关时请同时提供 host、port 和 allowHttpLan")
	}
	local := base
	if err := strictJSON(raw, &local); err != nil {
		return base, errors.New("本地配置的字段类型不正确")
	}
	local.Host = strings.TrimSpace(local.Host)
	if !local.valid() {
		return base, errors.New("网关配置无效；非本机地址须是可信内网，并显式设置 allowHttpLan: true")
	}
	return local, nil
}

func httpClient(c config) *http.Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			dialer := &net.Dialer{}
			for _, addr := range ips {
				if (c.AllowHTTP && provision.PrivateIP(addr.IP)) || addr.IP.IsLoopback() {
					conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
					if err == nil {
						return conn, nil
					}
				}
			}
			return nil, errors.New("无法连接内网或本机网关；请核对网关地址和端口")
		},
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("网关重定向已拒绝")
		},
	}
}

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
