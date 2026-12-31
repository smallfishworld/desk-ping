package main

import (
	"context"
	"errors"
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
		if call(user32, "GetWindowLongW", h, -20)&0x02000000 != 0 {
			t.Fatal("WS_EX_COMPOSITED must remain disabled to prevent native scroll flicker")
		}
		if call(user32, "GetWindowLongW", h, -16)&0x02000000 == 0 {
			t.Fatal("WS_CLIPCHILDREN missing")
		}
		var cloaked uint32
		if hrError(call(dwmapi, "DwmGetWindowAttribute", h, 14, ptr(&cloaked), 4)) == nil && cloaked != 0 {
			t.Fatalf("center window remained cloaked after presentation: %d", cloaked)
		}
		m := panels[h]
		children := make([]uintptr, len(m.controls))
		for j, c := range m.controls {
			children[j] = c.hwnd
		}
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
		if hrError(call(dwmapi, "DwmGetWindowAttribute", h, 14, ptr(&cloaked), 4)) == nil && cloaked != 0 {
			t.Fatalf("center window remained cloaked after restore: %d", cloaked)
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
		for _, ch := range children {
			if _, ok := paintBuffers[ch]; ok {
				t.Fatalf("child paint buffer retained after close: %#x", ch)
			}
		}
	}
}

