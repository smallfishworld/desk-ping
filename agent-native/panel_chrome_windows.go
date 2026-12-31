package main

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

const titleHeight int32 = 40
const panelBaseCenterW int32 = 880
const panelBaseSettingsH int32 = 606

type panelControl struct {
	hwnd       uintptr
	x, y, w, h int32
	font       int
}
type panelMetrics struct {
	title    string
	dpi      int32
	controls []panelControl
	fonts    [4]uintptr
	rowFonts [2]uintptr
	scroll   int32
	hover    int
	ownFrame bool
}

var panels = map[uintptr]*panelMetrics{}

var monitorDLL = windows.NewLazySystemDLL("shcore.dll")

func dpiForWindow(hwnd uintptr, fallback int32) int32 {
	if n := call(user32, "GetDpiForWindow", hwnd); n >= 96 && n <= 480 {
		return int32(n)
	}
	mon := call(user32, "MonitorFromWindow", hwnd, 2)
	return dpiForMonitor(mon, fallback)
}
func dpiForMonitor(mon uintptr, fallback int32) int32 {
	var x, y uint32
	if mon != 0 && cachedProc(monitorDLL, "GetDpiForMonitor").Find() == nil && call(monitorDLL, "GetDpiForMonitor", mon, 0, ptr(&x), ptr(&y)) == 0 && x >= 96 && x <= 480 {
		return int32(x)
	}
	return fallback
}

type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}

