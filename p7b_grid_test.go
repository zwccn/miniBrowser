package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

func TestP7BGridLayout(t *testing.T) {
	src := `<!doctype html><html><head><style>
	* { box-sizing: border-box; }
	body { margin: 0; }
	#g { display: grid; width: 400px; grid-template-columns: 100px 1fr; grid-template-rows: 50px 60px; gap: 10px; }
	.a { background: #f00; }
	.b { background: #0f0; }
	.c { background: #00f; grid-column: 1 / 3; }
	</style></head><body><div id="g"><div class="a"></div><div class="b"></div><div class="c"></div></div></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{}).Layout(doc, styles, 800, 600)
	g := findBoxByNode(root, doc.FindByID("g"))
	if g == nil {
		t.Fatal("未找到 Grid 容器盒")
	}
	if len(g.Children) != 3 {
		t.Fatalf("Grid 子盒数量错误: %d", len(g.Children))
	}
	a, b, c := g.Children[0], g.Children[1], g.Children[2]
	if a.Rect.X != 0 || a.Rect.Y != 0 || a.Rect.W != 100 || a.Rect.H != 50 {
		t.Fatalf(".a 几何错误: %+v", a.Rect)
	}
	if b.Rect.X != 110 || b.Rect.Y != 0 || b.Rect.W != 290 {
		t.Fatalf(".b 几何错误: %+v", b.Rect)
	}
	if c.Rect.X != 0 || c.Rect.Y != 60 || c.Rect.W != 400 {
		t.Fatalf(".c 跨列几何错误: %+v", c.Rect)
	}
}
