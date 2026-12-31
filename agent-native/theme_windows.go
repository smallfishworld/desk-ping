package main

import (
	"math"
	u16 "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	comctl  = windows.NewLazySystemDLL("comctl32.dll")
	dwmapi  = windows.NewLazySystemDLL("dwmapi.dll")
	uxtheme = windows.NewLazySystemDLL("uxtheme.dll")
)

type initCommonControlsEx struct {
	Size uint32
	ICC  uint32
}

var (
	// 提纯深炭蓝灰层级与高对比青绿强调色
	clrBg               = rgb(17, 22, 29)
	clrBgBot            = rgb(17, 22, 29)
	clrCard             = rgb(28, 35, 46)
	clrCardBot          = rgb(28, 35, 46)
	clrCardAlt          = rgb(28, 35, 46)
	clrCardAltBot       = rgb(28, 35, 46)
	clrBorder           = rgb(47, 59, 77)
	clrHeader           = rgb(22, 28, 37)
	clrHeaderBot        = rgb(22, 28, 37)
	clrHeaderGlow       = rgb(47, 59, 77)
	clrHeaderFg         = rgb(241, 245, 249)
	clrHeaderMu         = rgb(148, 163, 184)
	clrText             = rgb(241, 245, 249)
	clrTextSub          = rgb(203, 213, 225)
	clrMuted            = rgb(148, 163, 184)
	clrAccent           = rgb(20, 184, 166)
	clrAccentTop        = rgb(20, 184, 166)
	clrAccentEnd        = rgb(20, 184, 166)
	clrAccentPrs        = rgb(15, 118, 110)
	clrDotUnread        = rgb(45, 212, 191)
	clrListUnread       = rgb(251, 113, 133)
	clrCardActionBg     = rgb(24, 58, 62)
	clrCardActionBorder = rgb(45, 128, 126)
	clrCardActionText   = rgb(94, 234, 212)
	clrPillBg           = rgb(22, 54, 62)
	clrPillFg           = rgb(94, 234, 212)
	clrSuccess          = rgb(52, 211, 153)
	clrSuccessBg        = rgb(20, 56, 46)
	clrSuccessBar       = rgb(52, 211, 153)
	clrWarning          = rgb(251, 191, 36)
	clrWarnBg           = rgb(61, 46, 22)
	clrWarnBar          = rgb(251, 191, 36)
	clrDanger           = rgb(248, 113, 113)
	clrDangerBg         = rgb(66, 30, 36)
	clrDangerBar        = rgb(248, 113, 113)
	clrInfoFg           = rgb(96, 165, 250)
	clrInfoBg           = rgb(26, 45, 71)
	clrInfoBar          = rgb(59, 130, 246)
	clrTrackBg          = rgb(18, 24, 32)
	clrInputBg          = rgb(18, 24, 32)
	clrInputBdr         = rgb(47, 59, 77)
	clrSelBg            = rgb(33, 49, 66)
	clrSelBg2           = rgb(33, 49, 66)
	clrSelBorder        = rgb(45, 212, 191)
	clrDivider          = rgb(47, 59, 77)
	clrRowBg            = rgb(24, 31, 41)
	clrRowBorder        = rgb(47, 59, 77)
	clrBtnTop           = rgb(36, 45, 59)
	clrBtnBot           = rgb(36, 45, 59)
	clrBtnBorder        = rgb(63, 78, 100)
	clrTabActTop        = rgb(24, 58, 66)
	clrTabActBot        = rgb(24, 58, 66)
	clrTabActBdr        = rgb(24, 58, 66)
	clrTabActFg         = rgb(94, 234, 212)
	clrDisabledBg       = rgb(30, 38, 49)
	clrDisabledFg       = rgb(100, 116, 139)
	clrNeutralBg        = rgb(36, 45, 59)
	clrNeutralFg        = rgb(186, 198, 214)
)

func initVisualStyles() {
	ic := initCommonControlsEx{Size: 8, ICC: 0x40FF}
	call(comctl, "InitCommonControlsEx", ptr(&ic))
}

func loadAppIcons(inst uintptr, dpi int32) (uintptr, uintptr) {
	bigW := int(call(user32, "GetSystemMetrics", 11))
	bigH := int(call(user32, "GetSystemMetrics", 12))
	if bigW <= 0 || bigH <= 0 {
		bigW, bigH = int(dpi*32/96), int(dpi*32/96)
	}
	smW := int(call(user32, "GetSystemMetrics", 49))
	smH := int(call(user32, "GetSystemMetrics", 50))
	if smW <= 0 || smH <= 0 {
		smW, smH = int(dpi*16/96), int(dpi*16/96)
	}
	const lrShared = 0x8000
	big := call(user32, "LoadImageW", inst, uintptr(1), 1, bigW, bigH, lrShared)
	small := call(user32, "LoadImageW", inst, uintptr(1), 1, smW, smH, lrShared)
	if big == 0 {
		big = call(user32, "LoadIconW", 0, 32516)
	}
	if small == 0 {
		small = big
	}
	return big, small
}