func monitorWork(mon uintptr) rect {
	info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if mon != 0 && call(user32, "GetMonitorInfoW", mon, ptr(&info)) != 0 {
		return info.Work
	}
	var work rect
	if call(user32, "SystemParametersInfoW", 48, 0, ptr(&work), 0) == 0 {
		work.Right = int32(call(user32, "GetSystemMetrics", 0))
		work.Bottom = int32(call(user32, "GetSystemMetrics", 1))
	}
	return work
}
func (m *panelMetrics) px(n int32) int32 { return n * m.dpi / 96 }
func (m *panelMetrics) updateFonts(dpi int32) {
	if m.dpi == dpi && m.fonts[0] != 0 {
		return
	}
	old := m.fonts
	oldRows := m.rowFonts
	m.rowFonts = [2]uintptr{}
	m.dpi = dpi
	m.fonts = [4]uintptr{makeFont(dpi, 9, 400), makeFont(dpi, 9, 600), makeFont(dpi, 11, 700), makeFont(dpi, 8, 400)}
	if m.title == "DeskPing · 通知中心" {
		for _, f := range m.fonts {
			deleteUIFont(f)
		}
		m.fonts = [4]uintptr{makeFontFace(dpi, 10, 400, "Segoe UI"), makeFontFace(dpi, 10, 600, "Segoe UI"), makeFontFace(dpi, 14, 700, "Segoe UI"), makeFontFace(dpi, 9, 400, "Segoe UI")}
		if rowDPI := centerRowDPI(dpi); rowDPI < dpi {
			m.rowFonts = [2]uintptr{makeFontFace(rowDPI, 10, 400, "Segoe UI"), makeFontFace(rowDPI, 9, 400, "Segoe UI")}
		}
	}
	for _, c := range m.controls {
		send(c.hwnd, 0x30, int(m.fonts[c.font]), 1)
	}
	for _, f := range oldRows {
		deleteUIFont(f)
	}
	for _, f := range old {
		deleteUIFont(f)
	}
}
func deleteUIFont(f uintptr) {
	if f != 0 && f != call(gdi, "GetStockObject", 17) {
		call(gdi, "DeleteObject", f)
	}
}
func releasePanel(hwnd uintptr) {
	if m := panels[hwnd]; m != nil {
		delete(panels, hwnd)
		for _, f := range m.rowFonts {
			deleteUIFont(f)
		}
		for _, f := range m.fonts {
			deleteUIFont(f)
		}
	}
}
func (t *tray) usePanelMetrics(hwnd uintptr) func() {
	m := panels[hwnd]
	if m == nil {
		return func() {}
	}
	dpi, fonts := t.dpi, [4]uintptr{t.fontBody, t.fontBold, t.fontTitle, t.fontSmall}
	t.dpi = m.dpi
	t.fontBody, t.fontBold, t.fontTitle, t.fontSmall = m.fonts[0], m.fonts[1], m.fonts[2], m.fonts[3]
	return func() {
		t.dpi = dpi
		t.fontBody, t.fontBold, t.fontTitle, t.fontSmall = fonts[0], fonts[1], fonts[2], fonts[3]
	}
}
func (t *tray) layoutPanel(hwnd uintptr) {
	m := panels[hwnd]
	if m == nil || call(user32, "IsIconic", hwnd) != 0 {
		return
	}
	var cr rect
	call(user32, "GetClientRect", hwnd, ptr(&cr))
	w, h := cr.Right*96/m.dpi, cr.Bottom*96/m.dpi-titleHeight
	w = max(w, 1)
	h = max(h, 1)
	center := hwnd == t.center.hwnd
	maxScroll := int32(0)
	if !center {
		maxScroll = max(0, panelBaseSettingsH-h)
	}
	m.scroll = min(maxScroll, max(0, m.scroll))
	if !center {
		info := scrollInfo{Size: uint32(unsafe.Sizeof(scrollInfo{})), Mask: 7, Max: panelBaseSettingsH - 1, Page: uint32(h), Pos: m.scroll}
		call(user32, "SetScrollInfo", hwnd, 1, ptr(&info), 1)
	}
	for _, c := range m.controls {
		x, y, cw, ch := c.x, c.y, c.w, c.h
		if center {
			split := centerSplit(w)
			dx := split - 386
			if c.x >= 386 {
				x += dx
			}
			switch c.hwnd {
			case t.center.tabAll, t.center.tabUnread, t.center.tabAlert:
				cell := max(60, (split-62)/3)
				x = 29
				if c.hwnd == t.center.tabUnread {
					x += cell + 3
				}
				if c.hwnd == t.center.tabAlert {
					x += (cell + 3) * 2
				}
				cw = cell
			case t.center.search:
				cw = max(50, cw+dx)
			case t.center.markAllBtn:
				x = w - 256
			case t.center.clearBtn:
				x = w - 156
			case t.center.settingsBtn:
				x = w - 56
			case t.center.list:
				cw += dx
				ch = max(34, h-214)
			case t.center.body:
				cw = max(50, w-split-61)
				i := t.history.index(t.center.selected)
				ch = centerBodyLimit(h, i >= 0 && reportURL(t.history[i].Notice.URL) != "")
			case t.center.open:
				footer := centerFooterButtons(w)
				x, cw = footer.openLeft, footer.openWidth
				y = h - 80
			case t.center.readToggle, t.center.copyBtn:
				footer := centerFooterButtons(w)
				x, cw = footer.readLeft, footer.secondaryWidth
				if c.hwnd == t.center.copyBtn {
					x = footer.copyLeft
				}
				y = h - 80
			}
		} else {
			dx := w - 600
			switch c.hwnd {
			case t.options.host, t.options.port:
				host, port := settingsGatewayInputs(w)
				input := host
				if c.hwnd == t.options.port {
					input = port
				}
				x, cw = input.editLeft(), input.editWidth()
			case t.options.historyDays, t.options.duration, t.options.test:
				x += dx
			case t.options.result, t.options.sysNotify, t.options.sound:
				cw = max(60, cw+dx)
			case t.options.save, t.options.cancelBtn:
				x += dx
			}
		}
		// Position controls without painting intermediate layouts.
		flags := uint32(0x001c | 0x0040) // NOZORDER | NOREDRAW | NOACTIVATE | SHOWWINDOW
		if y < m.scroll || y+ch-m.scroll > h {
			flags = 0x001c | 0x0080 // HIDEWINDOW
		}
		call(user32, "SetWindowPos", c.hwnd, 0, m.px(x), m.px(y+titleHeight-m.scroll), m.px(cw), m.px(ch), flags)
	}
	if center && t.center.body != 0 {
		var r rect
		call(user32, "GetClientRect", t.center.body, ptr(&r))
		t.center.bodyHeight = t.fitCenterBody(m, r.Bottom)
		call(user32, "MoveWindow", t.center.body, m.px(centerSplit(w)+18), m.px(centerBodyTop+titleHeight), r.Right, t.center.bodyHeight, 0)
	}
	if center && t.center.list != 0 {
		send(t.center.list, 0x01a0, 0, int(centerRowHeight(m.dpi)))
	}
	call(user32, "RedrawWindow", hwnd, 0, 0, 0x00a1) // INVALIDATE | NOERASE | ALLCHILDREN
}

