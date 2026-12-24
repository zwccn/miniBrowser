package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

// stubMeasurer 提供确定性文本度量，避免测试依赖字体系统。
type stubMeasurer struct{}

func (stubMeasurer) MeasureText(s string, fontSize float64, _ int) (float64, float64) {
	return float64(len(s)) * fontSize * 0.5, fontSize * 1.2
}

func TestPipelineHello(t *testing.T) {
	const src = `<!doctype html><html><head><style>
	  h1 { color: red; }
	  .note { color: #1a6dbb; font-size: 20px; }
	</style></head><body>
	  <h1>Hello, World!</h1>
	  <p class="note" style="margin-left: 24px">Pure Go, zero CGO browser.</p>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatalf("dom.Parse: %v", err)
	}
	if doc.Root == nil || doc.Root.Tag != "html" {
		t.Fatalf("期望根节点 html，实际: %+v", doc.Root)
	}

	styles := css.NewEngine(doc).Compute(doc)
	lay := &layout.Engine{Measurer: stubMeasurer{}}
	box := lay.Layout(doc, styles, 800, 600)
	if box == nil {
		t.Fatal("Layout 返回 nil")
	}

	cmds := paint.Build(box)
	var texts []paint.Command
	for _, c := range cmds {
		if c.Kind == paint.CmdText {
			texts = append(texts, c)
		}
	}
	if len(texts) != 2 {
		t.Fatalf("期望 2 条文本指令，实际 %d", len(texts))
	}
	if texts[0].Text != "Hello, World!" {
		t.Errorf("首条文本 = %q", texts[0].Text)
	}
	if !texts[0].Bold || texts[0].FontSize != 32 {
		t.Errorf("h1 样式未生效: bold=%v size=%v", texts[0].Bold, texts[0].FontSize)
	}
	if texts[0].Color.R != 1 || texts[0].Color.G != 0 || texts[0].Color.B != 0 {
		t.Errorf("h1 color 期望 red，实际 %+v", texts[0].Color)
	}
	if texts[1].Color.R >= 1 || texts[1].Color.B <= 0.5 {
		t.Errorf(".note color 期望蓝色系，实际 %+v", texts[1].Color)
	}
	if texts[0].Rect.Y >= texts[1].Rect.Y {
		t.Errorf("h1 应在 .note 之上: y1=%v y2=%v", texts[0].Rect.Y, texts[1].Rect.Y)
	}
}

// TestDivAndInlineStyle 验证 div 块级布局、行内样式与样式继承隔离：
// display/margin/padding/background 等非继承属性不得下传到子节点。
func TestDivAndInlineStyle(t *testing.T) {
	const src = `<html><body>
<div style="background-color: #f0f0f0; padding: 12px; margin-bottom: 10px;">
  <div style="color: red; font-size: 24px; font-weight: bold;">Outer DIV Title</div>
  <div style="color: #1a6dbb; margin-left: 20px;">Indented child DIV</div>
</div>
<div style="background: #ddeeff; display: none;">Hidden DIV</div>
<p style="color: green;">Paragraph text <span style="color: purple; font-size: 20px;">inline span</span> mixed</p>
</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatalf("dom.Parse: %v", err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	lay := &layout.Engine{Measurer: stubMeasurer{}}
	box := lay.Layout(doc, styles, 800, 600)
	cmds := paint.Build(box)

	var texts []paint.Command
	var rects []paint.Command
	for _, c := range cmds {
		switch c.Kind {
		case paint.CmdText:
			texts = append(texts, c)
		case paint.CmdRect:
			rects = append(rects, c)
		}
	}
	// display:none 的 div 应被跳过，共 5 段文本
	if len(texts) != 5 {
		t.Fatalf("期望 5 条文本指令（hidden 不显示），实际 %d", len(texts))
	}
	// 仅外层 div 有背景色
	if len(rects) != 1 {
		t.Errorf("期望 1 个背景矩形，实际 %d", len(rects))
	}
	// 第一段红色粗体标题，第二段蓝色缩进
	if !texts[0].Bold || texts[0].Color.R != 1 || texts[0].Color.G != 0 {
		t.Errorf("首段期望红色粗体，实际 %+v", texts[0])
	}
	if texts[1].Rect.X <= texts[0].Rect.X {
		t.Errorf("缩进子 div 应右移: x1=%v x2=%v", texts[0].Rect.X, texts[1].Rect.X)
	}
	// 行内混排：三段文本应在同一 y，且 span 段为紫色（CSS 具名色）
	if texts[2].Rect.Y != texts[3].Rect.Y || texts[3].Rect.Y != texts[4].Rect.Y {
		t.Errorf("行内混排应同一行: y=%v,%v,%v", texts[2].Rect.Y, texts[3].Rect.Y, texts[4].Rect.Y)
	}
	if texts[3].Text != "inline span" || texts[3].Color.R == 0 || texts[3].Color.B == 0 {
		t.Errorf("span 期望紫色，实际 %+v", texts[3])
	}
	// 非继承属性隔离：文本节点不应继承父级的 margin/padding
	var checkNoInheritedBox func(*layout.Box)
	checkNoInheritedBox = func(b *layout.Box) {
		if b.Node != nil && b.Node.Type == dom.TextNode {
			s := b.Style
			if s.Margin.Top.Val != 0 || s.Margin.Left.Val != 0 || s.Padding.Top.Val != 0 || s.Padding.Left.Val != 0 {
				t.Errorf("文本节点继承了非继承属性: %+v", s)
			}
			if s.Display != "inline" {
				t.Errorf("文本节点 display 期望 inline，实际 %q", s.Display)
			}
		}
		for _, c := range b.Children {
			checkNoInheritedBox(c)
		}
	}
	checkNoInheritedBox(box)
}

func TestFontBookMeasure(t *testing.T) {
	fb, err := render.NewFontBook()
	if err != nil {
		t.Fatalf("NewFontBook: %v", err)
	}
	defer fb.Close()
	w, h := fb.MeasureText("Hello", 24, 400)
	if w <= 0 || h <= 0 {
		t.Fatalf("MeasureText 返回无效尺寸: %v x %v", w, h)
	}
	wb, _ := fb.MeasureText("Hello", 24, 700)
	if wb <= w {
		t.Errorf("粗体宽度应 >= 常规: bold=%v regular=%v", wb, w)
	}
}
