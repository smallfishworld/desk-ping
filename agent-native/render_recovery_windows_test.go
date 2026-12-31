//go:build windows

package main

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func renderTestDC(t *testing.T) uintptr {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	stopDirect2D()
	previous := active
	active = nil
	t.Cleanup(func() {
		d2dCall = comCall
		stopDirect2D()
		active = previous
	})
	dc := call(gdi, "CreateCompatibleDC", 0)
	if dc == 0 {
		t.Fatal("CreateCompatibleDC")
	}
	t.Cleanup(func() { call(gdi, "DeleteDC", dc) })
	bi := bmpInfoHeader{Size: uint32(unsafe.Sizeof(bmpInfoHeader{})), Width: 160, Height: -96, Planes: 1, BitCount: 32}
	var bits uintptr
	bmp := call(gdi, "CreateDIBSection", dc, ptr(&bi), 0, ptr(&bits), 0, 0)
	if bmp == 0 {
		t.Fatal("CreateDIBSection")
	}
	t.Cleanup(func() { call(gdi, "DeleteObject", bmp) })
	old := call(gdi, "SelectObject", dc, bmp)
	if old == 0 {
		t.Fatal("SelectObject")
	}
	t.Cleanup(func() { call(gdi, "SelectObject", dc, old) })
	return dc
}

func expectPixel(t *testing.T, dc uintptr, x, y int, want uintptr) {
	t.Helper()
	if got := call(gdi, "GetPixel", dc, x, y); got != want {
		t.Fatalf("(%d,%d) got %#x want %#x", x, y, got, want)
	}
}

func TestRenderGDIFallback(t *testing.T) {
	dc := renderTestDC(t)
	d2dDllMissing = true
	area := rect{0, 0, 140, 76}
	oldFont := call(gdi, "GetCurrentObject", dc, 6)
	gdiFill(dc, rect{0, 0, 160, 96}, clrBg)
	call(gdi, "SetViewportOrgEx", dc, 8, 10, 0)
	withD2DFrame(dc, area, func() {
		if !d2dFrameGDI {
			t.Fatal("missing DLL must use GDI")
		}
		d2dSetViewportOffset(0, -5)
		fillFast(dc, rect{0, 0, 160, 101}, clrCard)
		drawRadiusBox(dc, rect{12, 18, 48, 46}, 5, clrDotUnread, clrText)
		drawCircle(dc, 68, 32, 8, clrText)
		if measureTextWidth(dc, 0, "DeskPing") <= 0 {
			t.Fatal("zero fallback width")
		}
		if _, h, ok := measureFrameText(dc, "one\ntwo", 100, false); !ok || h <= 0 {
			t.Fatal("no wrapped metrics")
		}
		draw(dc, "DeskPing", rect{12, 50, 112, 88}, clrText, 0x20)
		d2dDrawIconGlyph(dc, "\uE8BB", rect{115, 50, 140, 88}, 14, clrText)
	})
	var orig point
	call(gdi, "GetViewportOrgEx", dc, ptr(&orig))
	if orig != (point{8, 10}) || call(gdi, "GetCurrentObject", dc, 6) != oldFont || d2dFrameGDI || d2dFrameDC != 0 {
		t.Fatal("leaked DC state")
	}
	call(gdi, "SetViewportOrgEx", dc, 0, 0, 0)
	expectPixel(t, dc, 9, 9, clrBg)
	expectPixel(t, dc, 9, 10, clrCard)
	expectPixel(t, dc, 30, 25, clrDotUnread)
	expectPixel(t, dc, 68, 27, clrText)
	for y := 45; y < 83; y++ {
		for x := 12; x < 112; x++ {
			c := call(gdi, "GetPixel", dc, x, y)
			if c != clrCard && uint32(c) != 0xffffffff {
				return
			}
		}
	}
	t.Fatal("GDI text was not drawn")
}