// Keep the native sizing frame, but prevent the system theme from drawing a bright edge.
func configurePanelPresentation(hwnd uintptr, m *panelMetrics, center bool) {
	if cachedProc(dwmapi, "DwmSetWindowAttribute").Find() != nil {
		return
	}
	disableTransitions := uint32(1)
	call(dwmapi, "DwmSetWindowAttribute", hwnd, 3, ptr(&disableTransitions), 4)
	if !center {
		return
	}
	border := uint32(clrHeader)
	if hrError(call(dwmapi, "DwmSetWindowAttribute", hwnd, 34, ptr(&border), 4)) == nil {
		return
	}
	// Windows 10 lacks DWMWA_BORDER_COLOR; draw only the non-client frame ourselves.
	enableOwnedPanelFrame(hwnd, m)
}

func enableOwnedPanelFrame(hwnd uintptr, m *panelMetrics) bool {
	policy := uint32(1) // DWMNCRP_DISABLED
	m.ownFrame = true
	if hrError(call(dwmapi, "DwmSetWindowAttribute", hwnd, 2, ptr(&policy), 4)) != nil {
		m.ownFrame = false
	}
	return m.ownFrame
}

func panelFrameRects(window, client rect, origin point) [4]rect {
	w, h := window.Right-window.Left, window.Bottom-window.Top
	x, y := origin.X-window.Left, origin.Y-window.Top
	left, top := max(0, min(x, w)), max(0, min(y, h))
	right, bottom := max(left, min(x+client.Right, w)), max(top, min(y+client.Bottom, h))
	return [4]rect{{0, 0, w, top}, {0, bottom, w, h}, {0, top, left, bottom}, {right, top, w, bottom}}
}

func paintPanelFrame(hwnd uintptr) bool {
	var window, client rect
	var origin point
	if call(user32, "IsIconic", hwnd) != 0 ||
		call(user32, "GetWindowRect", hwnd, ptr(&window)) == 0 ||
		call(user32, "GetClientRect", hwnd, ptr(&client)) == 0 ||
		call(user32, "ClientToScreen", hwnd, ptr(&origin)) == 0 {
		return false
	}
	dc := call(user32, "GetWindowDC", hwnd)
	if dc == 0 {
		return false
	}
	defer call(user32, "ReleaseDC", hwnd, dc)
	for _, r := range panelFrameRects(window, client, origin) {
		if r.Right > r.Left && r.Bottom > r.Top {
			fillFast(dc, r, clrHeader)
		}
	}
	return true
}