func applyDarkCheckboxTheme(hwnd uintptr) {
	if hwnd != 0 {
		// Disable light visual-style text override so WM_CTLCOLORSTATIC renders crisp light text on dark cards.
		call(uxtheme, "SetWindowTheme", hwnd, ptr(utf16("")), ptr(utf16("")))
	}
}

func applyWindowChrome(hwnd, bigIcon, smallIcon uintptr) {
	applyWindowChromeTheme(hwnd, bigIcon, smallIcon, true)
}

func disableWindowTransitions(hwnd uintptr) {
	if hwnd == 0 || cachedProc(dwmapi, "DwmSetWindowAttribute").Find() != nil {
		return
	}
	disable := uint32(1)
	call(dwmapi, "DwmSetWindowAttribute", hwnd, 3, ptr(&disable), 4) // DWMWA_TRANSITIONS_FORCEDISABLED
}

func setWindowBorderColor(hwnd, color uintptr) bool {
	if hwnd == 0 || cachedProc(dwmapi, "DwmSetWindowAttribute").Find() != nil {
		return false
	}
	border := uint32(color)
	return hrError(call(dwmapi, "DwmSetWindowAttribute", hwnd, 34, ptr(&border), 4)) == nil // DWMWA_BORDER_COLOR
}

// Cloak hidden/iconic windows until their first complete frame (including children) is painted and flushed to DWM.
func presentWindow(hwnd uintptr, showCmd int, activate bool) {
	if hwnd == 0 {
		return
	}
	hiddenOrIconic := call(user32, "IsWindowVisible", hwnd) == 0 || call(user32, "IsIconic", hwnd) != 0
	if !hiddenOrIconic {
		if activate {
			call(user32, "SetForegroundWindow", hwnd)
		}
		return
	}
	cloaked := false
	if cachedProc(dwmapi, "DwmSetWindowAttribute").Find() == nil {
		on := uint32(1)
		if hrError(call(dwmapi, "DwmSetWindowAttribute", hwnd, 13, ptr(&on), 4)) == nil { // DWMWA_CLOAK
			cloaked = true
			defer func() {
				off := uint32(0)
				call(dwmapi, "DwmSetWindowAttribute", hwnd, 13, ptr(&off), 4)
			}()
		}
	}
	if showCmd != 0 {
		call(user32, "ShowWindow", hwnd, showCmd)
	}
	if activate {
		call(user32, "SetForegroundWindow", hwnd)
	}
	call(user32, "RedrawWindow", hwnd, 0, 0, 0x0585) // RDW_INVALIDATE | RDW_ERASE | RDW_ALLCHILDREN | RDW_UPDATENOW | RDW_FRAME
	call(gdi, "GdiFlush")
	if cloaked && cachedProc(dwmapi, "DwmIsCompositionEnabled").Find() == nil && cachedProc(dwmapi, "DwmFlush").Find() == nil {
		var enabled int32
		if hrError(call(dwmapi, "DwmIsCompositionEnabled", ptr(&enabled))) == nil && enabled != 0 {
			call(dwmapi, "DwmFlush")
		}
	}
}

func applyWindowChromeTheme(hwnd, bigIcon, smallIcon uintptr, darkTitlebar bool) {
	if hwnd == 0 {
		return
	}
	if bigIcon != 0 {
		call(user32, "SendMessageW", hwnd, 0x0080, 1, bigIcon)
	}
	if smallIcon != 0 {
		call(user32, "SendMessageW", hwnd, 0x0080, 0, smallIcon)
	}
	// Best-effort titlebar theme, rounded corners, and disabled transitions on Windows 10/11.
	var dark uint32
	if darkTitlebar {
		dark = 1
	}
	call(dwmapi, "DwmSetWindowAttribute", hwnd, 20, ptr(&dark), 4)
	pref := uint32(2)
	call(dwmapi, "DwmSetWindowAttribute", hwnd, 33, ptr(&pref), 4)
	disableWindowTransitions(hwnd)
}

func makeFont(dpi int32, pt int, weight int) uintptr {
	return makeFontHalfPt(dpi, pt*2, weight, "Microsoft YaHei UI")
}

func makeFontFace(dpi int32, pt, weight int, face string) uintptr {
	return makeFontHalfPt(dpi, pt*2, weight, face)
}

