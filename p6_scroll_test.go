package main

import (
	"fmt"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

func setupP6(t *testing.T, src string, vw, vh float64) (*dom.Document, *event.Dispatcher, *js.MoeEngine, *layout.Box) {
	t.Helper()
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	disp := event.NewDispatcher(doc)
	event.InstallFormDefaults(disp)
	eng := js.NewMoeEngine(doc)
	eng.SetDispatcher(disp)
	eng.SetViewport(func() (float64, float64) { return vw, vh })
	styles := css.NewEngine(doc).ComputeWithViewport(doc, vw, vh)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, vw, vh)
	disp.Viewport = &layout.Rect{X: 0, Y: 0, W: vw, H: vh}
	disp.SetBoxTree(root)
	return doc, disp, eng, root
}

func TestP6DocumentScrollWheelAndFixed(t *testing.T) {
	const src = `<html><body>
		<div style="height:1200px;background:#eef">LONG</div>
		<div id="fixed" style="position:fixed;top:0;left:0;width:50px;height:20px;background:#ff0000">FIX</div>
	</body></html>`
	doc, disp, _, root := setupP6(t, src, 800, 400)
	if root.Clip == nil {
		t.Fatal("文档溢出时未建立视口裁剪区")
	}
	maxX, maxY := disp.ScrollRange(doc.Root)
	if maxY < 700 || maxX != 0 {
		t.Fatalf("文档滚动范围异常: maxX=%v maxY=%v", maxX, maxY)
	}
	if !disp.HandleWheel(100, 100, 0, 120, 0, event.Modifiers{}) {
		t.Fatal("滚轮未驱动文档滚动")
	}
	if doc.Root.ScrollY != 120 {
		t.Fatalf("滚轮滚动量错误: %v", doc.Root.ScrollY)
	}
	// 行模式与上限钳制
	disp.HandleWheel(100, 100, 0, 100, 1, event.Modifiers{})
	if doc.Root.ScrollY != maxY {
		t.Fatalf("滚动未钳制到上限: got=%v max=%v", doc.Root.ScrollY, maxY)
	}
	disp.HandleScrollKey("Home")
	if doc.Root.ScrollY != 0 {
		t.Fatalf("Home 未回到顶部: %v", doc.Root.ScrollY)
	}
	disp.HandleScrollKey("PageDown")
	if doc.Root.ScrollY <= 0 {
		t.Fatal("PageDown 未滚动页面")
	}

	// fixed 元素绘制坐标不受文档滚动影响，且裁剪区重置为视口
	cmds := paint.Build(root, paint.Rect{X: 0, Y: 0, W: 800, H: 400})
	found := false
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdRect && cmd.Color.R > 0.9 && cmd.Color.G < 0.2 && cmd.Color.B < 0.2 {
			if cmd.Rect.Y != 0 {
				t.Fatalf("fixed 元素随文档滚动偏移: y=%v", cmd.Rect.Y)
			}
			if cmd.Clip == nil || cmd.Clip.W != 800 || cmd.Clip.H != 400 {
				t.Fatalf("fixed 元素裁剪区不是视口: %v", cmd.Clip)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("未找到 fixed 红色块绘制命令")
	}

	// wheel 事件可被 preventDefault 取消
	disp.AddListener(doc.Root, "wheel", func(ev *event.Event) { ev.PreventDefault() })
	before := doc.Root.ScrollY
	if disp.HandleWheel(100, 100, 0, 50, 0, event.Modifiers{}) {
		t.Fatal("preventDefault 后仍发生滚动")
	}
	if doc.Root.ScrollY != before {
		t.Fatalf("preventDefault 后滚动偏移被修改: %v -> %v", before, doc.Root.ScrollY)
	}
}

func TestP6ScrollbarAndInnerContainer(t *testing.T) {
	const src = `<html><body>
		<div id="scroller" style="width:100px;height:60px;overflow:auto">
			<div id="inner" style="width:100px;height:300px;background:#ff0000">TALL</div>
		</div>
	</body></html>`
	doc, disp, eng, root := setupP6(t, src, 800, 600)
	box := findNodeBox(root, doc.FindByID("scroller"))
	if box == nil || !box.Scrollable || !box.HasVScroll || box.HasHScroll {
		t.Fatalf("滚动容器状态异常: scrollable=%v v=%v h=%v", box.Scrollable, box.HasVScroll, box.HasHScroll)
	}
	if box.ContentH < 299 || box.ClientH != 60 {
		t.Fatalf("内容/可视尺寸异常: content=%v client=%v", box.ContentH, box.ClientH)
	}
	cmds := paint.Build(root, paint.Rect{X: 0, Y: 0, W: 800, H: 600})
	sb := 0
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdScrollbar && cmd.Vertical {
			sb++
			if cmd.ThumbLen <= 0 || cmd.ThumbLen > cmd.Rect.H {
				t.Fatalf("滚动条滑块长度异常: %v", cmd.ThumbLen)
			}
		}
	}
	if sb != 1 {
		t.Fatalf("期望 1 条纵向滚动条指令，实际 %d", sb)
	}

	if _, err := eng.Exec(`document.getElementById('scroller').scrollTop = 1000;`); err != nil {
		t.Fatal(err)
	}
	maxX, maxY := disp.ScrollRange(doc.FindByID("scroller"))
	if doc.FindByID("scroller").ScrollY != maxY || maxY < 200 || maxX != 0 {
		t.Fatalf("scrollTop 未钳制到上限: got=%v max=%v", doc.FindByID("scroller").ScrollY, maxY)
	}
	// 内层容器滚动不应扩大文档根滚动范围
	if root.HasVScroll {
		t.Fatal("文档根不应因内层滚动容器而溢出")
	}
}

