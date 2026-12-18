// Package provision is the only binary format shared by DeskPing and its offline tool.
package provision

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

const Header = "DeskPingNative:OfflineDefaults:3:"

// DefaultSlot is fixed-width ASCII and contains no default deployment information.
// The long placeholder makes it unambiguous even when its short header is elsewhere in the binary.
const DefaultSlot = Header + "////////" +
	"................................................................................................................................" +
	"................................................................................................................................" +
	"................................................................................................................................" +
	"................................................................................................................................" +
	"................................................................................................................................" +
	"................................................................................................................................" +
	"................................................................................................................................" +
	"................................................................................................................................"

type Parameters struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Duration  int    `json:"durationSec"`
	Sound     bool   `json:"sound"`
	TrustCode string `json:"trustCode,omitempty"`
}

// Plaintext is restricted to trusted private networks. DNS names are checked again at dial time.
func PrivateIPv4(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && (v4.IsLoopback() || v4.IsPrivate())
}

// ParseTrustCode accepts only the canonical public routing enrollment string.
func ParseTrustCode(code string) (ed25519.PublicKey, int, error) {
	if code == "" {
		return nil, 0, nil
	}
	invalid := errors.New("信任码无效，请从可信渠道重新复制完整的 DP1 信任码")
	if len(code) < 49 || len(code) > 53 || !strings.HasPrefix(code, "DP1.") {
		return nil, 0, invalid
	}
	public, number, ok := strings.Cut(code[4:], ".")
	if !ok || len(public) != base64.RawURLEncoding.EncodedLen(ed25519.PublicKeySize) {
		return nil, 0, invalid
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(public)
	if err != nil || len(key) != ed25519.PublicKeySize || base64.RawURLEncoding.EncodeToString(key) != public {
		return nil, 0, invalid
	}
	port, err := strconv.ParseUint(number, 10, 16)
	if err != nil || strconv.FormatUint(port, 10) != number {
		return nil, 0, invalid
	}
	return ed25519.PublicKey(key), int(port), nil
}

var dns = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,251}[A-Za-z0-9.])?$`)

func (p Parameters) Validate() (Parameters, error) {
	p.Host = strings.TrimSpace(p.Host)
	_, discoveryPort, err := ParseTrustCode(p.TrustCode)
	if err != nil {
		return p, err
	}
	if p.Host == "" && discoveryPort == 0 {
		return p, errors.New("请输入网关主机或 IP；仅在信任码启用了局域网发现时可以留空")
	}
	if p.Host != "" && net.ParseIP(p.Host) == nil {
		if !dns.MatchString(p.Host) {
			return p, errors.New("请输入主机名或 IP，不能包含 URL、端口或路径")
		}
		for _, label := range strings.Split(strings.TrimSuffix(p.Host, "."), ".") {
			if len(label) < 1 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return p, errors.New("主机名格式无效")
			}
		}
	}
	if p.Port < 1 || p.Port > 65535 {
		return p, errors.New("端口必须是 1–65535 的整数")
	}
	if ip := net.ParseIP(p.Host); ip != nil && (strings.Contains(p.Host, ":") || !PrivateIPv4(ip)) {
		return p, errors.New("只允许本机或可信内网的 IPv4 网关地址")
	}
	if p.Duration < 3 || p.Duration > 60 {
		return p, errors.New("普通卡片时长必须是 3–60 秒")
	}
	return p, nil
}

func Encode(params Parameters) (string, error) {
	params, err := params.Validate()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	b64 := base64.RawStdEncoding.EncodeToString(data)
	record := fmt.Sprintf("%s%08x%x%s", Header, len(b64), digest, b64)
	if len(record) > len(DefaultSlot) {
		return "", errors.New("参数已超出配置区容量")
	}
	return record + strings.Repeat(".", len(DefaultSlot)-len(record)), nil
}

func Decode(slot string) (Parameters, bool, error) {
	var params Parameters
	invalid := errors.New("内嵌配置损坏或版本不符，请使用新版配对工具重新生成客户端")
	if len(slot) != len(DefaultSlot) || !strings.HasPrefix(slot, Header) {
		return params, false, invalid
	}
	payload := slot[len(Header):]
	if payload[:8] == "////////" && strings.Trim(payload[8:], ".") == "" {
		return Parameters{}, false, nil
	}
	count, err := strconv.ParseUint(payload[:8], 16, 16)
	if err != nil || count == 0 || int(count) > len(payload)-72 {
		return params, false, invalid
	}
	end := 72 + int(count)
	if strings.Trim(payload[end:], ".") != "" {
		return params, false, invalid
	}
	decoded, err := base64.RawStdEncoding.Strict().DecodeString(payload[72:end])
	if err != nil {
		return params, false, invalid
	}
	digest := sha256.Sum256(decoded)
	if hex.EncodeToString(digest[:]) != payload[8:72] {
		return params, false, invalid
	}
	d := json.NewDecoder(bytes.NewReader(decoded))
	d.DisallowUnknownFields()
	if d.Decode(&params) != nil {
		return params, false, invalid
	}
	canonical, err := json.Marshal(params)
	if err != nil || !bytes.Equal(canonical, decoded) {
		return params, false, invalid
	}
	params, err = params.Validate()
	if err != nil {
		return params, false, invalid
	}
	return params, true, nil
}
