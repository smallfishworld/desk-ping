package main

type menuEntry struct {
	id        int
	label     string
	badge     string
	checked   bool
	danger    bool
	separator bool
	top       int32
	bottom    int32
}

func trayMenuPosition(px, py, w, h, left, top, right, bottom, margin int32) (int32, int32) {
	x, y := px, py-h
	if x+w > right-margin {
		x = px - w
	}
	if y < top+margin {
		y = py
	}
	return max(left+margin, min(x, right-w-margin)), max(top+margin, min(y, bottom-h-margin))
}
func menuNext(items []menuEntry, current, direction int) int {
	if len(items) == 0 {
		return -1
	}
	if current < 0 || current >= len(items) {
		if direction < 0 {
			current = 0
		} else {
			current = len(items) - 1
		}
	}
	for i := 0; i < len(items); i++ {
		current = (current + direction + len(items)) % len(items)
		if !items[current].separator {
			return current
		}
	}
	return -1
}

func menuHit(items []menuEntry, y int32) int {
	for i, item := range items {
		if !item.separator && y >= item.top && y < item.bottom {
			return i
		}
	}
	return -1
}
