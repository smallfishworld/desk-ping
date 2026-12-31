package main

func centerBodyHeight(lines, lineHeight, limit, padding int32) int32 {
	if limit <= 0 {
		return 0
	}
	if lines < 1 {
		lines = 1
	}
	if lineHeight < 1 {
		lineHeight = 1
	}
	return int32(min(int64(limit), int64(lines)*int64(lineHeight)+int64(padding)))
}

func centerThumb(count, top, page, height, minThumb int32) (offset, size int32) {
	if count <= page || page <= 0 || height <= 0 {
		return 0, 0
	}
	size = min(height, max(minThumb, int32(int64(height)*int64(page)/int64(count))))
	top = max(0, min(top, count-page))
	offset = int32(int64(height-size) * int64(top) / int64(count-page))
	return
}

func centerWheelStep(remainder, delta int) (lines, next int) {
	accumulated := remainder + delta
	return accumulated / 120 * 3, accumulated % 120
}

func centerThumbPosition(count, page, height, size, offset int32) int32 {
	travel := height - size
	if count <= page || travel <= 0 {
		return 0
	}
	offset = max(0, min(offset, travel))
	return int32(int64(offset) * int64(count-page) / int64(travel))
}

// Notification-center detail geometry, in logical 96-DPI units.
// Two lines at size 14pt retain 52 DIP, with source, divider and body below.
const (
	centerTitleTop      int32 = 123
	centerTitleBottom   int32 = 175
	centerDetailDivider int32 = 201
	centerBodyTop       int32 = 210
)

func centerBodyLimit(h int32, link bool) int32 {
	reserve := int32(106)
	if link {
		reserve = 167
	}
	return max(0, h-centerBodyTop-reserve)
}
func centerListTop(count, page, top, step int32) int32 {
	if count <= 0 {
		return 0
	}
	last := max(0, count-max(1, page))
	return int32(max(int64(0), min(int64(last), int64(top)-int64(step))))
}

// LBS_OWNERDRAWFIXED has a documented physical 255-pixel height limit.
const centerRowDIP int32 = 88

func centerRowHeight(dpi int32) int32 {
	return max(1, min(255, centerRowDIP*dpi/96))
}
func centerRowDPI(dpi int32) int32 {
	return min(dpi, 255*96/centerRowDIP)
}

// Match the reference's roughly 36% list at normal window sizes, while
// retaining the existing 386-DIP readability cap for maximized windows.
// Extra horizontal space belongs to the full message, not an oversized
// list of one-line titles and summaries.
func centerSplit(w int32) int32 {
	return min(386, max(230, w*36/100))
}

type centerRowMarkerGeometry struct {
	left, top, diameter, contentLeft int32
	visible                          bool
}

// Use physical row height to honor the owner-draw height cap and row-font scaling.
func centerRowMarker(rowHeight int32, read bool) centerRowMarkerGeometry {
	p := func(n int32) int32 { return n * rowHeight / centerRowDIP }
	d := max(1, p(6))
	return centerRowMarkerGeometry{p(4) + p(6), p(1) + p(19) - d/2, d, p(4) + p(21), !read}
}
