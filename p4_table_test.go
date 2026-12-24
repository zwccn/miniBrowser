package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

func TestP4TableFixedLayout(t *testing.T) {
	const src = `<html><body><table style="width:400px;table-layout:fixed">
		<colgroup><col style="width:100px"><col><col></colgroup>
		<tr><th>A</th><th>B</th><th>C</th></tr>
		<tr><td rowspan="2">R</td><td>1</td><td>2</td></tr>
		<tr><td colspan="2">SUM</td></tr>
	</table></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	table := doc.QuerySelector("table")
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	tb := findNodeBox(root, table)
	if tb == nil || tb.Rect.W != 400 {
		t.Fatalf("表格宽度错误: %+v", tb)
	}
	allCells := append(doc.QuerySelectorAll("td"), doc.QuerySelectorAll("th")...)
	cellBox := func(text string) *layout.Box {
		for _, n := range allCells {
			if n.TextContent() == text {
				return findNodeBox(root, n)
			}
		}
		return nil
	}
	r := cellBox("R")
	one := cellBox("1")
	two := cellBox("2")
	sum := cellBox("SUM")
	if r == nil || one == nil || two == nil || sum == nil {
		t.Fatal("未找到全部单元格的布局盒")
	}
	// 列宽：100 / 150 / 150（含 1px UA padding）
	if !(r.Rect.X < one.Rect.X && one.Rect.X < two.Rect.X) {
		t.Fatalf("列顺序错误: R=%v 1=%v 2=%v", r.Rect.X, one.Rect.X, two.Rect.X)
	}
	if got := one.Rect.X - r.Rect.X; got < 98 || got > 102 {
		t.Fatalf("第一列宽度应约 100px，实际 %v", got)
	}
	// colspan=2 的单元格跨越第 2、3 列
	if got := sum.Rect.W; got < 296 || got > 300 {
		t.Fatalf("colspan=2 宽度应约 300px，实际 %v", got)
	}
	if !(sum.Rect.X > r.Rect.X && one.Rect.Y < sum.Rect.Y) {
		t.Fatalf("colspan 单元格位置错误: sum=%+v", sum.Rect)
	}
	// rowspan=2 的单元格高度应覆盖两行
	if r.Rect.H < one.Rect.H*2-2 {
		t.Fatalf("rowspan=2 高度不足: R=%v one=%v", r.Rect.H, one.Rect.H)
	}
}
