package main

import (
	"net/netip"
	"runtime"

	"testing"
)

func TestLocalEndpointWindowPreservesManualSettings(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	f := form{dpi: 96, instance: win(kernel, "GetModuleHandleW", 0)}
	f.root = win(user, "CreateWindowExW", 0, text("Static"), text("Configurator controls test"), 0,
		0, 0, 690, 506, 0, 0, f.instance, 0)
	if f.root == 0 {
		t.Fatal("could not create a hidden parent window")
	}
	defer win(user, "DestroyWindow", f.root)
	f.makeControls()
	const manual = "gateway.example.internal"
	const fingerprint = "00112233445566778899AABBCCDDEEFF00112233445566778899AABBCCDDEEFF"
	const cbSetCurSel = 0x014e
	set(f.host, manual)
	set(f.port, "18443")
	set(f.pin, fingerprint)
	f.localRead = true
	f.localSnapshot = localSnapshot{hostname: "LAB-PC", addresses: []localAddress{
		{netip.MustParseAddr("192.168.20.5"), "Test LAN", adapterEthernet},
		{netip.MustParseAddr("2001:db8::20"), "Test IPv6", adapterEthernet},
	}}
	f.refreshLocalChoices()
	f.fillLocalSelection()
	if len(f.localChoices) != 3 || get(f.host) != manual || win(user, "IsWindowEnabled", f.localApply) != 0 {
		t.Fatal("refresh selected an address or changed manual input")
	}
	win(user, "SendMessageW", f.localList, cbSetCurSel, 0, 0)
	f.updateLocalSelection()
	if get(f.host) != manual || win(user, "IsWindowEnabled", f.localApply) == 0 {
		t.Fatal("browsing selected an address prematurely or fill remains disabled")
	}
	f.fillLocalSelection()
	if get(f.host) != "192.168.20.5" || get(f.port) != "18443" || get(f.pin) != fingerprint || f.httpMode() {
		t.Fatal("explicit fill did not change exactly the host")
	}
	win(user, "SendMessageW", f.mode, cbSetCurSel, 1, 0)
	f.updateTransport()
	if len(f.localChoices) != 2 || get(f.host) != "192.168.20.5" || get(f.pin) != fingerprint {
		t.Fatal("transport change did not hide the non-private IP or preserve manual fields")
	}
	f.localSnapshot = localSnapshot{readIPError: true}
	f.refreshLocalChoices()
	if len(f.localChoices) != 0 || get(f.localHint) == "" || get(f.host) != "192.168.20.5" ||
		win(user, "IsWindowEnabled", f.localApply) != 0 {
		t.Fatal("empty or failed snapshot should not apply a candidate")
	}
}

func TestLocalEndpointWindowsSnapshot(t *testing.T) {
	snapshot := readLocalEndpoints()
	if snapshot.readIPError {
		t.Fatal("Windows IP Helper could not enumerate local addresses")
	}
	// No assertion of a network, DNS availability, or the machine's actual addresses.
	// Invalid Windows names are already screened by candidate selection.
}
