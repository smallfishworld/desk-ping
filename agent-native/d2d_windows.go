//go:build windows

package main

import (
	"math"
	"runtime"
	"time"
	u16 "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	d2d1Dll   = windows.NewLazySystemDLL("d2d1.dll")
	dwriteDll = windows.NewLazySystemDLL("dwrite.dll")

	d2dFactory    uintptr
	d2dRT         uintptr
	d2dBrush      uintptr
	dwriteFactory uintptr
	d2dDllMissing bool
	d2dRetryAfter time.Time
	d2dIconFont   = "Segoe MDL2 Assets"

	d2dFrameDC   uintptr
	d2dFrameBind rect
	d2dFrameOrig point
	d2dFormats   = map[d2dFormatKey]d2dCachedFormat{}

	iidD2D1Factory   = guid("06152247-6f50-465a-9245-118bfd3b6007")
	iidDWriteFactory = guid("b859ee5a-d838-4b5b-a2e8-1adc7d93db48")
)

const (
	dxgiFormatB8G8R8A8UNORM       uint32 = 87
	d2d1AlphaModeIgnore           uint32 = 3
	d2d1AntialiasPerPrimitive     uint32 = 0
	d2d1TextAntialiasModeGray     uint32 = 2
	d2d1DrawTextOptionsClip       uint32 = 0x02
	d2d1DrawTextOptionsColorFont  uint32 = 0x04
	d2dErrRecreateTarget          uint32 = 0x8899000C
	dwriteWordWrappingWrap        uint32 = 0
	dwriteWordWrappingNoWrap      uint32 = 1
	dwriteTrimmingGranularityChar uint32 = 1
	dwriteTrimmingGranularityWord uint32 = 2
	d2dFormatStyleMask            uint32 = 0x01 | 0x02 | 0x04 | 0x08 | 0x20 | 0x8000 | 0x40000
	d2dMaxCachedFormats                  = 128
)

type d2dFormatKey struct {
	face     string
	sizeBits uint32
	weight   uint32
	style    uint32
}

type d2dCachedFormat struct {
	format   uintptr
	trimSign uintptr
}

type d2d1PixelFormat struct {
	Format    uint32
	AlphaMode uint32
}

type d2d1RenderTargetProps struct {
	Type        uint32
	PixelFormat d2d1PixelFormat
	DpiX, DpiY  float32
	Usage       uint32
	MinLevel    uint32
}

type d2d1ColorF struct {
	R, G, B, A float32
}

type d2d1RectF struct {
	Left, Top, Right, Bottom float32
}

type d2d1RoundedRect struct {
	Rect             d2d1RectF
	RadiusX, RadiusY float32
}

type d2d1Ellipse struct {
	CenterX, CenterY float32
	RadiusX, RadiusY float32
}

type d2d1Matrix3x2F struct {
	M11, M12, M21, M22, Dx, Dy float32
}

type dwriteTrimming struct {
	Granularity    uint32
	Delimiter      uint32
	DelimiterCount uint32
}

type dwriteTextMetrics struct {
	Left                             float32
	Top                              float32
	Width                            float32
	WidthIncludingTrailingWhitespace float32
	Height                           float32
	LayoutWidth                      float32
	LayoutHeight                     float32
	MaxBidiReorderingDepth           uint32
	LineCount                        uint32
}

type logFontW struct {
	Height, Width, Escapement, Orientation, Weight                                             int32
	Italic, Underline, StrikeOut, CharSet, OutPrecision, ClipPrecision, Quality, PitchAndFamily uint8
	FaceName                                                                                   [32]uint16
}

func colorRefToD2D(color uintptr) d2d1ColorF {
	return d2d1ColorF{
		R: float32(color&0xFF) / 255.0,
		G: float32((color>>8)&0xFF) / 255.0,
		B: float32((color>>16)&0xFF) / 255.0,
		A: 1.0,
	}
}

