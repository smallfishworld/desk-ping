package main

import (
	"context"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestNativeCenterScrollAndLayout(t *testing.T) {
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
	ui := &tray{ctx: ctx, dpi: 96, cfg: config{Host: "127.0.0.1", Port: 3303}}
	active = ui
	defer func() { active = nil }()
	ui.history.add(notice{ID: "long", Title: "代码评审", Body: strings.Repeat("正文回归样例\n", 100), URL: "http://example.test/report"})
	ui.history.add(notice{ID: "short", Title: "短通知", Body: "本地记录", URL: "http://example.test/report"})
	ui.center.selected = "short"
	if !ui.showCenter() {
		t.Fatal("center not visible")
	}
	defer call(user32, "DestroyWindow", ui.center.hwnd)
	short := ui.center.bodyHeight
	if g := ui.centerScrollGeometry(ui.center.body, false); g.size != 0 {
		t.Fatal("short body scrollbar")
	}
	ui.center.selected = "long"
	ui.renderCenterDetail()
	if ui.center.bodyHeight <= short {
		t.Fatal("body did not expand")
	}
	g := ui.centerScrollGeometry(ui.center.body, false)
	if g.size == 0 {
		t.Fatal("long body scrollbar missing")
	}
	// Scroll the native edit without changing its content/selection contract.
	call(user32, "SendMessageW", ui.center.body, 0x020a, uintptr(uint16(65416))<<16, 0)
	if next := ui.centerScrollGeometry(ui.center.body, false).top; next <= g.top {
		t.Fatal("wheel did not scroll")
	}
	send(ui.center.body, 0x00b1, 0, -1) // EM_SETSEL, all text
	var start, end uint32
	call(user32, "SendMessageW", ui.center.body, 0x00b0, ptr(&start), ptr(&end))
	if end <= start {
		t.Fatal("native text selection missing")
	}
}
