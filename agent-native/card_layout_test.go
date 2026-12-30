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