func TestP6GeometryAndViewportJSAPI(t *testing.T) {
	const src = `<html><body>
		<div id="box" style="width:100px;height:60px;overflow:auto">
			<div id="inner" style="width:100px;height:300px">TALL</div>
		</div>
		<div id="far" style="height:100px">FAR</div>
	</body></html>`
	doc, disp, eng, _ := setupP6(t, src, 800, 600)
	_, err := eng.Exec(`
		window.__init = {
			iw: window.innerWidth, ih: window.innerHeight,
			sh: document.getElementById('box').scrollHeight,
			ch: document.getElementById('box').clientHeight,
			top: document.getElementById('inner').getBoundingClientRect().top,
		};
		document.getElementById('inner').scrollIntoView();
		window.__after = document.getElementById('box').scrollTop;
		window.scrollTo(0, 30);
		window.__docY = window.scrollY;
		window.__afterTop = document.getElementById('inner').getBoundingClientRect().top;
		let rafRan = false;
		window.requestAnimationFrame(() => { rafRan = true; });
		window.__raf = rafRan;
	`)
	if err != nil {
		t.Fatal(err)
	}
	init := evalP6Object(t, eng, "window.__init")
	if init["iw"] != 800 || init["ih"] != 600 {
		t.Fatalf("innerWidth/Height 异常: %v", init)
	}
	if init["sh"] < 299 || init["ch"] != 60 {
		t.Fatalf("scrollHeight/clientHeight 异常: %v", init)
	}
	if init["top"] < 0 {
		t.Fatalf("初始 getBoundingClientRect().top 异常: %v", init["top"])
	}
	after := evalP6Number(t, eng, "window.__after")
	if after <= 0 {
		t.Fatalf("scrollIntoView 未滚动容器: %v", after)
	}
	if evalP6Number(t, eng, "window.__docY") < 0 {
		t.Fatal("window.scrollY 异常")
	}
	if findNodeBox(disp.Root, doc.FindByID("inner")) == nil {
		t.Fatal("缺少 inner 盒")
	}
	if v, err := eng.Exec("window.__raf"); err != nil || v != "false" {
		t.Fatalf("requestAnimationFrame 回调不应同步执行: %q err=%v", v, err)
	}
	eng.RunDueTimers()
}

func evalP6Number(t *testing.T, eng *js.MoeEngine, expr string) float64 {
	t.Helper()
	v, err := eng.Exec(expr)
	if err != nil {
		t.Fatal(err)
	}
	var f float64
	if _, err := fmt.Sscan(v, &f); err != nil {
		t.Fatalf("解析数值 %q 失败: %v", v, err)
	}
	return f
}

func evalP6Object(t *testing.T, eng *js.MoeEngine, expr string) map[string]float64 {
	t.Helper()
	res := map[string]float64{}
	for _, key := range []string{"iw", "ih", "sh", "ch", "top"} {
		res[key] = evalP6Number(t, eng, expr+"."+key)
	}
	return res
}
