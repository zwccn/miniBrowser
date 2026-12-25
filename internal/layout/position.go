package layout

import (
	"gobrowser/internal/css"
)

// containingBlock 返回 b 的包含块（padding box 的绝对坐标与尺寸）。
// 依据 CSS 2.1 §10.1：absolute 取最近非 static 祖先的 padding edge；
// fixed 取视口；否则取初始包含块（视口）。
func (s *layoutSession) containingBlock(b *Box) Rect {
	if b.Style.Position == "fixed" {
		return Rect{X: 0, Y: 0, W: s.viewportW, H: s.viewportH}
	}
	for p := b.Parent; p != nil; p = p.Parent {
		if p.Style.Position != "static" {
			return Rect{
				X: p.Rect.X - p.Padding.Left - p.BorderWidth,
				Y: p.Rect.Y - p.Padding.Top - p.BorderWidth,
				W: p.Rect.W + p.Padding.Left + p.Padding.Right + 2*p.BorderWidth,
				H: p.Rect.H + p.Padding.Top + p.Padding.Bottom + 2*p.BorderWidth,
			}
		}
	}
	return Rect{X: 0, Y: 0, W: s.viewportW, H: s.viewportH}
}

// applyRelativeOffset 在常规流定位后平移 relative 盒及其整棵子树。
func (s *layoutSession) applyRelativeOffset(b *Box) {
	if b.Style.Position != "relative" {
		return
	}
	ctx := css.ResolveCtx{
		FontSize: b.Style.FontSize, RootFontSize: 16,
		ViewportW: s.viewportW, ViewportH: s.viewportH,
		ContainingW: b.ParentRectWidth(),
	}
	var dx, dy float64
	switch {
	case !b.Style.Left.IsAuto():
		dx = b.Style.Left.Resolve(ctx)
	case !b.Style.Right.IsAuto():
		dx = -b.Style.Right.Resolve(ctx)
	}
	switch {
	case !b.Style.Top.IsAuto():
		dy = b.Style.Top.Resolve(ctx)
	case !b.Style.Bottom.IsAuto():
		dy = -b.Style.Bottom.Resolve(ctx)
	}
	if dx == 0 && dy == 0 {
		return
	}
	shiftBox(b, dx, dy)
}

// shiftBox 递归平移 Box 及其所有内容（含列表标记）。
func shiftBox(b *Box, dx, dy float64) {
	if b == nil {
		return
	}
	b.Rect.X += dx
	b.Rect.Y += dy
	b.MarkerX += dx
	b.MarkerY += dy
	for _, c := range b.Children {
		shiftBox(c, dx, dy)
	}
}

// ParentRectWidth 返回父内容盒宽度，供相对偏移的百分比换算使用。
func (b *Box) ParentRectWidth() float64 {
	if b.Parent != nil {
		return b.Parent.Rect.W
	}
	return 0
}

