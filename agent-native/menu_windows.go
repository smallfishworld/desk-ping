package main

import (
	"fmt"
	"strings"
	"unsafe"
)

type trayMenuState struct {
	items    []menuEntry
	hover    int
	tracking bool
	width    int32
	height   int32
	headerH  int32
	dpi      int32
	fonts    [3]uintptr
	keyboard bool
}

type trackMouseEvent struct {
	Size      uint32
	Flags     uint32
	Window    uintptr
	HoverTime uint32
}

func (t *tray) buildMenuState(dpi int32) trayMenuState {
	p := func(n int32) int32 { return n * dpi / 96 }
	w := p(256)
	headerH := p(58)
	y := headerH + p(5)

	var entries []menuEntry
	addItem := func(id int, label, badge string, checked, danger bool) {
		h := p(31)
		entries = append(entries, menuEntry{
			id: id, label: label, badge: badge, checked: checked, danger: danger,
			top: y, bottom: y + h,
		})
		y += h
	}
	addSep := func() {
		h := p(9)
		entries = append(entries, menuEntry{separator: true, top: y, bottom: y + h})
		y += h
	}

	unread := t.history.unread()
	badge := ""
	if unread > 0 {
		if unread > 99 {
			badge = "99+"
		} else {
			badge = fmt.Sprintf("%d", unread)
		}
	}
	addItem(4, "通知中心", badge, false, false)
	addItem(5, "网关与通知设置", "", false, false)
	addSep()
	if !t.noAutostart {
		addItem(1, "开机自启", "", t.autostart(), false)
	}
	addItem(3, "第三方许可", "", false, false)
	addSep()
	addItem(2, "退出", "", false, true)

	return trayMenuState{
		items:   entries,
		hover:   -1,
		width:   w,
		height:  y + p(4),
		headerH: headerH,
		dpi:     dpi,
	}
}

type trayIconIdentifier struct {
	Size   uint32
	Window uintptr
	ID     uint32
	GUID   [16]byte
}

func (t *tray) menu(context bool) {
	if t.menuWnd != 0 {
		call(user32, "DestroyWindow", t.menuWnd)
	}
	var pt point
	call(user32, "GetCursorPos", ptr(&pt))
	// The shell's keyboard context-menu invocation may leave the mouse on a
	// different monitor. Anchor to the actual icon whenever the shell can locate it.
	if context && cachedProc(shell, "Shell_NotifyIconGetRect").Find() == nil {
		id := trayIconIdentifier{Window: t.root, ID: t.icon.ID}
		id.Size = uint32(unsafe.Sizeof(id))
		var icon rect
		if call(shell, "Shell_NotifyIconGetRect", ptr(&id), ptr(&icon)) == 0 {
			pt = point{(icon.Left + icon.Right) / 2, icon.Top}
		}
	}
	// MonitorFromPoint's POINT is passed by value; use MonitorFromRect to
	// avoid the different x86/x64 calling conventions for the packed POINT.
	r := rect{pt.X, pt.Y, pt.X + 1, pt.Y + 1}
	mon := call(user32, "MonitorFromRect", ptr(&r), 2)
	work := monitorWork(mon)
	dpi := dpiForMonitor(mon, t.dpi)
	t.menuState = t.buildMenuState(dpi)
	w, h := t.menuState.width, t.menuState.height
	x, y := trayMenuPosition(pt.X, pt.Y, w, h, work.Left, work.Top, work.Right, work.Bottom, 4*dpi/96)

	inst := call(kernel, "GetModuleHandleW", 0)
	hwnd := call(user32, "CreateWindowExW",
		uintptr(0x00000088), // WS_EX_TOPMOST | WS_EX_TOOLWINDOW
		ptr(utf16("DeskPingTrayMenu")),
		ptr(utf16("")),
		uintptr(wsPopup),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		t.root, 0, inst, 0,
	)
	if hwnd == 0 {
		t.menuState = trayMenuState{}
		return
	}
	t.menuState.fonts = [3]uintptr{makeFont(dpi, 9, 400), makeFont(dpi, 9, 600), makeFont(dpi, 8, 400)}
	t.menuWnd = hwnd
	applyWindowChrome(hwnd, 0, 0)
	call(user32, "ShowWindow", hwnd, 5) // SW_SHOW
	call(user32, "SetForegroundWindow", hwnd)
	call(user32, "SetFocus", hwnd)
}