func TestFlickerPreventionPopupsAndBuffers(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initVisualStyles()
	inst := call(kernel, "GetModuleHandleW", 0)
	proc := syscall.NewCallback(windowProc)
	for _, spec := range []struct {
		name  string
		style uint32
	}{
		{"DeskPingNativeCard", 0},
		{"DeskPingTrayMenu", 0x00020000},
	} {
		if err := registerStyled(spec.name, spec.style, inst, proc, 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		defer call(user32, "UnregisterClassW", ptr(utf16(spec.name)), inst)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{ctx: ctx, dpi: 96, cfg: config{Host: "127.0.0.1", Port: 3303}, pref: settings{Duration: 60}, shown: map[string]bool{}, saveSig: make(chan struct{}, 1), ignoreUserNotifyState: true}
	active = ui
	defer func() { active = nil }()
	defer func() {
		for len(ui.cards) > 0 {
			ui.closeCard(ui.cards[0])
		}
		if ui.menuWnd != 0 {
			call(user32, "DestroyWindow", ui.menuWnd)
		}
	}()

	// Display 3 stacked cards, verify visible & uncloaked, close bottom card and check relayout.
	for i := 0; i < 3; i++ {
		ui.enqueue(notice{ID: "card-" + string(rune('a'+i)), Title: "测试弹窗", Body: "检查无闪烁首帧与重排"})
	}
	if len(ui.cards) != 3 {
		t.Fatalf("cards count = %d, want 3", len(ui.cards))
	}
	cardHandles := make([]uintptr, len(ui.cards))
	var tops [3]int32
	for i, c := range ui.cards {
		cardHandles[i] = c.wnd
		if call(user32, "IsWindowVisible", c.wnd) == 0 {
			t.Fatalf("card %d not visible", i)
		}
		var cloaked uint32
		if hrError(call(dwmapi, "DwmGetWindowAttribute", c.wnd, 14, ptr(&cloaked), 4)) == nil && cloaked != 0 {
			t.Fatalf("card %d remained cloaked: %d", i, cloaked)
		}
		var r rect
		call(user32, "GetWindowRect", c.wnd, ptr(&r))
		tops[i] = r.Top
	}
	ui.closeCard(ui.cards[0])
	if _, ok := paintBuffers[cardHandles[0]]; ok {
		t.Fatal("closed card paint buffer retained")
	}
	var movedRect rect
	call(user32, "GetWindowRect", ui.cards[0].wnd, ptr(&movedRect))
	if movedRect.Top <= tops[1] {
		t.Fatalf("second card did not shift down after closing bottom card: before=%d after=%d", tops[1], movedRect.Top)
	}
	for len(ui.cards) > 0 {
		ui.closeCard(ui.cards[0])
	}
	for _, h := range cardHandles {
		if _, ok := paintBuffers[h]; ok {
			t.Fatalf("card paint buffer retained: %#x", h)
		}
	}

	// Open and close tray menu, verifying visibility, uncloaked state and buffer cleanup.
	ui.menu(false)
	mh := ui.menuWnd
	if mh == 0 || call(user32, "IsWindowVisible", mh) == 0 {
		t.Fatal("tray menu not visible")
	}
	var cloaked uint32
	if hrError(call(dwmapi, "DwmGetWindowAttribute", mh, 14, ptr(&cloaked), 4)) == nil && cloaked != 0 {
		t.Fatalf("tray menu remained cloaked: %d", cloaked)
	}
	call(user32, "DestroyWindow", mh)
	if _, ok := paintBuffers[mh]; ok {
		t.Fatal("tray menu paint buffer retained")
	}
}

func TestHiddenParentLayoutHidesOverflowControls(t *testing.T) {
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

	s := &ui.options
	s.hwnd = ui.panel("DeskPing · 设置", int(panelBaseSettingsW), 360)
	if s.hwnd == 0 {
		t.Fatal("settings panel creation failed")
	}
	h := s.hwnd
	s.host = ui.control(h, "Edit", ui.cfg.Host, 0x00010080, 0, 46, 216, 426, int(uiEditInnerH))
	s.test = ui.controlFont(h, "Button", "测试连接", 0x0001000B, ui.fontBody, 21, 552, 158, 92, int(uiControlH))
	s.cancelBtn = ui.control(h, "Button", "取消", 0x0001000B, 2, 448, 578, 84, int(uiPrimaryH))
	s.save = ui.controlFont(h, "Button", "保存设置", 0x0001000B, ui.fontBold, 22, 540, 578, 120, int(uiPrimaryH))
	m := panels[h]
	children := make([]uintptr, len(m.controls))
	for i, c := range m.controls {
		children[i] = c.hwnd
	}
	targetH := m.px(360 + titleHeight)
	call(user32, "SetWindowPos", h, 0, 0, 0, m.px(panelBaseSettingsW), targetH, 0x0016) // SWP_NOMOVE | SWP_NOZORDER | SWP_NOACTIVATE
	if call(user32, "IsWindowVisible", h) != 0 {
		t.Fatal("expected settings panel to stay hidden")
	}
	ui.layoutPanel(h)
	const wsVisible = 0x10000000
	for _, tc := range []struct {
		name string
		hwnd uintptr
		want bool
	}{
		{"host", s.host, true},
		{"test", s.test, true},
		{"cancelBtn", s.cancelBtn, false},
		{"save", s.save, false},
	} {
		got := (call(user32, "GetWindowLongW", tc.hwnd, -16) & wsVisible) != 0
		if got != tc.want {
			t.Fatalf("%s WS_VISIBLE = %v, want %v", tc.name, got, tc.want)
		}
	}
	call(user32, "DestroyWindow", h)
	if _, ok := panels[h]; ok {
		t.Fatal("panel metrics retained after close")
	}
	if _, ok := paintBuffers[h]; ok {
		t.Fatal("paint buffer retained after close")
	}
	for _, ch := range children {
		if _, ok := paintBuffers[ch]; ok {
			t.Fatalf("child paint buffer retained after close: %#x", ch)
		}
	}
}

func TestConnectFallsBackWhenLocalConfigCorrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{
		ctx:       ctx,
		cfg:       config{Host: "127.0.0.1", Port: 3303, Duration: 60},
		configErr: errors.New("config.json 不是有效的对象"),
		shown:     map[string]bool{},
		events:    make(chan uiEvent, 16),
	}
	ui.connect()
	if ui.disconnect == nil {
		t.Fatal("expected tray.connect to proceed with valid fallback config despite configErr")
	}
	if ui.status == configError(ui.configErr) {
		t.Fatalf("unexpected aborted status: %q", ui.status)
	}
	ui.disconnect()
}
