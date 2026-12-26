package layout

import (
	"math"
	"sort"
	"strings"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

// flexItem 保存一个 flex item 在主轴/交叉轴上的协商尺寸。
type flexItem struct {
	box              *Box
	mar              css.Rect
	pad              css.Rect
	bw               float64
	base             float64 // 假设主轴尺寸（含 margin/padding/border）
	main             float64 // 最终主轴外尺寸
	cross            float64 // 交叉轴内容尺寸
	crossAuto        bool
	minMain, maxMain float64
	pos              float64 // 主轴起点（margin box 左上角）
}

// layoutFlex 实现 CSS Flexible Box Layout Module Level 1 (2018-11-06 CR) 常用子集：
// flex-direction / flex-wrap / justify-content / align-items / align-content /
// align-self / flex-grow / flex-shrink / flex-basis / flex / order / gap。
func (s *layoutSession) layoutFlex(b *Box, contentX, contentY, contentW, viewportH float64, ctx css.ResolveCtx, forcedH float64) {
	c := css.ResolveCtx{
		FontSize: b.Style.FontSize, RootFontSize: ctx.RootFontSize,
		ViewportW: ctx.ViewportW, ViewportH: viewportH, ContainingW: contentW,
	}
	isRow := b.Style.FlexDirection == "row" || b.Style.FlexDirection == "row-reverse"
	reverseMain := b.Style.FlexDirection == "row-reverse" || b.Style.FlexDirection == "column-reverse"
	wrap := b.Style.FlexWrap
	colGap := b.Style.ColumnGap.Resolve(c)
	rowGap := b.Style.RowGap.Resolve(c)
	mainGap, crossGap := colGap, rowGap
	if !isRow {
		mainGap, crossGap = rowGap, colGap
	}

	// 主轴长度：row 取容器内容宽；column 取显式高度（auto 时由内容决定，不伸缩）
	// 若父 flex 容器已通过 flex-grow 分配确定高度（forcedH），则主轴确定。
	mainSize := contentW
	mainDefinite := true
	if !isRow {
		if b.Style.Height.IsAuto() {
			if forcedH > 0 {
				mainSize = forcedH
			} else {
				mainDefinite = false
				mainSize = 0
			}
		} else {
			// 显式高度得到主轴内容高度（百分比按纵轴基准解析）；border-box 需扣除内边距与边框。
			mainSize = b.Style.Height.ResolveY(c)
			if b.Style.BoxSizing == "border-box" {
				mainSize -= b.Padding.Top + b.Padding.Bottom + b.BorderWidth*2
			}
			if mainSize < 0 {
				mainSize = 0
			}
		}
	}

	var items []*flexItem
	var positioned []*Box
	for _, child := range b.Children {
		// CSS Flexbox L1 §4：仅含空白的匿名 flex item 不渲染
		if child.Node != nil && child.Node.Type == dom.TextNode && strings.TrimSpace(child.Text) == "" {
			continue
		}
		if child.Style.Position == "absolute" || child.Style.Position == "fixed" {
			child.StaticX, child.StaticY = contentX, contentY
			s.positioned = append(s.positioned, child)
			positioned = append(positioned, child)
			continue
		}
		items = append(items, s.makeFlexItem(child, c, isRow, contentW, viewportH))
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].box.Style.Order < items[j].box.Style.Order
	})
	b.Children = make([]*Box, 0, len(items)+len(positioned))
	for _, it := range items {
		b.Children = append(b.Children, it.box)
	}
	b.Children = append(b.Children, positioned...)

	if len(items) == 0 {
		if forcedH > 0 {
			b.Rect.H = forcedH
		} else if !isRow {
			b.Rect.H = mainSize
		}
		return
	}

	// 1. 分行
	var lines [][]*flexItem
	if wrap == "nowrap" {
		lines = [][]*flexItem{items}
	} else {
		var cur []*flexItem
		curMain := 0.0
		for _, it := range items {
			add := it.base
			if len(cur) > 0 {
				add += mainGap
			}
			if len(cur) > 0 && curMain+add > mainSize+0.5 {
				lines = append(lines, cur)
				cur, curMain = nil, 0
				add = it.base
			}
			cur = append(cur, it)
			curMain += add
		}
		if len(cur) > 0 {
			lines = append(lines, cur)
		}
		if wrap == "wrap-reverse" {
			for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
				lines[i], lines[j] = lines[j], lines[i]
			}
		}
	}

	// 2. 主轴伸缩与对齐（先确定每项的最终主轴尺寸与位置）
	for _, line := range lines {
		s.resolveFlexibleLengths(line, mainSize, mainGap, mainDefinite)
		s.justifyLine(line, mainSize, mainGap, b.Style.JustifyContent, contentX, contentY, isRow, reverseMain)
	}

	// 3. 交叉轴尺寸、行高与 align-content 偏移
	lineCross := make([]float64, len(lines))
	for li, line := range lines {
		for _, it := range line {
			it.cross, it.crossAuto = s.flexCrossSize(it, c, isRow, contentW, viewportH)
			outer := it.crossOuter(isRow)
			if outer > lineCross[li] {
				lineCross[li] = outer
			}
		}
	}
	crossSize := contentW
	if isRow {
		totalCross := crossGap * float64(len(lines)-1)
		for _, h := range lineCross {
			totalCross += h
		}
		crossSize = totalCross
		targetH := forcedH
		if !b.Style.Height.IsAuto() {
			targetH = b.Style.Height.ResolveY(c)
		}
		if targetH > crossSize {
			crossSize = targetH
		}
	} else if contentW > 0 {
		// column 容器的交叉轴（水平）由容器内容宽确定：flex 行不得超出容器宽度，
		// 否则 align-items:stretch 的子项会被撑到固有宽度之和而非容器宽。
		for i := range lineCross {
			if lineCross[i] > contentW {
				lineCross[i] = contentW
			}
		}
	}
	lineOffsets := alignContentOffsets(lineCross, crossSize, crossGap, b.Style.AlignContent)

	// 4. 逐行摆放子项
	crossCursor := contentY
	if !isRow {
		crossCursor = contentX
	}
	for li, line := range lines {
		lineStart := crossCursor + lineOffsets[li]
		for _, it := range line {
			align := it.box.Style.AlignSelf
			if align == "auto" {
				align = b.Style.AlignItems
			}
			crossOffset := flexAlignOffset(align, lineCross[li], it.crossOuter(isRow))
			var cx, cy, cw, ch float64
			if isRow {
				cx = it.pos + it.mar.Left + it.bw + it.pad.Left
				cy = lineStart + crossOffset + it.mar.Top + it.bw + it.pad.Top
				cw = it.main - it.mar.Left - it.mar.Right - it.bw*2 - it.pad.Left - it.pad.Right
				ch = it.cross
				if align == "stretch" && it.crossAuto {
					ch = lineCross[li] - it.mar.Top - it.mar.Bottom - it.bw*2 - it.pad.Top - it.pad.Bottom
				}
			} else {
				cx = lineStart + crossOffset + it.mar.Left + it.bw + it.pad.Left
				cy = it.pos + it.mar.Top + it.bw + it.pad.Top
				cw = it.cross
				if align == "stretch" && it.crossAuto {
					cw = lineCross[li] - it.mar.Left - it.mar.Right - it.bw*2 - it.pad.Left - it.pad.Right
				}
				ch = it.main - it.mar.Top - it.mar.Bottom - it.bw*2 - it.pad.Top - it.pad.Bottom
			}
			if cw < 0 {
				cw = 0
			}
			if ch < 0 {
				ch = 0
			}
			itemCtx := c
			itemCtx.ContainingW = cw
			s.layoutBoxContent(it.box, cx, cy, cw, viewportH, itemCtx, ch)
		}
		crossCursor += lineCross[li] + crossGap
	}

	// 5. 容器高度
	if forcedH > 0 {
		b.Rect.H = forcedH
	} else if isRow {
		b.Rect.H = crossSize
	} else if mainDefinite {
		b.Rect.H = mainSize
	} else {
		// column + auto 高度：取内容实际跨度
		maxBottom := contentY
		for _, it := range items {
			if bottom := it.box.Rect.Y + it.box.Rect.H + it.box.Padding.Bottom + it.box.BorderWidth + it.mar.Bottom; bottom > maxBottom {
				maxBottom = bottom
			}
		}
		b.Rect.H = maxBottom - contentY
	}
}

