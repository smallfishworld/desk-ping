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
	msimg32 = windows.NewLazySystemDLL("msimg32.dll")
	uxtheme = windows.NewLazySystemDLL("uxtheme.dll")
)

type initCommonControlsEx struct {
	Size uint32
	ICC  uint32
}

type triVertex struct {
	X, Y                    int32
	Red, Green, Blue, Alpha uint16
}

type gradientRect struct {
	UpperLeft, LowerRight uint32
}

var (
	// 深蓝灰界面与低饱和青绿强调色
	clrBg               = rgb(15, 24, 32)
	clrBgBot            = rgb(15, 24, 32)
	clrCard             = rgb(23, 33, 44)
	clrCardBot          = rgb(23, 33, 44)
	clrCardAlt          = rgb(23, 33, 44)
	clrCardAltBot       = rgb(23, 33, 44)
	clrBorder           = rgb(42, 56, 70)
	clrHeader           = rgb(20, 29, 39)
	clrHeaderBot        = rgb(20, 29, 39)
	clrHeaderGlow       = rgb(42, 56, 70)
	clrHeaderFg         = rgb(231, 238, 245)
	clrHeaderMu         = rgb(155, 174, 191)
	clrText             = rgb(231, 238, 245)
	clrTextSub          = rgb(197, 210, 223)
	clrMuted            = rgb(155, 174, 191)
	clrAccent           = rgb(40, 110, 102)
	clrAccentTop        = rgb(34, 94, 87)
	clrAccentEnd        = rgb(34, 94, 87)
	clrAccentPrs        = rgb(30, 75, 72)
	clrDotUnread        = rgb(106, 214, 196)
	clrListUnread       = rgb(255, 98, 109)
	clrCardActionBg     = rgb(40, 70, 69)
	clrCardActionBorder = rgb(60, 97, 94)
	clrCardActionText   = rgb(135, 223, 206)
	clrPillBg           = rgb(35, 59, 67)
	clrPillFg           = rgb(106, 214, 196)
	clrSuccess          = rgb(104, 213, 173)
	clrSuccessBg        = rgb(32, 58, 52)
	clrSuccessBar       = rgb(104, 213, 173)
	clrWarning          = rgb(231, 180, 123)
	clrWarnBg           = rgb(58, 48, 38)
	clrWarnBar          = rgb(231, 180, 123)
	clrDanger           = rgb(239, 143, 145)
	clrDangerBg         = rgb(59, 41, 46)
	clrDangerBar        = rgb(239, 143, 145)
	clrInfoFg           = rgb(166, 215, 224)
	clrInfoBg           = rgb(34, 49, 64)
	clrInfoBar          = rgb(106, 214, 196)
	clrTrackBg          = rgb(16, 25, 34)
	clrInputBg          = rgb(16, 25, 34)
	clrInputBdr         = rgb(42, 56, 70)
	clrSelBg            = rgb(36, 55, 68)
	clrSelBg2           = rgb(36, 55, 68)
	clrSelBorder        = rgb(106, 214, 196)
	clrDivider          = rgb(42, 56, 70)
	clrRowBg            = rgb(20, 30, 40)
	clrRowBorder        = rgb(42, 56, 70)
	clrBtnTop           = rgb(27, 40, 53)
	clrBtnBot           = rgb(27, 40, 53)
	clrBtnBorder        = rgb(52, 68, 83)
	clrTabActTop        = rgb(36, 59, 67)
	clrTabActBot        = rgb(36, 59, 67)
	clrTabActBdr        = rgb(36, 59, 67)
	clrTabActFg         = rgb(106, 214, 196)
	clrDisabledBg       = rgb(31, 42, 52)
	clrDisabledFg       = rgb(106, 122, 136)
	clrNeutralBg        = rgb(34, 49, 64)
	clrNeutralFg        = rgb(166, 183, 199)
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
	oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 18)) // DC_BRUSH
	call(gdi, "SetDCBrushColor", dc, color)
	call(user32, "FillRect", dc, ptr(&area), call(gdi, "GetStockObject", 18))
	call(gdi, "SelectObject", dc, oldBrush)
}

