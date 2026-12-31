package main

import "strings"

// Allocate additional bounded space for multi-line notification bodies.
func noticeCardHeight(body string) int32 {
	if body == "" {
		return noticeCardHeightForLines(0)
	}
	lines := int32(0)
	for _, line := range strings.Split(body, "\n") {
		lines += max(1, int32((len([]rune(line))+30)/31))
		if lines >= 8 {
			break
		}
	}
	return noticeCardHeightForLines(lines)
}

func noticeCardHeightForLines(lines int32) int32 {
	if lines <= 0 {
		return 92
	}
	if lines == 1 {
		return 110
	}
	return min(cardMaxHeightDIP, 128+min(3, max(0, lines-2))*18)
}

// Includes the exact rendered height so emoji slightly taller than sample text
// do not round a 2-line body up into an extra phantom line.
func measuredNoticeCardHeight(bodyHeight, lineHeight, dpi int32) int32 {
	p := func(n int32) int32 { return n * dpi / 96 }
	needed := p(cardBodyTopDIP+cardFooterHeightDIP+cardBodyGapDIP) + max(0, bodyHeight)
	return min(p(cardMaxHeightDIP), max(p(noticeCardHeightForLines(1)), needed))
}

type cardHeaderGeometry struct {
	closeLeft, closeBottom, pinLeft, pinSize, timeLeft, timeRight int32
}

func notificationHeaderGeometry(width, dpi int32) cardHeaderGeometry {
	p := func(n int32) int32 { return n * dpi / 96 }
	closeLeft := width - p(40)
	return cardHeaderGeometry{closeLeft, p(30), closeLeft - p(20), p(12), width - p(96), closeLeft - p(4)}
}

func (g cardHeaderGeometry) closes(x, y int32) bool {
	return x >= g.closeLeft && y <= g.closeBottom
}

const (
	cardWidthDIP        int32 = 388
	cardBodyTopDIP      int32 = 52
	cardBodyGapDIP      int32 = 4
	cardFooterHeightDIP int32 = 36
	cardButtonHeightDIP int32 = 26
	cardMaxHeightDIP    int32 = 176
)

type cardFooterGeometry struct {
	top, bodyBottom, buttonLeft, buttonTop, buttonRight, buttonBottom, statusLeft, statusRight, trackTop int32
	compactStatus                                                                                        bool
}

func notificationFooterGeometry(width, height, dpi int32) cardFooterGeometry {
	p := func(n int32) int32 { return n * dpi / 96 }
	top := height - p(cardFooterHeightDIP)
	margin := min(p(14), max(0, (width-p(60))/2))
	right := max(margin, width-margin)
	available := right - margin
	compact := available < p(116+8+100)
	statusReserve := p(100)
	if compact {
		statusReserve = p(44)
	}
	gap := p(8)
	if available < p(64)+gap+statusReserve {
		statusReserve, gap = 0, 0
	}
	buttonWidth := min(p(116), max(0, available-statusReserve-gap))
	left := right - buttonWidth
	buttonBottom := height - p(6)
	return cardFooterGeometry{top, top - p(cardBodyGapDIP), left, buttonBottom - p(cardButtonHeightDIP), right, buttonBottom, margin, max(margin, left-gap), height - p(3), compact}
}

type cardActionContent struct {
	labelLeft, labelRight, arrowLeft, arrowSize int32
}

// Center the measured label and optional arrow as a group. Never reserve icon
// space when the label would be truncated.
func notificationActionContent(footer cardFooterGeometry, dpi, labelWidth int32, hasURL bool) cardActionContent {
	p := func(n int32) int32 { return n * dpi / 96 }
	width := footer.buttonRight - footer.buttonLeft
	arrow, gap := int32(0), int32(0)
	if hasURL && width >= labelWidth+p(11)+p(7)+p(8) {
		arrow, gap = p(11), p(7)
	}
	labelWidth = min(width, labelWidth)
	group := labelWidth + gap + arrow
	left := footer.buttonLeft + (width-group)/2
	return cardActionContent{left, left + labelWidth, left + labelWidth + gap, arrow}
}
