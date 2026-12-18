package main

import (
	"testing"
	"time"
)

func TestStickyQueueProgress(t *testing.T) {
	now := time.Now()
	active := []notice{
		{Level: "error", Received: now.Add(-30 * time.Second)},
		{Priority: "high", Received: now},
		{Priority: "critical", Received: now},
	}
	if yieldCard(active, 0, now) != -1 || yieldCard(active, 1, now.Add(-time.Second)) != -1 {
		t.Fatal("dismissed before demand or minimum visibility")
	}
	if yieldCard(active, 1, now) != 0 {
		t.Fatal("sticky cards blocked the next notice")
	}
	active[2].Priority = "normal"
	if yieldCard(active, 1, now) != -1 || yieldCard(active[:2], 1, now) != -1 {
		t.Fatal("a free or expiring slot should preserve sticky notices")
	}
}
