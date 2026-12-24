package main

import (
	"math"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

func p7Style(t *testing.T, html string, env css.MediaEnv) map[*dom.Node]css.ComputedStyle {
	t.Helper()
	doc, err := dom.Parse(html)
	if err != nil {
		t.Fatal(err)
	}
	return css.NewEngineWithEnv(doc, nil, "", env).ComputeWithViewport(doc, env.ViewportW, env.ViewportH)
}

func p7FindStyle(t *testing.T, html string, id string, env css.MediaEnv) css.ComputedStyle {
	t.Helper()
	doc, err := dom.Parse(html)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", env).ComputeWithViewport(doc, env.ViewportW, env.ViewportH)
	n := doc.FindByID(id)
	if n == nil {
		t.Fatalf("找不到 #%s", id)
	}
	return styles[n]
}

func approxEq(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func TestP7CalcAndCustomProperties(t *testing.T) {
	const src = `<html><head><style>
		:root { --gap: 12px; --pad: calc(var(--gap) * 2); }
		#a { width: calc(100% - var(--pad)); height: calc(2 * 1rem + 4px);
		     margin-left: calc(var(--missing, 8px) + 2px); }
		#b { color: var(--brand, #336699); }
		#c { --brand: #ff0000; color: var(--brand); }
	</style></head><body><div id="a"></div><p id="b"></p><div id="c"></div></body></html>`
	a := p7FindStyle(t, src, "a", css.DefaultMediaEnv())
	ctx := css.ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: 800, ContainingH: 600}
	if got := a.Width.Resolve(ctx); !approxEq(got, 800-24, 0.01) {
		t.Fatalf("calc width = %v, want 776", got)
	}
	if got := a.Height.Resolve(ctx); !approxEq(got, 36, 0.01) {
		t.Fatalf("calc(2 * 1rem + 4px) = %v, want 36", got)
	}
	if got := a.Margin.Left.Resolve(ctx); !approxEq(got, 10, 0.01) {
		t.Fatalf("var(--missing, 8px) + 2px = %v, want 10", got)
	}
	b := p7FindStyle(t, src, "b", css.DefaultMediaEnv())
	if !approxEq(b.Color.B, 153.0/255, 0.01) {
		t.Fatalf("var() 回退颜色失败: %+v", b.Color)
	}
	c := p7FindStyle(t, src, "c", css.DefaultMediaEnv())
	if !approxEq(c.Color.R, 1, 0.01) || c.Color.G != 0 {
		t.Fatalf("继承自定义属性失败: %+v", c.Color)
	}
}

func TestP7MediaQueries(t *testing.T) {
	const src = `<html><head><style>
		#box { width: 100px; background: #ffffff; }
		@media (min-width: 600px) and (prefers-color-scheme: dark) {
			#box { width: 300px; background: #112233; }
		}
		@media (orientation: portrait) { #box { height: 90px; } }
		@media print { #box { display: none; } }
	</style></head><body><div id="box"></div></body></html>`
	wide := css.MediaEnv{ViewportW: 900, ViewportH: 600, DarkMode: true}
	st := p7FindStyle(t, src, "box", wide)
	if got := st.Width.Resolve(css.ResolveCtx{ContainingW: 900}); !approxEq(got, 300, 0.01) {
		t.Fatalf("@media 宽屏深色未生效: width=%v", got)
	}
	if st.Display == "none" {
		t.Fatal("@media print 不应在 screen 生效")
	}
	narrow := css.MediaEnv{ViewportW: 400, ViewportH: 800, DarkMode: true}
	st2 := p7FindStyle(t, src, "box", narrow)
	if got := st2.Width.Resolve(css.ResolveCtx{ContainingW: 400}); !approxEq(got, 100, 0.01) {
		t.Fatalf("@media 窄屏应回退: width=%v", got)
	}
	if got := st2.Height.Resolve(css.ResolveCtx{}); !approxEq(got, 90, 0.01) {
		t.Fatalf("@media orientation: portrait 未生效: height=%v", got)
	}
}

func TestP7FontFaces(t *testing.T) {
	const src = `@font-face { font-family: "Demo Sans"; src: url("fonts/demo.ttf") format("truetype"); font-weight: 700; }
	@media screen { @font-face { font-family: 'Inline'; src: url(inline.woff2); } }`
	faces := css.ParseFontFaces(src)
	if len(faces) != 2 {
		t.Fatalf("提取 @font-face 失败: %d", len(faces))
	}
	if faces[0].Family != "Demo Sans" || faces[0].Src != "fonts/demo.ttf" || faces[0].Weight != 700 {
		t.Fatalf("第一条 @font-face 解析错误: %+v", faces[0])
	}
	if faces[1].Family != "Inline" || faces[1].Src != "inline.woff2" {
		t.Fatalf("嵌套 @font-face 解析错误: %+v", faces[1])
	}
}

func TestP7VisualCSSProperties(t *testing.T) {
	const src = `<html><head><style>#v {
		min-height: 120px; max-height: 200px;
		text-indent: 2em; letter-spacing: 3px; word-spacing: 6px;
		text-overflow: ellipsis; white-space: nowrap;
		text-transform: uppercase; word-break: break-all;
		box-shadow: 4px 6px 10px rgba(0,0,0,0.4);
		text-shadow: 1px 1px 2px red;
		background-image: linear-gradient(90deg, #ff0000, #0000ff);
		background-size: cover; background-position: center; background-repeat: no-repeat;
		outline: 2px dashed #00ff00; outline-offset: 3px;
		accent-color: #123456; cursor: pointer; aspect-ratio: 16 / 9;
	}</style></head><body><div id="v"></div></body></html>`
	s := p7FindStyle(t, src, "v", css.DefaultMediaEnv())
	ctx := css.ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: 800, ContainingH: 600}
	if got := s.MinHeight.Resolve(ctx); got != 120 || s.MaxHeight.Resolve(ctx) != 200 {
		t.Fatalf("min/max-height 错误: %v / %v", s.MinHeight.Resolve(ctx), s.MaxHeight.Resolve(ctx))
	}
	if got := s.TextIndent.Resolve(ctx); got != 32 || s.LetterSpacing.Resolve(ctx) != 3 || s.WordSpacing.Resolve(ctx) != 6 {
		t.Fatalf("文本间距错误: indent=%v ls=%v ws=%v", got, s.LetterSpacing.Resolve(ctx), s.WordSpacing.Resolve(ctx))
	}
	if s.TextOverflow != "ellipsis" || s.TextTransform != "uppercase" || s.WordBreak != "break-all" {
		t.Fatalf("文本变换/溢出属性错误: %+v", s)
	}
	if len(s.Shadows) != 1 || s.Shadows[0].OffsetX != 4 || s.Shadows[0].Blur != 10 {
		t.Fatalf("box-shadow 解析错误: %+v", s.Shadows)
	}
	if len(s.TextShadows) != 1 || s.TextShadows[0].Color.R != 1 {
		t.Fatalf("text-shadow 解析错误: %+v", s.TextShadows)
	}
	if s.BackgroundImage.Kind != "linear-gradient" || len(s.BackgroundImage.Gradient.Stops) != 2 ||
		s.BackgroundSize.Kind != "cover" || s.BackgroundRepeat.X || s.BackgroundRepeat.Y {
		t.Fatalf("背景属性解析错误: %+v %+v", s.BackgroundImage, s.BackgroundSize)
	}
	if s.OutlineStyle != "dashed" || s.OutlineWidth != 2 || s.OutlineOffset != 3 {
		t.Fatalf("outline 解析错误: %+v", s)
	}
	if !s.HasAccentColor || s.Cursor != "pointer" || !approxEq(s.AspectRatio, 16.0/9, 0.001) {
		t.Fatalf("accent/cursor/aspect-ratio 错误: %+v", s)
	}
}

