package main

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

type adapterKind uint8

const (
	adapterOther adapterKind = iota
	adapterEthernet
	adapterWiFi
	adapterTunnel
	adapterVirtual
)

func classifyAdapter(kind adapterKind, name, description string) adapterKind {
	// Some VPNs and virtual adapters identify themselves as Ethernet.
	info := strings.ToLower(name + " " + description)
	for _, mark := range []string{"vpn", "tunnel", "wireguard", "wintun", "tailscale", "zerotier", "tap-windows"} {
		if strings.Contains(info, mark) {
			return adapterTunnel
		}
	}
	for _, mark := range []string{"vethernet", "virtual", "hyper-v", "vmware", "virtualbox", "vbox"} {
		if strings.Contains(info, mark) {
			return adapterVirtual
		}
	}
	return kind
}

func (k adapterKind) label() string {
	switch k {
	case adapterEthernet:
		return "以太网"
	case adapterWiFi:
		return "Wi-Fi"
	case adapterTunnel:
		return "VPN / 隧道"
	case adapterVirtual:
		return "虚拟网卡"
	default:
		return "其他网卡"
	}
}

type localAddress struct {
	ip   netip.Addr
	name string
	kind adapterKind
}

type localSnapshot struct {
	hostname    string
	addresses   []localAddress
	readIPError bool
}

type endpointChoice struct {
	host, label string
	rank        int
	isIP        bool
}

func chooseLocalEndpoints(snapshot localSnapshot, plaintext bool) []endpointChoice {
	choices := make([]endpointChoice, 0, len(snapshot.addresses)+1)
	for _, address := range snapshot.addresses {
		ip := address.ip.Unmap()
		// Plain address configuration has no interface-zone field. Exclude all
		// local-only or non-unicast addresses even when the OS reports them.
		if ip.Zone() != "" || !ip.IsGlobalUnicast() || (plaintext && !ip.IsPrivate()) {
			continue
		}
		host, family := ip.String(), "IPv4"
		if ip.Is6() {
			family = "IPv6"
		}
		scope, rank := "仅 HTTPS", 6
		if ip.IsPrivate() {
			scope, rank = "内网", 0
			if ip.Is6() {
				rank = 3
			}
		}
		// Favor physical-looking LAN interfaces within each address family,
		// without implying that any candidate is reachable from a peer.
		switch address.kind {
		case adapterEthernet, adapterWiFi:
		case adapterOther:
			rank++
		default:
			rank += 2
		}
		label := fmt.Sprintf("%s   ·   %s %s   ·   %s", host, scope, family, address.kind.label())
		if name := strings.Join(strings.Fields(address.name), " "); name != "" {
			label += " / " + name
		}
		choices = append(choices, endpointChoice{host: host, label: label, rank: rank, isIP: true})
	}
	if validComputerName(snapshot.hostname) {
		choices = append(choices, endpointChoice{
			host: snapshot.hostname, label: snapshot.hostname + "   ·   本机主机名（需能被客户端解析）", rank: 5,
		})
	}
	sort.SliceStable(choices, func(i, j int) bool {
		a, b := choices[i], choices[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.host != b.host {
			return a.host < b.host
		}
		return a.label < b.label
	})
	seen := make(map[string]bool, len(choices))
	result := choices[:0]
	for _, choice := range choices {
		key := strings.ToLower(choice.host)
		if !seen[key] {
			seen[key] = true
			result = append(result, choice)
		}
	}
	return result
}

// Windows PhysicalDnsHostname is a single DNS label; incompatible names
// should not be proposed only to be rejected by the template validator.
func validComputerName(name string) bool {
	if len(name) < 1 || len(name) > 63 || name[0] == '-' || name[len(name)-1] == '-' {
		return false
	}
	for _, c := range name {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}