// layoutPositioned 在常规流结束后摆放 absolute / fixed 元素。
func (s *layoutSession) layoutPositioned(root *Box, ctx css.ResolveCtx) {
	s.collectSticky(root)
	// 用索引遍历：摆放一个定位盒时会递归布局其内容并可能收集嵌套的 absolute/fixed 子元素，
	// 这些新元素需要继续定位，且其 containingBlock 依赖父盒已完成的几何。
	for i := 0; i < len(s.positioned); i++ {
		b := s.positioned[i]
		cb := s.containingBlock(b)
		c := css.ResolveCtx{
			FontSize: b.Style.FontSize, RootFontSize: ctx.RootFontSize,
			ViewportW: s.viewportW, ViewportH: s.viewportH,
			ContainingW: cb.W,
		}
		mar := b.Style.Margin.Resolve(c)
		pad := b.Style.Padding.Resolve(c)
		bw := b.Style.BorderWidth
		b.Margin, b.Padding, b.BorderWidth, b.BorderRadius = mar, pad, bw, b.Style.BorderRadius

		// 主尺寸：width 优先；否则 left+right 同时指定时由包含块推导；否则 shrink-to-fit
		outerW := cb.W - mar.Left - mar.Right
		if !b.Style.Width.IsAuto() {
			outerW = b.Style.Width.Resolve(c)
			if b.Style.BoxSizing != "border-box" {
				outerW += pad.Left + pad.Right + bw*2
			}
		} else if !b.Style.Left.IsAuto() && !b.Style.Right.IsAuto() {
			outerW = cb.W - b.Style.Left.Resolve(c) - b.Style.Right.Resolve(c) - mar.Left - mar.Right
		} else {
			pref, _ := s.inlineSize(b)
			if pref > outerW {
				pref = outerW
			}
			outerW = pref + pad.Left + pad.Right + bw*2 + mar.Left + mar.Right
		}
		if !b.Style.MaxWidth.IsAuto() {
			maxW := b.Style.MaxWidth.Resolve(c)
			if b.Style.BoxSizing != "border-box" {
				maxW += pad.Left + pad.Right + bw*2
			}
			if maxW < outerW {
				outerW = maxW
			}
		}
		if !b.Style.MinWidth.IsAuto() {
			minW := b.Style.MinWidth.Resolve(c)
			if b.Style.BoxSizing != "border-box" {
				minW += pad.Left + pad.Right + bw*2
			}
			if minW > outerW {
				outerW = minW
			}
		}
		if outerW < 0 {
			outerW = 0
		}
		contentW := outerW - pad.Left - pad.Right - bw*2 - mar.Left - mar.Right
		if contentW < 0 {
			contentW = 0
		}

		// 高度：height 显式值；top+bottom 同时指定且 height:auto 时由包含块推导
		var forcedH float64
		if !b.Style.Height.IsAuto() {
			forcedH = b.Style.Height.Resolve(c)
			if b.Style.BoxSizing == "border-box" {
				forcedH -= pad.Top + pad.Bottom + bw*2
				if forcedH < 0 {
					forcedH = 0
				}
			}
		} else if !b.Style.Top.IsAuto() && !b.Style.Bottom.IsAuto() {
			outerH := cb.H - b.Style.Top.Resolve(c) - b.Style.Bottom.Resolve(c) - mar.Top - mar.Bottom
			forcedH = outerH - pad.Top - pad.Bottom - bw*2
			if forcedH < 0 {
				forcedH = 0
			}
		}

		outerX := cb.X + mar.Left
		switch {
		case !b.Style.Left.IsAuto():
			outerX = cb.X + b.Style.Left.Resolve(c)
		case !b.Style.Right.IsAuto():
			outerX = cb.X + cb.W - b.Style.Right.Resolve(c) - outerW
		default:
			outerX = b.StaticX - mar.Left - pad.Left - bw
		}
		outerY := cb.Y + mar.Top
		switch {
		case !b.Style.Top.IsAuto():
			outerY = cb.Y + b.Style.Top.Resolve(c)
		case !b.Style.Bottom.IsAuto() && forcedH > 0:
			outerY = cb.Y + cb.H - b.Style.Bottom.Resolve(c) - (forcedH + pad.Top + pad.Bottom + bw*2 + mar.Top + mar.Bottom)
		default:
			outerY = b.StaticY - mar.Top - pad.Top - bw
		}
		contentX := outerX + bw + pad.Left
		contentY := outerY + bw + pad.Top
		s.layoutBoxContent(b, contentX, contentY, contentW, s.viewportH, c, forcedH)
		// bottom 指定、top auto 且高度由内容决定时，按实际高度反推 y
		if b.Style.Top.IsAuto() && !b.Style.Bottom.IsAuto() && forcedH == 0 {
			b.Rect.Y = cb.Y + cb.H - b.Style.Bottom.Resolve(c) - bw - pad.Bottom - b.Rect.H
		}

		// showModal() 打开的 <dialog> 在视口中居中，并绘制模态遮罩。
		if b.Modal {
			outerW := b.Rect.W + pad.Left + pad.Right + bw*2 + mar.Left + mar.Right
			outerH := b.Rect.H + pad.Top + pad.Bottom + bw*2 + mar.Top + mar.Bottom
			curX := b.Rect.X - bw - pad.Left - mar.Left
			curY := b.Rect.Y - bw - pad.Top - mar.Top
			dx := (s.viewportW-outerW)/2 - curX
			dy := (s.viewportH-outerH)/2 - curY
			if dx < 0 {
				dx = 0
			}
			if dy < 0 {
				dy = 0
			}
			shiftBox(b, dx, dy)
			b.Backdrop = &Rect{X: 0, Y: 0, W: s.viewportW, H: s.viewportH}
		}
	}
	s.layoutSticky()
	_ = root
}