func (t *tray) paintMenu(hwnd uintptr) {
	paintBuffered(hwnd, func(dc uintptr, _, _ int32) {
		p := func(n int32) int32 { return n * t.menuState.dpi / 96 }
		w, h := t.menuState.width, t.menuState.height
		headerH := t.menuState.headerH

		fillGradient(dc, rect{0, 0, w, h}, clrCard, clrCardBot, false)
		oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 5))
		oldPen := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 19))
		call(gdi, "SetDCPenColor", dc, clrBorder)
		call(gdi, "Rectangle", dc, 0, 0, int(w), int(h))
		call(gdi, "SelectObject", dc, oldPen)
		call(gdi, "SelectObject", dc, oldBrush)

		fillGradient(dc, rect{1, 1, w - 1, headerH}, clrCardAlt, clrCard, false)
		drawFeatheredDivider(dc, 1, headerH-1, w-1, clrDivider, clrHeaderGlow)

		dotColor := clrWarnBar
		if strings.HasPrefix(t.status, "已连接 ") {
			dotColor = clrSuccessBar
		}
		call(user32, "DrawIconEx", dc, p(12), p(8), t.smallIcon, p(22), p(22), 0, 0, 3)
		call(gdi, "SetBkMode", dc, 1)
		const singleVC = 0x20 | 0x04 | 0x8000
		call(gdi, "SelectObject", dc, t.menuState.fonts[1])
		draw(dc, "DeskPing", rect{p(42), p(6), w - p(76), p(32)}, clrText, singleVC)
		status := "离线"
		if strings.HasPrefix(t.status, "已连接 ") {
			status = "在线"
		}
		drawCircle(dc, w-p(59), p(19), p(3), dotColor)
		call(gdi, "SelectObject", dc, t.menuState.fonts[2])
		draw(dc, status, rect{w - p(49), p(6), w - p(10), p(32)}, dotColor, singleVC)
		verText := "v" + normalizeUpgradeVersion(agentVersion)
		draw(dc, verText, rect{p(12), p(34), w - p(10), p(52)}, clrMuted, singleVC)

		for i, item := range t.menuState.items {
			if item.separator {
				mid := (item.top + item.bottom) / 2
				fill(dc, rect{p(10), mid, w - p(10), mid + 1}, clrBorder)
				continue
			}
			hovered := i == t.menuState.hover
			textColor := clrText
			if item.danger {
				textColor = clrDanger
			}
			if hovered {
				if item.danger {
					drawRoundedBox(dc, rect{p(6), item.top + p(1), w - p(6), item.bottom - p(1)}, p(6), clrDangerBg, clrDangerBar)
					textColor = clrDanger
				} else {
					drawGradientRoundedBox(dc, rect{p(6), item.top + p(1), w - p(6), item.bottom - p(1)}, p(6), clrSelBg, clrSelBg2, clrSelBorder, true)
					textColor = clrText
				}
			}
			call(gdi, "SelectObject", dc, t.menuState.fonts[0])
			drawMenuGlyph(dc, item.id, p(14), (item.top+item.bottom-p(14))/2, p(14), textColor)
			draw(dc, item.label, rect{p(42), item.top, w - p(48), item.bottom}, textColor, singleVC)
			if item.checked {
				call(gdi, "SelectObject", dc, t.menuState.fonts[1])
				draw(dc, "✓", rect{w - p(34), item.top, w - p(12), item.bottom}, clrAccent, singleVC|2)
			} else if item.badge != "" {
				bw := p(24)
				if len(item.badge) > 2 {
					bw = p(30)
				}
				bh := p(18)
				by := item.top + (item.bottom-item.top-bh)/2
				bx := w - p(12) - bw
				drawRoundedBox(dc, rect{bx, by, bx + bw, by + bh}, p(8), clrPillBg, clrPillBg)
				call(gdi, "SelectObject", dc, t.menuState.fonts[2])
				draw(dc, item.badge, rect{bx, by, bx + bw, by + bh}, clrPillFg, 0x20|0x04|0x01)
			}
		}
	})
}

