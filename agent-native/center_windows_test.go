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
	ui := &tray{ctx: ctx, dpi: 96, cfg: config{Host: "127.0.0.1", Port: 3303}, shown: map[string]bool{}, saveSig: make(chan struct{}, 1)}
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

	// Keep a nontrivial selection and scroll position while a new notice arrives.
	send(ui.center.body, 0x00b1, 5, 15)
	send(ui.center.body, 0x00b6, 0, 15)             // EM_LINESCROLL
	firstLine := send(ui.center.body, 0x00ce, 0, 0) // EM_GETFIRSTVISIBLELINE
	call(user32, "SendMessageW", ui.center.body, 0x00b0, ptr(&start), ptr(&end))
	if firstLine == 0 || start == end {
		t.Fatalf("test precondition: first=%d selection=%d,%d", firstLine, start, end)
	}
	ui.recordDisplayed(notice{ID: "new", Title: "New", Body: "incoming"})
	var nextStart, nextEnd uint32
	call(user32, "SendMessageW", ui.center.body, 0x00b0, ptr(&nextStart), ptr(&nextEnd))
	if ui.center.selected != "long" || nextStart != start || nextEnd != end || send(ui.center.body, 0x00ce, 0, 0) != firstLine {
		t.Fatal("incoming notice reset active detail selection or scroll")
	}

	// Exercise user search through the real Edit EN_CHANGE notification.
	put(ui.center.search, "短通知")
	if ui.center.selected != "short" || len(ui.center.visible) != 1 || call(user32, "IsWindowEnabled", ui.center.open) == 0 {
		t.Fatal("search did not replace hidden detail with matching notification")
	}
	put(ui.center.search, "does-not-match-any-notice")
	if ui.center.selected != "" || len(ui.center.visible) != 0 {
		t.Fatal("empty search retained an actionable hidden notification")
	}
	for _, btn := range []uintptr{ui.center.readToggle, ui.center.copyBtn, ui.center.open} {
		if call(user32, "IsWindowEnabled", btn) != 0 {
			t.Fatal("empty search left a single-notification action enabled")
		}
	}

	// Apply the actual WM_COMMAND route for tabs and native list selection.
	put(ui.center.search, "")
	send(ui.center.hwnd, wmCommand, centerTabUnreadID, ui.center.tabUnread)
	row := ui.visibleRowForID("long")
	if row < 0 {
		t.Fatal("expected unread row")
	}
	send(ui.center.list, 0x0186, row, 0)
	send(ui.center.hwnd, wmCommand, centerListID|1<<16, ui.center.list)
	i := ui.history.index("long")
	if i < 0 || !ui.history[i].Read || ui.visibleRowForID("long") >= 0 || ui.center.selected != "long" ||
		call(user32, "IsWindowEnabled", ui.center.copyBtn) == 0 {
		t.Fatal("reading an unread row must retain its detail and actions")
	}
	send(ui.center.hwnd, wmCommand, centerTabAllID, ui.center.tabAll)
	if ui.center.selected != "long" || ui.visibleRowForID("long") < 0 {
		t.Fatal("matching selection was not retained on tab change")
	}
	send(ui.center.hwnd, wmCommand, centerTabAlertID, ui.center.tabAlert)
	if ui.center.selected != "" || call(user32, "IsWindowEnabled", ui.center.open) != 0 {
		t.Fatal("explicit tab change retained nonmatching detail")
	}

	// Verify list scrolling erases nothing directly and only invalidates the scrollbar track on parent.
	send(ui.center.hwnd, wmCommand, centerTabAllID, ui.center.tabAll)
	for i := 0; i < 30; i++ {
		ui.history.add(notice{ID: "scroll-" + strings.Repeat("x", i%3) + string(rune('a'+i%26)) + string(rune('0'+i/10)), Title: "滚动压测", Body: "测试双缓冲与局部轨道重绘"})
	}
	ui.renderHistory()
	if call(user32, "SendMessageW", ui.center.list, 0x0014, 0, 0) != 1 {
		t.Fatal("list WM_ERASEBKGND must be suppressed")
	}
	// Clear pending parent update rect before wheel scroll.
	call(user32, "ValidateRect", ui.center.hwnd, 0)
	send(ui.center.list, 0x0197, 0, 0)
	call(user32, "ValidateRect", ui.center.hwnd, 0)
	call(user32, "SendMessageW", ui.center.list, 0x020A, uintptr(uint16(65416))<<16, 0)
	var dirty rect
	if call(user32, "GetUpdateRect", ui.center.hwnd, ptr(&dirty), 0) != 0 {
		restore := ui.usePanelMetrics(ui.center.hwnd)
		track := ui.centerScrollGeometry(ui.center.list, true).track
		restore()
		if dirty.Left < track.Left || dirty.Top < track.Top || dirty.Right > track.Right || dirty.Bottom > track.Bottom {
			t.Fatalf("list scroll invalidated outside scrollbar track: dirty=%+v track=%+v", dirty, track)
		}
	}
}
