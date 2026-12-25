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