// applyOverflowClip 在内容布局完成后记录 overflow 容器的 padding box 裁剪区。
func (s *layoutSession) applyOverflowClip(b *Box) {
	if b == nil || b.Style.Overflow == "visible" {
		return
	}
	b.Clip = &Rect{
		X: b.Rect.X - b.Padding.Left - b.BorderWidth,
		Y: b.Rect.Y - b.Padding.Top - b.BorderWidth,
		W: b.Rect.W + b.Padding.Left + b.Padding.Right + 2*b.BorderWidth,
		H: b.Rect.H + b.Padding.Top + b.Padding.Bottom + 2*b.BorderWidth,
	}
}

// collectSticky 从整棵渲染树收集 sticky 盒，覆盖常规流、Flex 与表格单元格。
func (s *layoutSession) collectSticky(b *Box) {
	if b == nil {
		return
	}
	if b.Style.Position == "sticky" {
		s.sticky = append(s.sticky, b)
	}
	for _, c := range b.Children {
		s.collectSticky(c)
	}
}

// layoutSticky 按 CSS Positioned Layout Level 3 的 sticky 约束调整常规流盒。
// 吸附视口取最近 overflow != visible 祖先的 padding box（否则取视口），
// 位置不得超出直接父盒的 padding box。
func (s *layoutSession) layoutSticky() {
	for _, b := range s.sticky {
		viewport := Rect{X: 0, Y: 0, W: s.viewportW, H: s.viewportH}
		var scroller *Box
		for p := b.Parent; p != nil; p = p.Parent {
			if p.Style.Overflow != "visible" && p.Clip != nil {
				viewport = *p.Clip
				scroller = p
				break
			}
		}
		// 约束矩形取滚动容器的 padding box（视觉固定），否则取直接父盒的 padding box
		bound := viewport
		if scroller != nil {
			bound = *scroller.Clip
		} else if b.Parent != nil {
			p := b.Parent
			bound = Rect{
				X: p.Rect.X - p.Padding.Left - p.BorderWidth,
				Y: p.Rect.Y - p.Padding.Top - p.BorderWidth,
				W: p.Rect.W + p.Padding.Left + p.Padding.Right + 2*p.BorderWidth,
				H: p.Rect.H + p.Padding.Top + p.Padding.Bottom + 2*p.BorderWidth,
			}
		}
		scrollX, scrollY := 0.0, 0.0
		for p := b.Parent; p != nil; p = p.Parent {
			scrollX += p.ScrollX
			scrollY += p.ScrollY
			if p == scroller {
				break
			}
		}
		outerW := b.Rect.W + b.Padding.Left + b.Padding.Right + b.BorderWidth*2
		outerH := b.Rect.H + b.Padding.Top + b.Padding.Bottom + b.BorderWidth*2
		outerX := b.Rect.X - b.Padding.Left - b.BorderWidth - scrollX
		outerY := b.Rect.Y - b.Padding.Top - b.BorderWidth - scrollY
		c := css.ResolveCtx{
			FontSize: b.Style.FontSize, RootFontSize: 16,
			ViewportW: s.viewportW, ViewportH: s.viewportH, ContainingW: viewport.W,
		}
		var dx, dy float64
		switch {
		case !b.Style.Top.IsAuto():
			if want := viewport.Y + b.Style.Top.Resolve(c); outerY < want {
				dy = want - outerY
			}
		case !b.Style.Bottom.IsAuto():
			if want := viewport.Y + viewport.H - b.Style.Bottom.Resolve(c) - outerH; outerY > want {
				dy = want - outerY
			}
		}
		switch {
		case !b.Style.Left.IsAuto():
			if want := viewport.X + b.Style.Left.Resolve(c); outerX < want {
				dx = want - outerX
			}
		case !b.Style.Right.IsAuto():
			if want := viewport.X + viewport.W - b.Style.Right.Resolve(c) - outerW; outerX > want {
				dx = want - outerX
			}
		}
		// 约束在父盒 padding box 内（使用视觉坐标）
		if outerX+dx < bound.X {
			dx = bound.X - outerX
		}
		if maxDx := bound.X + bound.W - outerX - outerW; dx > maxDx {
			dx = maxDx
		}
		if outerY+dy < bound.Y {
			dy = bound.Y - outerY
		}
		if maxDy := bound.Y + bound.H - outerY - outerH; dy > maxDy {
			dy = maxDy
		}
		shiftBox(b, dx, dy)
	}
}