func detectIconFont() string {
	var coll uintptr
	if hrError(comCall(dwriteFactory, 3, ptr(&coll), uint32(0))) != nil || coll == 0 {
		return "Segoe MDL2 Assets"
	}
	defer comRelease(coll)
	name := utf16("Segoe Fluent Icons")
	var index uint32
	var exists int32
	hr := comCall(coll, 5, ptr(name), ptr(&index), ptr(&exists))
	runtime.KeepAlive(name)
	if hrError(hr) == nil && exists != 0 {
		return "Segoe Fluent Icons"
	}
	return "Segoe MDL2 Assets"
}

func startDirect2D() bool {
	return ensureDirect2D()
}

func ensureDirect2D() bool {
	if d2dFactory != 0 && dwriteFactory != 0 && d2dRT != 0 && d2dBrush != 0 {
		return true
	}
	if d2dDllMissing || time.Now().Before(d2dRetryAfter) {
		return false
	}
	if cachedProc(d2d1Dll, "D2D1CreateFactory").Find() != nil || cachedProc(dwriteDll, "DWriteCreateFactory").Find() != nil {
		d2dDllMissing = true
		return false
	}
	failTransient := func() bool {
		releaseD2DTarget()
		d2dRetryAfter = time.Now().Add(500 * time.Millisecond)
		return false
	}
	if d2dFactory == 0 {
		hr := call(d2d1Dll, "D2D1CreateFactory", 0, ptr(&iidD2D1Factory), 0, ptr(&d2dFactory))
		runtime.KeepAlive(&iidD2D1Factory)
		if hrError(hr) != nil || d2dFactory == 0 {
			d2dFactory = 0
			return failTransient()
		}
	}
	if dwriteFactory == 0 {
		hr := call(dwriteDll, "DWriteCreateFactory", 0, ptr(&iidDWriteFactory), ptr(&dwriteFactory))
		runtime.KeepAlive(&iidDWriteFactory)
		if hrError(hr) != nil || dwriteFactory == 0 {
			dwriteFactory = 0
			return failTransient()
		}
		d2dIconFont = detectIconFont()
	}
	if d2dRT == 0 {
		props := d2d1RenderTargetProps{
			PixelFormat: d2d1PixelFormat{Format: dxgiFormatB8G8R8A8UNORM, AlphaMode: d2d1AlphaModeIgnore},
			DpiX:        96,
			DpiY:        96,
		}
		hr := comCall(d2dFactory, 16, ptr(&props), ptr(&d2dRT)) // CreateDCRenderTarget
		runtime.KeepAlive(&props)
		if hrError(hr) != nil || d2dRT == 0 {
			d2dRT = 0
			return failTransient()
		}
	}
	if d2dBrush == 0 {
		col := d2d1ColorF{R: 1, G: 1, B: 1, A: 1}
		hr := comCall(d2dRT, 8, ptr(&col), uintptr(0), ptr(&d2dBrush)) // CreateSolidColorBrush
		runtime.KeepAlive(&col)
		if hrError(hr) != nil || d2dBrush == 0 {
			d2dBrush = 0
			return failTransient()
		}
	}
	d2dRetryAfter = time.Time{}
	return true
}

func clearFormatCache() {
	for k, cf := range d2dFormats {
		comRelease(cf.trimSign)
		comRelease(cf.format)
		delete(d2dFormats, k)
	}
}

func releaseD2DTarget() {
	if d2dBrush != 0 {
		comRelease(d2dBrush)
		d2dBrush = 0
	}
	if d2dRT != 0 {
		comRelease(d2dRT)
		d2dRT = 0
	}
}

