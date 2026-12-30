package main

import "testing"

func TestSettingsGatewayInputs(t *testing.T) {
	for _, width := range []int32{350, 420, 512, 600, 800, 1000} {
		for _, dpi := range []int32{96, 120, 144, 192} {
			p := func(n int32) int32 { return n * dpi / 96 }
			host, port := settingsGatewayInputs(width)
			if host.right >= port.left || port.right > width || host.right <= host.left || port.right <= port.left {
				t.Fatalf("bad fields %d: %+v %+v", width, host, port)
			}
			for _, g := range []settingsInputGeometry{host, port} {
				if p(g.editLeft()) <= p(g.left) || p(g.editLeft())+p(g.editWidth()) >= p(g.right) {
					t.Fatalf("field outside frame %d/%d: %+v", width, dpi, g)
				}
			}
		}
	}
}
