package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

func TestP5TableAutoColumnWidths(t *testing.T) {
	const src = `<html><body><table style="width:400px">
		<tr><td style="padding:0">A</td><td style="padding:0">VeryLongContent</td></tr>
	</table></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	cells := doc.QuerySelectorAll("td")
	if len(cells) != 2 {
		t.Fatalf("单元格数量错误: %d", len(cells))
	}
	a, b := findNodeBox(root, cells[0]), findNodeBox(root, cells[1])
	if a == nil || b == nil {
		t.Fatal("未找到单元格布局盒")
	}
	if a.Rect.W >= b.Rect.W {
		t.Fatalf("auto 列宽应按内容分配: A=%v B=%v", a.Rect.W, b.Rect.W)
	}
	if got := a.Rect.W + b.Rect.W; got < 398 || got > 402 {
		t.Fatalf("auto 列宽总和应等于表格宽度: %v", got)
	}
}

func TestP5TableCollapsedBorderConflict(t *testing.T) {
	const src = `<html><body><table style="width:200px;border-collapse:collapse;border:1px solid #000">
		<tr><td style="border:1px solid #ccc">A</td><td style="border:3px solid #f00">B</td></tr>
	</table></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	cells := doc.QuerySelectorAll("td")
	a, b := findNodeBox(root, cells[0]), findNodeBox(root, cells[1])
	if a == nil || b == nil {
		t.Fatal("未找到单元格布局盒")
	}
	if !a.CollapseMode || !b.CollapseMode {
		t.Fatal("未启用折叠边框模型")
	}
	// 共享边：A 的右边框与 B 的左边框冲突，3px 红色胜出并由 A 绘制
	if a.CollapseBorders[1].Width != 3 || a.CollapseBorders[1].Color.R < 0.9 {
		t.Fatalf("共享边冲突消解错误: A.right=%+v", a.CollapseBorders[1])
	}
	if b.CollapseBorders[3].Draw {
		t.Fatal("B 的左边框不应重复绘制")
	}
	cmds := paint.Build(root)
	tb := findNodeBox(root, doc.QuerySelector("table"))
	sharedBars := 0
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdRect && cmd.Color.R > 0.9 && cmd.Color.G < 0.2 && cmd.Color.B < 0.2 &&
			cmd.Rect.W == 3 && cmd.Rect.X < tb.Rect.X+tb.Rect.W-5 {
			sharedBars++
		}
	}
	if sharedBars != 1 {
		t.Fatalf("3px 红色共享边应只绘制一次，实际 %d 次", sharedBars)
	}
}

func TestP5TableAnonymousCellAndVerticalAlign(t *testing.T) {
	const src = `<html><body><table style="width:300px;border-collapse:collapse">
		<tr><td style="vertical-align:bottom;height:60px">X</td></tr>
	</table>
	<script>
		var tr = document.querySelector('tr');
		var d = document.createElement('div');
		d.textContent = '匿名';
		tr.appendChild(d);
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	tr := doc.QuerySelector("tr")
	trBox := findNodeBox(root, tr)
	anon, explicit := 0, 0
	for _, c := range trBox.Children {
		if c.Display == "table-cell" {
			if c.Node != nil && c.Node.Tag == "div" {
				anon++
			} else {
				explicit++
			}
		}
	}
	if anon != 1 || explicit != 1 {
		t.Fatalf("匿名单元格包装错误: anon=%d explicit=%d", anon, explicit)
	}
	td := findNodeBox(root, doc.QuerySelector("td"))
	if td == nil || td.Rect.H < 50 {
		t.Fatalf("单元格高度不足: %+v", td)
	}
	if len(td.Children) == 0 {
		t.Fatal("单元格无文本内容盒")
	}
	// vertical-align: bottom 使文本靠近单元格底部
	child := td.Children[0]
	if child.Rect.Y+child.Rect.H < td.Rect.Y+td.Rect.H-2 {
		t.Fatalf("vertical-align: bottom 未生效: child=%+v cell=%+v", child.Rect, td.Rect)
	}
}