func stopDirect2D() {
	d2dFrameDC = 0
	for hwnd := range paintBuffers {
		releasePaintBuffer(hwnd)
	}
	clearFormatCache()
	releaseD2DTarget()
	if dwriteFactory != 0 {
		comRelease(dwriteFactory)
		dwriteFactory = 0
	}
	if d2dFactory != 0 {
		comRelease(d2dFactory)
		d2dFactory = 0
	}
	d2dFrameOrig = point{}
	d2dDllMissing = false
	d2dRetryAfter = time.Time{}
}

func d2dSetBrushColor(color uintptr) uintptr {
	if d2dBrush == 0 {
		return 0
	}
	col := colorRefToD2D(color)
	comCall(d2dBrush, 8, ptr(&col)) // SetColor
	runtime.KeepAlive(&col)
	return d2dBrush
}

func d2dSetViewportOffset(ox, oy int32) {
	if d2dFrameDC == 0 || d2dRT == 0 {
		return
	}
	d2dFrameOrig = point{X: ox, Y: oy}
	tf := d2d1Matrix3x2F{
		M11: 1,
		M22: 1,
		Dx:  float32(ox - d2dFrameBind.Left),
		Dy:  float32(oy - d2dFrameBind.Top),
	}
	comCall(d2dRT, 30, ptr(&tf)) // SetTransform
	runtime.KeepAlive(&tf)
}

func withD2DFrame(dc uintptr, logicalBind rect, fn func()) {
	if dc == 0 || fn == nil {
		return
	}
	if d2dFrameDC == dc {
		fn()
		return
	}
	prevDC, prevBind, prevOrig := d2dFrameDC, d2dFrameBind, d2dFrameOrig
	if prevDC != 0 && prevDC != dc {
		if d2dRT != 0 {
			hr := comCall(d2dRT, 49, uintptr(0), uintptr(0)) // pause outer EndDraw
			if uint32(hr) == d2dErrRecreateTarget {
				releaseD2DTarget()
			}
		}
		d2dFrameDC = 0
		defer func() {
			d2dFrameDC, d2dFrameBind, d2dFrameOrig = 0, rect{}, point{}
			if d2dRT == 0 {
				return
			}
			b := prevBind
			if hrError(comCall(d2dRT, 57, prevDC, ptr(&b))) != nil { // resume outer BindDC
				releaseD2DTarget()
				return
			}
			runtime.KeepAlive(&b)
			comCall(d2dRT, 32, d2d1AntialiasPerPrimitive)
			comCall(d2dRT, 34, d2d1TextAntialiasModeGray)
			comCall(d2dRT, 48) // resume outer BeginDraw
			d2dFrameDC, d2dFrameBind = prevDC, prevBind
			d2dSetViewportOffset(prevOrig.X, prevOrig.Y)
		}()
	}
	if !ensureDirect2D() {
		return
	}
	var orig point
	call(gdi, "GetViewportOrgEx", dc, ptr(&orig))
	bind := rect{
		Left:   max(0, logicalBind.Left+orig.X),
		Top:    max(0, logicalBind.Top+orig.Y),
		Right:  logicalBind.Right + orig.X,
		Bottom: logicalBind.Bottom + orig.Y,
	}
	if bind.Right <= bind.Left || bind.Bottom <= bind.Top {
		return
	}
	if orig.X != 0 || orig.Y != 0 {
		call(gdi, "SetViewportOrgEx", dc, 0, 0, 0)
		defer call(gdi, "SetViewportOrgEx", dc, orig.X, orig.Y, 0)
	}
	if hr := comCall(d2dRT, 57, dc, ptr(&bind)); hrError(hr) != nil { // BindDC
		if uint32(hr) == d2dErrRecreateTarget {
			releaseD2DTarget()
			d2dRetryAfter = time.Now().Add(500 * time.Millisecond)
		}
		return
	}
	runtime.KeepAlive(&bind)
	comCall(d2dRT, 32, d2d1AntialiasPerPrimitive) // SetAntialiasMode
	comCall(d2dRT, 34, d2d1TextAntialiasModeGray) // SetTextAntialiasMode
	comCall(d2dRT, 48)                            // BeginDraw
	d2dFrameDC, d2dFrameBind = dc, bind
	d2dSetViewportOffset(orig.X, orig.Y)
	defer func() {
		if d2dRT != 0 {
			hr := comCall(d2dRT, 49, uintptr(0), uintptr(0)) // EndDraw
			if hrError(hr) != nil {
				releaseD2DTarget()
				d2dRetryAfter = time.Now().Add(500 * time.Millisecond)
			}
		}
		d2dFrameDC, d2dFrameBind, d2dFrameOrig = 0, rect{}, point{}
	}()
	fn()
}