func TestP7LayoutAndPaintVisual(t *testing.T) {
	const src = `<html><body>
		<div id="card" style="width:200px;min-height:150px;background:linear-gradient(90deg,#ff0000,#0000ff);box-shadow:3px 3px 6px #000;outline:2px solid #00ff00">
			<p id="txt" style="text-indent:20px;letter-spacing:3px;text-shadow:1px 1px #888;text-transform:uppercase">hello world</p>
		</div>
		<div id="ratio" style="width:160px;aspect-ratio:2/1;background:#eee"></div>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).ComputeWithViewport(doc, 800, 600)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	card := findNodeBox(root, doc.FindByID("card"))
	ratio := findNodeBox(root, doc.FindByID("ratio"))
	if card == nil || !approxEq(card.Rect.H, 150, 0.01) {
		t.Fatalf("min-height 未生效: %+v", card)
	}
	if ratio == nil || !approxEq(ratio.Rect.H, 80, 0.01) {
		t.Fatalf("aspect-ratio 未生效: %+v", ratio)
	}
	cmds := paint.Build(root, paint.Rect{X: 0, Y: 0, W: 800, H: 600})
	kinds := map[paint.CommandKind]int{}
	texts := ""
	for _, c := range cmds {
		kinds[c.Kind]++
		if c.Kind == paint.CmdText {
			texts += c.Text
		}
	}
	for _, k := range []paint.CommandKind{paint.CmdShadow, paint.CmdBackground, paint.CmdOutline, paint.CmdTextShadow} {
		if kinds[k] == 0 {
			t.Fatalf("缺少绘制指令 %d", k)
		}
	}
	if texts != "HELLO WORLD" {
		t.Fatalf("text-transform 未生效: %q", texts)
	}
}
