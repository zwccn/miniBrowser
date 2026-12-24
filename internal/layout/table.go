// P4/P5 表格布局：CSS 2.1 §17，支持 fixed/auto 列宽、caption、
// colspan/rowspan 网格、匿名 table-cell 包装、单元格 vertical-align
// 与 border-collapse: collapse 的边框冲突消解。
package layout

import (
	"strconv"
	"strings"
	"unicode"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

type tableCell struct {
	box              *Box
	row, col         int
	rowspan, colspan int
}

// layoutTable 按 CSS 2.1 §17 排列 caption、行与单元格。
func (s *layoutSession) layoutTable(b *Box, contentX, contentY, contentW, viewportH float64, ctx css.ResolveCtx, forcedH float64) {
	for _, row := range collectTableRows(b) {
		wrapAnonymousCells(row)
	}
	rows := collectTableRows(b)
	nRows := len(rows)
	occupied := make([][]bool, nRows)
	var cells []*tableCell

	for ri, row := range rows {
		ci := 0
		for _, child := range row.Children {
			if child.Display != "table-cell" {
				continue
			}
			for ci < len(occupied[ri]) && occupied[ri][ci] {
				ci++
			}
			cs, rs := parseSpan(child.Node, "colspan"), parseSpan(child.Node, "rowspan")
			ensureCols(occupied, ci+cs)
			for r := ri; r < nRows && r < ri+rs; r++ {
				for c := ci; c < ci+cs; c++ {
					occupied[r][c] = true
				}
			}
			cells = append(cells, &tableCell{box: child, row: ri, col: ci, colspan: cs, rowspan: rs})
			ci += cs
		}
	}
	nCols := 0
	for _, r := range occupied {
		if len(r) > nCols {
			nCols = len(r)
		}
	}
	if nCols == 0 {
		b.Rect = Rect{X: contentX, Y: contentY, W: contentW, H: 0}
		return
	}

	// 网格：每个格子指向覆盖它的单元格
	grid := make([][]*tableCell, nRows)
	for r := range grid {
		grid[r] = make([]*tableCell, nCols)
	}
	for _, cell := range cells {
		for r := cell.row; r < nRows && r < cell.row+cell.rowspan; r++ {
			for c := cell.col; c < nCols && c < cell.col+cell.colspan; c++ {
				grid[r][c] = cell
			}
		}
	}

	collapse := b.Style.BorderCollapse == "collapse"
	colWidths := s.tableColumnWidths(b, cells, grid, nCols, contentW, ctx, collapse)

	// caption 位于表格上方
	y := contentY
	for _, c := range b.Children {
		if c.Display == "table-caption" {
			cCtx := ctx
			cCtx.ContainingW = contentW
			s.layoutBox(c, contentX, y, contentW, viewportH, cCtx)
			y += c.totalHeight()
		}
	}

	// 折叠边框冲突消解（CSS 2.1 §17.6.2.1）
	var borders map[*tableCell][4]BorderEdge
	if collapse {
		borders = resolveCollapsedBorders(b, cells, grid, nRows, nCols)
	}

	// 先以 (0,0) 为内容盒原点布局每个单元格，求出自然行高
	rowHeights := make([]float64, nRows)
	for _, cell := range cells {
		w := sumRanges(colWidths, cell.col, cell.colspan)
		prepareEdges(cell.box, ctx, w)
		if collapse {
			cell.box.CollapseMode = true
			cell.box.BorderWidth = 0
			cell.box.BorderRadius = 0
			cell.box.CollapseBorders = borders[cell]
			w -= cell.box.CollapseBorders[1].Width + cell.box.CollapseBorders[3].Width
		}
		innerW := w - cell.box.Margin.Left - cell.box.Margin.Right -
			cell.box.Padding.Left - cell.box.Padding.Right - cell.box.BorderWidth*2
		if innerW < 0 {
			innerW = 0
		}
		s.layoutBoxContent(cell.box, 0, 0, innerW, viewportH, ctx, 0)
		outerH := cell.box.Rect.H + cell.box.Padding.Top + cell.box.Padding.Bottom +
			cell.box.BorderWidth*2 + cell.box.Margin.Top + cell.box.Margin.Bottom
		if collapse {
			outerH += cell.box.CollapseBorders[0].Width + cell.box.CollapseBorders[2].Width
		}
		share := outerH / float64(cell.rowspan)
		for r := cell.row; r < nRows && r < cell.row+cell.rowspan; r++ {
			if share > rowHeights[r] {
				rowHeights[r] = share
			}
		}
	}

	// 将单元格平移到网格中的绝对位置，并按 vertical-align 对齐内容
	for _, cell := range cells {
		x := contentX + sumRanges(colWidths, 0, cell.col)
		cy := y + sumRanges(rowHeights, 0, cell.row)
		outerW := sumRanges(colWidths, cell.col, cell.colspan)
		outerH := sumRanges(rowHeights, cell.row, cell.rowspan)
		if collapse {
			cell.box.CollapseRect = Rect{X: x, Y: cy, W: outerW, H: outerH}
			edge := cell.box.CollapseBorders
			contentX0 := x + edge[3].Width + cell.box.Padding.Left + cell.box.Margin.Left
			contentY0 := cy + edge[0].Width + cell.box.Padding.Top + cell.box.Margin.Top
			dx := contentX0 - cell.box.Rect.X
			dy := contentY0 - cell.box.Rect.Y
			cell.box.Rect.W = outerW - edge[1].Width - edge[3].Width -
				cell.box.Padding.Left - cell.box.Padding.Right - cell.box.Margin.Left - cell.box.Margin.Right
			cell.box.Rect.H = outerH - edge[0].Width - edge[2].Width -
				cell.box.Padding.Top - cell.box.Padding.Bottom - cell.box.Margin.Top - cell.box.Margin.Bottom
			if cell.box.Rect.W < 0 {
				cell.box.Rect.W = 0
			}
			if cell.box.Rect.H < 0 {
				cell.box.Rect.H = 0
			}
			// 垂直对齐只平移子节点，内容盒坐标保持在单元格顶部
			shiftBox(cell.box, dx, dy)
			applyCellVerticalAlign(cell.box, cell.box.Rect.H)
			continue
		}
		dx := x + cell.box.Margin.Left + cell.box.BorderWidth + cell.box.Padding.Left - cell.box.Rect.X
		dy := cy + cell.box.Margin.Top + cell.box.BorderWidth + cell.box.Padding.Top - cell.box.Rect.Y
		if cell.rowspan > 1 {
			innerH := outerH - cell.box.Margin.Top - cell.box.Margin.Bottom -
				cell.box.Padding.Top - cell.box.Padding.Bottom - cell.box.BorderWidth*2
			if innerH > cell.box.Rect.H {
				cell.box.Rect.H = innerH
			}
		}
		shiftBox(cell.box, dx, dy)
		applyCellVerticalAlign(cell.box, cell.box.Rect.H)
	}

	tableH := sumRanges(rowHeights, 0, nRows)
	if forcedH > tableH {
		tableH = forcedH
	}
	b.Rect = Rect{X: contentX, Y: contentY, W: contentW, H: tableH}
}

// tableColumnWidths 按 table-layout 选择 fixed 或 auto 列宽算法（CSS 2.1 §17.3.2）。
func (s *layoutSession) tableColumnWidths(b *Box, cells []*tableCell, grid [][]*tableCell,
	nCols int, contentW float64, ctx css.ResolveCtx, collapse bool) []float64 {
	if b.Style.TableLayout == "auto" {
		return s.autoColumnWidths(b, cells, nCols, contentW, ctx, collapse)
	}
	colWidths := make([]float64, nCols)
	fixed := make([]bool, nCols)
	colAttrs := collectColWidths(b)
	for i := 0; i < nCols && i < len(colAttrs); i++ {
		if colAttrs[i] > 0 {
			colWidths[i], fixed[i] = colAttrs[i], true
		}
	}
	for _, cell := range cells {
		if cell.row == 0 && !fixed[cell.col] && !cell.box.Style.Width.IsAuto() {
			colWidths[cell.col] = cell.box.Style.Width.Resolve(ctx) / float64(cell.colspan)
			fixed[cell.col] = true
		}
	}
	used, unfixed := 0.0, 0
	for i := 0; i < nCols; i++ {
		if fixed[i] {
			used += colWidths[i]
		} else {
			unfixed++
		}
	}
	if unfixed > 0 {
		share := (contentW - used) / float64(unfixed)
		if share < 16 {
			share = 16
		}
		for i := 0; i < nCols; i++ {
			if !fixed[i] {
				colWidths[i] = share
			}
		}
	}
	total := sumRanges(colWidths, 0, nCols)
	if total > contentW && total > 0 {
		scale := contentW / total
		for i := range colWidths {
			colWidths[i] *= scale
		}
	}
	return colWidths
}

// autoColumnWidths 实现 CSS 2.1 §17.3.2.3 自动列宽：先求每列最小/最大内容宽度，
// 再从最小宽度出发按可用宽度水填充到最大宽度，仍有余量则按比例分配。
func (s *layoutSession) autoColumnWidths(b *Box, cells []*tableCell, nCols int,
	contentW float64, ctx css.ResolveCtx, collapse bool) []float64 {
	minW := make([]float64, nCols)
	maxW := make([]float64, nCols)
	for _, cell := range cells {
		prepareEdges(cell.box, ctx, contentW)
		cellMin, cellMax := s.cellContentWidths(cell.box)
		extra := cell.box.Padding.Left + cell.box.Padding.Right +
			cell.box.Margin.Left + cell.box.Margin.Right + cell.box.BorderWidth*2
		if collapse {
			// 折叠边框宽度由冲突消解决定，这里用单元格自身声明宽度的 2 倍作为保守估计
			extra += cell.box.Style.BorderWidth * 2
		}
		cellMin += extra
		cellMax += extra
		if !cell.box.Style.Width.IsAuto() {
			if explicit := cell.box.Style.Width.Resolve(ctx); explicit > cellMax {
				cellMax = explicit
			}
		}
		for i := cell.col; i < nCols && i < cell.col+cell.colspan; i++ {
			if cellMin/float64(cell.colspan) > minW[i] {
				minW[i] = cellMin / float64(cell.colspan)
			}
			if cellMax/float64(cell.colspan) > maxW[i] {
				maxW[i] = cellMax / float64(cell.colspan)
			}
		}
	}
	colAttrs := collectColWidths(b)
	for i := 0; i < nCols && i < len(colAttrs); i++ {
		if colAttrs[i] > 0 {
			if colAttrs[i] > minW[i] {
				minW[i] = colAttrs[i]
			}
			if colAttrs[i] > maxW[i] {
				maxW[i] = colAttrs[i]
			}
		}
	}

	widths := append([]float64(nil), minW...)
	used := sumRanges(widths, 0, nCols)
	avail := contentW - used
	if avail > 0 {
		// 第一轮：把超出最大宽度的列限制为 maxW，再分配剩余
		spread := func(limit []float64) {
			for {
				room := 0.0
				for i := range widths {
					if limit[i] > widths[i] {
						room += limit[i] - widths[i]
					}
				}
				if room <= 0 || avail <= 0 {
					return
				}
				give := avail
				if give > room {
					give = room
				}
				avail -= give
				for i := range widths {
					if limit[i] > widths[i] {
						add := give * (limit[i] - widths[i]) / room
						widths[i] += add
					}
				}
			}
		}
		spread(maxW)
		if avail > 0 {
			// 第二轮：所有列已达最大宽度，按最大宽度比例继续分配剩余空间
			totalMax := sumRanges(maxW, 0, nCols)
			if totalMax > 0 {
				for i := range widths {
					widths[i] += avail * maxW[i] / totalMax
				}
			} else {
				share := avail / float64(nCols)
				for i := range widths {
					widths[i] += share
				}
			}
		}
	} else if used > contentW && used > 0 {
		scale := contentW / used
		for i := range widths {
			widths[i] *= scale
		}
	}
	return widths
}

// cellContentWidths 估算单元格的最小（不可断词）与最大（整行）内容宽度。
func (s *layoutSession) cellContentWidths(b *Box) (float64, float64) {
	var minW, maxW float64
	var walk func(*Box)
	walk = func(cur *Box) {
		switch {
		case cur.Text != "":
			for _, line := range strings.Split(cur.Text, "\n") {
				w, _ := s.measure(line, cur.Style)
				if w > maxW {
					maxW = w
				}
				var piece strings.Builder
				for _, r := range line {
					if unicode.IsSpace(r) || unicode.IsPunct(r) {
						pw, _ := s.measure(piece.String(), cur.Style)
						if pw > minW {
							minW = pw
						}
						piece.Reset()
					} else {
						piece.WriteRune(r)
					}
				}
				pw, _ := s.measure(piece.String(), cur.Style)
				if pw > minW {
					minW = pw
				}
			}
		case cur.Image != nil:
			w := float64(cur.Image.Bounds().Dx())
			if w > minW {
				minW = w
			}
			if w > maxW {
				maxW = w
			}
		case cur.Canvas != nil:
			w := float64(cur.Canvas.Width)
			if w > minW {
				minW = w
			}
			if w > maxW {
				maxW = w
			}
		case cur.Control != ControlNone:
			w := 120.0
			if cur.Control == ControlCheckbox || cur.Control == ControlRadio {
				w = 20
			}
			if w > minW {
				minW = w
			}
			if w > maxW {
				maxW = w
			}
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(b)
	return minW, maxW
}

// resolveCollapsedBorders 按 CSS 2.1 §17.6.2.1 消解相邻单元格的边框冲突。
// 内部共享边仅由上方/左侧单元格绘制一次，外边框由边缘单元格绘制。
func resolveCollapsedBorders(table *Box, cells []*tableCell, grid [][]*tableCell, nRows, nCols int) map[*tableCell][4]BorderEdge {
	result := make(map[*tableCell][4]BorderEdge, len(cells))
	tableEdge := edgeOf(table, 0)
	for _, cell := range cells {
		var edges [4]BorderEdge
		for side := 0; side < 4; side++ {
			own := edgeOf(cell.box, side)
			winner := own
			switch side {
			case 0: // top
				if cell.row > 0 {
					if above := grid[cell.row-1][cell.col]; above != nil && above != cell {
						winner = pickEdge(edgeOf(above.box, 2), own)
						edges[side] = BorderEdge{} // 由上方单元格绘制其下边
						continue
					}
				}
			case 1: // right
				if cell.col+cell.colspan < nCols {
					if right := grid[cell.row][cell.col+cell.colspan]; right != nil && right != cell {
						winner = pickEdge(own, edgeOf(right.box, 3))
					}
				}
			case 2: // bottom
				if cell.row+cell.rowspan < nRows {
					if below := grid[cell.row+cell.rowspan][cell.col]; below != nil && below != cell {
						winner = pickEdge(own, edgeOf(below.box, 0))
					}
				}
			case 3: // left
				if cell.col > 0 {
					if left := grid[cell.row][cell.col-1]; left != nil && left != cell {
						winner = pickEdge(edgeOf(left.box, 1), own)
						edges[side] = BorderEdge{} // 由左侧单元格绘制其右边
						continue
					}
				}
			}
			winner = pickEdge(winner, tableEdge)
			winner.Draw = true
			edges[side] = winner
		}
		result[cell] = edges
	}
	return result
}

func edgeOf(b *Box, side int) BorderEdge {
	if b == nil || b.Style.BorderStyle == "none" || b.Style.BorderWidth <= 0 {
		return BorderEdge{}
	}
	priority := 1 // table / 其他
	if b.Node != nil {
		switch b.Node.Tag {
		case "td", "th":
			priority = 3
		case "tr":
			priority = 2
		}
	}
	return BorderEdge{Width: b.Style.BorderWidth, Color: b.Style.BorderColor, Priority: priority, Draw: priority > 0}
}

// pickEdge 按宽度优先、来源优先级次之的规则选择胜出边框（CSS 2.1 §17.6.2.1）。
func pickEdge(a, b BorderEdge) BorderEdge {
	if b.Width > a.Width || (b.Width == a.Width && b.Priority > a.Priority) {
		return b
	}
	return a
}

// applyCellVerticalAlign 在单元格内容盒内按 vertical-align 平移子节点。
func applyCellVerticalAlign(cell *Box, innerH float64) {
	if len(cell.Children) == 0 {
		return
	}
	minTop, maxBottom := 1e30, -1e30
	for _, c := range cell.Children {
		if y := c.Rect.Y - c.Margin.Top; y < minTop {
			minTop = y
		}
		if y := c.Rect.Y + c.Rect.H + c.Margin.Bottom; y > maxBottom {
			maxBottom = y
		}
	}
	contentH := maxBottom - minTop
	if contentH <= 0 {
		return
	}
	var dy float64
	switch cell.Style.VerticalAlign {
	case "middle":
		dy = (innerH - contentH) / 2
	case "bottom":
		dy = innerH - contentH
	}
	if dy != 0 {
		for _, c := range cell.Children {
			shiftBox(c, 0, dy)
		}
	}
}

// wrapAnonymousCells 将 <tr> 中非 table-cell 子节点包装为匿名表格单元格（CSS 2.1 §17.2.1）。
func wrapAnonymousCells(row *Box) {
	var out []*Box
	var anon *Box
	flush := func() {
		if anon != nil {
			out = append(out, anon)
			anon = nil
		}
	}
	for _, c := range row.Children {
		if c.Display == "table-cell" {
			flush()
			out = append(out, c)
			continue
		}
		if c.Style.Display == "none" {
			continue
		}
		// CSS 2.1 §17.2.1：忽略可折叠空白文本节点
		if c.Node != nil && c.Node.Type == dom.TextNode && strings.TrimSpace(c.Text) == "" {
			continue
		}
		if anon == nil {
			st := row.Style
			st.Display = "table-cell"
			st.Margin = css.ZeroEdges()
			st.Padding = css.ZeroEdges()
			st.BorderWidth = 0
			st.BorderStyle = "none"
			anon = &Box{
				Node: c.Node, Style: st, Display: "table-cell",
				PaintOrder: c.PaintOrder, StackZ: c.StackZ, Parent: row,
			}
		}
		c.Parent = anon
		anon.Children = append(anon.Children, c)
	}
	flush()
	row.Children = out
}

func collectTableRows(table *Box) []*Box {
	var rows []*Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b.Display == "table-row" {
			rows = append(rows, b)
			return
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	for _, c := range table.Children {
		if c.Display == "table-caption" {
			continue
		}
		walk(c)
	}
	return rows
}

func collectColWidths(table *Box) []float64 {
	var widths []float64
	var walk func(*Box)
	walk = func(b *Box) {
		if b.Node != nil && b.Node.Tag == "col" {
			w := 0.0
			if !b.Style.Width.IsAuto() {
				w = b.Style.Width.Resolve(css.ResolveCtx{FontSize: 16, RootFontSize: 16})
			} else if raw := b.Node.AttrValue("width"); raw != "" {
				if v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && v > 0 {
					w = v
				}
			}
			span := parseSpan(b.Node, "span")
			for i := 0; i < span; i++ {
				widths = append(widths, w)
			}
			return
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(table)
	return widths
}

func parseSpan(n *dom.Node, attr string) int {
	if n == nil {
		return 1
	}
	v, err := strconv.Atoi(strings.TrimSpace(n.AttrValue(attr)))
	if err != nil || v < 1 {
		return 1
	}
	if v > 100 {
		v = 100
	}
	return v
}

func ensureCols(occupied [][]bool, n int) {
	for i := range occupied {
		if len(occupied[i]) < n {
			ext := make([]bool, n-len(occupied[i]))
			occupied[i] = append(occupied[i], ext...)
		}
	}
}

func sumRanges(vals []float64, start, count int) float64 {
	total := 0.0
	for i := start; i < start+count && i < len(vals); i++ {
		total += vals[i]
	}
	return total
}

// prepareEdges 为未经过常规 layoutBox 的表格单元格计算 margin/padding/border。
func prepareEdges(b *Box, ctx css.ResolveCtx, availW float64) {
	c := css.ResolveCtx{
		FontSize: b.Style.FontSize, RootFontSize: ctx.RootFontSize,
		ViewportW: ctx.ViewportW, ViewportH: ctx.ViewportH,
		ContainingW: availW,
	}
	b.Margin = b.Style.Margin.Resolve(c)
	b.Padding = b.Style.Padding.Resolve(c)
	b.BorderWidth = b.Style.BorderWidth
	b.BorderRadius = b.Style.BorderRadius
}
