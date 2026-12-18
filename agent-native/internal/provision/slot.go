// Package provision is the only binary format shared by DeskPing and its offline tool.
package provision

import (
	"bytes"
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

const Header = "DeskPingNative:OfflineDefaults:1:"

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
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
	Duration    int    `json:"durationSec"`
	Sound       bool   `json:"sound"`
	Managed     bool   `json:"allowManagedNotifications"`
	Transport   string `json:"transport,omitempty"`
}

// Plaintext is restricted to trusted private networks. DNS names are checked again at dial time.
func PrivateIP(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

var dns = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,251}[A-Za-z0-9.])?$`)

func (p Parameters) Validate() (Parameters, error) {
	p.Host = strings.TrimSpace(p.Host)
	if net.ParseIP(p.Host) == nil {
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
	if p.Transport == "" {
		p.Transport = "https"
	} // v1 records without a mode stay pinned TLS.
	if p.Transport != "https" && p.Transport != "http" {
		return p, errors.New("连接模式必须是 https 或 http")
	}
	if p.Transport == "http" {
		if strings.TrimSpace(p.Fingerprint) != "" || p.Managed {
			return p, errors.New("HTTP 模式不携带证书指纹或受管设置")
		}
		if ip := net.ParseIP(p.Host); ip != nil && !PrivateIP(ip) {
			return p, errors.New("HTTP 只允许本机或可信内网地址")
		}
		p.Fingerprint = ""
	} else {
		p.Fingerprint = strings.ToUpper(strings.NewReplacer(":", "", "-", "", " ", "").Replace(p.Fingerprint))
		pin, err := hex.DecodeString(p.Fingerprint)
		if err != nil || len(pin) != sha256.Size {
			return p, errors.New("必须输入网关叶证书的 64 位十六进制 SHA-256 指纹")
		}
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
	invalid := errors.New("内嵌配置损坏或格式不符，未连接网关")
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
