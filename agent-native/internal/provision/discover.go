package provision

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DiscoveredGateway describes a reachable DeskPing gateway discovered on the local private LAN.
type DiscoveredGateway struct {
	IP       string
	Hostname string
	Port     int
	Trusted  bool
	Source   string
}

// DiscoverGateways probes the local private LAN for reachable DeskPing gateways and resolves
// their IP addresses and hostnames. When a valid trustCode with a UDP discovery port is given,
// it performs signed UDP broadcast discovery in parallel with local subnet TCP/WS probing.
func DiscoverGateways(parent context.Context, port int, trustCode string) ([]DiscoveredGateway, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("端口必须在 1 到 65535 之间")
	}
	var key ed25519.PublicKey
	var udpPort int
	if strings.TrimSpace(trustCode) != "" {
		var err error
		key, udpPort, err = ParseTrustCode(trustCode)
		if err != nil {
			return nil, err
		}
	}

	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()

	var mu sync.Mutex
	found := make(map[string]DiscoveredGateway)
	record := func(gw DiscoveredGateway) {
		k := fmt.Sprintf("%s:%d", gw.IP, gw.Port)
		mu.Lock()
		prev, exists := found[k]
		if !exists || (gw.Trusted && !prev.Trusted) {
			if gw.Hostname == "" && exists {
				gw.Hostname = prev.Hostname
			}
			found[k] = gw
		}
		mu.Unlock()
	}

	var wg sync.WaitGroup
	if key != nil && udpPort > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, gw := range discoverSignedUDP(ctx, key, udpPort) {
				record(gw)
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, gw := range discoverLANProbe(ctx, port, key) {
			record(gw)
		}
	}()
	wg.Wait()

	out := make([]DiscoveredGateway, 0, len(found))
	localIPs := localPrivateIPSet()
	localHost, _ := os.Hostname()
	for _, gw := range found {
		if gw.Hostname == "" {
			gw.Hostname = resolveGatewayHostname(ctx, gw.IP, localIPs, localHost)
		}
		out = append(out, gw)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Trusted != out[j].Trusted {
			return out[i].Trusted
		}
		iLoop := strings.HasPrefix(out[i].IP, "127.")
		jLoop := strings.HasPrefix(out[j].IP, "127.")
		if iLoop != jLoop {
			return !iLoop
		}
		if out[i].IP != out[j].IP {
			return out[i].IP < out[j].IP
		}
		return out[i].Port < out[j].Port
	})
	return out, nil
}

func discoverSignedUDP(parent context.Context, key ed25519.PublicKey, udpPort int) []DiscoveredGateway {
	ctx, cancel := context.WithTimeout(parent, 1800*time.Millisecond)
	defer cancel()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil
	}
	defer conn.Close()
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	var challenge [16]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return nil
	}
	nonce := base64.RawURLEncoding.EncodeToString(challenge[:])
	req, _ := json.Marshal(map[string]any{"type": "routing_discover", "v": 1, "nonce": nonce})

	targets := broadcastTargets()
	for _, target := range targets {
		_, _ = conn.WriteToUDP(req, &net.UDPAddr{IP: target, Port: udpPort})
	}

	_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	buf := make([]byte, 2048)
	var results []DiscoveredGateway
	seen := make(map[string]bool)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		var reply struct {
			Type, Nonce, Host, Purpose, Sig string
			V, Port                         int
			IssuedAt, ExpiresAt             int64
		}
		if json.Unmarshal(buf[:n], &reply) != nil || reply.V != 1 || reply.Type != "routing_proof" ||
			reply.Purpose != "discovery" || reply.Nonce != nonce || reply.Port < 1 || reply.Port > 65535 {
			continue
		}
		ip := net.ParseIP(reply.Host)
		if ip == nil || !PrivateIPv4(ip) || ip.IsLoopback() {
			continue
		}
		now := time.Now().UnixMilli()
		sig, err := base64.RawURLEncoding.Strict().DecodeString(reply.Sig)
		line := fmt.Sprintf("DeskPing/route-proof/v1\ndiscovery\n%s\n%s\n%d\n%d\n%d", nonce, reply.Host, reply.Port, reply.IssuedAt, reply.ExpiresAt)
		if err != nil || reply.IssuedAt <= 0 || reply.IssuedAt > now+30000 || reply.ExpiresAt <= now ||
			reply.ExpiresAt <= reply.IssuedAt || reply.ExpiresAt-reply.IssuedAt > 10000 ||
			!ed25519.Verify(key, []byte(line), sig) {
			continue
		}
		k := fmt.Sprintf("%s:%d", reply.Host, reply.Port)
		if seen[k] {
			continue
		}
		seen[k] = true
		results = append(results, DiscoveredGateway{
			IP:      reply.Host,
			Port:    reply.Port,
			Trusted: true,
			Source:  "签名发现",
		})
	}
	return results
}