func makeFontHalfPt(dpi int32, halfPt, weight int, face string) uintptr {
	height := -(halfPt*int(dpi) + 72) / 144
	f := call(gdi, "CreateFontW",
		height, 0, 0, 0, weight,
		0, 0, 0, 1, 0, 0, 5, 0, ptr(utf16(face)),
	)
	if f == 0 {
		return call(gdi, "GetStockObject", 17)
	}
	return f
}

// Unified font scale across notification center, settings, popup cards, and tray menu.
// [0] Body 9.5pt, [1] Bold 9.5pt, [2] Title 13pt, [3] Small 8.5pt.
func makeUIFontSet(dpi int32) [4]uintptr {
	return [4]uintptr{
		makeFontHalfPt(dpi, 19, 400, "Microsoft YaHei UI"),
		makeFontHalfPt(dpi, 19, 600, "Microsoft YaHei UI"),
		makeFontHalfPt(dpi, 26, 700, "Microsoft YaHei UI"),
		makeFontHalfPt(dpi, 17, 400, "Microsoft YaHei UI"),
	}
}

func fillFast(dc uintptr, area rect, color uintptr) {
	if d2dFrameDC == dc {
		d2dFillRect(dc, area, color)
		return
	}
	oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 18)) // DC_BRUSH
	call(gdi, "SetDCBrushColor", dc, color)
	call(user32, "FillRect", dc, ptr(&area), call(gdi, "GetStockObject", 18))
	call(gdi, "SelectObject", dc, oldBrush)
}

// drawRadiusBox treats radius as a true corner radius (not arc diameter).
func drawRadiusBox(dc uintptr, r rect, radius int32, fillColor, borderColor uintptr) {
	d2dFillRoundedBox(dc, r, radius, fillColor, borderColor)
}

func drawRoundedBox(dc uintptr, r rect, diameter int32, fillColor, borderColor uintptr) {
	d2dFillRoundedBox(dc, r, max(0, diameter/2), fillColor, borderColor)
}

func drawCircle(dc uintptr, cx, cy, r int32, fillColor uintptr) {
	drawFilledEllipse(dc, rect{cx - r, cy - r, cx + r, cy + r}, fillColor)
}

func drawFilledEllipse(dc uintptr, r rect, fillColor uintptr) {
	d2dFillEllipse(dc, r, fillColor)
}

type paintBuffer struct {
	dc, bmp, original uintptr
	w, h              int32
}

var paintBuffers = map[uintptr]paintBuffer{}

func releasePaintBuffer(hwnd uintptr) {
	b, ok := paintBuffers[hwnd]
	if !ok {
		return
	}
	delete(paintBuffers, hwnd)
	call(gdi, "SelectObject", b.dc, b.original)
	call(gdi, "DeleteObject", b.bmp)
	call(gdi, "DeleteDC", b.dc)
}
func paintBuffered(hwnd uintptr, drawFn func(dc uintptr, w, h int32)) {
	paintBufferedRegion(hwnd, func(dc uintptr, w, h int32, _ rect, _ bool) { drawFn(dc, w, h) })
}
func paintBufferedRegion(hwnd uintptr, drawFn func(dc uintptr, w, h int32, dirty rect, fresh bool)) {
	var ps paintStruct
	dc := call(user32, "BeginPaint", hwnd, ptr(&ps))
	if dc == 0 {
		return
	}
	defer call(user32, "EndPaint", hwnd, ptr(&ps))
	var cr rect
	call(user32, "GetClientRect", hwnd, ptr(&cr))
	w, h := cr.Right, cr.Bottom
	if w <= 0 || h <= 0 {
		return
	}
	b := paintBuffers[hwnd]
	fresh := b.dc == 0 || b.w != w || b.h != h
	if fresh {
		releasePaintBuffer(hwnd)
		b = paintBuffer{w: w, h: h, dc: call(gdi, "CreateCompatibleDC", dc)}
		if b.dc != 0 {
			b.bmp = call(gdi, "CreateCompatibleBitmap", dc, w, h)
		}
		if b.bmp != 0 {
			b.original = call(gdi, "SelectObject", b.dc, b.bmp)
			paintBuffers[hwnd] = b
		} else {
			if b.dc != 0 {
				call(gdi, "DeleteDC", b.dc)
			}
			b.dc = 0
		}
	}
	if b.dc == 0 {
		drawFn(dc, w, h, ps.Paint, true)
		return
	}
	saved := call(gdi, "SaveDC", b.dc)
	if saved == 0 {
		releasePaintBuffer(hwnd)
		drawFn(dc, w, h, ps.Paint, true)
		return
	}
	call(gdi, "SetBkMode", b.dc, 1)
	drawFn(b.dc, w, h, ps.Paint, fresh)
	if saved != 0 {
		call(gdi, "RestoreDC", b.dc, saved)
	}
	r := ps.Paint
	call(gdi, "BitBlt", dc, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, b.dc, r.Left, r.Top, 0x00CC0020)
}

