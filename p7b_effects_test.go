package main

import (
	"math"
	"os"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

func TestP7BTransformMatrix(t *testing.T) {
	ctx := css.ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: 100, ContainingH: 100}
	m := css.ParseTransformList("translateX(10px) scale(2)", ctx, 100, 100)
	if math.Abs(m[0]-2) > 1e-6 || math.Abs(m[4]-10) > 1e-6 {
		t.Fatalf("矩阵错误: %v", m)
	}
	rot := css.ParseTransformList("rotate(90deg)", ctx, 100, 100)
	if math.Abs(rot[0]) > 1e-6 || math.Abs(rot[1]-1) > 1e-6 || math.Abs(rot[2]+1) > 1e-6 {
		t.Fatalf("旋转矩阵错误: %v", rot)
	}
	ind := css.ParseIndependentTransforms("20px 10px", "-10deg", "0.85", ctx, 100, 100)
	if ind == (css.Matrix2D{1, 0, 0, 1, 0, 0}) {
		t.Fatal("独立属性未产生变换")
	}
	if math.Abs(ind[4]-20) > 1e-6 || math.Abs(ind[5]-10) > 1e-6 {
		t.Fatalf("独立属性平移错误: %v", ind)
	}
	st := css.DefaultStyle()
	st.TransTranslate = "20px 0"
	st.TransRotate = "-10deg"
	st.TransScale = "0.85"
	st.TransformBase = "translateX(5px)"
	got, ok := st.TransformMatrix(100, 100)
	if !ok {
		t.Fatal("TransformMatrix 应返回非单位矩阵")
	}
	// 规范顺序 translate * rotate * scale * transform：末尾 5px 平移会被独立属性缩放旋转
	if math.Abs(got[4]-24.18543295) > 1e-4 || math.Abs(got[5]+0.73800475) > 1e-4 {
		t.Fatalf("独立属性与 transform 组合错误: %v", got)
	}
}

func TestP7BEffectsCommands(t *testing.T) {
	data, err := os.ReadFile("demo_p7b_effects.html")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := dom.Parse(string(data))
	if err != nil {
		t.Fatal(err)
	}
	st := css.NewEngine(doc).ComputeWithViewport(doc, 560, 440)
	fonts, _ := render.NewFontBook()
	root := (&layout.Engine{Measurer: fonts}).Layout(doc, st, 560, 440)
	cmds := paint.Build(root, paint.Rect{W: 560, H: 440})
	var transformed, filtered, blended int
	for _, c := range cmds {
		if c.HasTransform {
			transformed++
		}
		if c.Filter != "" {
			filtered++
		}
		if c.BlendMode == "multiply" {
			blended++
		}
	}
	if transformed < 3 || filtered < 4 || blended < 2 {
		t.Fatalf("绘制指令缺失: transform=%d filter=%d blend=%d", transformed, filtered, blended)
	}
}

