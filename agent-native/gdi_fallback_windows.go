//go:build windows

package main

import (
	"math"
	u16 "unicode/utf16"
)

// Bind rectangles are device coordinates. Clip before applying the scrolling origin.
func drawGDIFrame(dc uintptr, bind rect, orig point, fn func()) {
	saved := call(gdi, "SaveDC", dc)
	if saved == 0 {
		return
	}
	defer call(gdi, "RestoreDC", dc, saved)
	if call(gdi, "SetViewportOrgEx", dc, 0, 0, 0) == 0 ||
		call(gdi, "IntersectClipRect", dc, bind.Left, bind.Top, bind.Right, bind.Bottom) == 0 ||
		call(gdi, "SetViewportOrgEx", dc, orig.X, orig.Y, 0) == 0 {
		return
	}
	call(gdi, "SetBkMode", dc, 1)
	fn()
}

func gdiFill(dc uintptr, r rect, color uintptr) {
	brush := call(gdi, "GetStockObject", 18) // DC_BRUSH
	previous := call(gdi, "SelectObject", dc, brush)
	old := call(gdi, "SetDCBrushColor", dc, color)
	call(user32, "FillRect", dc, ptr(&r), brush)
	call(gdi, "SetDCBrushColor", dc, old)
	if previous != 0 {
		call(gdi, "SelectObject", dc, previous)
	}
}

// Stock objects and colors are restored together by drawGDIFrame.
func gdiShape(dc uintptr, r rect, diameter int32, fill, border uintptr, ellipse bool) {
	call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 18)) // DC_BRUSH
	call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 19)) // DC_PEN
	call(gdi, "SetDCBrushColor", dc, fill)
	call(gdi, "SetDCPenColor", dc, border)
	switch {
	case ellipse:
		call(gdi, "Ellipse", dc, r.Left, r.Top, r.Right, r.Bottom)
	case diameter > 0:
		call(gdi, "RoundRect", dc, r.Left, r.Top, r.Right, r.Bottom, diameter, diameter)
	default:
		call(gdi, "Rectangle", dc, r.Left, r.Top, r.Right, r.Bottom)
	}
}

func gdiText(dc uintptr, content string, area rect, color, style uintptr, iconSize float32) {
	if iconSize > 0 {
		font := call(gdi, "CreateFontW", -int(math.Round(float64(iconSize))), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, ptr(utf16(d2dIconFont)))
		if font != 0 {
			defer call(gdi, "DeleteObject", font)
			old := call(gdi, "SelectObject", dc, font)
			if old != 0 {
				defer call(gdi, "SelectObject", dc, old)
			}
		}
	}
	call(gdi, "SetTextColor", dc, color)
	chars := u16.Encode([]rune(content))
	call(user32, "DrawTextW", dc, ptr(&chars[0]), len(chars), ptr(&area), style|0x800) // DT_NOPREFIX
}

func measureGDIText(dc uintptr, content string, maxWidth int32, singleLine bool) (int32, int32, bool) {
	if dc == 0 || content == "" {
		return 0, 0, false
	}
	flags := 0x400 | 0x800 // DT_CALCRECT | DT_NOPREFIX
	if singleLine {
		flags |= 0x20
	} else {
		flags |= 0x10
	}
	area := rect{Right: max(1, maxWidth)}
	chars := u16.Encode([]rune(content))
	if call(user32, "DrawTextW", dc, ptr(&chars[0]), len(chars), ptr(&area), flags) == 0 {
		return 0, 0, false
	}
	return area.Right - area.Left, area.Bottom - area.Top, true
}
