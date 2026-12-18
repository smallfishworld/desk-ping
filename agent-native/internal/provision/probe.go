package provision

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"
)

func HTTPClient() *http.Client {
	// Deliberately omit Proxy; environment proxies could forward plaintext.
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
			if err != nil {
				return nil, err
			}
			dialer := &net.Dialer{}
			for _, addr := range ips {
				if PrivateIPv4(addr) {
					conn, err := dialer.DialContext(ctx, "tcp4", net.JoinHostPort(addr.String(), port))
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

// Probe checks a single configured endpoint without registering a Windows user or consuming messages.
func Probe(parent context.Context, p Parameters) error {
	p, err := p.Validate()
	if err != nil {
		return err
	}
	if p.Host == "" {
		return errors.New("测试直连时请填写主机或 IP")
	}
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	key, _, _ := ParseTrustCode(p.TrustCode)
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", p.Host)
	if err != nil {
		return errors.New("无法解析主机名")
	}
	for _, ip := range ips {
		if !PrivateIPv4(ip) || (key != nil && ip.IsLoopback()) {
			continue
		}
		if probeIP(ctx, ip.String(), p.Port, key) {
			return nil
		}
	}
	return errors.New("未通过 DeskPing 连接验证，请检查地址、端口、版本和信任码")
}

func probeIP(ctx context.Context, host string, port int, key ed25519.PublicKey) bool {
	addr := "ws://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/ws"
	conn, _, err := websocket.Dial(ctx, addr, &websocket.DialOptions{HTTPClient: HTTPClient()})
	if err != nil {
		return false
	}
	defer conn.CloseNow()
	conn.SetReadLimit(2048)
	var challenge [16]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return false
	}
	nonce := base64.RawURLEncoding.EncodeToString(challenge[:])
	req := map[string]any{"type": "probe", "v": 1}
	if key != nil {
		req["type"], req["nonce"] = "routing_verify", nonce
	}
	payload, _ := json.Marshal(req)
	if conn.Write(ctx, websocket.MessageText, payload) != nil {
		return false
	}
	kind, raw, err := conn.Read(ctx)
	var reply struct {
		Type, Nonce, Host, Purpose, Sig string
		V, Port                         int
		IssuedAt, ExpiresAt             int64
	}
	if err != nil || kind != websocket.MessageText || json.Unmarshal(raw, &reply) != nil || reply.V != 1 {
		return false
	}
	if key == nil {
		return reply.Type == "deskping_ready"
	}
	now := time.Now().UnixMilli()
	sig, err := base64.RawURLEncoding.Strict().DecodeString(reply.Sig)
	line := fmt.Sprintf("DeskPing/route-proof/v1\nidentity\n%s\n%s\n%d\n%d\n%d", nonce, host, port, reply.IssuedAt, reply.ExpiresAt)
	return err == nil && reply.Type == "routing_proof" && reply.Purpose == "identity" && reply.Nonce == nonce &&
		reply.Host == host && reply.Port == port && reply.IssuedAt > 0 && reply.IssuedAt <= now+30000 &&
		reply.ExpiresAt > now && reply.ExpiresAt > reply.IssuedAt && reply.ExpiresAt-reply.IssuedAt <= 10000 &&
		ed25519.Verify(key, []byte(line), sig)
}
