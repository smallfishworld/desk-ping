package main

import (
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
	// Charcoal Aurora (暗夜极光 · 纯正黑曜底 + 靛蓝点睛)
	clrBg         = rgb(8, 9, 12)      // #08090C
	clrBgBot      = rgb(13, 14, 18)    // #0D0E12
	clrCard       = rgb(19, 20, 25)    // #131419
	clrCardBot    = rgb(14, 15, 19)    // #0E0F13
	clrCardAlt    = rgb(23, 24, 31)    // #17181F
	clrCardAltBot = rgb(18, 19, 24)    // #121318
	clrBorder     = rgb(35, 37, 46)    // #23252E
	clrHeader     = rgb(19, 20, 26)    // #13141A
	clrHeaderBot  = rgb(13, 14, 18)    // #0D0E12
	clrHeaderGlow = rgb(62, 82, 132)   // subtle feathered indigo-cyan hairline
	clrHeaderFg   = rgb(244, 244, 245) // #F4F4F5
	clrHeaderMu   = rgb(145, 148, 161) // #9194A1
	clrText       = rgb(244, 244, 245) // #F4F4F5
	clrTextSub    = rgb(212, 212, 216) // #D4D4D8
	clrMuted      = rgb(145, 148, 161) // #9194A1
	clrAccent     = rgb(59, 130, 246)  // #3B82F6
	clrAccentTop  = rgb(14, 165, 233)  // #0EA5E9
	clrAccentEnd  = rgb(99, 102, 241)  // #6366F1
	clrAccentPrs  = rgb(29, 78, 216)   // #1D4ED8
	clrDotUnread  = rgb(56, 189, 248)  // #38BDF8
	clrPillBg     = rgb(27, 35, 62)    // #1B233E
	clrPillFg     = rgb(199, 210, 254) // #C7D2FE
	clrSuccess    = rgb(134, 239, 172) // #86EFAC
	clrSuccessBg  = rgb(16, 52, 32)    // #103420
	clrSuccessBar = rgb(52, 211, 153)  // #34D399
	clrWarning    = rgb(253, 230, 138) // #FDE68A
	clrWarnBg     = rgb(66, 34, 14)    // #42220E
	clrWarnBar    = rgb(251, 191, 36)  // #FBBF24
	clrDanger     = rgb(252, 165, 165) // #FCA5A5
	clrDangerBg   = rgb(69, 20, 24)    // #451418
	clrDangerBar  = rgb(248, 113, 113) // #F87171
	clrInfoFg     = rgb(186, 230, 253) // #BAE6FD
	clrInfoBg     = rgb(16, 44, 68)    // #102C44
	clrInfoBar    = rgb(56, 189, 248)  // #38BDF8
	clrTrackBg    = rgb(9, 10, 13)     // #090A0D
	clrInputBg    = rgb(9, 10, 13)     // #090A0D
	clrInputBdr   = rgb(37, 39, 50)    // #252732
	clrSelBg      = rgb(21, 30, 52)    // #151E34
	clrSelBg2     = rgb(28, 29, 58)    // #1C1D3A
	clrSelBorder  = rgb(91, 141, 239)  // #5B8DEF
	clrDivider    = rgb(29, 31, 39)    // #1D1F27
	clrRowBg      = rgb(22, 23, 30)    // #16171E
	clrRowBorder  = rgb(28, 29, 37)    // #1C1D25
	clrBtnTop     = rgb(30, 31, 39)    // #1E1F27
	clrBtnBot     = rgb(22, 23, 30)    // #16171E
	clrBtnBorder  = rgb(45, 48, 61)    // #2D303D
	clrTabActTop  = rgb(31, 34, 46)    // #1F222E
	clrTabActBot  = rgb(24, 26, 36)    // #181A24
	clrTabActBdr  = rgb(59, 66, 92)    // #3B425C
	clrTabActFg   = rgb(224, 231, 255) // #E0E7FF
	clrDisabledBg = rgb(24, 25, 31)    // #18191F
	clrDisabledFg = rgb(90, 93, 108)   // #5A5D6C
	clrNeutralBg  = rgb(29, 31, 39)    // #1D1F27
	clrNeutralFg  = rgb(212, 212, 216) // #D4D4D8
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
	// Best-effort titlebar theme and rounded corners on Windows 10/11.
	var dark uint32
	if darkTitlebar {
		dark = 1
	}
	call(dwmapi, "DwmSetWindowAttribute", hwnd, 20, ptr(&dark), 4)
	pref := uint32(2)
	call(dwmapi, "DwmSetWindowAttribute", hwnd, 33, ptr(&pref), 4)
}