func TestRenderFaultRecovery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		method int
		hr     uintptr
		replay bool
	}{
		{"create", 16, 0x80004005, false},
		{"brush", 8, 0x80004005, false},
		{"bind", 57, 0x80004005, false},
		{"lostAtBind", 57, uintptr(d2dErrRecreateTarget), false},
		{"lostAtEnd", 49, uintptr(d2dErrRecreateTarget), true},
		{"end", 49, 0x80004005, true},
		{"textFormat", 15, 0x80004005, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dc := renderTestDC(t)
			area := rect{0, 0, 140, 76}
			calls, ends := 0, 0
			d2dCall = func(obj uintptr, method int, args ...any) uintptr {
				if method == 49 {
					ends++
					real := comCall(obj, method, args...)
					if method != tc.method {
						return real
					}
				}
				if method == tc.method {
					calls++
					return tc.hr
				}
				return comCall(obj, method, args...)
			}
			frames, fallbacks := 0, 0
			paint := func() {
				frames++
				if d2dFrameGDI {
					fallbacks++
					fillFast(dc, area, clrDotUnread)
				} else {
					fillFast(dc, area, clrBg)
				}
				draw(dc, "text", rect{0, 0, 80, 30}, clrText, 0x20)
			}
			withD2DFrame(dc, area, paint)
			if calls == 0 || fallbacks != 1 || frames != 1+ends || (ends == 1) != tc.replay || d2dRT != 0 || d2dBrush != 0 || d2dRecovery.retryAfter.IsZero() {
				t.Fatalf("fault calls=%d frames=%d GDI=%d ends=%d state=%+v", calls, frames, fallbacks, ends, d2dRecovery)
			}
			expectPixel(t, dc, 120, 50, clrDotUnread)
			d2dCall = comCall
			d2dRecovery.retryAfter = time.Now().Add(time.Minute)
			withD2DFrame(dc, area, paint)
			if fallbacks != 2 || d2dRT != 0 {
				t.Fatal("cooldown skipped GDI or retried too soon")
			}
			d2dRecovery.retryAfter = time.Time{}
			withD2DFrame(dc, area, paint)
			if fallbacks != 2 || d2dRT == 0 || d2dBrush == 0 {
				t.Fatal("target did not recover")
			}
			expectPixel(t, dc, 120, 50, clrBg)
		})
	}
}

func TestRenderSoftwareNestedDisplayReset(t *testing.T) {
	dc := renderTestDC(t)
	other := renderTestDC(t)
	area := rect{0, 0, 100, 80}
	d2dRecovery.targetType = d2dSoftware
	withD2DFrame(dc, area, func() {
		if d2dFrameGDI || d2dRT == 0 {
			t.Fatal("software D2D required")
		}
		rt := d2dRT
		d2dSetViewportOffset(10, 10)
		withD2DFrame(other, area, func() {
			if !d2dFrameGDI {
				t.Fatal("rebound active target")
			}
			fillFast(other, area, clrText)
			resetD2DDisplay()
		})
		if d2dRT != rt || d2dFrameDC != dc || d2dFrameGDI {
			t.Fatal("lost outer frame")
		}
		fillFast(dc, rect{0, 0, 10, 10}, clrDotUnread)
	})
	expectPixel(t, dc, 15, 15, clrDotUnread)
	expectPixel(t, other, 15, 15, clrText)
	if d2dRT != 0 || d2dBrush != 0 || d2dResetPending || d2dRecovery.targetType != d2dDefault || !ensureDirect2D() {
		t.Fatal("deferred recreation failed")
	}
	stopDirect2D()
	stopDirect2D()
	if d2dRT|d2dBrush|d2dFactory|dwriteFactory|d2dFrameDC != 0 || len(d2dFormats)+len(paintBuffers) != 0 {
		t.Fatal("resources retained")
	}
}

