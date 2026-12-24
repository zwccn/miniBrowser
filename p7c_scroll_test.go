package main

import (
	"fmt"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/event"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

func TestP7CScrollbarStyling(t *testing.T) {
	const src = `<html><head><style>
		#box { width: 120px; height: 100px; overflow: auto; }
		#box::-webkit-scrollbar { width: 16px; }
		#box::-webkit-scrollbar-track { background: #eeeeee; border-radius: 8px; }
		#box::-webkit-scrollbar-thumb { background: #336699; border-radius: 6px; }
	</style></head><body><div id="box"><div style="height:400px"></div></div></body></html>`
	doc, disp, _, _ := setupP6(t, src, 800, 400)
	styles := css.NewEngine(doc).ComputeWithViewport(doc, 800, 400)
	st := styles[doc.FindByID("box")]
	if st.ScrollbarWidth != 16 {
		t.Fatalf("::-webkit-scrollbar width = %v, want 16", st.ScrollbarWidth)
	}
	if !st.HasScrollbarTrackColor || st.ScrollbarTrackRadius != 8 {
		t.Fatalf("::-webkit-scrollbar-track 解析失败: %+v", st)
	}
	if !st.HasScrollbarThumbColor || st.ScrollbarThumbRadius != 6 || st.ScrollbarThumbColor.B < 0.5 {
		t.Fatalf("::-webkit-scrollbar-thumb 解析失败: %+v", st)
	}
	// 重新按含自定义样式的 ComputedStyle 布局，验证 Scrollbars 与 paint 指令传递外观。
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 400)
	disp.SetBoxTree(root)
	boxNode := doc.FindByID("box")
	box := findBoxByNode(root, boxNode)
	if box == nil {
		t.Fatal("找不到 #box 布局盒")
	}
	geoms := box.Scrollbars(box.Clip)
	if len(geoms) != 1 || geoms[0].Track.W != 16 || !geoms[0].HasThumbColor {
		t.Fatalf("滚动条几何未应用自定义宽度/颜色: %+v", geoms)
	}
	cmds := paint.Build(root, paint.Rect{X: 0, Y: 0, W: 800, H: 400})
	found := false
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdScrollbar && cmd.HasScrollbarThumbColor && cmd.ScrollbarThumbRadius == 6 && cmd.Rect.W == 16 {
			found = true
		}
	}
	if !found {
		t.Fatal("绘制指令未传递 ::-webkit-scrollbar 外观")
	}
}

func TestP7CScrollbarGutter(t *testing.T) {
	const src = `<html><head><style>
		#stable { width: 120px; height: 80px; overflow: auto; scrollbar-gutter: stable; }
		#both { width: 120px; height: 80px; overflow: auto; scrollbar-gutter: stable both-edges; }
	</style></head><body>
		<div id="stable"></div><div id="both"></div>
	</body></html>`
	doc, _, _, _ := setupP6(t, src, 800, 400)
	styles := css.NewEngine(doc).ComputeWithViewport(doc, 800, 400)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 400)
	stable := findBoxByNode(root, doc.FindByID("stable"))
	both := findBoxByNode(root, doc.FindByID("both"))
	if stable == nil || both == nil {
		t.Fatal("找不到测试容器")
	}
	gs := stable.Scrollbars(stable.Clip)
	if len(gs) != 1 || gs[0].Thumb.H != gs[0].Track.H {
		t.Fatalf("stable 应保留轨道但无滑块: %+v", gs)
	}
	gb := both.Scrollbars(both.Clip)
	if len(gb) != 2 || gb[1].Interactive || gb[1].Thumb.H != 0 {
		t.Fatalf("stable both-edges 应在左侧追加非交互 gutter: %+v", gb)
	}
}

func TestP7COverscrollBehavior(t *testing.T) {
	const template = `<html><head><style>
		body { margin: 0; }
		#outer { height: 200px; overflow: auto; overscroll-behavior: auto; }
		#inner { height: 100px; overflow: auto; overscroll-behavior: %s; }
		#inner-content { height: 400px; }
		#outer-content { height: 400px; }
	</style></head><body>
		<div id="outer"><div id="inner"><div id="inner-content"></div></div><div id="outer-content"></div></div>
	</body></html>`
	for _, tc := range []struct {
		behavior string
		wantOut  float64
	}{
		{"contain", 0},
		{"none", 0},
		{"auto", 200},
	} {
		src := fmt.Sprintf(template, tc.behavior)
		doc, disp, _, _ := setupP6(t, src, 800, 400)
		disp.HandleWheel(50, 50, 0, 500, 0, event.Modifiers{})
		inner, outer := doc.FindByID("inner"), doc.FindByID("outer")
		if inner.ScrollY != 300 {
			t.Fatalf("overscroll=%s: inner.ScrollY=%v, want 300", tc.behavior, inner.ScrollY)
		}
		if outer.ScrollY != tc.wantOut {
			t.Fatalf("overscroll=%s: outer.ScrollY=%v, want %v", tc.behavior, outer.ScrollY, tc.wantOut)
		}
	}
}

func TestP7CInert(t *testing.T) {
	const src = `<html><head><style>body{margin:0}button{display:block;width:80px;height:40px}</style></head><body>
		<div id="live" style="width:100px;height:100px"><button id="btn">OK</button></div>
		<div id="frozen" inert style="width:100px;height:100px"><button id="ibtn">NO</button></div>
	</body></html>`
	doc, disp, _, _ := setupP6(t, src, 800, 400)
	if hit := disp.HitTest(30, 20); hit != doc.FindByID("btn") {
		t.Fatalf("非 inert 区域命中错误: %v", hit)
	}
	if hit := disp.HitTest(30, 120); hit == doc.FindByID("ibtn") {
		t.Fatal("inert 子树仍被命中")
	}
	if disp.SetFocus(doc.FindByID("ibtn")) {
		t.Fatal("inert 元素不应获得焦点")
	}
	if !disp.SetFocus(doc.FindByID("btn")) {
		t.Fatal("非 inert 元素应获得焦点")
	}
}