// ScrollbarWidth 是 overlay 滚动条的视觉宽度（不占用布局宽度，避免影响既有排版）。
const ScrollbarWidth = 10.0

// ScrollbarGeometry 描述一条 overlay 滚动条的轨道与滑块绝对坐标。
// 由 Box.Scrollbars 统一计算，paint 绘制与 event 命中测试共用，保证二者一致。
type ScrollbarGeometry struct {
	Vertical        bool
	Track           Rect    // 轨道矩形（累积 clip 的右侧或底部）
	Thumb           Rect    // 滑块矩形（绝对坐标；Thumb.H/W 为 0 表示仅轨道）
	MaxScroll       float64 // 对应轴的最大滚动偏移
	Interactive     bool    // 是否响应指针交互（both-edges 的反向 gutter 为 false）
	TrackColor      css.Color
	ThumbColor      css.Color
	HasTrackColor   bool
	HasThumbColor   bool
	TrackRadius     float64
	ThumbRadius     float64
}

// Scrollbars 返回本盒在给定累积裁剪区下的可见滚动条几何。
// clip 为祖先与本盒 padding box 裁剪区的交集，与 paint.Build 中的 childCtx.clip 一致。
func (b *Box) Scrollbars(clip *Rect) []ScrollbarGeometry {
	if b == nil || clip == nil || (!b.HasVScroll && !b.HasHScroll) {
		return nil
	}
	sbW := b.Style.ScrollbarWidth
	if sbW <= 0 || sbW > 64 {
		sbW = ScrollbarWidth
	}
	gutter := b.Style.ScrollbarGutter != "auto"
	base := ScrollbarGeometry{
		TrackColor:    b.Style.ScrollbarTrackColor,
		ThumbColor:    b.Style.ScrollbarThumbColor,
		HasTrackColor: b.Style.HasScrollbarTrackColor,
		HasThumbColor: b.Style.HasScrollbarThumbColor,
		TrackRadius:   b.Style.ScrollbarTrackRadius,
		ThumbRadius:   b.Style.ScrollbarThumbRadius,
		Interactive:   true,
	}
	var out []ScrollbarGeometry
	if b.HasVScroll && (b.ContentH > b.ClientH || gutter) {
		trackH := b.ClientH
		thumbH := trackH
		maxScroll := b.ContentH - b.ClientH
		if maxScroll > 0 {
			thumbH = trackH * b.ClientH / b.ContentH
			if thumbH < 24 {
				thumbH = 24
			}
			if thumbH > trackH {
				thumbH = trackH
			}
		}
		pos := 0.0
		if maxScroll > 0 {
			pos = b.ScrollY / maxScroll * (trackH - thumbH)
		}
		track := Rect{X: clip.X + clip.W - sbW, Y: clip.Y, W: sbW, H: trackH}
		g := base
		g.Vertical = true
		g.Track = track
		g.Thumb = Rect{X: track.X, Y: track.Y + pos, W: sbW, H: thumbH}
		g.MaxScroll = maxScroll
		out = append(out, g)
		if gutter && b.Style.ScrollbarGutter == "stable both-edges" {
			left := base
			left.Vertical = true
			left.Interactive = false
			left.Track = Rect{X: clip.X, Y: clip.Y, W: sbW, H: trackH}
			left.Thumb = Rect{X: clip.X, Y: clip.Y, W: sbW, H: 0}
			out = append(out, left)
		}
	}
	if b.HasHScroll && b.ContentW > b.ClientW {
		trackW := b.ClientW
		thumbW := trackW * b.ClientW / b.ContentW
		if thumbW < 24 {
			thumbW = 24
		}
		if thumbW > trackW {
			thumbW = trackW
		}
		maxScroll := b.ContentW - b.ClientW
		pos := 0.0
		if maxScroll > 0 {
			pos = b.ScrollX / maxScroll * (trackW - thumbW)
		}
		track := Rect{X: clip.X, Y: clip.Y + clip.H - sbW, W: trackW, H: sbW}
		g := base
		g.Vertical = false
		g.Track = track
		g.Thumb = Rect{X: track.X + pos, Y: track.Y, W: thumbW, H: sbW}
		g.MaxScroll = maxScroll
		out = append(out, g)
	}
	return out
}

