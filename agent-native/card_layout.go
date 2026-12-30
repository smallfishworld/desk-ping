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
