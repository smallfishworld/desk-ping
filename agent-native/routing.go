package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"deskping/nativeagent/internal/provision"
	"github.com/coder/websocket"
)

const (
	routeFrameLimit  = 2048
	routeProofLife   = 10 * time.Second
	routePlanLife    = 24 * time.Hour
	routeClockSkew   = 30 * time.Second
	routeExploreLife = 1400 * time.Millisecond
	maxWireInteger   = 1<<53 - 1
)

type routeEndpoint struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

func (e routeEndpoint) valid() bool {
	ip, err := netip.ParseAddr(e.Host)
	return err == nil && ip.Is4() && ip.IsPrivate() && ip.String() == e.Host && e.Port > 0 && e.Port < 65536
}

type routeProof struct {
	routeEndpoint
	Type      string `json:"type"`
	V         int    `json:"v"`
	Purpose   string `json:"purpose"`
	Nonce     string `json:"nonce"`
	IssuedAt  int64  `json:"issuedAt"`
	ExpiresAt int64  `json:"expiresAt"`
	Sig       string `json:"sig"`
}

type routeMigration struct {
	routeEndpoint
	Type          string `json:"type"`
	V             int    `json:"v"`
	Sequence      int64  `json:"sequence"`
	IssuedAt      int64  `json:"issuedAt"`
	ExpiresAt     int64  `json:"expiresAt"`
	TargetUID     string `json:"targetUid"`
	TargetMachine string `json:"targetMachine"`
	Sig           string `json:"sig"`
}

func rawURL(value string, n int) ([]byte, bool) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return b, err == nil && len(b) == n && base64.RawURLEncoding.EncodeToString(b) == value
}

func routeNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func routeWindow(start, end int64, maxAge time.Duration) bool {
	return start > 0 && start <= maxWireInteger && end > start && end <= maxWireInteger && end-start <= maxAge.Milliseconds()
}

func routeFresh(start, end int64, now time.Time) bool {
	return start <= now.Add(routeClockSkew).UnixMilli() && end > now.UnixMilli()
}

func (p routeProof) signatureText() string {
	return fmt.Sprintf("DeskPing/route-proof/v1\n%s\n%s\n%s\n%d\n%d\n%d", p.Purpose, p.Nonce, p.Host, p.Port, p.IssuedAt, p.ExpiresAt)
}

func (p routeProof) verify(key ed25519.PublicKey, purpose, nonce string, expected routeEndpoint, now time.Time) bool {
	sig, ok := rawURL(p.Sig, ed25519.SignatureSize)
	return ok && p.Type == "routing_proof" && p.V == 1 && p.Purpose == purpose && p.Nonce == nonce &&
		p.routeEndpoint == expected && p.routeEndpoint.valid() &&
		routeWindow(p.IssuedAt, p.ExpiresAt, routeProofLife) && routeFresh(p.IssuedAt, p.ExpiresAt, now) &&
		ed25519.Verify(key, []byte(p.signatureText()), sig)
}

func (m routeMigration) signatureText() string {
	return fmt.Sprintf("DeskPing/route-migration/v1\n%s\n%d\n%d\n%d\n%d\n%s\n%s",
		m.Host, m.Port, m.Sequence, m.IssuedAt, m.ExpiresAt, m.TargetUID, m.TargetMachine)
}

func routeLabel(value string) bool {
	if len(value) > 128 || value != strings.TrimSpace(value) {
		return false
	}
	for _, r := range value {
		if r <= 0x1f || (r >= 0x7f && r <= 0x9f) || r == 0x2028 || r == 0x2029 || r == 0xfffd {
			return false
		}
	}
	return true
}

func (m routeMigration) authentic(key ed25519.PublicKey) bool {
	sig, ok := rawURL(m.Sig, ed25519.SignatureSize)
	return ok && m.Type == "routing_migration" && m.V == 1 && m.routeEndpoint.valid() &&
		m.Sequence >= m.IssuedAt && m.Sequence <= maxWireInteger && routeLabel(m.TargetUID) && routeLabel(m.TargetMachine) &&
		routeWindow(m.IssuedAt, m.ExpiresAt, routePlanLife) &&
		ed25519.Verify(key, []byte(m.signatureText()), sig)
}

func (m routeMigration) forAgent(user, machine string) bool {
	return (m.TargetUID == "" || strings.EqualFold(m.TargetUID, strings.TrimSpace(user))) &&
		(m.TargetMachine == "" || strings.EqualFold(m.TargetMachine, strings.TrimSpace(machine)))
}

// Only enrollments from this executable get a route journal. A missing file is
// bootstrap; a damaged journal is never interpreted as permission to roll back.
type trustedRoutes struct {
	key           ed25519.PublicKey
	discoveryPort int
	statePath     string
	latest        routeMigration
}

