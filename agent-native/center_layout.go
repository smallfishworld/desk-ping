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
