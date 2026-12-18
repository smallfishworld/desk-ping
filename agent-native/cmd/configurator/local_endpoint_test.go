package main

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestLocalEndpointRankingAndPlaintextFiltering(t *testing.T) {
	snapshot := localSnapshot{hostname: "LAB-PC", addresses: []localAddress{
		{netip.MustParseAddr("2001:db8::20"), "Ethernet", adapterEthernet},
		{netip.MustParseAddr("fd00::42"), "Ethernet", adapterEthernet},
		{netip.MustParseAddr("10.0.0.4"), "Work VPN", adapterTunnel},
		{netip.MustParseAddr("192.168.4.2"), "vEthernet (Lab)", adapterVirtual},
		{netip.MustParseAddr("192.168.4.2"), "Ethernet", adapterEthernet},
		{netip.MustParseAddr("::ffff:192.168.4.2"), "Duplicate", adapterOther},
		{netip.MustParseAddr("127.0.0.1"), "Loopback", adapterOther},
		{netip.MustParseAddr("::1"), "Loopback", adapterOther},
		{netip.MustParseAddr("169.254.4.1"), "No DHCP", adapterEthernet},
		{netip.MustParseAddr("fe80::1%5"), "No scope entry", adapterEthernet},
		{netip.MustParseAddr("224.0.0.1"), "Multicast", adapterEthernet},
		{netip.MustParseAddr("0.0.0.0"), "Unspecified", adapterEthernet},
		{netip.MustParseAddr("255.255.255.255"), "Broadcast", adapterEthernet},
	}}
	for _, plaintext := range []bool{false, true} {
		choices := chooseLocalEndpoints(snapshot, plaintext)
		want := []string{"192.168.4.2", "10.0.0.4", "fd00::42", "LAB-PC"}
		if !plaintext {
			want = append(want, "2001:db8::20")
		}
		var got []string
		for _, c := range choices {
			params := parameters()
			params.Host = c.host
			if plaintext {
				params.Transport, params.Fingerprint, params.Managed = "http", "", false
			}
			if _, err := params.Validate(); err != nil {
				t.Fatalf("proposed incompatible host: %v", err)
			}
			got = append(got, c.host)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("plaintext=%v: got %q, want %q", plaintext, got, want)
		}
		if !strings.Contains(choices[0].label, "Ethernet") || !strings.Contains(choices[1].label, "VPN") {
			t.Fatal("interface label missing")
		}
	}
}

func TestLocalEndpointWithoutInterfacesKeepsPossibleHostname(t *testing.T) {
	if choices := chooseLocalEndpoints(localSnapshot{hostname: "WINDOWS-7", readIPError: true}, true); len(choices) != 1 || choices[0].isIP {
		t.Fatalf("expected just the hostname, got %+v", choices)
	}
	for _, hostname := range []string{"", "-test", "LOCAL_HOST", "name ", "用户-PC", strings.Repeat("a", 64), "https://host"} {
		if choices := chooseLocalEndpoints(localSnapshot{hostname: hostname}, false); len(choices) != 0 {
			t.Fatalf("unsupported local hostname %q", hostname)
		}
	}
	for _, item := range []struct {
		name, description string
		want              adapterKind
	}{
		{"Ethernet", "Intel Ethernet Adapter", adapterEthernet},
		{"Ethernet 2", "WireGuard Tunnel", adapterTunnel},
		{"vEthernet (Default Switch)", "Hyper-V Virtual Ethernet", adapterVirtual},
	} {
		if got := classifyAdapter(adapterEthernet, item.name, item.description); got != item.want {
			t.Fatalf("classify %q: got %v, want %v", item.name, got, item.want)
		}
	}
}