// Validate the actual Win32 release results. GDI handles may be cached or reused.
func trackBufferHandles(t *testing.T, fail string) (live map[uintptr]string, counts *[3]int) {
	t.Helper()
	live = make(map[uintptr]string)
	counts = new([3]int) // allocations, successful releases, injected failures
	paintBufferCall = func(dll *windows.LazyDLL, proc string, args ...any) uintptr {
		if proc == fail {
			counts[2]++
			return 0
		}
		ret := call(dll, proc, args...)
		switch proc {
		case "CreateCompatibleDC", "CreateCompatibleBitmap":
			if ret != 0 {
				if _, exists := live[ret]; exists {
					t.Errorf("allocated handle already live: %#x", ret)
				}
				live[ret] = proc
				counts[0]++
			}
		case "DeleteDC", "DeleteObject":
			handle := args[0].(uintptr)
			want := "CreateCompatibleBitmap"
			if proc == "DeleteDC" {
				want = "CreateCompatibleDC"
			}
			if live[handle] != want || ret == 0 {
				t.Errorf("%s(%#x) returned %d, tracked kind=%q", proc, handle, ret, live[handle])
			} else {
				delete(live, handle)
				counts[1]++
			}
		}
		return ret
	}
	t.Cleanup(func() { paintBufferCall = call })
	return
}

func gdiObjectCount() uintptr {
	call(gdi, "GdiFlush")
	return call(user32, "GetGuiResources", call(kernel, "GetCurrentProcess"), 0)
}

func TestRenderBufferCleanup(t *testing.T) {
	dc := renderTestDC(t)
	d2dDllMissing = true
	live, counts := trackBufferHandles(t, "")
	before := gdiObjectCount()
	const key = 0x4321
	for n := 0; n < 50; n++ {
		drawBufferedItem(key, dc, rect{20, 15, 90 + int32(n%2), 55}, func(buf uintptr, w, h int32) {
			withD2DFrame(buf, rect{0, 0, w, h}, func() { fillFast(buf, rect{0, 0, w, h}, clrCard) })
		})
		expectPixel(t, dc, 25, 20, clrCard)
	}
	b := paintBuffers[key]
	if b.dc == 0 {
		t.Fatal("missing cached DC")
	}
	releasePaintBuffer(key)
	releasePaintBuffer(key)
	if len(live) != 0 || counts[0] != 100 || counts[1] != counts[0] || paintBuffers[key].dc != 0 {
		t.Fatalf("buffer releases: allocations=%d releases=%d live=%v", counts[0], counts[1], live)
	}
	after := gdiObjectCount()
	if before != 0 && after > before+8 {
		t.Fatalf("GDI object count grew from %d to %d", before, after)
	}
	ui := &tray{fontBody: makeFont(96, 10, 400), bgBrush: call(gdi, "CreateSolidBrush", clrCard), cardFonts: makeUIFontSet(96)}
	ui.cleanupGDI()
	ui.cleanupGDI()
	if ui.bgBrush|ui.fontBody != 0 || ui.cardFonts != [4]uintptr{} {
		t.Fatal("non-idempotent cleanup")
	}
}