func d2dRun(dc uintptr, area rect, op func()) {
	if d2dFrameDC == dc {
		if d2dRT == 0 || d2dBrush == 0 {
			return
		}
		op()
		return
	}
	withD2DFrame(dc, area, func() {
		if d2dRT == 0 || d2dBrush == 0 {
			return
		}
		op()
	})
}

func dcFontSpec(dc uintptr) (face string, size float32, weight uint32) {
	face = "Microsoft YaHei UI"
	size = 13
	weight = 400
	hfont := call(gdi, "GetCurrentObject", dc, 6) // OBJ_FONT
	if hfont == 0 {
		return
	}
	var lf logFontW
	if call(gdi, "GetObjectW", hfont, unsafe.Sizeof(lf), ptr(&lf)) == 0 {
		return
	}
	if name := windows.UTF16ToString(lf.FaceName[:]); name != "" {
		face = name
	}
	if lf.Height < 0 {
		size = float32(-lf.Height)
	} else if lf.Height > 0 {
		size = float32(lf.Height)
	}
	if lf.Weight >= 100 && lf.Weight <= 999 {
		weight = uint32(lf.Weight)
	}
	return
}

func cachedDirectWriteFormat(face string, size float32, weight uint32, style uintptr) (d2dCachedFormat, bool) {
	if !ensureDirect2D() {
		return d2dCachedFormat{}, false
	}
	masked := uint32(style) & d2dFormatStyleMask
	key := d2dFormatKey{
		face:     face,
		sizeBits: math.Float32bits(size),
		weight:   weight,
		style:    masked,
	}
	if cf, ok := d2dFormats[key]; ok {
		return cf, true
	}
	if len(d2dFormats) >= d2dMaxCachedFormats {
		clearFormatCache()
	}
	family := utf16(face)
	locale := utf16("zh-cn")
	var format, trimSign uintptr
	hr := comCall(
		dwriteFactory, 15, // CreateTextFormat
		ptr(family), uintptr(0), weight, uint32(0), uint32(5),
		floatArg(size), ptr(locale), ptr(&format),
	)
	runtime.KeepAlive(family)
	runtime.KeepAlive(locale)
	if hrError(hr) != nil || format == 0 {
		return d2dCachedFormat{}, false
	}
	switch {
	case masked&0x01 != 0: // DT_CENTER
		comCall(format, 3, uint32(2))
	case masked&0x02 != 0: // DT_RIGHT
		comCall(format, 3, uint32(1))
	default:
		comCall(format, 3, uint32(0))
	}
	switch {
	case masked&0x04 != 0: // DT_VCENTER
		comCall(format, 4, uint32(2))
	case masked&0x08 != 0: // DT_BOTTOM
		comCall(format, 4, uint32(1))
	default:
		comCall(format, 4, uint32(0))
	}
	if masked&0x20 != 0 { // DT_SINGLELINE
		comCall(format, 5, dwriteWordWrappingNoWrap)
	} else {
		comCall(format, 5, dwriteWordWrappingWrap)
	}
	if masked&0x8000 != 0 || masked&0x40000 != 0 { // DT_END_ELLIPSIS | DT_WORD_ELLIPSIS
		if hrError(comCall(dwriteFactory, 20, format, ptr(&trimSign))) == nil && trimSign != 0 {
			gran := dwriteTrimmingGranularityChar
			if masked&0x40000 != 0 {
				gran = dwriteTrimmingGranularityWord
			}
			trim := dwriteTrimming{Granularity: gran}
			comCall(format, 9, ptr(&trim), trimSign) // SetTrimming
			runtime.KeepAlive(&trim)
		}
	}
	cf := d2dCachedFormat{format: format, trimSign: trimSign}
	d2dFormats[key] = cf
	return cf, true
}

