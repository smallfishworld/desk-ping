package main

import "strings"

// Allocate additional bounded space for multi-line notification bodies.
func noticeCardHeight(body string) int32 {
	if body == "" {
		return 140
	}
	lines := int32(0)
	for _, line := range strings.Split(body, "\n") {
		lines += max(1, int32((len([]rune(line))+30)/31))
		if lines >= 5 {
			break
		}
	}
	return 140 + min(84, max(28, lines*18))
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

const cardFooterHeightDIP int32 = 50

type cardFooterGeometry struct {
	top, bodyBottom, buttonLeft, buttonTop, buttonRight, buttonBottom, statusLeft, statusRight, trackTop int32
}

func notificationFooterGeometry(width, height, dpi int32) cardFooterGeometry {
	p := func(n int32) int32 { return n * dpi / 96 }
	top := height - p(cardFooterHeightDIP)
	left := p(14)
	right := max(left, min(left+p(132), width-p(96)))
	return cardFooterGeometry{top, top - p(6), left, height - p(7) - p(36), right, height - p(7), right + p(8), width - p(14), height - p(3)}
}
