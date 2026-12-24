package main

import (
	"testing"
	"time"

	"gobrowser/internal/css"
	"gobrowser/internal/js"
)

func TestP7BScrollSnapCSS(t *testing.T) {
	st := css.DefaultStyle()
	st.Apply([]css.Declaration{
		{Property: "scroll-behavior", Value: "smooth"},
		{Property: "scroll-snap-type", Value: "y mandatory"},
		{Property: "scroll-snap-align", Value: "center"},
		{Property: "scroll-padding", Value: "10px 20px"},
		{Property: "scroll-margin-top", Value: "30px"},
	})
	if st.ScrollBehavior != "smooth" || st.ScrollSnapType != "y mandatory" || st.ScrollSnapAlign != "center" {
		t.Fatalf("scroll 属性解析错误: %q %q %q", st.ScrollBehavior, st.ScrollSnapType, st.ScrollSnapAlign)
	}
	if st.ScrollPadding.Top != 10 || st.ScrollPadding.Left != 20 || st.ScrollPadding.Right != 20 {
		t.Fatalf("scroll-padding 错误: %+v", st.ScrollPadding)
	}
	if st.ScrollMargin.Top != 30 {
		t.Fatalf("scroll-margin-top 错误: %+v", st.ScrollMargin)
	}
}

func TestP7BScrollSnapPosition(t *testing.T) {
	const src = `<html><head><title>init</title><style>
		* { box-sizing: border-box; margin: 0; }
		#scroller { height: 200px; overflow: auto; scroll-snap-type: y mandatory; }
		.item { height: 200px; scroll-snap-align: start; }
	</style></head><body><div id="scroller">
		<div class="item" id="a"></div><div class="item" id="b"></div><div class="item" id="c"></div>
	</div></body></html>`
	_, disp, _ := setupP7(t, src)
	scroller := disp.Doc.FindByID("scroller")
	if scroller == nil {
		t.Fatal("未找到 scroller")
	}
	mx, my := disp.ScrollRange(scroller)
	if my < 300 {
		t.Fatalf("滚动范围不足: %v,%v", mx, my)
	}
	disp.SetScroll(scroller, 0, 110)
	if scroller.ScrollY != 200 {
		t.Fatalf("吸附位置 = %v, want 200", scroller.ScrollY)
	}
	disp.SetScroll(scroller, 0, 390)
	if scroller.ScrollY != 400 {
		t.Fatalf("第二个吸附点 = %v, want 400", scroller.ScrollY)
	}
}

func TestP7BScrollPaddingAndMargin(t *testing.T) {
	const src = `<html><head><title>init</title><style>
		* { box-sizing: border-box; margin: 0; }
		#scroller { height: 200px; overflow: auto; scroll-padding-top: 20px; }
		#spacer { height: 800px; }
		#target { height: 40px; scroll-margin-top: 30px; }
		#after { height: 300px; }
	</style></head><body><div id="scroller">
		<div id="spacer"></div><div id="target"></div><div id="after"></div>
	</div></body></html>`
	_, disp, _ := setupP7(t, src)
	target := disp.Doc.FindByID("target")
	scroller := disp.Doc.FindByID("scroller")
	disp.SetScroll(scroller, 0, 900)
	if !disp.ScrollIntoView(target) {
		t.Fatal("scrollIntoView 未产生滚动")
	}
	// target 顶边 800，scroll-margin-top 30，scroll-padding-top 20 → 期望滚动 800 - 30 - 20 = 750
	if scroller.ScrollY != 750 {
		t.Fatalf("scrollIntoView 偏移 = %v, want 750", scroller.ScrollY)
	}
}

func TestP7BSmoothScroll(t *testing.T) {
	const src = `<html><head><title>init</title><style>
		html { scroll-behavior: smooth; }
		body { margin: 0; }
		#spacer { height: 1400px; }
	</style></head><body><div id="spacer"></div><script>
		window.scrollTo(0, 300);
	</script></body></html>`
	doc, disp, eng := setupP7(t, src)
	for _, code := range js.ExtractScripts(doc) {
		evalP7(t, eng, code)
	}
	if disp.Doc.Root.ScrollY != 0 {
		t.Fatalf("smooth 滚动应立即保持原位，got %v", disp.Doc.Root.ScrollY)
	}
	eng.AdvanceVirtualTime(400 * time.Millisecond)
	if disp.Doc.Root.ScrollY != 300 {
		t.Fatalf("smooth 滚动完成位置 = %v, want 300", disp.Doc.Root.ScrollY)
	}
}