func d2dFillRect(dc uintptr, r rect, color uintptr) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	d2dRun(dc, r, func() {
		brush := d2dSetBrushColor(color)
		if brush == 0 || d2dRT == 0 {
			return
		}
		rf := d2d1RectF{
			Left:   float32(r.Left),
			Top:    float32(r.Top),
			Right:  float32(r.Right),
			Bottom: float32(r.Bottom),
		}
		comCall(d2dRT, 17, ptr(&rf), brush) // FillRectangle
		runtime.KeepAlive(&rf)
	})
}

func d2dFillRoundedBox(dc uintptr, r rect, radius int32, fillColor, borderColor uintptr) {
	w, h := float32(r.Right-r.Left), float32(r.Bottom-r.Top)
	if w <= 0 || h <= 0 {
		return
	}
	rad := min(float32(max(0, radius)), w/2, h/2)
	d2dRun(dc, r, func() {
		if borderColor != fillColor && w >= 2 && h >= 2 {
			bBrush := d2dSetBrushColor(borderColor)
			if bBrush == 0 || d2dRT == 0 {
				return
			}
			outer := d2d1RoundedRect{
				Rect: d2d1RectF{
					Left:   float32(r.Left),
					Top:    float32(r.Top),
					Right:  float32(r.Right),
					Bottom: float32(r.Bottom),
				},
				RadiusX: rad,
				RadiusY: rad,
			}
			comCall(d2dRT, 19, ptr(&outer), bBrush) // FillRoundedRectangle
			runtime.KeepAlive(&outer)

			fBrush := d2dSetBrushColor(fillColor)
			if fBrush == 0 || d2dRT == 0 {
				return
			}
			innerRad := max(0, rad-1)
			inner := d2d1RoundedRect{
				Rect: d2d1RectF{
					Left:   float32(r.Left + 1),
					Top:    float32(r.Top + 1),
					Right:  float32(r.Right - 1),
					Bottom: float32(r.Bottom - 1),
				},
				RadiusX: innerRad,
				RadiusY: innerRad,
			}
			comCall(d2dRT, 19, ptr(&inner), fBrush) // FillRoundedRectangle
			runtime.KeepAlive(&inner)
			return
		}
		brush := d2dSetBrushColor(fillColor)
		if brush == 0 || d2dRT == 0 {
			return
		}
		rr := d2d1RoundedRect{
			Rect: d2d1RectF{
				Left:   float32(r.Left),
				Top:    float32(r.Top),
				Right:  float32(r.Right),
				Bottom: float32(r.Bottom),
			},
			RadiusX: rad,
			RadiusY: rad,
		}
		comCall(d2dRT, 19, ptr(&rr), brush) // FillRoundedRectangle
		runtime.KeepAlive(&rr)
	})
}

func d2dFillEllipse(dc uintptr, r rect, fillColor uintptr) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	d2dRun(dc, r, func() {
		brush := d2dSetBrushColor(fillColor)
		if brush == 0 || d2dRT == 0 {
			return
		}
		el := d2d1Ellipse{
			CenterX: float32(r.Left+r.Right) / 2,
			CenterY: float32(r.Top+r.Bottom) / 2,
			RadiusX: float32(r.Right-r.Left) / 2,
			RadiusY: float32(r.Bottom-r.Top) / 2,
		}
		comCall(d2dRT, 21, ptr(&el), brush) // FillEllipse
		runtime.KeepAlive(&el)
	})
}

