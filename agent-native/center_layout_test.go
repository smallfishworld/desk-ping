package main

import "testing"

func TestCenterBodyHeight(t *testing.T) {
	for _, scale := range []int32{1, 2, 3} {
		if got := centerBodyHeight(1, 17*scale, 200*scale, 6*scale); got != 23*scale {
			t.Fatalf("short body %d", got)
		}
		if got := centerBodyHeight(1000, 17*scale, 200*scale, 6*scale); got != 200*scale {
			t.Fatalf("long body %d", got)
		}
	}
	if got := centerBodyHeight(1<<30, 30, 50, 6); got != 50 {
		t.Fatal(got)
	}
}
func TestCenterThumb(t *testing.T) {
	if _, size := centerThumb(4, 0, 5, 100, 20); size != 0 {
		t.Fatal("unneeded scrollbar")
	}
	if off, size := centerThumb(100, 95, 5, 100, 20); off != 80 || size != 20 {
		t.Fatalf("bottom %d %d", off, size)
	}
	if off, size := centerThumb(100, -5, 5, 100, 20); off != 0 || size != 20 {
		t.Fatalf("top %d %d", off, size)
	}
}
func TestCenterWheel(t *testing.T) {
	if lines, rem := centerWheelStep(0, 60); lines != 0 || rem != 60 {
		t.Fatal(lines, rem)
	}
	if lines, rem := centerWheelStep(60, 60); lines != 3 || rem != 0 {
		t.Fatal(lines, rem)
	}
	if lines, rem := centerWheelStep(-60, -180); lines != -6 || rem != 0 {
		t.Fatal(lines, rem)
	}
}

func TestCenterThumbPosition(t *testing.T) {
	if n := centerThumbPosition(100, 5, 100, 20, 80); n != 95 {
		t.Fatal(n)
	}
	if n := centerThumbPosition(100, 5, 100, 20, -3); n != 0 {
		t.Fatal(n)
	}
	if n := centerThumbPosition(2, 5, 100, 20, 60); n != 0 {
		t.Fatal(n)
	}
}

func TestCenterDetailMinimum150DPI(t *testing.T) {
	// Minimum 700×480 DIP, title bar is 40 DIP. At 150% the
	// 14pt two-line title gets at least 78 native pixels.
	px := func(dip int32) int32 { return dip * 144 / 96 }
	const bodyArea int32 = 480 - 40
	if px(centerTitleBottom-centerTitleTop) < 78 {
		t.Fatal("two-line title clipped")
	}
	if centerDetailDivider <= centerTitleBottom || centerBodyTop <= centerDetailDivider {
		t.Fatal("header overlap")
	}
	maxBody := centerBodyLimit(bodyArea, true)
	if maxBody < 36 {
		t.Fatal("long body inaccessible")
	}
	linkBottom := px(centerBodyTop) + px(maxBody) + px(22) + px(27)
	if linkBottom > px(bodyArea-92) {
		t.Fatal("report link overlaps footer")
	}
	if centerBodyLimit(bodyArea, false) <= maxBody {
		t.Fatal("no-link body fails to use space")
	}
}

func TestCenterListWheelBounds(t *testing.T) {
	for _, c := range []struct{ count, page, top, step, want int32 }{
		{100, 5, 90, -1000, 95},
		{100, 5, 95, -3, 95},
		{100, 5, 2, 20, 0},
		{4, 5, 0, -100, 0},
		{0, 5, 0, -3, 0},
		{100, 5, 50, -3, 53},
	} {
		if got := centerListTop(c.count, c.page, c.top, c.step); got != c.want {
			t.Fatalf("%+v got %d", c, got)
		}
	}
}

func TestCenterRowHeightHighDPI(t *testing.T) {
	for _, c := range []struct{ dpi, height int32 }{{96, 88}, {144, 132}, {192, 176}, {240, 220}, {288, 255}, {384, 255}, {480, 255}} {
		h := centerRowHeight(c.dpi)
		if h != c.height {
			t.Fatalf("%+v got %d", c, h)
		}
		if centerRowDPI(c.dpi) > c.dpi || centerRowDIP*centerRowDPI(c.dpi)/96 > 255 {
			t.Fatal("row font scaling exceeds cap")
		}
		if p := func(n int32) int32 { return n * h / centerRowDIP }; p(57) >= h-p(7)-p(1) {
			t.Fatal("preview clipped")
		}
	}
}

func TestCenterResponsiveSplit(t *testing.T) {
	for _, c := range []struct{ width, left int32 }{
		{600, 230}, {700, 259}, {720, 266}, {880, 325}, {1000, 370}, {1060, 392}, {1080, 399},
		{1440, 460}, {1920, 460}, {2560, 460}, {3840, 460},
	} {
		got := centerSplit(c.width)
		if got != c.left || c.width-got < 370 {
			t.Fatalf("split %d: %d want %d", c.width, got, c.left)
		}
	}
	// A 4K monitor at 100%,150%,200% DPI keeps the same logical
	// upper list width, scaled to native pixels.
	for _, dpi := range []int32{96, 144, 192, 288} {
		logical := 3840 * 96 / dpi
		if centerSplit(logical) != 460 {
			t.Fatalf("4K DPI %d split changed", dpi)
		}
	}
}

func TestCenterUnreadMarkerGeometry(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192, 288, 384} {
		h := centerRowHeight(dpi)
		unread := centerRowMarker(h, false)
		read := centerRowMarker(h, true)
		if !unread.visible || read.visible || unread.contentLeft != read.contentLeft || unread.left+unread.diameter >= unread.contentLeft || unread.diameter != 6*h/centerRowDIP || unread.top < h*9/centerRowDIP || unread.top+unread.diameter > h*30/centerRowDIP {
			t.Fatalf("dpi=%d unread=%+v read=%+v", dpi, unread, read)
		}
	}
}

// Validate the same footer geometry used by the native controls, including
// physical coordinates after one DIP-to-pixel conversion.
func TestCenterWideSplitActions(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192, 288} {
		p := func(n int32) int32 { return n * dpi / 96 }
		for _, w := range []int32{600, 700, 720, 880, 1080, 1440, 1920, 2560} {
			split := centerSplit(w)
			b := centerFooterButtons(w)
			cell := max(54, (split-64)/3)
			if p(35+2*(cell+3)+cell) > p(split-20) || p(b.readLeft) < p(split+18) || p(b.readLeft)+p(b.secondaryWidth) >= p(b.copyLeft) || p(b.copyLeft)+p(b.secondaryWidth) >= p(b.openLeft) || p(b.openLeft)+p(b.openWidth) != p(w-36) || b.openWidth < 100 || w-split-66 < 300 {
				t.Fatalf("width=%d dpi=%d split=%d footer=%+v", w, dpi, split, b)
			}
		}
	}
}