func drawOutlinedBox(dc uintptr, r rect, fillColor, borderColor uintptr) {
	oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 18)) // DC_BRUSH
	oldPen := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 19))   // DC_PEN
	call(gdi, "SetDCBrushColor", dc, fillColor)
	call(gdi, "SetDCPenColor", dc, borderColor)
	call(gdi, "Rectangle", dc, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
	call(gdi, "SelectObject", dc, oldPen)
	call(gdi, "SelectObject", dc, oldBrush)
}

// drawRadiusBox treats radius as a true corner radius (not arc diameter).
func drawRadiusBox(dc uintptr, r rect, radius int32, fillColor, borderColor uintptr) {
	drawRoundedBox(dc, r, max(0, radius*2), fillColor, borderColor)
}

func drawRoundedBox(dc uintptr, r rect, radius int32, fillColor, borderColor uintptr) {
	if drawSmoothBox(dc, r, radius, fillColor, borderColor) {
		return
	}
	oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 18)) // DC_BRUSH
	oldPen := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 19))   // DC_PEN
	call(gdi, "SetDCBrushColor", dc, fillColor)
	call(gdi, "SetDCPenColor", dc, borderColor)
	call(gdi, "RoundRect", dc, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom), int(radius), int(radius))
	call(gdi, "SelectObject", dc, oldPen)
	call(gdi, "SelectObject", dc, oldBrush)
}

func fillGradient(dc uintptr, r rect, c1, c2 uintptr, horizontal bool) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	v := [2]triVertex{
		{
			X: r.Left, Y: r.Top,
			Red:   uint16((c1 & 0xff) << 8),
			Green: uint16(((c1 >> 8) & 0xff) << 8),
			Blue:  uint16(((c1 >> 16) & 0xff) << 8),
		},
		{
			X: r.Right, Y: r.Bottom,
			Red:   uint16((c2 & 0xff) << 8),
			Green: uint16(((c2 >> 8) & 0xff) << 8),
			Blue:  uint16(((c2 >> 16) & 0xff) << 8),
		},
	}
	gr := gradientRect{UpperLeft: 0, LowerRight: 1}
	mode := uintptr(1) // GRADIENT_FILL_RECT_V
	if horizontal {
		mode = 0 // GRADIENT_FILL_RECT_H
	}
	if call(msimg32, "GradientFill", dc, ptr(&v[0]), 2, ptr(&gr), 1, mode) == 0 {
		fillFast(dc, r, c1)
	}
}

func drawGradientRoundedBox(dc uintptr, r rect, radius int32, c1, c2, borderColor uintptr, horizontal bool) {
	drawRoundedBox(dc, r, radius, c1, borderColor)
}

func drawFeatheredDivider(dc uintptr, x1, y, x2 int32, edgeClr, midClr uintptr) {
	if x2 <= x1 {
		return
	}
	mid := (x1 + x2) / 2
	fillGradient(dc, rect{x1, y, mid, y + 1}, edgeClr, midClr, true)
	fillGradient(dc, rect{mid, y, x2, y + 1}, midClr, edgeClr, true)
}

func drawCircle(dc uintptr, cx, cy, r int32, fillColor uintptr) {
	drawFilledEllipse(dc, rect{cx - r, cy - r, cx + r, cy + r}, fillColor)
}

