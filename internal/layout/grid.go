package layout

import (
	"math"
	"strings"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

type gridPlacedItem struct {
	box                           *Box
	col, row, colSpan, rowSpan     int  // 0-based 起点与跨度
	colDef, rowDef                 bool // 是否显式指定起始网格线
	mar                           css.Rect
	pad                           css.Rect
	bw                            float64
	measuredW, measuredH          float64 // 含 margin/padding/border 的外尺寸
	intrinsicW                    float64 // 内容固有宽度（非 stretch 对齐时按内容收缩）
}

// layoutGrid 实现 CSS Grid Layout Module Level 1（无 subgrid）的常用子集：
// grid-template-columns/rows（fr/px/%/auto/minmax/repeat）、grid-auto-columns/rows、
// grid-column/grid-row（线号与 span）、grid-auto-flow（row/column）、gap/grid-gap、
// justify-items/align-items/align-self/justify-content/align-content。
func (s *layoutSession) layoutGrid(b *Box, contentX, contentY, contentW, viewportH float64, ctx css.ResolveCtx, forcedH float64) {
	c := css.ResolveCtx{
		FontSize: b.Style.FontSize, RootFontSize: ctx.RootFontSize,
		ViewportW: ctx.ViewportW, ViewportH: viewportH, ContainingW: contentW,
	}
	colGap := b.Style.ColumnGap.Resolve(c)
	rowGap := b.Style.RowGap.Resolve(c)

	var items []*gridPlacedItem
	var positioned []*Box
	for _, child := range b.Children {
		if child.Node != nil && child.Node.Type == dom.TextNode && strings.TrimSpace(child.Text) == "" {
			continue
		}
		mar := child.Style.Margin.Resolve(c)
		pad := child.Style.Padding.Resolve(c)
		bw := child.Style.BorderWidth
		child.Margin, child.Padding, child.BorderWidth, child.BorderRadius = mar, pad, bw, child.Style.BorderRadius
		if child.Style.Position == "absolute" || child.Style.Position == "fixed" {
			child.StaticX, child.StaticY = contentX, contentY
			s.positioned = append(s.positioned, child)
			positioned = append(positioned, child)
			continue
		}
		it := &gridPlacedItem{box: child, mar: mar, pad: pad, bw: bw}
		cp := css.ParseGridPlacement(child.Style.GridColumn)
		rp := css.ParseGridPlacement(child.Style.GridRow)
		it.col, it.colSpan, it.colDef = placementStartSpan(cp)
		it.row, it.rowSpan, it.rowDef = placementStartSpan(rp)
		items = append(items, it)
	}
	b.Children = make([]*Box, 0, len(items)+len(positioned))
	for _, it := range items {
		b.Children = append(b.Children, it.box)
	}
	b.Children = append(b.Children, positioned...)

	autoColTrack := parseAutoTrack(b.Style.GridAutoColumns)
	autoRowTrack := parseAutoTrack(b.Style.GridAutoRows)
	cols := css.ParseGridTracks(b.Style.GridTemplateColumns)
	rows := css.ParseGridTracks(b.Style.GridTemplateRows)
	if len(cols) == 0 {
		cols = []css.GridTrack{autoColTrack}
	}
	if len(rows) == 0 {
		rows = []css.GridTrack{autoRowTrack}
	}

	placeGridItems(items, len(cols), len(rows), b.Style.GridAutoFlow == "column")
	// 扩展隐式轨道
	maxCol, maxRow := 0, 0
	for _, it := range items {
		if it.col+it.colSpan > maxCol {
			maxCol = it.col + it.colSpan
		}
		if it.row+it.rowSpan > maxRow {
			maxRow = it.row + it.rowSpan
		}
	}
	for len(cols) < maxCol {
		cols = append(cols, autoColTrack)
	}
	for len(rows) < maxRow {
		rows = append(rows, autoRowTrack)
	}

	colWidths := resolveGridColumns(cols, contentW, colGap, c)
	rowHeights := resolveGridRows(rows, contentW, rowGap, c, b.Style.Height, forcedH)

	// 测量每个 item 在分配列宽下的高度，供 auto 行使用
	s.measureGridItems(items, colWidths, colGap, viewportH, c)
	autoRowHeights := gridAutoRowSizes(rows, items, rowHeights, rowGap, c)
	rowHeights = applyAutoRows(rows, rowHeights, autoRowHeights, rowGap, contentW, b.Style.Height, forcedH)

	// 容器高度确定且 align-content 为默认 stretch/normal 时，auto 行拉伸填满容器；
	// 否则 align-items:center 的单元格没有剩余空间（如 .avatar{display:grid;place-items:center}）。
	ac := b.Style.AlignContent
	if ac == "" || ac == "normal" || ac == "stretch" {
		targetH := forcedH
		if targetH <= 0 && !b.Style.Height.IsAuto() {
			targetH = b.Style.Height.Resolve(c)
		}
		if targetH > 0 {
			curH := sumSlice(rowHeights) + rowGap*math.Max(0, float64(len(rowHeights)-1))
			if extra := targetH - curH; extra > 0 {
				autoCount := 0
				for _, t := range rows {
					if t.Kind == "auto" || t.Kind == "min-content" || t.Kind == "max-content" {
						autoCount++
					}
				}
				if autoCount > 0 {
					for i, t := range rows {
						if t.Kind == "auto" || t.Kind == "min-content" || t.Kind == "max-content" {
							rowHeights[i] += extra / float64(autoCount)
						}
					}
				}
			}
		}
	}

	// 容器显式高度下的额外空间按 align-content 分配
	gridX, gridY := contentX, contentY
	contentH := sumSlice(rowHeights) + rowGap*math.Max(0, float64(len(rows)-1))
	if forcedH > 0 && forcedH > contentH {
		contentH = forcedH
	} else if !b.Style.Height.IsAuto() {
		h := b.Style.Height.Resolve(c)
		if b.Style.Overflow != "visible" || h > contentH {
			contentH = h
		}
	}
	if extra := contentH - (sumSlice(rowHeights) + rowGap*math.Max(0, float64(len(rows)-1))); extra > 0 {
		switch b.Style.AlignContent {
		case "center":
			gridY += extra / 2
		case "end", "flex-end":
			gridY += extra
		case "space-between":
			rowGap += extra / math.Max(1, float64(len(rows)-1))
		case "space-around":
			rowGap += extra / math.Max(1, float64(len(rows)))
		}
	}
	// 主轴额外空间按 justify-content 分配
	usedW := sumSlice(colWidths) + colGap*math.Max(0, float64(len(cols)-1))
	if extra := contentW - usedW; extra > 0 {
		switch b.Style.JustifyContent {
		case "center":
			gridX += extra / 2
		case "end", "flex-end":
			gridX += extra
		case "space-between":
			colGap += extra / math.Max(1, float64(len(cols)-1))
		case "space-around":
			colGap += extra / math.Max(1, float64(len(cols)))
		}
	}

	s.positionGridItems(items, colWidths, rowHeights, colGap, rowGap, gridX, gridY, viewportH, c, b.Style.JustifyItems, b.Style.AlignItems)
	b.Rect = Rect{X: contentX, Y: contentY, W: contentW, H: contentH}
}

func parseAutoTrack(s string) css.GridTrack {
	tracks := css.ParseGridTracks(s)
	if len(tracks) > 0 {
		return tracks[0]
	}
	return css.GridTrack{Kind: "auto"}
}

func placementStartSpan(p css.GridPlacement) (int, int, bool) {
	span := p.Span
	if span <= 0 && p.Start > 0 && p.End > p.Start {
		span = p.End - p.Start
	}
	if span <= 0 {
		span = 1
	}
	definite := p.Start > 0
	start := p.Start - 1
	if start < 0 {
		start = 0
	}
	return start, span, definite
}

// placeGridItems 按 CSS Grid §8.5 稀疏自动放置算法分配每个 item 的网格区域。
func placeGridItems(items []*gridPlacedItem, cols, rows int, columnFirst bool) {
	cells := make(map[int64]bool)
	cellID := func(r, c int) int64 { return int64(r)<<20 | int64(c) }
	fits := func(r, c, rs, cs int) bool {
		for rr := r; rr < r+rs; rr++ {
			for cc := c; cc < c+cs; cc++ {
				if cells[cellID(rr, cc)] {
					return false
				}
			}
		}
		return true
	}
	mark := func(r, c, rs, cs int) {
		for rr := r; rr < r+rs; rr++ {
			for cc := c; cc < c+cs; cc++ {
				cells[cellID(rr, cc)] = true
			}
		}
	}

	// 1. 明确行列位置
	for _, it := range items {
		if it.rowDef && it.colDef {
			mark(it.row, it.col, it.rowSpan, it.colSpan)
		}
	}
	// 2. 行明确、列 auto：按 DOM 顺序从当前行开始找首个空列
	for _, it := range items {
		if it.rowDef && !it.colDef {
			placed := false
			for c := 0; c+it.colSpan <= cols; c++ {
				if fits(it.row, c, it.rowSpan, it.colSpan) {
					it.col = c
					mark(it.row, c, it.rowSpan, it.colSpan)
					placed = true
					break
				}
			}
			if !placed {
				for c := cols; ; c++ {
					if fits(it.row, c, it.rowSpan, it.colSpan) {
						it.col = c
						mark(it.row, c, it.rowSpan, it.colSpan)
						break
					}
				}
			}
		}
	}
	// 3. 行 auto：按 DOM 顺序使用单调递增的自动放置游标（CSS Grid §8.5）
	curRow, curCol := 0, 0
	for _, it := range items {
		if it.rowDef {
			continue
		}
		if columnFirst && !it.colDef {
			found := false
			for c := curCol; c+it.colSpan <= cols || !found; c++ {
				for r := 0; ; r++ {
					if fits(r, c, it.rowSpan, it.colSpan) {
						it.row, it.col = r, c
						mark(r, c, it.rowSpan, it.colSpan)
						curCol = c
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			continue
		}
		if it.colDef {
			// 列明确：固定列，从游标行起向下找首个空行
			for r := curRow; ; r++ {
				if fits(r, it.col, it.rowSpan, it.colSpan) {
					it.row = r
					mark(r, it.col, it.rowSpan, it.colSpan)
					if r >= curRow {
						curRow = r
					}
					break
				}
			}
			continue
		}
		found := false
		for r := curRow; !found; r++ {
			startC := 0
			if r == curRow {
				startC = curCol
			}
			for c := startC; c+it.colSpan <= cols; c++ {
				if fits(r, c, it.rowSpan, it.colSpan) {
					it.row, it.col = r, c
					mark(r, c, it.rowSpan, it.colSpan)
					curRow, curCol = r, c
					found = true
					break
				}
			}
		}
	}
}

func sumSlice(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s
}

// resolveGridColumns 分配列像素宽度：固定/百分比优先，fr 与 auto 瓜分剩余空间。
func resolveGridColumns(tracks []css.GridTrack, avail, gap float64, ctx css.ResolveCtx) []float64 {
	n := len(tracks)
	widths := make([]float64, n)
	remaining := avail - gap*math.Max(0, float64(n-1))
	frTotal := 0.0
	autoCount := 0
	for i, t := range tracks {
		switch t.Kind {
		case "fixed":
			widths[i] = math.Min(css.ResolveTrack(t, avail, ctx), math.Max(0, remaining))
			remaining -= widths[i]
		case "percent":
			widths[i] = math.Min(css.ResolveTrack(t, avail, ctx), math.Max(0, remaining))
			remaining -= widths[i]
		case "minmax":
			if t.Kind == "minmax" && t.Max != nil && t.Max.Kind == "fr" {
				frTotal += t.Max.Val
			} else {
				widths[i] = css.ResolveTrack(t, avail, ctx)
				remaining -= widths[i]
			}
		case "fr":
			frTotal += t.Val
		default:
			autoCount++
		}
	}
	if remaining < 0 {
		remaining = 0
	}
	if frTotal > 0 {
		unit := remaining / frTotal
		for i, t := range tracks {
			if t.Kind == "fr" {
				widths[i] = unit * t.Val
			} else if t.Kind == "minmax" && t.Max != nil && t.Max.Kind == "fr" {
				widths[i] = unit * t.Max.Val
			}
		}
		remaining = 0
	} else if autoCount > 0 {
		share := remaining / float64(autoCount)
		for i, t := range tracks {
			if t.Kind != "fixed" && t.Kind != "percent" && t.Kind != "minmax" {
				widths[i] = share
			}
		}
	}
	return widths
}

func resolveGridRows(tracks []css.GridTrack, avail, gap float64, ctx css.ResolveCtx, explicit css.Length, forcedH float64) []float64 {
	n := len(tracks)
	heights := make([]float64, n)
	if !explicit.IsAuto() && forcedH <= 0 {
		avail = explicit.Resolve(ctx)
	}
	remaining := avail - gap*math.Max(0, float64(n-1))
	frTotal := 0.0
	for i, t := range tracks {
		switch t.Kind {
		case "fixed", "percent", "minmax":
			if t.Kind == "minmax" && t.Max != nil && t.Max.Kind == "fr" {
				frTotal += t.Max.Val
			} else {
				heights[i] = css.ResolveTrack(t, avail, ctx)
			}
		case "fr":
			frTotal += t.Val
		}
	}
	if frTotal > 0 && remaining > 0 {
		unit := remaining / frTotal
		for i, t := range tracks {
			if t.Kind == "fr" {
				heights[i] = unit * t.Val
			} else if t.Kind == "minmax" && t.Max != nil && t.Max.Kind == "fr" {
				heights[i] = unit * t.Max.Val
			}
		}
	}
	return heights
}

func gridSpanWidth(widths []float64, gap float64, start, span int) float64 {
	w := gap * math.Max(0, float64(span-1))
	for i := start; i < start+span && i < len(widths); i++ {
		w += widths[i]
	}
	return w
}

func (s *layoutSession) measureGridItems(items []*gridPlacedItem, colWidths []float64, colGap, viewportH float64, ctx css.ResolveCtx) {
	for _, it := range items {
		cellW := gridSpanWidth(colWidths, colGap, it.col, it.colSpan)
		outerW := cellW - it.mar.Left - it.mar.Right
		contentW := outerW - it.pad.Left - it.pad.Right - it.bw*2
		if contentW < 0 {
			contentW = 0
		}
		itemCtx := css.ResolveCtx{FontSize: it.box.Style.FontSize, RootFontSize: ctx.RootFontSize,
			ViewportW: ctx.ViewportW, ViewportH: viewportH, ContainingW: contentW}
		s.layoutBoxContent(it.box, 0, 0, contentW, viewportH, itemCtx, 0)
		it.measuredW = contentW + it.pad.Left + it.pad.Right + it.bw*2 + it.mar.Left + it.mar.Right
		it.measuredH = it.box.Rect.H + it.pad.Top + it.pad.Bottom + it.bw*2 + it.mar.Top + it.mar.Bottom
		intrinsic, _ := s.inlineSize(it.box)
		it.intrinsicW = intrinsic + it.pad.Left + it.pad.Right + it.bw*2 + it.mar.Left + it.mar.Right
	}
}

func gridAutoRowSizes(rows []css.GridTrack, items []*gridPlacedItem, base []float64, gap float64, ctx css.ResolveCtx) []float64 {
	out := make([]float64, len(rows))
	copy(out, base)
	for _, it := range items {
		if it.measuredH <= out[it.row] {
			continue
		}
		autoRows := 0
		for r := it.row; r < it.row+it.rowSpan && r < len(rows); r++ {
			if rows[r].Kind == "auto" || rows[r].Kind == "min-content" || rows[r].Kind == "max-content" {
				autoRows++
			}
		}
		if autoRows == 0 {
			continue
		}
		need := (it.measuredH - gap*float64(it.rowSpan-1)) / float64(autoRows)
		for r := it.row; r < it.row+it.rowSpan && r < len(rows); r++ {
			if rows[r].Kind == "auto" || rows[r].Kind == "min-content" || rows[r].Kind == "max-content" {
				if need > out[r] {
					out[r] = need
				}
			}
		}
	}
	return out
}

func applyAutoRows(rows []css.GridTrack, base, measured []float64, gap, avail float64, explicit css.Length, forcedH float64) []float64 {
	out := make([]float64, len(rows))
	for i, t := range rows {
		if t.Kind == "auto" || t.Kind == "min-content" || t.Kind == "max-content" {
			out[i] = math.Max(base[i], measured[i])
		} else {
			out[i] = base[i]
		}
	}
	return out
}

func (s *layoutSession) positionGridItems(items []*gridPlacedItem, colWidths, rowHeights []float64, colGap, rowGap, contentX, contentY, viewportH float64, ctx css.ResolveCtx, containerJustify, containerAlign string) {
	for _, it := range items {
		x := contentX
		for c := 0; c < it.col && c < len(colWidths); c++ {
			x += colWidths[c] + colGap
		}
		y := contentY
		for r := 0; r < it.row && r < len(rowHeights); r++ {
			y += rowHeights[r] + rowGap
		}
		cellW := gridSpanWidth(colWidths, colGap, it.col, it.colSpan)
		cellH := 0.0
		for r := it.row; r < it.row+it.rowSpan && r < len(rowHeights); r++ {
			cellH += rowHeights[r] + rowGap
		}
		cellH -= rowGap

		outerW := cellW - it.mar.Left - it.mar.Right
		itemW := outerW - it.pad.Left - it.pad.Right - it.bw*2
		if itemW < 0 {
			itemW = 0
		}
		justify := containerJustify
		if justify == "normal" || justify == "" {
			justify = "stretch"
		}
		if justify == "flex-start" {
			justify = "start"
		} else if justify == "flex-end" {
			justify = "end"
		}
		innerX := x + it.mar.Left + it.bw + it.pad.Left
		switch justify {
		case "center", "end", "start":
			// 非 stretch：按显式 width 或固有宽收缩，而非填满单元格。
			if !it.box.Style.Width.IsAuto() {
				itemW = it.box.Style.Width.Resolve(ctx)
			} else {
				itemW = it.intrinsicW - it.mar.Left - it.mar.Right - it.pad.Left - it.pad.Right - it.bw*2
			}
			if itemW < 0 {
				itemW = 0
			}
			space := outerW - (it.pad.Left + it.pad.Right + it.bw*2) - itemW
			if justify == "center" {
				innerX += math.Max(0, space/2)
			} else if justify == "end" {
				innerX += math.Max(0, space)
			}
		}
		align := it.box.Style.AlignSelf
		if align == "auto" || align == "" {
			align = containerAlign
		}
		if align == "" {
			align = "stretch"
		}
		innerY := y + it.mar.Top + it.bw + it.pad.Top
		var forcedH float64
		if align == "center" || align == "end" {
			intrinsic := it.measuredH - it.mar.Top - it.mar.Bottom - it.pad.Top - it.pad.Bottom - it.bw*2
			space := cellH - it.mar.Top - it.mar.Bottom - (it.pad.Top + it.pad.Bottom + it.bw*2) - intrinsic
			if align == "center" {
				innerY += math.Max(0, space/2)
			} else {
				innerY += math.Max(0, space)
			}
		} else if align == "stretch" {
			forcedH = cellH - it.mar.Top - it.mar.Bottom - it.pad.Top - it.pad.Bottom - it.bw*2
			if forcedH < 0 {
				forcedH = 0
			}
		}
		itemCtx := css.ResolveCtx{FontSize: it.box.Style.FontSize, RootFontSize: ctx.RootFontSize,
			ViewportW: ctx.ViewportW, ViewportH: viewportH, ContainingW: itemW}
		s.layoutBoxContent(it.box, innerX, innerY, itemW, viewportH, itemCtx, forcedH)
	}
}
