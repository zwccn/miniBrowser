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