func (it *flexItem) crossOuter(isRow bool) float64 {
	if isRow {
		return it.cross + it.mar.Top + it.mar.Bottom + it.pad.Top + it.pad.Bottom + 2*it.bw
	}
	return it.cross + it.mar.Left + it.mar.Right + it.pad.Left + it.pad.Right + 2*it.bw
}

// makeFlexItem 计算单个 flex item 的边距、边框与假设主轴尺寸。
func (s *layoutSession) makeFlexItem(box *Box, c css.ResolveCtx, isRow bool, containerW, viewportH float64) *flexItem {
	st := box.Style
	mar := st.Margin.Resolve(c)
	pad := st.Padding.Resolve(c)
	bw := st.BorderWidth
	box.Margin, box.Padding, box.BorderWidth, box.BorderRadius = mar, pad, bw, st.BorderRadius
	it := &flexItem{box: box, mar: mar, pad: pad, bw: bw}

	mainPad, mainBw, mainMar := pad.Top+pad.Bottom, bw*2, mar.Top+mar.Bottom
	if isRow {
		mainPad, mainMar = pad.Left+pad.Right, mar.Left+mar.Right
		it.minMain = st.MinWidth.Resolve(c) + mainMar + mainPad + mainBw
		if !st.MaxWidth.IsAuto() {
			it.maxMain = st.MaxWidth.Resolve(c) + mainMar + mainPad + mainBw
		} else {
			it.maxMain = math.Inf(1)
		}
	} else {
		it.minMain = mainMar + mainPad + mainBw
		it.maxMain = math.Inf(1)
	}
	mainExtra := pad.Top + pad.Bottom + bw*2 + mar.Top + mar.Bottom
	if isRow {
		mainExtra = pad.Left + pad.Right + bw*2 + mar.Left + mar.Right
	}

	switch {
	case isRow && !st.Width.IsAuto():
		v := st.Width.Resolve(c)
		if st.BoxSizing != "border-box" {
			v += pad.Left + pad.Right + bw*2
		}
		it.base = v + mar.Left + mar.Right
	case !isRow && !st.Height.IsAuto():
		v := st.Height.ResolveY(c)
		if st.BoxSizing != "border-box" {
			v += pad.Top + pad.Bottom + bw*2
		}
		it.base = v + mar.Top + mar.Bottom
	case !st.FlexBasis.IsAuto():
		it.base = st.FlexBasis.Resolve(c) + mainExtra
	default:
		it.base = s.intrinsicFlexSize(box, c, isRow, containerW, viewportH)
	}
	return it
}