func drawBufferedItem(hwnd, targetDC uintptr, r rect, drawFn func(dc uintptr, w, h int32)) {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if targetDC == 0 || w <= 0 || h <= 0 {
		return
	}
	var memDC, bmp, original uintptr
	cached := false
	if hwnd != 0 {
		b := paintBuffers[hwnd]
		if b.dc == 0 || b.w != w || b.h != h {
			releasePaintBuffer(hwnd)
			b = paintBuffer{w: w, h: h, dc: call(gdi, "CreateCompatibleDC", targetDC)}
			if b.dc != 0 {
				b.bmp = call(gdi, "CreateCompatibleBitmap", targetDC, w, h)
			}
			if b.bmp != 0 {
				b.original = call(gdi, "SelectObject", b.dc, b.bmp)
				paintBuffers[hwnd] = b
			} else if b.dc != 0 {
				call(gdi, "DeleteDC", b.dc)
				b.dc = 0
			}
		}
		if b.dc != 0 {
			memDC = b.dc
			cached = true
		}
	} else {
		memDC = call(gdi, "CreateCompatibleDC", targetDC)
		if memDC != 0 {
			bmp = call(gdi, "CreateCompatibleBitmap", targetDC, w, h)
			if bmp != 0 {
				original = call(gdi, "SelectObject", memDC, bmp)
			} else {
				call(gdi, "DeleteDC", memDC)
				memDC = 0
			}
		}
	}
	drawDirect := func() {
		savedTarget := call(gdi, "SaveDC", targetDC)
		if savedTarget == 0 {
			return
		}
		defer call(gdi, "RestoreDC", targetDC, savedTarget)
		call(gdi, "IntersectClipRect", targetDC, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
		call(gdi, "OffsetViewportOrgEx", targetDC, int(r.Left), int(r.Top), 0)
		call(gdi, "SetBkMode", targetDC, 1)
		drawFn(targetDC, w, h)
	}
	if memDC == 0 {
		drawDirect()
		return
	}
	if !cached {
		defer func() {
			call(gdi, "SelectObject", memDC, original)
			call(gdi, "DeleteObject", bmp)
			call(gdi, "DeleteDC", memDC)
		}()
	}
	saved := call(gdi, "SaveDC", memDC)
	if saved == 0 {
		if cached {
			releasePaintBuffer(hwnd)
		}
		drawDirect()
		return
	}
	call(gdi, "SetBkMode", memDC, 1)
	drawFn(memDC, w, h)
	call(gdi, "RestoreDC", memDC, saved)
	call(gdi, "BitBlt", targetDC, r.Left, r.Top, w, h, memDC, 0, 0, 0x00CC0020)
}

func floatArg(v float32) uintptr { return uintptr(math.Float32bits(v)) }

func copyUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	for i := range dst {
		dst[i] = 0
	}
	clean := u16.Encode([]rune(s))
	n := len(dst) - 1
	if len(clean) < n {
		n = len(clean)
	}
	// Avoid splitting a UTF-16 surrogate pair at the truncation boundary.
	if n > 0 && clean[n-1] >= 0xD800 && clean[n-1] <= 0xDBFF {
		n--
	}
	copy(dst[:n], clean[:n])
}

func measureTextWidth(dc, font uintptr, text string) int32 {
	if text == "" {
		return 0
	}
	if font == 0 {
		font = call(gdi, "GetStockObject", 17)
	}
	old := call(gdi, "SelectObject", dc, font)
	defer call(gdi, "SelectObject", dc, old)
	w, _, ok := measureDirectWriteText(dc, text, 10000, true)
	if !ok {
		return 0
	}
	return w
}

func copyTextToClipboard(hwnd uintptr, text string) bool {
	encoded := u16.Encode([]rune(text))
	encoded = append(encoded, 0)
	byteLen := len(encoded) * 2
	hMem := call(kernel, "GlobalAlloc", 0x0002, byteLen) // GMEM_MOVEABLE
	if hMem == 0 {
		return false
	}
	locked := call(kernel, "GlobalLock", hMem)
	if locked == 0 {
		call(kernel, "GlobalFree", hMem)
		return false
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(locked)), len(encoded))
	copy(dst, encoded)
	call(kernel, "GlobalUnlock", hMem)
	if call(user32, "OpenClipboard", hwnd) == 0 {
		call(kernel, "GlobalFree", hMem)
		return false
	}
	call(user32, "EmptyClipboard")
	ok := call(user32, "SetClipboardData", 13, hMem) != 0 // CF_UNICODETEXT
	call(user32, "CloseClipboard")
	if !ok {
		call(kernel, "GlobalFree", hMem)
	}
	return ok
}
