package main

import (
	"fmt"
	"strings"
	"unsafe"
)

type menuEntry struct {
	id        int
	label     string
	badge     string
	checked   bool
	danger    bool
	separator bool
	top       int32
	bottom    int32
}

type trayMenuState struct {
	items    []menuEntry
	hover    int
	tracking bool
	width    int32
	height   int32
	headerH  int32
}

type trackMouseEvent struct {
	Size      uint32
	Flags     uint32
	Window    uintptr
	HoverTime uint32
}

func (t *tray) buildMenuState() trayMenuState {
	p := t.px
	w := p(256)
	headerH := p(36)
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
	}
}

func (t *tray) menu() {
	if t.menuWnd != 0 {
		call(user32, "DestroyWindow", t.menuWnd)
		t.menuWnd = 0
	}
	t.menuState = t.buildMenuState()
	var pt point
	call(user32, "GetCursorPos", ptr(&pt))
	var work rect
	if call(user32, "SystemParametersInfoW", 48, 0, ptr(&work), 0) == 0 {
		work.Right = int32(call(user32, "GetSystemMetrics", 0))
		work.Bottom = int32(call(user32, "GetSystemMetrics", 1))
	}
	w, h := t.menuState.width, t.menuState.height
	x := pt.X
	if x+w > work.Right-4 {
		x = pt.X - w
	}
	x = max(work.Left+4, min(x, work.Right-w-4))
	y := pt.Y - h
	if y < work.Top+4 {
		y = pt.Y
	}
	y = max(work.Top+4, min(y, work.Bottom-h-4))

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
		return
	}
	t.menuWnd = hwnd
	applyWindowChrome(hwnd, 0, 0)
	call(user32, "ShowWindow", hwnd, 5) // SW_SHOW
	call(user32, "SetForegroundWindow", hwnd)
	call(user32, "SetFocus", hwnd)
}

func (t *tray) menuHit(y int32) int {
	for i, item := range t.menuState.items {
		if !item.separator && y >= item.top && y < item.bottom {
			return i
		}
	}
	return -1
}

func (t *tray) paintMenu(hwnd uintptr) {
	paintBuffered(hwnd, func(dc uintptr, _, _ int32) {
		p := t.px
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
		drawCircle(dc, p(16), headerH/2, p(4), dotColor)

		call(gdi, "SetBkMode", dc, 1)
		const singleVC = 0x20 | 0x04 | 0x8000 // DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS
		verText := "v" + normalizeUpgradeVersion(agentVersion)
		verW := p(104)
		call(gdi, "SelectObject", dc, t.fontSmall)
		draw(dc, t.status, rect{p(27), 0, w - verW - p(8), headerH - 1}, clrText, singleVC)
		draw(dc, verText, rect{w - verW - p(8), 0, w - p(10), headerH - 1}, clrMuted, singleVC|2)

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
			call(gdi, "SelectObject", dc, t.fontBody)
			draw(dc, item.label, rect{p(14), item.top, w - p(48), item.bottom}, textColor, singleVC)
			if item.checked {
				call(gdi, "SelectObject", dc, t.fontBold)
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
				call(gdi, "SelectObject", dc, t.fontSmall)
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
		if next := t.menuHit(y); next != t.menuState.hover {
			t.menuState.hover = next
			call(user32, "InvalidateRect", hwnd, 0, 0)
		}
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		t.menuState.tracking = false
		if t.menuState.hover != -1 {
			t.menuState.hover = -1
			call(user32, "InvalidateRect", hwnd, 0, 0)
		}
		return 0
	case wmLButtonUp:
		y := int32(int16((l >> 16) & 0xffff))
		idx := t.menuHit(y)
		chosen := 0
		if idx >= 0 {
			chosen = t.menuState.items[idx].id
		}
		call(user32, "DestroyWindow", hwnd)
		switch {
		case chosen == 1 && !t.noAutostart:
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
		return 0
	case 0x0006: // WM_ACTIVATE
		if w&0xffff == 0 {
			call(user32, "DestroyWindow", hwnd)
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if w == 0x1B {
			call(user32, "DestroyWindow", hwnd)
		}
		return 0
	case wmDestroy:
		if t.menuWnd == hwnd {
			t.menuWnd = 0
			t.menuState = trayMenuState{}
		}
		return 0
	}
	return call(user32, "DefWindowProcW", hwnd, msg, w, l)
}