// finalizeScroll 在定位与 sticky 调整完成后统一计算各滚动容器的内容尺寸与滚动条状态。
func (s *layoutSession) finalizeScroll(root *Box, vw, vh float64) {
	if root == nil {
		return
	}
	// 文档根：内容超出视口时建立视口裁剪区，使文档可滚动。
	if root.Style.Overflow != "hidden" {
		cw, ch := contentExtent(root, Rect{X: 0, Y: 0, W: vw, H: vh})
		if cw > vw || ch > vh {
			root.Clip = &Rect{X: 0, Y: 0, W: vw, H: vh}
		}
	}
	s.walkScroll(root, true)
}

func (s *layoutSession) walkScroll(b *Box, isRoot bool) {
	if b == nil {
		return
	}
	if b.Clip != nil {
		cw, ch := contentExtent(b, *b.Clip)
		b.Scrollable = true
		b.ClientW, b.ClientH = b.Clip.W, b.Clip.H
		b.ContentW, b.ContentH = cw, ch
		showBar := isRoot || b.Style.Overflow == "auto" || b.Style.Overflow == "scroll"
		gutter := b.Style.ScrollbarGutter != "auto"
		b.HasVScroll = showBar && (ch > b.ClientH+0.5 || gutter)
		b.HasHScroll = showBar && cw > b.ClientW+0.5
	}
	for _, c := range b.Children {
		s.walkScroll(c, false)
	}
}

// contentExtent 计算容器内所有后代（相对 clip 原点）占据的内容宽高，
// 至少为 clip 自身尺寸；fixed 后代与嵌套滚动容器的内部内容不计入外层滚动范围。
func contentExtent(b *Box, clip Rect) (float64, float64) {
	w, h := clip.W, clip.H
	var walk func(*Box)
	walk = func(x *Box) {
		if x == nil || x.Style.Position == "fixed" || x.Style.Visibility == "hidden" {
			return
		}
		r := x.Rect
		r.X -= x.Padding.Left + x.BorderWidth
		r.Y -= x.Padding.Top + x.BorderWidth
		r.W += x.Padding.Left + x.Padding.Right + 2*x.BorderWidth
		r.H += x.Padding.Top + x.Padding.Bottom + 2*x.BorderWidth
		if right := r.X + r.W - clip.X; right > w {
			w = right
		}
		if bottom := r.Y + r.H - clip.Y; bottom > h {
			h = bottom
		}
		if x != b && x.Clip != nil {
			return // 内层滚动容器的内容由内层自己滚动
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	for _, c := range b.Children {
		walk(c)
	}
	return w, h
}
