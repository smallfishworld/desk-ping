package main

import (
	"slices"
	"testing"
	"time"
)

func TestRenderTargetSelection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		initial   uint32
		successAt int
		want      []uint32
	}{
		{"default", d2dDefault, 1, []uint32{0}},
		{"software", d2dDefault, 2, []uint32{0, 1}},
		{"unavailable", d2dDefault, 0, []uint32{0, 1}},
		{"software retry", d2dSoftware, 0, []uint32{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := renderRecovery{targetType: tc.initial}
			var calls []uint32
			ok := r.createTarget(func(kind uint32) bool {
				calls = append(calls, kind)
				return len(calls) == tc.successAt
			})
			if ok != (tc.successAt != 0) || !slices.Equal(calls, tc.want) || r.targetType != tc.want[len(tc.want)-1] {
				t.Fatalf("ok=%v calls=%v state=%+v", ok, calls, r)
			}
		})
	}
}

func TestRenderRetryBoundedUntilPresent(t *testing.T) {
	var r renderRecovery
	now := time.Unix(123, 0)
	if !r.failed(now) || r.retryAfter.Sub(now) != 500*time.Millisecond {
		t.Fatal("missing first retry")
	}
	for i := 0; i < 100; i++ {
		now = r.retryAfter
		r.presented(now)
		if r.failed(now) || !r.retryAfter.After(now) {
			t.Fatal("retry storm or lost cooldown")
		}
	}
	r.presented(r.retryAfter.Add(renderCooldown))
	if !r.retryAfter.IsZero() || !r.failed(now) {
		t.Fatal("successful frame did not rearm recovery")
	}
}