func makeFont(dpi int32, pt int, weight int) uintptr {
	height := -(pt*int(dpi) + 36) / 72
	f := call(gdi, "CreateFontW",
		height, 0, 0, 0, weight,
		0, 0, 0, 1, 0, 0, 5, 0, ptr(utf16("Microsoft YaHei UI")),
	)
	if f == 0 {
		return call(gdi, "GetStockObject", 17)
	}
	return f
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

func drawRoundedBox(dc uintptr, r rect, radius int32, fillColor, borderColor uintptr) {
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
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	saved := call(gdi, "SaveDC", dc)
	rgn := call(gdi, "CreateRoundRectRgn", int(r.Left), int(r.Top), int(r.Right+1), int(r.Bottom+1), int(radius), int(radius))
	if rgn != 0 {
		call(gdi, "SelectClipRgn", dc, rgn)
		fillGradient(dc, r, c1, c2, horizontal)
		call(gdi, "DeleteObject", rgn)
	} else {
		fillGradient(dc, r, c1, c2, horizontal)
	}
	if saved != 0 {
		call(gdi, "RestoreDC", dc, saved)
	}
	oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 5)) // NULL_BRUSH
	oldPen := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 19))  // DC_PEN
	call(gdi, "SetDCPenColor", dc, borderColor)
	call(gdi, "RoundRect", dc, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom), int(radius), int(radius))
	call(gdi, "SelectObject", dc, oldPen)
	call(gdi, "SelectObject", dc, oldBrush)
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
	oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 18)) // DC_BRUSH
	oldPen := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 19))   // DC_PEN
	call(gdi, "SetDCBrushColor", dc, fillColor)
	call(gdi, "SetDCPenColor", dc, fillColor)
	call(gdi, "Ellipse", dc, int(cx-r), int(cy-r), int(cx+r), int(cy+r))
	call(gdi, "SelectObject", dc, oldPen)
	call(gdi, "SelectObject", dc, oldBrush)
}

func paintBuffered(hwnd uintptr, drawFn func(dc uintptr, w, h int32)) {
	var ps paintStruct
	dc := call(user32, "BeginPaint", hwnd, ptr(&ps))
	if dc == 0 {
		return
	}
	defer call(user32, "EndPaint", hwnd, ptr(&ps))
	var cr rect
	call(user32, "GetClientRect", hwnd, ptr(&cr))
	w, h := cr.Right-cr.Left, cr.Bottom-cr.Top
	if w <= 0 || h <= 0 {
		return
	}
	memDC := call(gdi, "CreateCompatibleDC", dc)
	var bmp uintptr
	if memDC != 0 {
		bmp = call(gdi, "CreateCompatibleBitmap", dc, int(w), int(h))
	}
	if memDC != 0 && bmp != 0 {
		oldBmp := call(gdi, "SelectObject", memDC, bmp)
		oldFont := call(gdi, "GetCurrentObject", memDC, 6) // OBJ_FONT
		call(gdi, "SetBkMode", memDC, 1)                   // TRANSPARENT
		drawFn(memDC, w, h)
		if oldFont != 0 {
			call(gdi, "SelectObject", memDC, oldFont)
		}
		call(gdi, "BitBlt", dc, 0, 0, int(w), int(h), memDC, 0, 0, 0x00CC0020) // SRCCOPY
		call(gdi, "SelectObject", memDC, oldBmp)
		call(gdi, "DeleteObject", bmp)
		call(gdi, "DeleteDC", memDC)
		return
	}
	if memDC != 0 {
		call(gdi, "DeleteDC", memDC)
	}
	call(gdi, "SetBkMode", dc, 1)
	drawFn(dc, w, h)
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
