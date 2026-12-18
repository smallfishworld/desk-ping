package main

import (
	"errors"
	"net/netip"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func readLocalEndpoints() localSnapshot {
	name, _ := os.Hostname() // GetComputerNameExW: local machine name, not a DNS lookup.
	snapshot := localSnapshot{hostname: name}
	const flags = windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST | windows.GAA_FLAG_SKIP_DNS_SERVER
	const maxAdapterBuffer = 1 << 20
	for size, attempt := uint32(15000), 0; attempt < 3 && size <= maxAdapterBuffer; attempt++ {
		buffer := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buffer[0]))
		required := size
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, first, &required)
		if errors.Is(err, windows.ERROR_NO_DATA) || (err == nil && required == 0) {
			return snapshot
		}
		if err == nil {
			snapshot.addresses = usableInterfaceAddresses(first)
			runtime.KeepAlive(buffer)
			return snapshot
		}
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) || required <= size {
			break
		}
		size = required
	}
	snapshot.readIPError = true
	return snapshot
}

func usableInterfaceAddresses(first *windows.IpAdapterAddresses) []localAddress {
	var addresses []localAddress
	for adapter := first; adapter != nil; adapter = adapter.Next {
		if adapter.OperStatus != windows.IfOperStatusUp || adapter.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK {
			continue
		}
		kind := adapterOther
		switch adapter.IfType {
		case windows.IF_TYPE_ETHERNET_CSMACD:
			kind = adapterEthernet
		case windows.IF_TYPE_IEEE80211:
			kind = adapterWiFi
		case windows.IF_TYPE_TUNNEL, windows.IF_TYPE_PPP:
			kind = adapterTunnel
		}
		name := windows.UTF16PtrToString(adapter.FriendlyName)
		description := windows.UTF16PtrToString(adapter.Description)
		if name == "" {
			name = description
		}
		kind = classifyAdapter(kind, name, description)
		for unicast := adapter.FirstUnicastAddress; unicast != nil; unicast = unicast.Next {
			if unicast.DadState != windows.IpDadStatePreferred || unicast.Address.Sockaddr == nil || unicast.Address.SockaddrLength <= 0 {
				continue
			}
			if ip, ok := netip.AddrFromSlice(unicast.Address.IP()); ok {
				addresses = append(addresses, localAddress{ip: ip, name: name, kind: kind})
			}
		}
	}
	return addresses
}
