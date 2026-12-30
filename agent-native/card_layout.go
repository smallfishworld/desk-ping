package main

import "strings"

// Allocate additional bounded space for multi-line notification bodies.
func noticeCardHeight(body string) int32 {
	if body == "" {
		return 126
	}
	lines := int32(0)
	for _, line := range strings.Split(body, "\n") {
		lines += max(1, int32((len([]rune(line))+30)/31))
		if lines >= 5 {
			break
		}
	}
	return 126 + min(84, max(28, lines*18))
}

type cardHeaderGeometry struct {
	closeLeft, closeBottom, pinLeft, pinSize, timeLeft, timeRight int32
}

func notificationHeaderGeometry(width, dpi int32) cardHeaderGeometry {
	p := func(n int32) int32 { return n * dpi / 96 }
	closeLeft := width - p(40)
	return cardHeaderGeometry{closeLeft, p(32), closeLeft - p(20), p(12), width - p(96), closeLeft - p(4)}
}

func (g cardHeaderGeometry) closes(x, y int32) bool {
	return x >= g.closeLeft && y <= g.closeBottom
}
