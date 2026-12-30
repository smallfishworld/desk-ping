package main

import "testing"

func TestMenuNextSkipsSeparators(t *testing.T) {
	items := []menuEntry{{id: 4}, {separator: true}, {id: 5}, {separator: true}}
	for _, c := range []struct{ current, dir, want int }{{-1, 1, 0}, {-1, -1, 2}, {0, 1, 2}, {2, 1, 0}, {0, -1, 2}, {2, -1, 0}} {
		if got := menuNext(items, c.current, c.dir); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
	if menuNext([]menuEntry{{separator: true}}, -1, 1) != -1 {
		t.Fatal("separator selected")
	}
}
func TestTrayMenuPositionNegativeMonitor150Percent(t *testing.T) {
	// Secondary monitor sits left of primary; coordinates use physical pixels.
	x, y := trayMenuPosition(-20, 1040, 384, 372, -1920, 0, 0, 1040, 6)
	if x != -404 || y != 662 {
		t.Fatalf("bottom-right position = %d,%d", x, y)
	}
	x, y = trayMenuPosition(-1920, 0, 384, 372, -1920, 0, 0, 1040, 6)
	if x != -1914 || y != 6 {
		t.Fatalf("top-left position = %d,%d", x, y)
	}
}

func TestMenuHitBoundaries(t *testing.T) {
	items := []menuEntry{{top: 95, bottom: 141}, {separator: true, top: 141, bottom: 154}, {top: 154, bottom: 200}}
	for y, want := range map[int32]int{94: -1, 95: 0, 140: 0, 141: -1, 153: -1, 154: 2, 199: 2, 200: -1} {
		if got := menuHit(items, y); got != want {
			t.Errorf("y=%d: got %d want %d", y, got, want)
		}
	}
}
