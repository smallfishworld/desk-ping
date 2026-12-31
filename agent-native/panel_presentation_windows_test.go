package main

import (
	"context"
	"runtime"
	"syscall"
	"testing"
)

func TestPanelFrameRects(t *testing.T) {
	window := rect{-100, -60, 780, 560}
	client := rect{0, 0, 864, 604}
	want := [4]rect{{0, 0, 880, 8}, {0, 612, 880, 620}, {0, 8, 8, 612}, {872, 8, 880, 612}}
	if got := panelFrameRects(window, client, point{-92, -52}); got != want {
		t.Fatalf("frame rectangles = %+v, want %+v", got, want)
	}
}

func TestTrayMenuWithoutLicenseEntry(t *testing.T) {
	for _, noAutostart := range []bool{false, true} {
		ui := &tray{noAutostart: noAutostart}
		menu := ui.buildMenuState(144)
		var ids []int
		for i, item := range menu.items {
			if item.separator {
				if i == 0 || i+1 == len(menu.items) || menu.items[i-1].separator {
					t.Fatal("dangling separator")
				}
				continue
			}
			ids = append(ids, item.id)
		}
		want := []int{4, 5, 1, 2}
		if noAutostart {
			want = []int{4, 5, 2}
		}
		if len(ids) != len(want) {
			t.Fatalf("menu ids: %v; want %v", ids, want)
		}
		for i := range want {
			if ids[i] != want[i] {
				t.Fatalf("menu ids: %v; want %v", ids, want)
			}
		}
	}
}

func TestPanelPresentation(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initVisualStyles()
	inst := call(kernel, "GetModuleHandleW", 0)
	if err := register("DeskPingPanel", inst, syscall.NewCallback(windowProc), 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	defer call(user32, "UnregisterClassW", ptr(utf16("DeskPingPanel")), inst)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{ctx: ctx, dpi: 96, cfg: config{Host: "127.0.0.1", Port: 3303}, shown: map[string]bool{}, saveSig: make(chan struct{}, 1)}
	active = ui
	defer func() { active = nil }()
	ui.history.add(notice{ID: "sample", Title: "Sample", Body: "Body", URL: "http://example.test/report"})
	for i := 0; i < 3; i++ {
		if !ui.showCenter() {
			t.Fatal("center not visible")
		}
		h := ui.center.hwnd
		if call(user32, "GetWindowLongW", h, -20)&0x02000000 == 0 {
			t.Fatal("panel child composition not enabled")
		}
		m := panels[h]
		if !m.ownFrame {
			var border uint32
			if hrError(call(dwmapi, "DwmGetWindowAttribute", h, 34, ptr(&border), 4)) == nil && border != uint32(clrHeader) {
				t.Fatalf("border color = %#x", border)
			}
		}
		if call(user32, "GetWindowLongW", h, -16)&0x00040000 == 0 {
			t.Fatal("native resizable frame lost")
		}
		if i == 1 && enableOwnedPanelFrame(h, m) {
			if !paintPanelFrame(h) {
				t.Fatal("legacy frame paint failed")
			}
			call(user32, "RedrawWindow", h, 0, 0, 0x05a1)
		}
		call(user32, "ShowWindow", h, 6)
		if !ui.showCenter() || call(user32, "IsIconic", h) != 0 {
			t.Fatal("restore failed")
		}
		call(user32, "ShowWindow", h, 3)
		if !ui.showCenter() || call(user32, "IsZoomed", h) == 0 {
			t.Fatal("raising the maximized center restored its size")
		}
		call(user32, "ShowWindow", h, 9)
		if !ui.showCenter() || call(user32, "IsZoomed", h) != 0 {
			t.Fatal("normal restore failed")
		}
		if call(user32, "IsWindowVisible", ui.center.list) == 0 || call(user32, "IsWindowVisible", ui.center.body) == 0 {
			t.Fatal("children hidden after restore")
		}
		call(user32, "DestroyWindow", h)
		if _, ok := panels[h]; ok {
			t.Fatal("panel metrics retained after close")
		}
		if _, ok := paintBuffers[h]; ok {
			t.Fatal("paint buffer retained after close")
		}
	}
}
