package main

import (
	"os"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

func TestP5OverflowClipAndScroll(t *testing.T) {
	const src = `<html><body>
		<div id="box" style="width:100px;height:40px;overflow:hidden">
			<div id="inner" style="width:100px;height:200px;background:#ff0000">TALL</div>
		</div>
		<script>
			document.getElementById('box').scrollTop = 50;
		</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	styles := css.NewEngine(doc).Compute(doc)
	t.Logf("box style overflow=%q scrollY=%v", styles[doc.FindByID("box")].Overflow, doc.FindByID("box").ScrollY)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	box := findNodeBox(root, doc.FindByID("box"))
	if box.Clip == nil || box.ScrollY != 50 {
		t.Fatalf("overflow 裁剪或滚动偏移未生效: clip=%v scrollY=%v", box.Clip, box.ScrollY)
	}
	cmds := paint.Build(root)
	clipped := 0
	for _, cmd := range cmds {
		if cmd.Clip != nil && cmd.Color.R > 0.9 && cmd.Color.G < 0.2 {
			clipped++
		}
	}
	if clipped == 0 {
		t.Fatal("溢出内容未携带裁剪区")
	}
	// 光栅化：box 之外的区域不得被 inner 背景涂红
	fonts, err := render.NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	img := render.NewSurface(fonts).RenderToImage(cmds, 800, 600)
	bx, by := int(box.Clip.X), int(box.Clip.Y)
	r, g, b, a := img.At(bx+50, by+50).RGBA()
	if r < 0xe000 || g < 0xe000 || b < 0xe000 {
		t.Fatalf("裁剪区外被错误涂色: %x %x %x %x", r, g, b, a)
	}
	r, g, b, a = img.At(bx+50, by+10).RGBA()
	if a == 0 || r < 0x8000 || g > 0x4000 {
		t.Fatalf("裁剪区内未显示滚动后的红色内容: %x %x %x %x", r, g, b, a)
	}
	// 命中测试：裁剪区外的点不应命中 inner
	disp := event.NewDispatcher(doc)
	disp.SetBoxTree(root)
	if n := disp.HitTest(float64(bx+50), float64(by+50)); n == doc.FindByID("inner") {
		t.Fatal("裁剪区外不应命中 inner")
	}
}

func TestP5OverflowDemo(t *testing.T) {
	raw, err := os.ReadFile("demo_p5_overflow.html")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := dom.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 620, 320)
	sc := findNodeBox(root, doc.FindByID("scroller"))
	st := findNodeBox(root, doc.QuerySelector(".sticky"))
	if sc == nil || st == nil {
		t.Fatal("缺少滚动容器或 sticky 盒")
	}
	if visualY := st.Rect.Y - sc.ScrollY; visualY < sc.Clip.Y-1 || visualY > sc.Clip.Y+1 {
		t.Fatalf("sticky 未吸附到滚动容器顶部: visualY=%v clip.Y=%v", visualY, sc.Clip.Y)
	}
	yellow := 0
	for _, cmd := range paint.Build(root) {
		if cmd.Kind == paint.CmdRect && cmd.Color.R > 0.9 && cmd.Color.G > 0.7 && cmd.Color.B < 0.5 {
			yellow++
		}
	}
	if yellow == 0 {
		t.Fatal("演示页未生成 sticky 黄色背景命令")
	}
}

func TestP5StickyInFlexScroll(t *testing.T) {
	const src = `<html><body>
		<div style="display:flex">
			<div style="width:210px">
				<div id="scroller" style="width:200px;height:150px;overflow:auto">
					<div id="sticky" style="position:sticky;top:0;height:28px;background:#ffd166">STICKY</div>
					<div style="height:320px">BODY</div>
				</div>
			</div>
		</div>
		<script>document.getElementById('scroller').scrollTop = 50;</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	box := findNodeBox(root, doc.FindByID("scroller"))
	sticky := findNodeBox(root, doc.FindByID("sticky"))
	if box == nil || sticky == nil || box.Clip == nil {
		t.Fatal("缺少滚动容器、sticky 或裁剪区")
	}
	t.Logf("clip=%+v scrollY=%v sticky=%+v", *box.Clip, box.ScrollY, sticky.Rect)
	visualY := sticky.Rect.Y - box.ScrollY
	if visualY < box.Clip.Y-1 || visualY > box.Clip.Y+1 {
		t.Fatalf("sticky 未吸附到容器顶部: visualY=%v clip.Y=%v", visualY, box.Clip.Y)
	}
	cmds := paint.Build(root)
	yellow := 0
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdRect && cmd.Color.R > 0.9 && cmd.Color.G > 0.7 && cmd.Color.B < 0.5 {
			yellow++
			t.Logf("yellow rect=%+v clip=%+v", cmd.Rect, cmd.Clip)
		}
	}
	if yellow == 0 {
		t.Fatal("未生成 sticky 黄色背景命令")
	}
}

func TestP5StickyPositioning(t *testing.T) {
	const src = `<html><body>
		<div id="box" style="width:200px;height:120px;overflow:auto">
			<div style="height:100px"></div>
			<div id="sticky" style="position:sticky;top:10px;height:30px;background:#00ff00">STICKY</div>
			<div style="height:200px"></div>
		</div>
		<script>document.getElementById('box').scrollTop = 150;</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	box := findNodeBox(root, doc.FindByID("box"))
	sticky := findNodeBox(root, doc.FindByID("sticky"))
	if sticky == nil || box == nil || box.Clip == nil {
		t.Fatal("未找到 sticky、滚动容器或裁剪区")
	}
	// 绘制坐标 = Rect.Y - 祖先 scrollY；应吸附在 box 顶部 + 10px
	visualY := sticky.Rect.Y - box.ScrollY
	want := box.Clip.Y + 10
	if visualY < want-1 || visualY > want+1 {
		t.Fatalf("sticky 未吸附到容器 top:10px: visualY=%v want=%v", visualY, want)
	}
	// 不得超出容器 padding box 下界
	if visualY+sticky.Rect.H > box.Clip.Y+box.Clip.H+1 {
		t.Fatalf("sticky 超出容器下界: visualY=%v clip=%+v", visualY, *box.Clip)
	}
}