// intrinsicFlexSize 估算 flex item 的内容固有尺寸（主轴方向）。
func (s *layoutSession) intrinsicFlexSize(box *Box, c css.ResolveCtx, isRow bool, containerW, viewportH float64) float64 {
	mar := box.Margin
	pad := box.Padding
	bw := box.BorderWidth
	mainExtra := pad.Top + pad.Bottom + bw*2 + mar.Top + mar.Bottom
	if isRow {
		mainExtra = pad.Left + pad.Right + bw*2 + mar.Left + mar.Right
		w, _ := s.inlineSize(box)
		return w + mainExtra
	}
	itemCtx := c
	st := box.Style
	itemCtx.FontSize = st.FontSize
	itemCtx.ContainingW = containerW - pad.Left - pad.Right - bw*2 - mar.Left - mar.Right
	// column flex 主轴（高度）测量须按交叉轴受 width/max-width 约束后的宽度断行，
	// 否则 max-width:30ch 等多行文本会按容器全宽算成一行、低估主轴固有高度。
	if !st.Width.IsAuto() {
		w := st.Width.Resolve(itemCtx)
		if st.BoxSizing == "border-box" {
			w -= pad.Left + pad.Right + bw*2
		}
		if w < itemCtx.ContainingW {
			itemCtx.ContainingW = w
		}
	}
	if !st.MaxWidth.IsAuto() {
		mw := st.MaxWidth.Resolve(itemCtx)
		if st.BoxSizing == "border-box" {
			mw -= pad.Left + pad.Right + bw*2
		}
		if mw < itemCtx.ContainingW {
			itemCtx.ContainingW = mw
		}
	}
	if itemCtx.ContainingW < 0 {
		itemCtx.ContainingW = 0
	}
	// 测量性调用不得破坏原始 Children（文本断行会把文本节点替换为片段盒）。
	savedChildren := box.Children
	s.layoutBoxContent(box, 0, 0, itemCtx.ContainingW, viewportH, itemCtx, 0)
	box.Children = savedChildren
	return box.Rect.H + mainExtra
}

