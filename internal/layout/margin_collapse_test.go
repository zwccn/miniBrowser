package layout

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

type mcMeasurer struct{}

func (mcMeasurer) MeasureText(s string, size float64, weight int) (float64, float64) {
	return 0, 0
}

// TestAdjacentBlockMarginCollapseAcrossWhitespace 覆盖相邻块级兄弟的垂直
// margin 折叠：HTML 源码中元素间的缩进/换行会产生纯空白文本节点，它不应
// 打断折叠，否则 h1(mb=21) 与 h2(mt=20) 间距会变成 41 而非 max(21,20)=21。
func TestAdjacentBlockMarginCollapseAcrossWhitespace(t *testing.T) {
	src := `<html><head><style>
		h1 { font-size: 32px; margin: 21px 0; }
		h2 { font-size: 24px; margin: 20px 0; }
		p  { font-size: 16px; margin: 16px 0; }
	</style></head><body>
		<h1>One</h1>
		<h2>Two</h2>
		<p>Three</p>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)

	var body *Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b == nil {
			return
		}
		if b.Node != nil && b.Node.Tag == "body" {
			body = b
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	if body == nil {
		t.Fatal("未找到 body")
	}
	var blocks []*Box
	for _, c := range body.Children {
		if c.Node != nil && c.Node.Type == dom.ElementNode {
			blocks = append(blocks, c)
		}
	}
	if len(blocks) != 3 {
		t.Fatalf("期望 3 个块级子节点，得到 %d", len(blocks))
	}
	// h1 内容底 -> h2 内容顶 之间的间距应为 max(21,20)=21，而非相加 41。
	gap12 := blocks[1].Rect.Y - (blocks[0].Rect.Y + blocks[0].Rect.H)
	if gap12 < 20.0 || gap12 > 22.0 {
		t.Errorf("h1/h2 折叠间距异常: got %.2f, want ≈21 (max of 21,20)", gap12)
	}
	// h2(mb=20) 与 p(mt=16) 折叠应为 20，而非相加 36。
	gap23 := blocks[2].Rect.Y - (blocks[1].Rect.Y + blocks[1].Rect.H)
	if gap23 < 19.0 || gap23 > 21.0 {
		t.Errorf("h2/p 折叠间距异常: got %.2f, want ≈20 (max of 20,16)", gap23)
	}
}

// TestParentChildMarginTopCollapse 覆盖父子 margin-top 折叠链（CSS 2.1 §8.3.1）：
// 无边框/内边距/未建立 BFC 的 html>body>h1 三者连续折叠为 max(0,16,21)=21，
// h1 的 border box 顶应位于 y≈21（而非 16+21=37）。
func TestParentChildMarginTopCollapse(t *testing.T) {
	src := `<html><head><style>
		body { margin: 16px; }
		h1 { font-size: 32px; margin: 21px 0; height: 40px; }
	</style></head><body>
		<h1>Heading</h1>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)

	var h1 *Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b == nil {
			return
		}
		if b.Node != nil && b.Node.Tag == "h1" {
			h1 = b
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	if h1 == nil {
		t.Fatal("未找到 h1")
	}
	// max(body.mt=16, h1.mt=21) = 21，而非相加 37。
	if y := h1.Rect.Y; y < 20.0 || y > 22.0 {
		t.Errorf("父子折叠后 h1 顶边异常: got %.2f, want ≈21 (max of 16,21)", y)
	}
}

// TestParentChildCollapseBlockedByBFC 覆盖 BFC 阻断父子折叠：
// 父级有 padding 或 overflow!=visible 时，子的 margin-top 不与父折叠。
func TestParentChildCollapseBlockedByBFC(t *testing.T) {
	src := `<html><head><style>
		body { margin: 16px; padding: 1px; }
		h1 { font-size: 32px; margin: 21px 0; height: 40px; }
	</style></head><body>
		<h1>Heading</h1>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)

	var h1 *Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b == nil {
			return
		}
		if b.Node != nil && b.Node.Tag == "h1" {
			h1 = b
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	if h1 == nil {
		t.Fatal("未找到 h1")
	}
	// body mt=16 + padding 1 + h1 mt=21 = 38，不折叠。
	if y := h1.Rect.Y; y < 37.0 || y > 39.0 {
		t.Errorf("BFC 阻断折叠后 h1 顶边异常: got %.2f, want ≈38 (16+1+21)", y)
	}
}

// TestRootMarginDoesNotCollapseWithChildren 覆盖根元素不参与父子折叠：
// html 的上 margin 不与 body 折叠，body 与首子按自身 em 系数折叠。
// body{font-size:14px;margin:16px} + 首 p{font-size:24px;margin:1em}
// 应得 max(16,24)=24（而非根折叠后的 16 或按 14px 误算的 14）。
func TestRootMarginDoesNotCollapseWithChildren(t *testing.T) {
	src := `<html><head><style>
		body { margin: 16px; font-size: 14px; }
		p { font-size: 24px; margin: 1em 0; height: 30px; }
	</style></head><body>
		<p>Big</p>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)

	var p *Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b == nil {
			return
		}
		if b.Node != nil && b.Node.Tag == "p" {
			p = b
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	if p == nil {
		t.Fatal("未找到 p")
	}
	// max(body.mt=16, p.mt=1em*24=24) = 24。
	if y := p.Rect.Y; y < 23.0 || y > 25.0 {
		t.Errorf("根不折叠 + 子 em 外边距后 p 顶边异常: got %.2f, want ≈24", y)
	}
}

// TestSiblingCollapseInsidePaddedContainer 覆盖相邻兄弟 margin 折叠与父级 padding 无关：
// fieldset 有 padding 时，其内部两个 .row(margin:6px 0) 之间仍折叠为 max(6,6)=6。
func TestSiblingCollapseInsidePaddedContainer(t *testing.T) {
	src := `<html><head><style>
		fieldset { padding: 10px; margin: 10px; }
		.row { margin: 6px 0; height: 20px; }
	</style></head><body>
		<fieldset><div class="row">A</div><div class="row">B</div></fieldset>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)

	var rows []*Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b == nil {
			return
		}
		if b.Node != nil && b.Node.AttrValue("class") == "row" {
			rows = append(rows, b)
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	if len(rows) != 2 {
		t.Fatalf("期望 2 个 .row，得 %d", len(rows))
	}
	gap := rows[1].Rect.Y - (rows[0].Rect.Y + rows[0].Rect.H)
	if gap < 5.0 || gap > 7.0 {
		t.Errorf("有 padding 容器内兄弟折叠间距异常: got %.2f, want ≈6", gap)
	}
}
