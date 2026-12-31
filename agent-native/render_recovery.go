package main

import "time"

const (
	d2dDefault     uint32 = 0
	d2dSoftware    uint32 = 1
	renderCooldown        = 500 * time.Millisecond
)

// Owned by the window thread. A failed automatic repaint must not start a paint loop.
type renderRecovery struct {
	targetType uint32
	retryAfter time.Time
}

func (r *renderRecovery) failed(now time.Time) bool {
	arm := r.retryAfter.IsZero()
	r.retryAfter = now.Add(renderCooldown)
	return arm
}

// A successful title bar alone does not prove the failing body DC recovered.
// Rearm only after a quiet interval so mixed good/bad DCs cannot spin the timer.
func (r *renderRecovery) presented(now time.Time) {
	if !now.Before(r.retryAfter.Add(renderCooldown)) {
		r.retryAfter = time.Time{}
	}
}

func (r *renderRecovery) createTarget(create func(uint32) bool) bool {
	if create(r.targetType) {
		return true
	}
	if r.targetType == d2dSoftware {
		return false
	}
	r.targetType = d2dSoftware
	return create(d2dSoftware)
}
