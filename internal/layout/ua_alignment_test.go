package layout

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

func findByTag(b *Box, tag string) *Box {
	if b == nil {
		return nil
	}
	if b.Node != nil && b.Node.Tag == tag {
		return b
	}
	for _, c := range b.Children {
		if got := findByTag(c, tag); got != nil {
			return got
		}
	}
	return nil
}

// TestTextareaRowsDefaultHeight 覆盖 textarea rows 属性决定默认高度：
// rows=2 时 border-box 高 ≈36px，rows=4 时 ≈66px（Chrome UA 公式）。
func TestTextareaRowsDefaultHeight(t *testing.T) {
	for _, tc := range []struct {
		rows   int
		wantLo float64
		wantHi float64
	}{
		{2, 34, 38},
		{4, 64, 68},
	} {
		src := `<html><body><textarea rows="` + itoa(tc.rows) + `">x</textarea></body></html>`
		doc, err := dom.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
		box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)
		ta := findByTag(box, "textarea")
		if ta == nil {
			t.Fatal("未找到 textarea")
		}
		outer := ta.totalHeight()
		if outer < tc.wantLo || outer > tc.wantHi {
			t.Errorf("rows=%d 的 textarea 外高 %.2f 不在 [%.0f,%.0f]", tc.rows, outer, tc.wantLo, tc.wantHi)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// TestGridRowSpanStretch 覆盖 grid-row: span 2 的跨行项应拉伸填满两个网格行。
func TestGridRowSpanStretch(t *testing.T) {
	src := `<html><head><style>
		.g { display: grid; grid-template-columns: repeat(2, 100px); gap: 8px; }
		.c { height: 30px; }
		.tall { grid-row: span 2; }
	</style></head><body>
		<div class="g">
			<div class="c tall">Tall</div>
			<div class="c">A</div>
			<div class="c">B</div>
		</div>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)
	var tall *Box
	for _, c := range box.Children {
		if c.Node != nil && c.Node.Tag == "body" {
			for _, d := range c.Children {
				if d.Node != nil && d.Node.AttrValue("class") == "g" {
					tall = d.Children[0]
				}
			}
		}
	}
	if tall == nil {
		t.Fatal("未找到跨行项")
	}
	// 两行 30px + 8px gap = 68px，跨行项应拉伸至约 68px（而非 30px）。
	if h := tall.Rect.H; h < 64 || h > 72 {
		t.Errorf("跨行项高度 %.2f 未拉伸填满两行（期望 ≈68）", h)
	}
}

// TestFlexColumnExplicitHeightContentBox 覆盖 column flex 容器显式高度
// 在 content-box 下应等于 height 值（含 padding/border 在外），且主轴分布生效。
func TestFlexColumnExplicitHeightContentBox(t *testing.T) {
	src := `<html><head><style>
		.f { display: flex; flex-direction: column; height: 90px; padding: 6px; border: 1px solid #000; justify-content: space-between; }
		.i { height: 20px; }
	</style></head><body><div class="f"><div class="i">A</div><div class="i">B</div></div></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)
	var f *Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b == nil {
			return
		}
		if b.Node != nil && b.Node.AttrValue("class") == "f" {
			f = b
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	if f == nil || len(f.Children) != 2 {
		t.Fatal("未找到 flex 容器与两项")
	}
	if h := f.Rect.H; h < 89 || h > 91 {
		t.Errorf("column flex 内容高 %.2f 应为 90（content-box），而非扣除 padding 的 76", h)
	}
	gap := f.Children[1].Rect.Y - (f.Children[0].Rect.Y + f.Children[0].Rect.H)
	if gap < 48 || gap > 52 {
		t.Errorf("space-between 主轴间距 %.2f 异常（期望 ≈50）", gap)
	}
}

// TestFormControlUAStyles 覆盖 Chrome 109 表单控件的 UA 默认尺寸与配色：
// border #767676、input 178x22、checkbox/radio 13x13、button 背景 #f0f0f0。
func TestFormControlUAStyles(t *testing.T) {
	src := `<html><body>
		<input id="t" type="text">
		<input id="cb" type="checkbox" checked>
		<input id="r" type="radio" checked>
		<button id="b">Submit</button>
		<select id="s"><option>Beijing</option><option selected>Shanghai</option></select>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	byID := map[string]css.ComputedStyle{}
	for n, s := range styles {
		if n.Type == dom.ElementNode {
			byID[n.AttrValue("id")] = s
		}
	}
	borderCol := byID["t"].BorderColor
	if borderCol.R < 0.44 || borderCol.R > 0.48 || borderCol.G < 0.44 || borderCol.G > 0.48 {
		t.Errorf("input 边框色应为 #767676(≈0.463)，got %.3f/%.3f", borderCol.R, borderCol.G)
	}
	if w := byID["t"].Width.Resolve(css.ResolveCtx{FontSize: 13}); w != 178 {
		t.Errorf("text input 默认宽应为 178，got %.2f", w)
	}
	if w := byID["cb"].Width.Resolve(css.ResolveCtx{FontSize: 13}); w != 13 {
		t.Errorf("checkbox 默认宽应为 13，got %.2f", w)
	}
	if w := byID["r"].Width.Resolve(css.ResolveCtx{FontSize: 13}); w != 13 {
		t.Errorf("radio 默认宽应为 13，got %.2f", w)
	}
	if bg := byID["b"].BackgroundColor; bg.R < 0.93 || bg.R > 0.95 {
		t.Errorf("button 背景应为 #f0f0f0(≈0.941)，got %.3f", bg.R)
	}
	if r := byID["r"].BorderRadiusPct; r != 50 {
		t.Errorf("radio 圆角应为 50%%，got %.1f", r)
	}
}

// TestLegendRidesFieldsetBorder 覆盖 fieldset 首个 legend 骑在顶边框：
// legend 上移使盒顶对齐 fieldset 边框盒顶，且宽度 shrink-to-fit（不撑满整行）。
func TestLegendRidesFieldsetBorder(t *testing.T) {
	src := `<html><head><style>
		fieldset { border: 1px solid #aaa; padding: 10px 12px; }
		legend { padding: 0 4px; }
	</style></head><body><fieldset><legend>Account</legend><div>row</div></fieldset></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&Engine{Measurer: mcMeasurer{}}).Layout(doc, styles, 800, 600)
	fs := findByTag(box, "fieldset")
	lg := findByTag(box, "legend")
	if fs == nil || lg == nil {
		t.Fatal("未找到 fieldset/legend")
	}
	fsBorderTop := fs.Rect.Y - fs.Padding.Top - fs.BorderWidth
	lgBorderTop := lg.Rect.Y - lg.Padding.Top - lg.BorderWidth
	if d := lgBorderTop - fsBorderTop; d < -1 || d > 1 {
		t.Errorf("legend 盒顶应对齐 fieldset 边框盒顶，偏移 %.2f", d)
	}
	// legend 宽度 shrink-to-fit（Account 约 50px + padding 8px），远小于 fieldset 内容宽。
	if lg.Rect.W >= fs.Rect.W*0.5 {
		t.Errorf("legend 应 shrink-to-fit，got w=%.2f vs fieldset 内容宽 %.2f", lg.Rect.W, fs.Rect.W)
	}
}