func loadTrustedRoutes(code, path, user, machine string) (*trustedRoutes, error) {
	key, port, err := provision.ParseTrustCode(code)
	if err != nil || len(key) == 0 {
		return nil, err
	}
	if path == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(key)
		path = filepath.Join(root, "DeskPing", "routing", fmt.Sprintf("%x.json", digest))
	}
	r := &trustedRoutes{key: key, discoveryPort: port, statePath: path}
	raw, err := readLimited(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return r, nil
	case err != nil:
		return nil, err
	case len(raw) > routeFrameLimit || strictJSON(raw, &r.latest) != nil ||
		!r.latest.authentic(key) || !r.latest.forAgent(user, machine):
		return nil, errors.New("保存的网关路由无法校验；需由管理员检查")
	default:
		return r, nil // Validity limits delivery of an instruction, not its durable effect.
	}
}

func (r *trustedRoutes) persist(m routeMigration) error {
	if err := os.MkdirAll(filepath.Dir(r.statePath), 0700); err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(r.statePath), ".deskping-route-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := replaceRouteFile(f.Name(), r.statePath); err != nil {
		return err
	}
	r.latest = m
	return nil
}

func (e routeEndpoint) config(base config) config {
	base.Host, base.Port = e.Host, e.Port
	return base
}

func verifyRouteSocket(ctx context.Context, conn *websocket.Conn, key ed25519.PublicKey, expected routeEndpoint, plan *routeMigration) error {
	nonce, err := routeNonce()
	if err != nil {
		return err
	}
	req := map[string]any{"type": "routing_verify", "nonce": nonce}
	if plan != nil {
		req["migration"] = *plan
	}
	if err := writeFrame(ctx, conn, req); err != nil {
		return err
	}
	kind, raw, err := conn.Read(ctx)
	if err != nil {
		return err
	}
	var p routeProof
	if kind != websocket.MessageText || len(raw) > routeFrameLimit || strictJSON(raw, &p) != nil ||
		!p.verify(key, "identity", nonce, expected, time.Now()) {
		return errors.New("网关地址或签名身份不匹配")
	}
	return nil
}

// Only directed broadcast on RFC1918 addresses assigned to an up, broadcast
// capable interface. No port scans, adjacency probes, unicast guesses or DNS.
type routeInterface struct {
	ip        net.IP
	subnet    *net.IPNet
	broadcast net.IP
}

func routeInterfaces() []routeInterface {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []routeInterface
	seen := make(map[string]bool)
	for _, iface := range ifaces {
		if iface.Flags&(net.FlagUp|net.FlagBroadcast) != (net.FlagUp|net.FlagBroadcast) || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := n.IP.To4()
			ones, bits := n.Mask.Size()
			if ip == nil || !ip.IsPrivate() || bits != 32 || ones < 8 || ones > 30 || seen[ip.String()] {
				continue
			}
			broadcast := make(net.IP, net.IPv4len)
			for i := range broadcast {
				broadcast[i] = ip[i] | ^n.Mask[i]
			}
			if !broadcast.IsPrivate() {
				continue
			}
			seen[ip.String()] = true
			out = append(out, routeInterface{ip, n, broadcast})
			if len(out) == 8 {
				return out
			}
		}
	}
	return out
}

func (r *trustedRoutes) discover(ctx context.Context) <-chan routeEndpoint {
	found := make(chan routeEndpoint, 8)
	go func() {
		defer close(found)
		if r.discoveryPort == 0 {
			return
		}
		ctx, stop := context.WithTimeout(ctx, routeExploreLife)
		defer stop()
		var group sync.WaitGroup
		for _, iface := range routeInterfaces() {
			group.Go(func() { r.probeBroadcast(ctx, iface, found) })
		}
		group.Wait()
	}()
	return found
}

func (r *trustedRoutes) probeBroadcast(ctx context.Context, iface routeInterface, found chan<- routeEndpoint) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: iface.ip})
	if err != nil {
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	until, _ := ctx.Deadline()
	_ = conn.SetDeadline(until)
	nonce, err := routeNonce()
	if err != nil {
		return
	}
	probe, _ := json.Marshal(struct {
		Type  string `json:"type"`
		V     int    `json:"v"`
		Nonce string `json:"nonce"`
	}{"routing_discover", 1, nonce})
	if _, err = conn.WriteToUDP(probe, &net.UDPAddr{IP: iface.broadcast, Port: r.discoveryPort}); err != nil {
		return
	}
	var wire [1025]byte
	seen := make(map[routeEndpoint]bool)
	for i := 0; i < 32; i++ {
		n, from, err := conn.ReadFromUDP(wire[:])
		if err != nil {
			return
		}
		if n > 1024 || !iface.subnet.Contains(from.IP) {
			continue
		}
		var p routeProof
		if strictJSON(wire[:n], &p) != nil || seen[p.routeEndpoint] ||
			!p.verify(r.key, "discovery", nonce, routeEndpoint{from.IP.String(), p.Port}, time.Now()) {
			continue
		}
		seen[p.routeEndpoint] = true
		select {
		case found <- p.routeEndpoint:
		case <-ctx.Done():
			return
		}
	}
}
