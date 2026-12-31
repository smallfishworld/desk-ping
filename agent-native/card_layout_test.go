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
		{"", 140}, {"短正文", 168}, {"一\n二\n三", 194}, {strings.Repeat("长", 2000), 224},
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
		for _, w := range []int32{250, 420, 600} {
			for _, body := range []string{"", "短正文", "一\n二\n三", strings.Repeat("长", 2000)} {
				h := p(noticeCardHeight(body))
				g := notificationFooterGeometry(p(w), h, dpi)
				if g.buttonRight-g.buttonLeft != p(132) || g.buttonBottom-g.buttonTop != p(36) || g.buttonTop < g.top || g.bodyBottom >= g.top || g.bodyBottom < p(58) || g.statusLeft <= g.buttonRight || g.statusRight <= g.statusLeft || g.trackTop <= g.buttonBottom {
					t.Fatalf("width=%d dpi=%d geom=%+v", w, dpi, g)
				}
			}
		}
	}
}
