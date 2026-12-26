package css

import (
	"math"
	"testing"

	"gobrowser/internal/dom"
)

// TestLineHeightNormalInheritance 校验 line-height: normal 作为可继承关键字，
// 由宿主按元素自身字体解析，且显式数值行高覆盖后不再走 normal。
func TestLineHeightNormalInheritance(t *testing.T) {
	defer SetLineHeightProvider(nil)
	SetLineHeightProvider(func(family string, size float64, weight int, italic bool) float64 {
		switch family {
		case "arial", "times new roman":
			return 1.15 * size
		default:
			return 1.45 * size
		}
	})
	doc, err := dom.Parse(`<html><body style="font-size:16px"><p id="a">A</p><p id="b" style="font-family:Arial">B</p><p id="c" style="font-family:Arial;line-height:2">C</p><p id="d" style="font-size:24px">D</p></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(doc)
	styles := eng.Compute(doc)
	byID := func(id string) ComputedStyle {
		for n, st := range styles {
			if n.AttrValue("id") == id {
				return st
			}
		}
		t.Fatalf("找不到 #%s", id)
		return ComputedStyle{}
	}
	// 默认字体 normal 行高倍数 1.45，且子元素字号变化仍按 normal 重算。
	if lh := byID("a").LineHeight; math.Abs(lh-1.45) > 0.01 {
		t.Errorf("默认字体 normal 行高倍数应为 1.45, 得 %.3f", lh)
	}
	if lh := byID("b").LineHeight; math.Abs(lh-1.15) > 0.01 {
		t.Errorf("Arial normal 行高倍数应为 1.15, 得 %.3f", lh)
	}
	if lh := byID("c").LineHeight; math.Abs(lh-2.0) > 0.01 {
		t.Errorf("显式 line-height:2 应覆盖 normal, 得 %.3f", lh)
	}
	if st := byID("d"); !st.LineHeightIsNormal || math.Abs(st.LineHeight-1.45) > 0.01 {
		t.Errorf("未指定行高的子元素应继承 normal 关键字并按自身字体解析, 得 normal=%v lh=%.3f", st.LineHeightIsNormal, st.LineHeight)
	}
}

// TestTextareaDefaultRowsHeight 校验无 rows 属性的 textarea 按 HTML 标准默认 2 行，
// 高度按 border-box = rows×行高 + 实际 padding + 边框计算（含作者样式覆盖 padding 的情形）。
func TestTextareaDefaultRowsHeight(t *testing.T) {
	doc, err := dom.Parse(`<html><body>
		<textarea id="def" style="font-size:13px;padding:5px 8px;border:1px solid #9fb0c8"></textarea>
		<textarea id="r3" rows="3" style="font-size:13px;padding:2px 2px;border:1px solid #767676"></textarea>
		<textarea id="explicit" style="height:80px"></textarea>
	</body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	styles := NewEngine(doc).Compute(doc)
	byID := func(id string) ComputedStyle {
		for n, st := range styles {
			if n.AttrValue("id") == id {
				return st
			}
		}
		t.Fatalf("未找到 #%s", id)
		return ComputedStyle{}
	}
	ctx := ResolveCtx{FontSize: 13, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: 800}
	// 默认 2 行：2×(13×1.15) + padding(5+5) + border(1+1) = 29.9 + 12 = 41.9
	def := byID("def")
	if got, want := def.Height.Resolve(ctx), 41.9; math.Abs(got-want) > 0.5 {
		t.Errorf("默认 textarea 高度 = %.1f, want %.1f", got, want)
	}
	// 显式 rows=3：3×(13×1.15) + padding(2+2) + border(1+1) = 44.85 + 6 = 50.85
	r3 := byID("r3")
	if got, want := r3.Height.Resolve(ctx), 50.85; math.Abs(got-want) > 0.5 {
		t.Errorf("rows=3 textarea 高度 = %.1f, want %.1f", got, want)
	}
	// 作者显式 height 优先，不被 rows 覆盖
	ex := byID("explicit")
	if got, want := ex.Height.Resolve(ctx), 80.0; math.Abs(got-want) > 0.5 {
		t.Errorf("显式 height textarea 高度 = %.1f, want %.1f", got, want)
	}
}