func drawFilledEllipse(dc uintptr, r rect, fillColor uintptr) {
	oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 18)) // DC_BRUSH
	oldPen := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 19))   // DC_PEN
	call(gdi, "SetDCBrushColor", dc, fillColor)
	call(gdi, "SetDCPenColor", dc, fillColor)
	call(gdi, "Ellipse", dc, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
	call(gdi, "SelectObject", dc, oldPen)
	call(gdi, "SelectObject", dc, oldBrush)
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

var gdiplus = windows.NewLazySystemDLL("gdiplus.dll")
var gdipToken uintptr

type gdipStartup struct {
	Version                        uint32
	Callback                       uintptr
	SuppressThread, SuppressCodecs int32
}

func startGDIPlus() {
	if cachedProc(gdiplus, "GdiplusStartup").Find() != nil {
		return
	}
	input := gdipStartup{Version: 1}
	if call(gdiplus, "GdiplusStartup", ptr(&gdipToken), ptr(&input), 0) != 0 {
		gdipToken = 0
	}
}
func stopGDIPlus() {
	for hwnd := range paintBuffers {
		releasePaintBuffer(hwnd)
	}
	if gdipToken != 0 {
		call(gdiplus, "GdiplusShutdown", gdipToken)
		gdipToken = 0
	}
}
func argb(c uintptr) uint32      { return uint32(0xff000000 | (c&255)<<16 | (c & 0xff00) | (c>>16)&255) }
func floatArg(v float32) uintptr { return uintptr(math.Float32bits(v)) }
func drawSmoothBox(dc uintptr, r rect, radius int32, fillColor, borderColor uintptr) bool {
	if gdipToken == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return false
	}
	w, h := r.Right-r.Left-1, r.Bottom-r.Top-1
	if w <= 0 || h <= 0 {
		return false
	}
	d := min(radius, w, h)
	if d < 2 {
		return false
	}
	var origin point
	call(gdi, "GetViewportOrgEx", dc, ptr(&origin))
	if origin.X != 0 || origin.Y != 0 {
		call(gdi, "SetViewportOrgEx", dc, 0, 0, 0)
		defer call(gdi, "SetViewportOrgEx", dc, origin.X, origin.Y, 0)
		r.Left += origin.X
		r.Right += origin.X
		r.Top += origin.Y
		r.Bottom += origin.Y
	}
	var graphics, path, brush, pen uintptr
	if call(gdiplus, "GdipCreateFromHDC", dc, ptr(&graphics)) != 0 || graphics == 0 {
		return false
	}
	defer call(gdiplus, "GdipDeleteGraphics", graphics)
	if call(gdiplus, "GdipSetSmoothingMode", graphics, 4) != 0 {
		return false
	}
	if call(gdiplus, "GdipCreatePath", 0, ptr(&path)) != 0 {
		return false
	}
	defer call(gdiplus, "GdipDeletePath", path)
	arcs := []struct {
		x, y  int32
		angle float32
	}{{r.Left, r.Top, 180}, {r.Left + w - d, r.Top, 270}, {r.Left + w - d, r.Top + h - d, 0}, {r.Left, r.Top + h - d, 90}}
	for _, a := range arcs {
		if call(gdiplus, "GdipAddPathArcI", path, a.x, a.y, d, d, floatArg(a.angle), floatArg(90)) != 0 {
			return false
		}
	}
	if call(gdiplus, "GdipClosePathFigure", path) != 0 {
		return false
	}
	if call(gdiplus, "GdipCreateSolidFill", argb(fillColor), ptr(&brush)) != 0 {
		return false
	}
	defer call(gdiplus, "GdipDeleteBrush", brush)
	if call(gdiplus, "GdipFillPath", graphics, brush, path) != 0 {
		return false
	}
	if fillColor == borderColor {
		return true
	}
	if call(gdiplus, "GdipCreatePen1", argb(borderColor), floatArg(1), 2, ptr(&pen)) != 0 {
		return false
	}
	defer call(gdiplus, "GdipDeletePen", pen)
	return call(gdiplus, "GdipDrawPath", graphics, pen, path) == 0
}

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
	var r rect
	call(user32, "DrawTextW", dc, ptr(utf16(text)), ^uintptr(0), ptr(&r), 0x0C20) // DT_CALCRECT | DT_SINGLELINE | DT_NOPREFIX
	call(gdi, "SelectObject", dc, old)
	return r.Right - r.Left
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