func TestRenderAutomaticRepaint(t *testing.T) {
	dc := renderTestDC(t)
	// A hidden top-level window receives WM_TIMER even when nothing is moving.
	h := call(user32, "CreateWindowExW", 0, ptr(utf16("STATIC")), 0, 0, 0, 0, 100, 80, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal("CreateWindowExW")
	}
	defer call(user32, "DestroyWindow", h)
	popup := call(user32, "CreateWindowExW", 0x08000080, ptr(utf16("STATIC")), 0, uintptr(wsPopup), 0, 0, 100, 80, h, 0, 0, 0)
	if popup == 0 {
		t.Fatal("popup")
	}
	defer call(user32, "DestroyWindow", popup)
	call(user32, "ShowWindow", popup, 4)
	active = &tray{root: h, menuWnd: popup}
	call(user32, "ValidateRect", popup, 0)
	if call(user32, "GetUpdateRect", popup, 0, 0) != 0 {
		t.Fatal("unexpected initial invalidation")
	}
	d2dCall = func(obj uintptr, method int, args ...any) uintptr {
		if method == 57 {
			return 0x80004005
		}
		return comCall(obj, method, args...)
	}
	area := rect{0, 0, 80, 60}
	withD2DFrame(dc, area, func() { fillFast(dc, area, clrCard) })
	d2dCall = comCall
	timers := 0
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		var m message
		if call(user32, "PeekMessageW", ptr(&m), h, wmTimer, wmTimer, 1) != 0 && m.W == timerRenderRetryID {
			timers++
			windowProc(h, wmTimer, m.W, 0)
			if call(user32, "GetUpdateRect", popup, 0, 0) != 0 {
				withD2DFrame(dc, area, func() {
					if d2dFrameGDI {
						t.Fatal("timer did not restore D2D")
					}
					fillFast(dc, area, clrText)
				})
				expectPixel(t, dc, 30, 30, clrText)
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no idle repaint, timers=%d state=%+v", timers, d2dRecovery)
}

func TestRenderDefaultTargetFallsBackToSoftware(t *testing.T) {
	dc := renderTestDC(t)
	font := makeFontFace(96, 14, 400, "Arial")
	defer deleteUIFont(font)
	old := call(gdi, "SelectObject", dc, font)
	defer call(gdi, "SelectObject", dc, old)
	var targetKinds []uint32
	d2dCall = func(obj uintptr, method int, args ...any) uintptr {
		if method == 16 && obj == d2dFactory {
			props := (*d2d1RenderTargetProps)(args[0].(unsafe.Pointer))
			targetKinds = append(targetKinds, props.Type)
			if props.Type == d2dDefault {
				return 0x80004005
			}
		}
		return comCall(obj, method, args...)
	}
	area := rect{0, 0, 140, 80}
	withD2DFrame(dc, area, func() {
		if d2dFrameGDI {
			t.Fatal("software Direct2D was available")
		}
		fillFast(dc, area, clrBg)
		draw(dc, "DeskPing", rect{8, 8, 125, 45}, clrText, 0x20)
	})
	if len(targetKinds) != 2 || targetKinds[0] != d2dDefault || targetKinds[1] != d2dSoftware || d2dRT == 0 || d2dRecovery.targetType != d2dSoftware {
		t.Fatalf("target kinds=%v, state=%+v", targetKinds, d2dRecovery)
	}
	expectPixel(t, dc, 130, 70, clrBg)
	for y := 8; y < 45; y++ {
		for x := 8; x < 125; x++ {
			if color := call(gdi, "GetPixel", dc, x, y); color != clrBg && uint32(color) != 0xffffffff {
				return
			}
		}
	}
	t.Fatal("no text pixels on software Direct2D target")
}

func TestRenderBufferFailureDrawsDirect(t *testing.T) {
	for _, operation := range []string{"CreateCompatibleDC", "CreateCompatibleBitmap", "SelectObject", "BitBlt"} {
		t.Run(operation, func(t *testing.T) {
			dc := renderTestDC(t)
			d2dDllMissing = true
			live, counts := trackBufferHandles(t, operation)
			const key = 0x5678
			r := rect{20, 15, 100, 70}
			gdiFill(dc, rect{0, 0, 160, 96}, clrBg)
			drawBufferedItem(key, dc, r, func(buf uintptr, w, h int32) {
				withD2DFrame(buf, rect{0, 0, w, h}, func() {
					fillFast(buf, rect{0, 0, w, h}, clrCard)
				})
			})
			if counts[2] != 1 || paintBuffers[key].dc != 0 {
				t.Fatal("buffer failure did not discard cache")
			}
			if len(live) != 0 || counts[0] != counts[1] {
				t.Fatalf("buffer releases: allocations=%d releases=%d live=%v", counts[0], counts[1], live)
			}
			expectPixel(t, dc, 25, 20, clrCard)
			expectPixel(t, dc, 19, 20, clrBg)
		})
	}
}