// flexCrossSize 返回交叉轴内容尺寸及是否为 auto（供 stretch 使用）。
func (s *layoutSession) flexCrossSize(it *flexItem, c css.ResolveCtx, isRow bool, containerW, viewportH float64) (float64, bool) {
	st := it.box.Style
	if isRow {
		if !st.Height.IsAuto() {
			h := st.Height.ResolveY(c)
			// it.cross 是内容尺寸；border-box 的显式高度含 padding/border，需扣除，
			// 否则作为 forcedH 传入 layoutBoxContent 后会再叠加一次（如 textarea 高 42→54px）。
			if st.BoxSizing == "border-box" {
				h -= it.pad.Top + it.pad.Bottom + it.bw*2
				if h < 0 {
					h = 0
				}
			}
			return h, false
		}
		itemCtx := c
		measureW := it.main - it.mar.Left - it.mar.Right - it.bw*2 - it.pad.Left - it.pad.Right
		// width:auto 且无 max-width 的 row flex 项，主轴宽由内容自然宽度决定；
		// 测量交叉轴高度时以其固有宽度为上界，避免 it.main 估算偏差把子文本误判为换行
		// （如 .clock 的占位符 --:--:-- 被误断成两行，撑高 .topbar）。
		if st.Width.IsAuto() && st.MaxWidth.IsAuto() {
			if nat, _ := s.inlineSize(it.box); nat > measureW {
				measureW = nat
			}
		}
		if measureW < 0 {
			measureW = 0
		}
		itemCtx.ContainingW = measureW
		savedChildren := it.box.Children
		s.layoutBoxContent(it.box, 0, 0, itemCtx.ContainingW, viewportH, itemCtx, 0)
		it.box.Children = savedChildren
		return it.box.Rect.H, true
	}
	itemCtx := c
	itemCtx.FontSize = st.FontSize // ch/em/ex 相对元素自身字体，而非父容器
	if !st.Width.IsAuto() {
		w := st.Width.Resolve(itemCtx)
		if st.BoxSizing == "border-box" {
			w -= it.pad.Left + it.pad.Right + it.bw*2
			if w < 0 {
				w = 0
			}
		}
		return w, false
	}
	w, _ := s.inlineSize(it.box)
	// column flex 交叉轴（水平）受 max-width 约束（如 max-width:30ch 触发中文换行）。
	if !st.MaxWidth.IsAuto() {
		if mw := st.MaxWidth.Resolve(itemCtx); mw < w {
			w = mw
		}
	}
	return w, true
}

