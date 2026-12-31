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
		return 116
	}
	if lines == 1 {
		return 130
	}
	return min(cardMaxHeightDIP, 148+min(4, max(0, lines-2))*18)
}

// Includes the exact rendered height in case font metrics or wrapping differ.
func measuredNoticeCardHeight(bodyHeight, lineHeight, dpi int32) int32 {
	p := func(n int32) int32 { return n * dpi / 96 }
	lines := max(1, (bodyHeight+max(1, lineHeight)-1)/max(1, lineHeight))
	return min(p(cardMaxHeightDIP), max(p(noticeCardHeightForLines(lines)), p(58+cardFooterHeightDIP+3)+bodyHeight))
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

const (
	cardWidthDIP        int32 = 388
	cardFooterHeightDIP int32 = 42
	cardMaxHeightDIP    int32 = 208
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
	return cardFooterGeometry{top, top - p(3), left, height - p(8) - p(30), right, height - p(8), margin, max(margin, left-gap), height - p(3), compact}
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
	if hasURL && width >= labelWidth+p(12)+p(7)+p(8) {
		arrow, gap = p(12), p(7)
	}
	labelWidth = min(width, labelWidth)
	group := labelWidth + gap + arrow
	left := footer.buttonLeft + (width-group)/2
	return cardActionContent{left, left + labelWidth, left + labelWidth + gap, arrow}
}
