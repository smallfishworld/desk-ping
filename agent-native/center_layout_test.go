package main

import "testing"

func TestCenterBodyHeight(t *testing.T) {
	for _, scale := range []int32{1, 2, 3} {
		if got := centerBodyHeight(1, 17*scale, 200*scale, 6*scale); got != 23*scale {
			t.Fatalf("short body %d", got)
		}
		if got := centerBodyHeight(1000, 17*scale, 200*scale, 6*scale); got != 200*scale {
			t.Fatalf("long body %d", got)
		}
	}
	if got := centerBodyHeight(1<<30, 30, 50, 6); got != 50 {
		t.Fatal(got)
	}
}
func TestCenterThumb(t *testing.T) {
	if _, size := centerThumb(4, 0, 5, 100, 20); size != 0 {
		t.Fatal("unneeded scrollbar")
	}
	if off, size := centerThumb(100, 95, 5, 100, 20); off != 80 || size != 20 {
		t.Fatalf("bottom %d %d", off, size)
	}
	if off, size := centerThumb(100, -5, 5, 100, 20); off != 0 || size != 20 {
		t.Fatalf("top %d %d", off, size)
	}
}
func TestCenterWheel(t *testing.T) {
	if lines, rem := centerWheelStep(0, 60); lines != 0 || rem != 60 {
		t.Fatal(lines, rem)
	}
	if lines, rem := centerWheelStep(60, 60); lines != 3 || rem != 0 {
		t.Fatal(lines, rem)
	}
	if lines, rem := centerWheelStep(-60, -180); lines != -6 || rem != 0 {
		t.Fatal(lines, rem)
	}
}

func TestCenterThumbPosition(t *testing.T) {
	if n := centerThumbPosition(100, 5, 100, 20, 80); n != 95 {
		t.Fatal(n)
	}
	if n := centerThumbPosition(100, 5, 100, 20, -3); n != 0 {
		t.Fatal(n)
	}
	if n := centerThumbPosition(2, 5, 100, 20, 60); n != 0 {
		t.Fatal(n)
	}
}
