package main

import (
	u16 "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	comctl = windows.NewLazySystemDLL("comctl32.dll")
	dwmapi = windows.NewLazySystemDLL("dwmapi.dll")
)

type initCommonControlsEx struct {
	Size uint32
	ICC  uint32
}

var (
	clrBg        = rgb(244, 247, 252) // #F4F7FC
	clrCard      = rgb(255, 255, 255) // #FFFFFF
	clrCardAlt   = rgb(248, 250, 252) // #F8FAFC
	clrBorder    = rgb(222, 229, 240) // #DEE5F0
	clrHeader    = rgb(15, 23, 42)    // #0F172A
	clrHeaderFg  = rgb(248, 250, 252) // #F8FAFC
	clrHeaderMu  = rgb(148, 163, 184) // #94A3B8
	clrText      = rgb(22, 33, 54)    // #162136
	clrMuted     = rgb(100, 116, 139) // #64748B
	clrAccent    = rgb(37, 99, 235)   // #2563EB
	clrPillBg    = rgb(232, 241, 255) // #E8F1FF
	clrPillFg    = rgb(29, 78, 216)   // #1D4ED8
	clrSuccess   = rgb(22, 163, 74)   // #16A34A
	clrSuccessBg = rgb(220, 252, 231) // #DCFCE7
	clrWarning   = rgb(217, 119, 6)   // #D97706
	clrWarnBg    = rgb(254, 243, 199) // #FEF3C7
	clrDanger    = rgb(220, 38, 38)   // #DC2626
	clrDangerBg  = rgb(254, 226, 226) // #FEE2E2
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

func applyWindowChrome(hwnd, bigIcon, smallIcon uintptr) {
	if hwnd == 0 {
		return
	}
	if bigIcon != 0 {
		call(user32, "SendMessageW", hwnd, 0x0080, 1, bigIcon)
	}
	if smallIcon != 0 {
		call(user32, "SendMessageW", hwnd, 0x0080, 0, smallIcon)
	}
	// Best-effort dark titlebar and rounded corners on Windows 10/11.
	dark := uint32(1)
	_, _, _ = dwmapi.NewProc("DwmSetWindowAttribute").Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4)
	pref := uint32(2)
	_, _, _ = dwmapi.NewProc("DwmSetWindowAttribute").Call(hwnd, 33, uintptr(unsafe.Pointer(&pref)), 4)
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