func broadcastTargets() []net.IP {
	targets := []net.IP{net.IPv4bcast}
	seen := map[string]bool{net.IPv4bcast.String(): true}
	ifaces, err := net.Interfaces()
	if err != nil {
		return targets
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || !PrivateIPv4(v4) || v4.IsLoopback() || len(ipNet.Mask) != 4 {
				continue
			}
			bcast := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				bcast[i] = v4[i] | ^ipNet.Mask[i]
			}
			s := bcast.String()
			if !seen[s] {
				seen[s] = true
				targets = append(targets, bcast)
			}
		}
	}
	return targets
}

func localPrivateIPSet() map[string]bool {
	set := map[string]bool{"127.0.0.1": true}
	ifaces, err := net.Interfaces()
	if err != nil {
		return set
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok {
				if v4 := ipNet.IP.To4(); v4 != nil && PrivateIPv4(v4) {
					set[v4.String()] = true
				}
			}
		}
	}
	return set
}

func candidateLANIPs(includeLoopback bool) []string {
	var ips []string
	seen := make(map[string]bool)
	add := func(s string) {
		if !seen[s] && len(ips) < 512 {
			seen[s] = true
			ips = append(ips, s)
		}
	}
	if includeLoopback {
		add("127.0.0.1")
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	var prefixes []netip.Prefix
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || !PrivateIPv4(v4) || v4.IsLoopback() {
				continue
			}
			add(v4.String())
			addr, ok := netip.AddrFromSlice(v4)
			if !ok {
				continue
			}
			// Always probe the local /24 neighborhood around this interface IP.
			pfx := netip.PrefixFrom(addr, 24).Masked()
			prefixes = append(prefixes, pfx)
		}
	}
	for _, pfx := range prefixes {
		base := binary.BigEndian.Uint32(pfx.Addr().AsSlice())
		for host := uint32(1); host <= 254 && len(ips) < 512; host++ {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], base|host)
			add(netip.AddrFrom4(b).String())
		}
	}
	return ips
}

func discoverLANProbe(parent context.Context, port int, key ed25519.PublicKey) []DiscoveredGateway {
	candidates := candidateLANIPs(key == nil)
	if len(candidates) == 0 {
		return nil
	}
	jobs := make(chan string, len(candidates))
	for _, ip := range candidates {
		jobs <- ip
	}
	close(jobs)

	var mu sync.Mutex
	var results []DiscoveredGateway
	workers := 64
	if len(candidates) < workers {
		workers = len(candidates)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range jobs {
				if parent.Err() != nil {
					return
				}
				// Fast TCP check before WS handshake so closed hosts fail quickly.
				d := net.Dialer{Timeout: 260 * time.Millisecond}
				c, err := d.DialContext(parent, "tcp4", net.JoinHostPort(ip, strconv.Itoa(port)))
				if err != nil {
					continue
				}
				_ = c.Close()

				probeCtx, cancel := context.WithTimeout(parent, 1200*time.Millisecond)
				ok := probeIP(probeCtx, ip, port, key)
				cancel()
				if !ok {
					continue
				}
				src := "局域网探测"
				if ip == "127.0.0.1" {
					src = "本机探测"
				}
				mu.Lock()
				results = append(results, DiscoveredGateway{
					IP:      ip,
					Port:    port,
					Trusted: key != nil,
					Source:  src,
				})
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return results
}

func resolveGatewayHostname(parent context.Context, ip string, localIPs map[string]bool, localHost string) string {
	ctx, cancel := context.WithTimeout(parent, 450*time.Millisecond)
	defer cancel()
	names, err := net.DefaultResolver.LookupAddr(ctx, ip)
	if err == nil {
		for _, n := range names {
			clean := strings.TrimSuffix(strings.TrimSpace(n), ".")
			if clean != "" && !strings.EqualFold(clean, "localhost") && net.ParseIP(clean) == nil {
				return clean
			}
		}
	}
	if localIPs[ip] {
		return strings.TrimSpace(localHost)
	}
	return ""
}
