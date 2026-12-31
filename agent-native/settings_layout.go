package main

type settingsInputGeometry struct {
	left, right int32
}

func (g settingsInputGeometry) editLeft() int32  { return g.left + 10 }
func (g settingsInputGeometry) editWidth() int32 { return max(1, g.right-g.left-20) }

// Work in DIPs; both the input frames and actual child Edit HWNDs use these bounds.
func settingsGatewayInputs(width int32) (host, port settingsInputGeometry) {
	left := uiMargin + uiCardPad
	right := width - (uiMargin + uiCardPad)
	split := max(116, right-160)
	return settingsInputGeometry{left, split - uiGapMd}, settingsInputGeometry{split, right}
}
