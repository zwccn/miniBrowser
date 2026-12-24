package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

func styleOf(t *testing.T, src, tag string) css.ComputedStyle {
	t.Helper()
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	var found *dom.Node
	doc.Walk(func(n *dom.Node) {
		if found == nil && n.Type == dom.ElementNode && n.Tag == tag {
			found = n
		}
	})
	if found == nil {
		t.Fatalf("未找到 <%s>", tag)
	}
	return styles[found]
}

func TestP0UAStyles(t *testing.T) {
	const src = `<html><body>
		<strong>S</strong><em>E</em><u>U</u><s>D</s><mark>M</mark>
		<sub>Sub</sub><sup>Sup</sup><code>C</code><pre>P</pre>
		<a href="#">A</a><p hidden>H</p><h4>H4</h4><blockquote>Q</blockquote>
	</body></html>`
	if st := styleOf(t, src, "strong"); st.FontWeight != 700 {
		t.Errorf("strong 期望粗体，实际 %d", st.FontWeight)
	}
	if st := styleOf(t, src, "em"); st.FontStyle != "italic" {
		t.Errorf("em 期望斜体，实际 %q", st.FontStyle)
	}
	if st := styleOf(t, src, "u"); st.TextDecoration != "underline" {
		t.Errorf("u 期望下划线，实际 %q", st.TextDecoration)
	}
	if st := styleOf(t, src, "s"); st.TextDecoration != "line-through" {
		t.Errorf("s 期望删除线，实际 %q", st.TextDecoration)
	}
	if st := styleOf(t, src, "mark"); st.BackgroundColor.A != 1 || st.BackgroundColor.R != 1 {
		t.Errorf("mark 期望黄色背景，实际 %+v", st.BackgroundColor)
	}
	if st := styleOf(t, src, "sub"); st.VerticalAlign != "sub" || st.FontSize >= 16 {
		t.Errorf("sub 样式不正确: %+v", st)
	}
	if st := styleOf(t, src, "sup"); st.VerticalAlign != "super" {
		t.Errorf("sup 样式不正确: %+v", st)
	}
	if st := styleOf(t, src, "code"); st.FontFamily != "monospace" {
		t.Errorf("code 期望等宽字体，实际 %q", st.FontFamily)
	}
	if st := styleOf(t, src, "pre"); st.WhiteSpace != "pre" {
		t.Errorf("pre 期望保留空白，实际 %q", st.WhiteSpace)
	}
	if st := styleOf(t, src, "a"); st.TextDecoration != "underline" || st.Color.B < 0.8 {
		t.Errorf("a 默认样式不正确: %+v", st)
	}
	if st := styleOf(t, src, "p"); st.Display != "none" {
		t.Errorf("hidden 属性期望 display:none，实际 %q", st.Display)
	}
	if st := styleOf(t, src, "h4"); st.FontWeight != 700 || st.FontSize != 16 {
		t.Errorf("h4 默认样式不正确: %+v", st)
	}
	if st := styleOf(t, src, "blockquote"); st.Margin.Left.Val != 40 {
		t.Errorf("blockquote 期望左缩进 40px，实际 %v", st.Margin.Left.Val)
	}
}

func TestP0ColorAndUnits(t *testing.T) {
	cases := []struct {
		in   string
		want css.Color
	}{
		{"#f00", css.Color{1, 0, 0, 1}},
		{"#ff000080", css.Color{1, 0, 0, 128.0 / 255}},
		{"rgba(0, 255, 0, 0.5)", css.Color{0, 1, 0, 0.5}},
		{"rgb(10 20 30 / 0.25)", css.Color{10.0 / 255, 20.0 / 255, 30.0 / 255, 0.25}},
		{"hsl(120, 100%, 50%)", css.Color{0, 1, 0, 1}},
	}
	for _, tc := range cases {
		got, ok := css.ParseColor(tc.in)
		if !ok {
			t.Errorf("ParseColor(%q) 失败", tc.in)
			continue
		}
		for i, want := range []float64{tc.want.R, tc.want.G, tc.want.B, tc.want.A} {
			gotV := []float64{got.R, got.G, got.B, got.A}[i]
			if diff := gotV - want; diff > 0.01 || diff < -0.01 {
				t.Errorf("ParseColor(%q) 分量 %d = %v，期望 %v", tc.in, i, gotV, want)
			}
		}
	}
	const src = `<html><head><style>
		.box { width: 50%; padding: 1em; font-size: 20px; border: 2px solid #f00; border-radius: 8px; }
		.imp { color: red !important; }
	</style></head><body>
		<div class="box" style="color: blue">X</div>
		<p class="imp" style="color: green">Y</p>
	</body></html>`
	st := styleOf(t, src, "div")
	if st.Width.Unit != "%" || st.Width.Val != 50 {
		t.Errorf("width 期望 50%%，实际 %+v", st.Width)
	}
	if st.Padding.Left.Unit != "em" || st.Padding.Left.Val != 1 {
		t.Errorf("padding 期望 1em，实际 %+v", st.Padding.Left)
	}
	if st.BorderWidth != 2 || st.BorderRadius != 8 {
		t.Errorf("border/radius 未生效: %+v", st)
	}
	p := styleOf(t, src, "p")
	if p.Color.R != 1 || p.Color.G != 0 {
		t.Errorf("!important 期望 red，实际 %+v", p.Color)
	}
}

func TestP0LayoutFeatures(t *testing.T) {
	const src = `<html><head><style>
		.ib { display: inline-block; width: 100px; height: 40px; border: 1px solid #000; }
		.center { text-align: center; }
	</style></head><body>
		<p id="p1"><u>First</u><br>Second</p>
		<hr>
		<ul><li>One</li><li>Two</li></ul>
		<p class="center" style="width: 400px">Centered</p>
		<div><span class="ib">A</span><span class="ib">B</span></div>
		<pre>a   b</pre>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	cmds := paint.Build(box)

	var texts []paint.Command
	var lines, borders int
	for _, c := range cmds {
		switch c.Kind {
		case paint.CmdText:
			texts = append(texts, c)
		case paint.CmdLine:
			lines++
		case paint.CmdBorder:
			borders++
		}
	}
	// br 把 First / Second 分到不同行
	var firstY, secondY float64
	for _, c := range texts {
		if c.Text == "First" {
			firstY = c.Rect.Y
		}
		if c.Text == "Second" {
			secondY = c.Rect.Y
		}
	}
	if secondY <= firstY {
		t.Errorf("br 未换行: firstY=%v secondY=%v", firstY, secondY)
	}
	// 下划线/删除线装饰产生 CmdLine
	if lines == 0 {
		t.Errorf("期望文本装饰线指令，实际 0")
	}
	// hr + 2 个 inline-block 边框 = 3 条边框指令
	if borders < 3 {
		t.Errorf("期望至少 3 条边框指令（hr + 2 inline-block），实际 %d", borders)
	}
	// 列表标记
	var markers int
	var walk func(*layout.Box)
	walk = func(b *layout.Box) {
		if b.MarkerText != "" {
			markers++
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	if markers != 2 {
		t.Errorf("期望 2 个列表项标记，实际 %d", markers)
	}
	// pre 保留连续空格
	var preText string
	for _, c := range texts {
		if c.Text == "a   b" {
			preText = c.Text
		}
	}
	if preText != "a   b" {
		t.Errorf("pre 未保留连续空格，实际文本: %q", preText)
	}
}