func (t *tray) paintChrome(dc, hwnd uintptr, w int32) {
	p := t.px
	m := panels[hwnd]
	fillFast(dc, rect{0, 0, w, p(titleHeight)}, clrHeader)
	fillFast(dc, rect{0, p(titleHeight) - 1, w, p(titleHeight)}, clrDivider)
	call(user32, "DrawIconEx", dc, p(16), p(8), t.smallIcon, p(24), p(24), 0, 0, 3)
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
	if hwnd == t.center.hwnd {
		draw(dc, "DeskPing", rect{p(50), 0, p(126), p(titleHeight)}, clrText, 0x0824)
		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
		draw(dc, "通知中心", rect{p(128), 0, w - p(150), p(titleHeight)}, clrMuted, 0x8824)
	} else {
		draw(dc, m.title, rect{p(50), 0, w - p(150), p(titleHeight)}, clrText, 0x8824)
	}
	if m.hover > 0 {
		r := rect{w - p(int32(m.hover)*44), 0, w - p(int32(m.hover-1)*44), p(titleHeight)}
		color := clrBtnTop
		if m.hover == 1 {
			color = clrDangerBg
		}
		fillFast(dc, r, color)
	}
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
	draw(dc, "×", rect{w - p(44), 0, w, p(titleHeight)}, clrText, 0x0825)
	if hwnd == t.center.hwnd {
		glyph := "□"
		if call(user32, "IsZoomed", hwnd) != 0 {
			glyph = "❐"
		}
		draw(dc, glyph, rect{w - p(88), 0, w - p(44), p(titleHeight)}, clrMuted, 0x0825)
		draw(dc, "−", rect{w - p(132), 0, w - p(88), p(titleHeight)}, clrMuted, 0x0825)
	} else {
		draw(dc, "−", rect{w - p(88), 0, w - p(44), p(titleHeight)}, clrMuted, 0x0825)
	}
}

type scrollInfo struct {
	Size, Mask uint32
	Min, Max   int32
	Page       uint32
	Pos, Track int32
}

func (t *tray) panelChromeMessage(hwnd, msg, w, l uintptr) (uintptr, bool) {
	m := panels[hwnd]
	if m == nil {
		return 0, false
	}
	var cr rect
	call(user32, "GetClientRect", hwnd, ptr(&cr))
	mouse := point{int32(int16(l & 65535)), int32(int16(l >> 16))}
	if hwnd == t.center.hwnd && (msg == 0x0201 || msg == 0x0200 || msg == 0x0202 || msg == 0x0215) {
		if msg != 0x0200 || t.center.scrollDrag != 0 {
			restore := t.usePanelMetrics(hwnd)
			handled := t.centerScrollMouse(msg, mouse)
			restore()
			if handled {
				return 0, true
			}
		}
	}
	hit := func(pt point) int {
		if pt.Y < 0 || pt.Y >= m.px(titleHeight) || pt.X >= cr.Right {
			return 0
		}
		n := int((cr.Right-1-pt.X)/m.px(44)) + 1
		maxn := 2
		if hwnd == t.center.hwnd {
			maxn = 3
		}
		if n <= maxn {
			return n
		}
		return 0
	}
	switch msg {
	case 0x0085: // WM_NCPAINT
		if m.ownFrame && paintPanelFrame(hwnd) {
			return 0, true
		}
	case 0x0086: // WM_NCACTIVATE
		if m.ownFrame {
			// Leave activation semantics to Windows without repainting its light frame.
			result := call(user32, "DefWindowProcW", hwnd, msg, w, ^uintptr(0))
			paintPanelFrame(hwnd)
			return result, true
		}
	case 0x0084: // WM_NCHITTEST
		def := call(user32, "DefWindowProcW", hwnd, msg, w, l)
		if def != 1 {
			return def, true
		}
		call(user32, "ScreenToClient", hwnd, ptr(&mouse))
		if mouse.Y >= 0 && mouse.Y < m.px(titleHeight) && hit(mouse) == 0 {
			return 2, true
		}
		return def, true
	case 0x0200: // WM_MOUSEMOVE
		next := hit(mouse)
		if m.hover != next {
			m.hover = next
			call(user32, "InvalidateRect", hwnd, 0, 0)
		}
		if next != 0 {
			te := trackMouseEvent{Size: uint32(unsafe.Sizeof(trackMouseEvent{})), Flags: 2, Window: hwnd}
			call(user32, "TrackMouseEvent", ptr(&te))
		}
	case 0x02A3:
		m.hover = 0
		call(user32, "InvalidateRect", hwnd, 0, 0)
	case wmLButtonUp:
		switch hit(mouse) {
		case 1:
			call(user32, "SendMessageW", hwnd, wmClose, 0, 0)
			return 0, true
		case 2:
			if hwnd == t.center.hwnd {
				if call(user32, "IsZoomed", hwnd) != 0 {
					call(user32, "ShowWindow", hwnd, 9)
				} else {
					call(user32, "ShowWindow", hwnd, 3)
				}
			} else {
				call(user32, "ShowWindow", hwnd, 6)
			}
			return 0, true
		case 3:
			call(user32, "ShowWindow", hwnd, 6)
			return 0, true
		}
	case 0x02E0: // WM_DPICHANGED
		next := int32(w & 65535)
		if next >= 96 && next <= 480 {
			m.updateFonts(next)
		}
		if l != 0 {
			r := *(*rect)(unsafe.Pointer(l))
			work := monitorWork(call(user32, "MonitorFromRect", ptr(&r), 2))
			ww, hh := min(r.Right-r.Left, work.Right-work.Left), min(r.Bottom-r.Top, work.Bottom-work.Top)
			call(user32, "SetWindowPos", hwnd, 0, min(max(r.Left, work.Left), work.Right-ww), min(max(r.Top, work.Top), work.Bottom-hh), ww, hh, 0x14)
		}
		t.layoutPanel(hwnd)
		return 0, true
	case 0x0024: // WM_GETMINMAXINFO
		if l != 0 && hwnd == t.center.hwnd {
			r := (*[5]point)(unsafe.Pointer(l))
			work := monitorWork(call(user32, "MonitorFromWindow", hwnd, 2))
			r[3] = point{min(m.px(700), work.Right-work.Left), min(m.px(480), work.Bottom-work.Top)}
			return 0, true
		}
	case 0x0005: // WM_SIZE
		if w != 1 { // SIZE_MINIMIZED has no usable client layout.
			t.layoutPanel(hwnd)
		}
		return 0, true
	case 0x0115: // WM_VSCROLL
		if hwnd == t.options.hwnd {
			switch w & 65535 {
			case 0:
				m.scroll -= 30
			case 1:
				m.scroll += 30
			case 2:
				m.scroll -= 150
			case 3:
				m.scroll += 150
			case 4, 5:
				m.scroll = int32(w >> 16)
			case 6:
				m.scroll = 0
			case 7:
				m.scroll = panelBaseSettingsH
			}
			t.layoutPanel(hwnd)
			return 0, true
		}
	case 0x020A: // WM_MOUSEWHEEL on a small settings window
		if hwnd == t.options.hwnd {
			m.scroll -= int32(int16(w>>16)) / 120 * 48
			t.layoutPanel(hwnd)
			return 0, true
		}
	}
	return 0, false
}

