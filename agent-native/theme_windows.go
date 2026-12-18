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
	clrBg       = rgb(246, 248, 252) // #F6F8FC
	clrCard     = rgb(255, 255, 255) // #FFFFFF
	clrBorder   = rgb(226, 232, 240) // #E2E8F0
	clrHeader   = rgb(15, 23, 42)    // #0F172A
	clrHeaderFg = rgb(248, 250, 252) // #F8FAFC
	clrHeaderMu = rgb(148, 163, 184) // #94A3B8
	clrText     = rgb(30, 41, 59)    // #1E293B
	clrMuted    = rgb(100, 116, 139) // #64748B
	clrAccent   = rgb(37, 99, 235)   // #2563EB
	clrSuccess  = rgb(22, 163, 74)   // #16A34A
	clrWarning  = rgb(217, 119, 6)   // #D97706
	clrDanger   = rgb(220, 38, 38)   // #DC2626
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
	big := call(user32, "LoadImageW", inst, uintptr(1), 1, bigW, bigH, 0)
	small := call(user32, "LoadImageW", inst, uintptr(1), 1, smW, smH, 0)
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
	// Best-effort rounded corners on Windows 11; ignored gracefully on Windows 10.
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

func drawOutlinedBox(dc uintptr, r rect, fillColor, borderColor uintptr) {
	fill(dc, r, fillColor)
	pen := call(gdi, "CreatePen", 0, 1, borderColor)
	if pen != 0 {
		oldPen := call(gdi, "SelectObject", dc, pen)
		oldBrush := call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 5)) // NULL_BRUSH
		call(gdi, "Rectangle", dc, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
		call(gdi, "SelectObject", dc, oldBrush)
		call(gdi, "SelectObject", dc, oldPen)
		call(gdi, "DeleteObject", pen)
	}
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