func d2dDrawText(dc uintptr, content string, area rect, color, style uintptr) {
	if dc == 0 || content == "" || area.Right <= area.Left || area.Bottom <= area.Top {
		return
	}
	face, size, weight := dcFontSpec(dc)
	cf, ok := cachedDirectWriteFormat(face, size, weight, style)
	if !ok {
		return
	}
	chars := u16.Encode([]rune(content))
	if len(chars) == 0 {
		return
	}
	d2dRun(dc, area, func() {
		brush := d2dSetBrushColor(color)
		if brush == 0 || d2dRT == 0 {
			return
		}
		layout := d2d1RectF{
			Left:   float32(area.Left),
			Top:    float32(area.Top),
			Right:  float32(area.Right),
			Bottom: float32(area.Bottom),
		}
		comCall(
			d2dRT, 27, // DrawText
			ptr(&chars[0]), uint32(len(chars)), cf.format, ptr(&layout), brush,
			d2d1DrawTextOptionsColorFont|d2d1DrawTextOptionsClip, uint32(0),
		)
		runtime.KeepAlive(chars)
		runtime.KeepAlive(&layout)
	})
}

func d2dDrawIconGlyph(dc uintptr, glyph string, area rect, sizePx float32, color uintptr) {
	if dc == 0 || glyph == "" || area.Right <= area.Left || area.Bottom <= area.Top {
		return
	}
	if !ensureDirect2D() {
		return
	}
	cf, ok := cachedDirectWriteFormat(d2dIconFont, sizePx, 400, 0x25) // DT_SINGLELINE | DT_VCENTER | DT_CENTER
	if !ok {
		return
	}
	chars := u16.Encode([]rune(glyph))
	if len(chars) == 0 {
		return
	}
	d2dRun(dc, area, func() {
		brush := d2dSetBrushColor(color)
		if brush == 0 || d2dRT == 0 {
			return
		}
		layout := d2d1RectF{
			Left:   float32(area.Left),
			Top:    float32(area.Top),
			Right:  float32(area.Right),
			Bottom: float32(area.Bottom),
		}
		comCall(
			d2dRT, 27, // DrawText
			ptr(&chars[0]), uint32(len(chars)), cf.format, ptr(&layout), brush,
			d2d1DrawTextOptionsClip, uint32(0),
		)
		runtime.KeepAlive(chars)
		runtime.KeepAlive(&layout)
	})
}

func measureDirectWriteText(dc uintptr, content string, maxWidth int32, singleLine bool) (w, h int32, ok bool) {
	if dc == 0 || content == "" || !ensureDirect2D() {
		return 0, 0, false
	}
	face, size, weight := dcFontSpec(dc)
	var style uintptr
	if singleLine {
		style = 0x20 // DT_SINGLELINE
	}
	cf, fok := cachedDirectWriteFormat(face, size, weight, style)
	if !fok {
		return 0, 0, false
	}
	chars := u16.Encode([]rune(content))
	if len(chars) == 0 {
		return 0, 0, true
	}
	mw := float32(max(1, maxWidth))
	var layout uintptr
	hr := comCall(
		dwriteFactory, 18, // CreateTextLayout
		ptr(&chars[0]), uint32(len(chars)), cf.format,
		floatArg(mw), floatArg(10000), ptr(&layout),
	)
	runtime.KeepAlive(chars)
	if hrError(hr) != nil || layout == 0 {
		return 0, 0, false
	}
	defer comRelease(layout)
	var m dwriteTextMetrics
	if hrError(comCall(layout, 60, ptr(&m))) != nil { // GetMetrics
		return 0, 0, false
	}
	runtime.KeepAlive(&m)
	return int32(math.Ceil(float64(m.WidthIncludingTrailingWhitespace))), int32(math.Ceil(float64(m.Height))), true
}
