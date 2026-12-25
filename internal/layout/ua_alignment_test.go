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