// resolveFlexibleLengths 按 flex-grow / flex-shrink 分配主轴剩余空间。
func (s *layoutSession) resolveFlexibleLengths(line []*flexItem, mainSize, mainGap float64, definite bool) {
	sum, totalGrow, totalScaled := 0.0, 0.0, 0.0
	for _, it := range line {
		sum += it.base
		totalGrow += it.box.Style.FlexGrow
		totalScaled += it.box.Style.FlexShrink * it.base
	}
	sum += mainGap * float64(len(line)-1)
	free := mainSize - sum
	for _, it := range line {
		it.main = it.base
		if definite {
			if free > 0 && totalGrow > 0 {
				it.main += free * it.box.Style.FlexGrow / totalGrow
			} else if free < 0 && totalScaled > 0 {
				it.main += free * (it.box.Style.FlexShrink * it.base) / totalScaled
			}
		}
		if it.main < it.minMain {
			it.main = it.minMain
		}
		if it.main > it.maxMain {
			it.main = it.maxMain
		}
	}
}

// justifyLine 按 justify-content 排列一行内的 flex item，并写入 it.pos。
func (s *layoutSession) justifyLine(line []*flexItem, mainSize, mainGap float64, justify string,
	contentX, contentY float64, isRow, reverseMain bool) {
	start := contentX
	if !isRow {
		start = contentY
	}
	var sum float64
	for _, it := range line {
		sum += it.main
	}
	sum += mainGap * float64(len(line)-1)
	rem := mainSize - sum
	if rem < 0 {
		rem = 0
	}
	leading, extra := 0.0, 0.0
	n := float64(len(line))
	switch justify {
	case "flex-end", "end", "right":
		leading = rem
	case "center":
		leading = rem / 2
	case "space-between":
		if n > 1 {
			extra = rem / (n - 1)
		}
	case "space-around":
		extra = rem / n
		leading = extra / 2
	case "space-evenly":
		extra = rem / (n + 1)
		leading = extra
	}
	cursor := start + leading
	for _, it := range line {
		if reverseMain {
			it.pos = start + mainSize - (cursor - start) - it.main
		} else {
			it.pos = cursor
		}
		cursor += it.main + mainGap + extra
	}
}

// alignContentOffsets 返回每行在交叉轴上的起始偏移；stretch 时直接增大行高。
func alignContentOffsets(lineCross []float64, crossSize, crossGap float64, align string) []float64 {
	n := len(lineCross)
	offsets := make([]float64, n)
	if n == 1 {
		if align == "stretch" && crossSize > lineCross[0] {
			lineCross[0] = crossSize
		}
		return offsets
	}
	if n == 0 {
		return offsets
	}
	var sum float64
	for _, h := range lineCross {
		sum += h
	}
	sum += crossGap * float64(n-1)
	rem := crossSize - sum
	if rem <= 0 {
		return offsets
	}
	switch align {
	case "stretch":
		for i := range lineCross {
			lineCross[i] += rem / float64(n)
		}
	case "flex-end", "end":
		for i := range offsets {
			offsets[i] = rem
		}
	case "center":
		for i := range offsets {
			offsets[i] = rem / 2
		}
	case "space-between":
		for i := 1; i < n; i++ {
			offsets[i] = rem * float64(i) / float64(n-1)
		}
	case "space-around":
		step := rem / float64(n)
		for i := range offsets {
			offsets[i] = step*float64(i) + step/2
		}
	case "space-evenly":
		step := rem / float64(n+1)
		for i := range offsets {
			offsets[i] = step * float64(i+1)
		}
	}
	return offsets
}

// flexAlignOffset 计算 align-items / align-self 在交叉轴上的偏移。
func flexAlignOffset(align string, lineCross, outer float64) float64 {
	switch align {
	case "flex-end", "end", "self-end":
		return lineCross - outer
	case "center":
		return (lineCross - outer) / 2
	default: // stretch / flex-start / baseline
		return 0
	}
}
