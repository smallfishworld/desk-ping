package main

type settingsInputGeometry struct {
	left, right int32
}

func (g settingsInputGeometry) editLeft() int32  { return g.left + 8 }
func (g settingsInputGeometry) editWidth() int32 { return max(1, g.right-g.left-16) }

// Work in DIPs; both the input frames and actual child Edit HWNDs use these bounds.
func settingsGatewayInputs(width int32) (host, port settingsInputGeometry) {
	right := width - 34
	split := max(110, right-162)
	return settingsInputGeometry{34, split - 10}, settingsInputGeometry{split, right}
}
