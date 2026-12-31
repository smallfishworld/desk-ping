package main

import (
	"strings"
	"testing"
)

func TestNoticeCardHeight(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int32
	}{
		{"", 126}, {"短正文", 144}, {"一\n二", 154}, {"一\n二\n三", 172}, {strings.Repeat("长正文\n", 2000), 224}, {strings.Repeat("长", 2000), 224},
	} {
		if got := noticeCardHeight(tc.body); got != tc.want {
			t.Errorf("height=%d want %d", got, tc.want)
		}
	}
}

func TestNotificationHeaderGeometry(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, width := range []int32{250, 420, 800} {
			w := width * dpi / 96
			g := notificationHeaderGeometry(w, dpi)
			if g.closes(g.pinLeft, 13*dpi/96) || g.closes(g.pinLeft+g.pinSize, 25*dpi/96) || !g.closes(g.closeLeft, g.closeBottom) || g.closes(g.closeLeft-1, g.closeBottom) || g.timeRight >= g.closeLeft {
				t.Fatalf("width=%d dpi=%d: %+v", width, dpi, g)
			}
		}
	}
}

func TestNotificationFooterGeometry(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192, 288} {
		p := func(n int32) int32 { return n * dpi / 96 }
		for _, w := range []int32{100, 140, 180, 200, 220, 250, 420, 600} {
			for _, body := range []string{"", "短正文", "一\n二\n三", strings.Repeat("长", 2000)} {
				h := p(noticeCardHeight(body))
				g := notificationFooterGeometry(p(w), h, dpi)
				if g.buttonBottom-g.buttonTop != p(34) || g.buttonTop < g.top || g.bodyBottom >= g.top || g.bodyBottom < p(58) || g.statusRight > g.buttonLeft || g.trackTop <= g.buttonBottom || g.buttonRight > p(w) || g.buttonLeft >= g.buttonRight {
					t.Fatalf("width=%d dpi=%d geom=%+v", w, dpi, g)
				}
				if w == 420 && (g.buttonRight-g.buttonLeft != p(124) || g.buttonRight != p(w)-p(14) || h-g.buttonBottom != p(9) || g.compactStatus) {
					t.Fatalf("normal geometry %+v", g)
				}
				if w == 200 && !g.compactStatus {
					t.Fatalf("expected compact status %+v", g)
				}
				for _, link := range []bool{false, true} {
					c := notificationActionContent(g, dpi, p(52), link)
					if c.labelLeft < g.buttonLeft || c.labelRight > g.buttonRight || c.labelRight-c.labelLeft != min(p(52), g.buttonRight-g.buttonLeft) || (!link && c.arrowSize != 0) || (c.arrowSize > 0 && (c.arrowLeft < c.labelRight || c.arrowLeft+c.arrowSize > g.buttonRight)) {
						t.Fatalf("action %+v footer %+v", c, g)
					}
					if w == 420 && link && c.arrowSize == 0 {
						t.Fatal("missing external arrow")
					}
				}
			}
		}
	}
}

func TestMeasuredNoticeCardHeight(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192, 288} {
		p := func(n int32) int32 { return n * dpi / 96 }
		for lines := int32(1); lines <= 12; lines++ {
			line := p(16)
			height := measuredNoticeCardHeight(lines*line, line, dpi)
			g := notificationFooterGeometry(p(420), height, dpi)
			if height < p(noticeCardHeightForLines(lines)) || height > p(cardMaxHeightDIP) || g.bodyBottom-p(58) < min(lines*line, p(cardMaxHeightDIP)-p(cardFooterHeightDIP)-p(3)-p(58)) {
				t.Fatalf("dpi=%d lines=%d footer=%+v", dpi, lines, g)
			}
		}
	}
}

func TestNoticeCardHeightBoundedAtExtremeDPI(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192, 288, 384, 768} {
		p := func(n int32) int32 { return n * dpi / 96 }
		h := measuredNoticeCardHeight(p(30000), p(16), dpi)
		if h != p(cardMaxHeightDIP) {
			t.Fatalf("dpi=%d height=%d", dpi, h)
		}
		g := notificationFooterGeometry(p(420), h, dpi)
		if g.bodyBottom >= g.top || g.top > g.buttonTop || g.buttonBottom >= g.trackTop {
			t.Fatalf("footer overlap dpi=%d geometry=%+v", dpi, g)
		}
	}
}