// Tab traverses the logical controls, scrolling hidden rows into view first.
func (t *tray) tabSettings(reverse bool) {
	m := panels[t.options.hwnd]
	if m == nil {
		return
	}
	s := &t.options
	order := []uintptr{s.host, s.port, s.test, s.duration, s.sysNotify, s.sound, s.historyDays, s.cancelBtn, s.save}
	focus := call(user32, "GetFocus")
	i := -1
	for j, h := range order {
		if h == focus {
			i = j
			break
		}
	}
	dir := 1
	if reverse {
		dir = -1
		if i == -1 {
			i = 0
		}
	}
	var cr rect
	call(user32, "GetClientRect", s.hwnd, ptr(&cr))
	h := cr.Bottom*96/m.dpi - titleHeight
	for j := 0; j < len(order); j++ {
		i = (i + dir + len(order)) % len(order)
		next := order[i]
		if next == 0 || call(user32, "IsWindowEnabled", next) == 0 {
			continue
		}
		for _, c := range m.controls {
			if c.hwnd != next {
				continue
			}
			if c.y < m.scroll {
				m.scroll = c.y
			}
			if c.y+c.h > h+m.scroll {
				m.scroll = c.y + c.h - h
			}
			t.layoutPanel(s.hwnd)
			call(user32, "SetFocus", next)
			return
		}
	}
}
