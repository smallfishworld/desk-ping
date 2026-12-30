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
		{"", 126}, {"短正文", 154}, {"一\n二\n三", 180}, {strings.Repeat("长", 2000), 210},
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