func (t *tray) menuProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case wmPaint:
		t.paintMenu(hwnd)
		return 0
	case 0x0200: // WM_MOUSEMOVE
		t.menuState.keyboard = false
		if !t.menuState.tracking {
			tme := trackMouseEvent{
				Size:   uint32(unsafe.Sizeof(trackMouseEvent{})),
				Flags:  2, // TME_LEAVE
				Window: hwnd,
			}
			if call(user32, "TrackMouseEvent", ptr(&tme)) != 0 {
				t.menuState.tracking = true
			}
		}
		y := int32(int16((l >> 16) & 0xffff))
		if next := menuHit(t.menuState.items, y); next != t.menuState.hover {
			t.menuState.hover = next
			call(user32, "InvalidateRect", hwnd, 0, 0)
		}
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		t.menuState.tracking = false
		if !t.menuState.keyboard && t.menuState.hover != -1 {
			t.menuState.hover = -1
			call(user32, "InvalidateRect", hwnd, 0, 0)
		}
		return 0
	case wmLButtonUp:
		y := int32(int16((l >> 16) & 0xffff))
		idx := menuHit(t.menuState.items, y)
		t.chooseMenu(hwnd, idx)
		return 0
	case 0x0006: // WM_ACTIVATE
		if w&0xffff == 0 {
			call(user32, "DestroyWindow", hwnd)
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		switch w {
		case 0x1B: // Escape
			call(user32, "DestroyWindow", hwnd)
			t.returnTrayFocus()
		case 0x26, 0x28: // Up, Down
			dir := 1
			if w == 0x26 {
				dir = -1
			}
			t.menuState.keyboard = true
			t.menuState.hover = menuNext(t.menuState.items, t.menuState.hover, dir)
			call(user32, "InvalidateRect", hwnd, 0, 0)
		case 0x0D, 0x20: // Enter, Space
			if t.menuState.hover >= 0 {
				t.chooseMenu(hwnd, t.menuState.hover)
			}
		}
		return 0
	case wmDestroy:
		if t.menuWnd == hwnd {
			t.menuWnd = 0
			for _, f := range t.menuState.fonts {
				deleteUIFont(f)
			}
			t.menuState = trayMenuState{}
		}
		return 0
	}
	return call(user32, "DefWindowProcW", hwnd, msg, w, l)
}

// NIM_SETFOCUS returns keyboard navigation to the notification area.
func (t *tray) returnTrayFocus() {
	call(shell, "Shell_NotifyIconW", 3, ptr(&t.icon))
}
func (t *tray) chooseMenu(hwnd uintptr, idx int) {
	chosen := 0
	if idx >= 0 && idx < len(t.menuState.items) {
		chosen = t.menuState.items[idx].id
	}
	call(user32, "DestroyWindow", hwnd)
	switch {
	case chosen == 0:
		t.returnTrayFocus()
	case chosen == 1 && !t.noAutostart:
		defer t.returnTrayFocus()
		if err := t.setAutostart(!t.autostart()); err != nil {
			t.setStatus("无法更新自启动")
		}
	case chosen == 3:
		showLicenses(t.root)
	case chosen == 2:
		call(user32, "PostMessageW", t.root, wmClose, 0, 0)
	case chosen == 4:
		t.showCenter()
	case chosen == 5:
		t.showSettings()
	}

}

// Small native line icons share one stroke weight and scale with window DPI.
func drawMenuGlyph(dc uintptr, id int, x, y, sz int32, color uintptr) {
	pen := call(gdi, "CreatePen", 0, max(1, sz/9), color)
	if pen == 0 {
		return
	}
	old := call(gdi, "SelectObject", dc, pen)
	defer call(gdi, "DeleteObject", pen)
	defer call(gdi, "SelectObject", dc, old)
	path := func(points ...int32) {
		call(gdi, "MoveToEx", dc, x+points[0]*sz/16, y+points[1]*sz/16, 0)
		for i := 2; i < len(points); i += 2 {
			call(gdi, "LineTo", dc, x+points[i]*sz/16, y+points[i+1]*sz/16)
		}
	}
	switch id {
	case 4: // bell
		path(2, 12, 4, 10, 4, 6, 6, 3, 10, 3, 12, 6, 12, 10, 14, 12, 2, 12)
		path(6, 15, 10, 15)
	case 5: // sliders
		path(1, 3, 15, 3)
		path(5, 1, 5, 5)
		path(1, 8, 15, 8)
		path(11, 6, 11, 10)
		path(1, 13, 15, 13)
		path(6, 11, 6, 15)
	case 1:
		path(2, 8, 6, 12, 14, 3)
	case 3: // link
		path(8, 3, 5, 3, 1, 7, 1, 10, 4, 13, 8, 11)
		path(8, 5, 12, 3, 15, 6, 15, 9, 11, 13, 8, 13)
		path(5, 11, 11, 5)
	case 2: // power
		path(8, 1, 8, 8)
		path(4, 3, 1, 6, 1, 11, 4, 14, 12, 14, 15, 11, 15, 6, 12, 3)
	case 7: // external link
		path(3, 13, 13, 3)
		path(6, 3, 13, 3, 13, 10)
	case 6: // pin
		path(5, 1, 11, 1, 10, 6, 13, 10, 3, 10, 6, 6, 5, 1)
		path(8, 10, 8, 15)
	}
}
