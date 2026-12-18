package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"deskping/nativeagent/internal/provision"
)

// bundleDefaults is set at build time to base64-encoded public GUI defaults.
var bundleDefaults string

// Only the matching offline configurator can initialize this reserved region.
var offlineSlot = provision.DefaultSlot

type config struct {
	Host                      string `json:"host"`
	Port                      int    `json:"port"`
	TLS                       bool   `json:"useTls"`
	Fingerprint               string `json:"fingerprint"`
	Duration                  int    `json:"durationSec"`
	Sound                     bool   `json:"sound"`
	DiscoveryPort             int    `json:"discoveryPort"`
	AllowManagedNotifications bool   `json:"allowManagedNotifications"`
	AllowHTTP                 bool   `json:"allowHttpLan,omitempty"`
}

type settings struct {
	Duration int  `json:"durationSec"`
	Sound    bool `json:"sound"`
}

var dnsName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,251}[A-Za-z0-9.])?$`)

func validHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if !dnsName.MatchString(host) {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

func normalizePin(value string) string {
	return strings.ToUpper(strings.NewReplacer(":", "", "-", "", " ", "").Replace(value))
}

func validPin(value string) bool {
	pin, err := hex.DecodeString(value)
	return err == nil && len(pin) == sha256.Size
}

func validDuration(value int) bool { return value >= 3 && value <= 60 }

func (c config) valid() bool {
	if !validHost(c.Host) || c.Port < 1 || c.Port > 65535 || c.DiscoveryPort < 0 || c.DiscoveryPort > 65535 ||
		!validDuration(c.Duration) || c.Fingerprint != "" && (!c.TLS || !validPin(c.Fingerprint)) {
		return false
	}
	if c.TLS {
		return true
	}
	ip := net.ParseIP(c.Host)
	if strings.EqualFold(c.Host, "localhost") || ip != nil && ip.IsLoopback() {
		return true
	}
	return c.AllowHTTP && (ip == nil || provision.PrivateIP(ip))
}

func (c config) canManage() bool {
	return c.TLS && validPin(c.Fingerprint) && c.AllowManagedNotifications
}

func (c config) wsURL() string {
	scheme := "wss"
	if !c.TLS {
		scheme = "ws"
	}
	return (&url.URL{Scheme: scheme, Host: net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), Path: "/ws"}).String()
}

func loadConfigFile(path string) (config, error) {
	base := config{Port: 8443, TLS: true, Duration: 8, DiscoveryPort: 49321}
	bundled := bundleDefaults != ""
	if bundled {
		raw, err := base64.StdEncoding.DecodeString(bundleDefaults)
		if err != nil || json.Unmarshal(raw, &base) != nil {
			return config{}, errors.New("invalid embedded gateway configuration")
		}
		base.Fingerprint = normalizePin(base.Fingerprint)
		if !base.valid() || !base.TLS || !validPin(base.Fingerprint) {
			return config{}, errors.New("invalid embedded secured gateway")
		}
	}
	embedded, present, err := provision.Decode(offlineSlot)
	if err != nil {
		return config{}, err
	}
	if present {
		if bundled {
			return config{}, errors.New("conflicting embedded gateway configurations")
		}
		base.Host, base.Port, base.TLS, base.Fingerprint = embedded.Host, embedded.Port, embedded.Transport == "https", embedded.Fingerprint
		base.AllowHTTP = embedded.Transport == "http"
		if !base.valid() {
			return config{}, errors.New("内嵌配置中的连接模式或地址无效")
		}
		base.Duration, base.Sound, base.AllowManagedNotifications = embedded.Duration, embedded.Sound, embedded.Managed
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
		return base, errors.New("invalid config.json")
	}
	// An embedded trust group cannot be partially replaced by a sidecar.
	_, endpoint := keys["host"]
	if bundled && endpoint {
		for _, key := range []string{"host", "port", "useTls", "fingerprint"} {
			if value, ok := keys[key]; !ok || bytes.Equal(value, []byte("null")) {
				return base, errors.New("complete local TLS endpoint required")
			}
		}
	} else if bundled {
		for _, key := range []string{"port", "useTls", "fingerprint", "discoveryPort", "allowHttpLan"} {
			if _, ok := keys[key]; ok {
				return base, errors.New("complete local TLS endpoint required")
			}
		}
	}
	local := base
	if err := json.Unmarshal(raw, &local); err != nil {
		return base, err
	}
	local.Host = strings.TrimSpace(local.Host)
	local.Fingerprint = normalizePin(local.Fingerprint)
	if !local.valid() || (bundled && base.TLS && (!local.TLS || !validPin(local.Fingerprint))) ||
		(bundled && !base.TLS && local.TLS && !validPin(local.Fingerprint)) {
		return base, errors.New("invalid local gateway configuration")
	}
	return local, nil
}

func httpClient(c config) *http.Client {
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.Fingerprint != "" {
		pin, pinErr := hex.DecodeString(c.Fingerprint)
		// Exact, out-of-band leaf trust (including self-signed deployments). Go's
		// default PKI validator is replaced, never bypassed without authentication.
		tlsConfig.InsecureSkipVerify = true
		tlsConfig.VerifyConnection = func(state tls.ConnectionState) error {
			if pinErr != nil || len(pin) != sha256.Size || len(state.PeerCertificates) == 0 {
				return errors.New("missing fixed certificate identity")
			}
			cert := state.PeerCertificates[0]
			actual := sha256.Sum256(cert.Raw)
			now := time.Now()
			if subtle.ConstantTimeCompare(actual[:], pin) != 1 || now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
				return errors.New("gateway certificate pin or validity period mismatch")
			}
			return nil
		}
	}
	transport := &http.Transport{TLSClientConfig: tlsConfig, TLSHandshakeTimeout: 8 * time.Second}
	if !c.TLS {
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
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
			return nil, errors.New("HTTP 只允许可连接的内网或回环地址；请核对网关地址和端口")
		}
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("gateway redirects are not accepted")
		},
	}
}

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
		return nil, errors.New("oversized config")
	}
	return raw, err
}

func writePrivateJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".deskping-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(value); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func policyPath(c config, stateDir string) string {
	key := sha256.Sum256([]byte(c.wsURL() + "|" + c.Fingerprint))
	return filepath.Join(stateDir, "notification-policy", fmt.Sprintf("%x.json", key))
}

func effectivePolicy(c config, stateDir string) settings {
	fallback := settings{Duration: c.Duration, Sound: c.Sound}
	if stateDir == "" || !c.canManage() {
		return fallback
	}
	data, err := readLimited(policyPath(c, stateDir))
	if err != nil {
		return fallback
	}
	var s settings
	if json.Unmarshal(data, &s) != nil || !validDuration(s.Duration) {
		return fallback
	}
	return s
}

func applyPolicy(c config, stateDir string, data []byte) (settings, int, error) {
	if !c.canManage() || stateDir == "" {
		return settings{}, 0, errors.New("notification settings not managed")
	}
	var fields map[string]json.RawMessage
	var p struct {
		Type     string
		V        int
		Revision int
		Duration *int `json:"durationSec"`
		Sound    *bool
	}
	if json.Unmarshal(data, &fields) != nil || len(fields) != 5 || fields["durationSec"] == nil ||
		fields["sound"] == nil || json.Unmarshal(data, &p) != nil || p.Type != "notificationPolicy" ||
		p.V != 1 || p.Revision < 1 || p.Revision > 2147483647 {
		return settings{}, 0, errors.New("invalid policy frame")
	}
	path := policyPath(c, stateDir)
	if p.Duration == nil && p.Sound == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return settings{}, 0, err
		}
		return settings{Duration: c.Duration, Sound: c.Sound}, p.Revision, nil
	}
	if p.Duration == nil || p.Sound == nil || !validDuration(*p.Duration) {
		return settings{}, 0, errors.New("invalid preference values")
	}
	s := settings{Duration: *p.Duration, Sound: *p.Sound}
	return s, p.Revision, writePrivateJSON(path, s)
}
