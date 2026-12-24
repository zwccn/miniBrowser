package layout

// floatItem 记录一个浮动盒占据的边界区域（含 padding/border）。
type floatItem struct {
	rect Rect
	side string // "left" | "right"
}

// floatContext 维护一个块格式化上下文内的浮动占位区。
// 浮动本身不占常规流高度，但会缩小同行后续块与行内内容的可用宽度。
type floatContext struct {
	left, right float64 // 容器内容盒的左右绝对边界
	items       []floatItem
}

func newFloatContext(left, right float64) *floatContext {
	return &floatContext{left: left, right: right}
}

// insetsAt 返回 y 所在水平带被左右浮动占据的宽度。
func (f *floatContext) insetsAt(y float64) (left, right float64) {
	if f == nil {
		return 0, 0
	}
	for _, it := range f.items {
		if it.rect.Y > y+0.5 || it.rect.Y+it.rect.H <= y+0.5 {
			continue
		}
		switch it.side {
		case "left":
			if w := it.rect.X + it.rect.W - f.left; w > left {
				left = w
			}
		case "right":
			if w := f.right - it.rect.X; w > right {
				right = w
			}
		}
	}
	limit := f.right - f.left
	if left > limit {
		left = limit
	}
	if right > limit-left {
		right = limit - left
	}
	return left, right
}

// bottom 返回所有底部仍低于 y 的浮动中最靠下的边界。
func (f *floatContext) bottom(y float64) float64 {
	if f == nil {
		return y
	}
	bottom := y
	for _, it := range f.items {
		if it.rect.Y+it.rect.H > bottom {
			bottom = it.rect.Y + it.rect.H
		}
	}
	return bottom
}

// clearBottom 返回 clear 要求的最小 y 坐标。
func (f *floatContext) clearBottom(y float64, clear string) float64 {
	if f == nil || clear == "none" {
		return y
	}
	out := y
	for _, it := range f.items {
		if it.rect.Y+it.rect.H <= y {
			continue
		}
		if clear == "both" || clear == it.side {
			if it.rect.Y+it.rect.H > out {
				out = it.rect.Y + it.rect.H
			}
		}
	}
	return out
}

// overlapBottom 返回与 r 相交的第一个浮动的底部；无重叠时返回 0。
func (f *floatContext) overlapBottom(r Rect) float64 {
	for _, it := range f.items {
		if r.X < it.rect.X+it.rect.W-0.5 && r.X+r.W > it.rect.X+0.5 &&
			r.Y < it.rect.Y+it.rect.H-0.5 && r.Y+r.H > it.rect.Y+0.5 {
			return it.rect.Y + it.rect.H
		}
	}
	return 0
}

func (b *Box) borderRect() Rect {
	return Rect{
		X: b.Rect.X - b.Padding.Left - b.BorderWidth,
		Y: b.Rect.Y - b.Padding.Top - b.BorderWidth,
		W: b.Rect.W + b.Padding.Left + b.Padding.Right + 2*b.BorderWidth,
		H: b.Rect.H + b.Padding.Top + b.Padding.Bottom + 2*b.BorderWidth,
	}
}

// layoutFloat 按 CSS 2.1 §9.5 摆放左/右浮动盒，避开已存在的浮动。
func (s *layoutSession) layoutFloat(b *Box, fc *flowCtx) {
	c := fc.ctx
	c.ContainingW = fc.contentW
	mar := b.Style.Margin.Resolve(c)
	pad := b.Style.Padding.Resolve(c)
	bw := b.Style.BorderWidth
	b.Margin, b.Padding, b.BorderWidth, b.BorderRadius = mar, pad, bw, b.Style.BorderRadius

	// shrink-to-fit 宽度（CSS 2.1 §10.3.5）
	insetL, insetR := fc.floats.insetsAt(fc.y)
	avail := fc.contentW - insetL - insetR
	if avail < 0 {
		avail = 0
	}
	outerW := avail + mar.Left + mar.Right
	if !b.Style.Width.IsAuto() {
		outerW = b.Style.Width.Resolve(c)
		if b.Style.BoxSizing != "border-box" {
			outerW += pad.Left + pad.Right + bw*2
		}
		outerW += mar.Left + mar.Right
	} else {
		pref, _ := s.inlineSize(b)
		if pref+pad.Left+pad.Right+bw*2+mar.Left+mar.Right < outerW {
			outerW = pref + pad.Left + pad.Right + bw*2 + mar.Left + mar.Right
		}
	}
	if !b.Style.MaxWidth.IsAuto() {
		maxW := b.Style.MaxWidth.Resolve(c) + mar.Left + mar.Right
		if b.Style.BoxSizing != "border-box" {
			maxW += pad.Left + pad.Right + bw*2
		}
		if maxW < outerW {
			outerW = maxW
		}
	}
	if outerW < 0 {
		outerW = 0
	}

	y := fc.y
	for attempt := 0; attempt < 32; attempt++ {
		insetL, insetR = fc.floats.insetsAt(y)
		x := fc.x + insetL
		if b.Style.Float == "right" {
			x = fc.x + fc.contentW - insetR - outerW
		}
		s.layoutBox(b, x, y, outerW, fc.viewportH, c)
		r := b.borderRect()
		if hit := fc.floats.overlapBottom(r); hit > y+0.5 {
			y = hit
			continue
		}
		fc.floats.items = append(fc.floats.items, floatItem{rect: r, side: b.Style.Float})
		return
	}
}
