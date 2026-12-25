package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

func buildP3(t *testing.T, src string, w, h float64) (*dom.Document, map[*dom.Node]css.ComputedStyle, *layout.Box) {
	t.Helper()
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).ComputeWithViewport(doc, w, h)
	box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, w, h)
	return doc, styles, box
}

func boxByClass(b *layout.Box, class string) *layout.Box {
	if b == nil {
		return nil
	}
	if b.Node != nil && b.Node.Type == dom.ElementNode && b.Node.AttrValue("class") == class {
		return b
	}
	for _, c := range b.Children {
		if found := boxByClass(c, class); found != nil {
			return found
		}
	}
	return nil
}

func TestP3PositionAndFlexCSS(t *testing.T) {
	const src = `<style>
		.p { position: relative; top: -5px; left: 2em; z-index: 3; }
		.a { position: absolute; right: 10%; bottom: 2rem; }
		.f { position: fixed; float: left; clear: both; }
		.c { display: flex; flex-direction: row-reverse; flex-wrap: wrap-reverse;
		     justify-content: space-evenly; align-items: baseline; align-content: center;
		     gap: 8px 12px; }
		.i { flex: 2 0 120px; order: -1; align-self: flex-end; }
	</style>
	<div class="p"></div><div class="a"></div><div class="f"></div>
	<div class="c"><div class="i"></div></div>`
	doc, styles, _ := buildP3(t, src, 800, 600)
	get := func(class string) css.ComputedStyle {
		n := doc.QuerySelector("." + class)
		if n == nil {
			t.Fatalf("未找到 .%s", class)
		}
		return styles[n]
	}
	p := get("p")
	if p.Position != "relative" || p.Top.Val != -5 || p.Left.Unit != "em" || p.ZIndex != 3 || p.ZIndexAuto {
		t.Fatalf("relative 样式解析错误: %+v", p)
	}
	a := get("a")
	if a.Position != "absolute" || a.Right.Unit != "%" || a.Bottom.Unit != "rem" || !a.ZIndexAuto {
		t.Fatalf("absolute 样式解析错误: %+v", a)
	}
	f := get("f")
	if f.Position != "fixed" || f.Float != "left" || f.Clear != "both" {
		t.Fatalf("fixed/float/clear 样式解析错误: %+v", f)
	}
	c := get("c")
	if c.Display != "flex" || c.FlexDirection != "row-reverse" || c.FlexWrap != "wrap-reverse" ||
		c.JustifyContent != "space-evenly" || c.AlignItems != "baseline" || c.AlignContent != "center" ||
		c.RowGap.Val != 8 || c.ColumnGap.Val != 12 {
		t.Fatalf("flex 容器样式解析错误: %+v", c)
	}
	i := get("i")
	if i.FlexGrow != 2 || i.FlexShrink != 0 || i.FlexBasis.Val != 120 || i.Order != -1 || i.AlignSelf != "flex-end" {
		t.Fatalf("flex item 样式解析错误: %+v", i)
	}
}

func TestP3RelativeAbsoluteFixed(t *testing.T) {
	const src = `<style>
		body { margin: 0; }
		.stage { position: relative; left: 50px; top: 20px; width: 300px; height: 200px; background: #ffffff; }
		.rel { position: relative; left: 10px; top: 5px; width: 40px; height: 20px; background: #cccccc; }
		.abs { position: absolute; right: 12px; bottom: 8px; width: 30px; height: 20px; z-index: 10; background: #ff0000; }
		.fixed { position: fixed; right: 5px; top: 7px; width: 25px; height: 15px; background: #0000ff; }
		.neg { position: absolute; left: 0; top: 0; z-index: -1; width: 20px; height: 20px; background: #eeeeee; }
	</style>
	<div class="stage">
		<div class="rel"></div>
		<div class="abs"></div>
		<div class="neg"></div>
	</div>
	<div class="fixed"></div>`
	_, _, root := buildP3(t, src, 800, 600)
	stage := boxByClass(root, "stage")
	rel := boxByClass(root, "rel")
	abs := boxByClass(root, "abs")
	fixed := boxByClass(root, "fixed")
	neg := boxByClass(root, "neg")
	if stage == nil || rel == nil || abs == nil || fixed == nil || neg == nil {
		t.Fatal("未找到定位盒")
	}
	// stage 静态位置 (0,0)，relative 偏移 (+50,+20)
	if stage.Rect.X != 50 || stage.Rect.Y != 20 {
		t.Errorf("stage 相对偏移错误: %+v", stage.Rect)
	}
	// rel 在 stage 内容流起点 (50,20)，再偏移 (+10,+5)
	if rel.Rect.X != 60 || rel.Rect.Y != 25 {
		t.Errorf("rel 坐标错误: %+v", rel.Rect)
	}
	// abs 包含块是 stage 的 padding box (50,20,300,200)，right:12 bottom:8, w:30 h:20
	if abs.Rect.X != 308 || abs.Rect.Y != 192 {
		t.Errorf("abs 坐标错误: %+v", abs.Rect)
	}
	// fixed 包含块是视口 (0,0,800,600)，right:5 top:7, w:25
	if fixed.Rect.X != 770 || fixed.Rect.Y != 7 {
		t.Errorf("fixed 坐标错误: %+v", fixed.Rect)
	}
	if neg.StackZ != -1 || abs.StackZ != 10 {
		t.Errorf("z-index 未记录: neg=%d abs=%d", neg.StackZ, abs.StackZ)
	}

	// 绘制顺序：负 z-index 位于 stage 背景之上、rel 之下；abs 位于最上
	cmds := paint.Build(root)
	idx := func(pred func(paint.Command) bool) int {
		for i, c := range cmds {
			if pred(c) {
				return i
			}
		}
		return -1
	}
	stageBg := idx(func(c paint.Command) bool { return c.Kind == paint.CmdRect && c.PaintOrder == stage.PaintOrder })
	negCmd := idx(func(c paint.Command) bool { return c.SubOrder == 1 })
	relCmd := idx(func(c paint.Command) bool { return c.PaintOrder == rel.PaintOrder })
	absCmd := idx(func(c paint.Command) bool { return c.PaintOrder == abs.PaintOrder })
	if stageBg < 0 || negCmd < 0 || relCmd < 0 || absCmd < 0 {
		t.Fatalf("缺少绘制指令: stageBg=%d neg=%d rel=%d abs=%d", stageBg, negCmd, relCmd, absCmd)
	}
	if !(stageBg < negCmd && negCmd < relCmd && relCmd < absCmd) {
		t.Errorf("层叠顺序错误: stageBg=%d neg=%d rel=%d abs=%d", stageBg, negCmd, relCmd, absCmd)
	}

	// 命中测试：abs 所在位置应命中 abs 而非 stage
	d := event.NewDispatcher(nil)
	d.SetBoxTree(root)
	if target := d.HitTest(320, 200); target == nil || target.AttrValue("class") != "abs" {
		t.Errorf("z-index 命中测试错误: %v", target)
	}
}

func TestP3FloatAndClear(t *testing.T) {
	const src = `<style>
		body { margin: 0; }
		.wrap { width: 300px; }
		.left { float: left; width: 100px; height: 60px; }
		.right { float: right; width: 80px; height: 40px; }
		.text { margin: 0; }
		.clear { clear: both; height: 10px; }
	</style>
	<div class="wrap">
		<div class="left"></div><div class="right"></div>
		<p class="text">Some text beside the floats</p>
		<div class="clear"></div>
	</div>`
	_, _, root := buildP3(t, src, 800, 600)
	left := boxByClass(root, "left")
	right := boxByClass(root, "right")
	clear := boxByClass(root, "clear")
	if left == nil || right == nil || clear == nil {
		t.Fatal("未找到浮动或 clear 盒")
	}
	if left.Rect.X != 0 || left.Rect.Y != 0 || left.Rect.W != 100 {
		t.Errorf("左浮动位置错误: %+v", left.Rect)
	}
	if right.Rect.X != 220 || right.Rect.Y != 0 || right.Rect.W != 80 {
		t.Errorf("右浮动位置错误: %+v", right.Rect)
	}
	if clear.Rect.Y < 60 {
		t.Errorf("clear 未下移到浮动底部之下: %+v", clear.Rect)
	}
	// 文本首行应位于左右浮动之间（x >= 100，且右边界 <= 220）
	cmds := paint.Build(root)
	found := false
	for _, c := range cmds {
		if c.Kind == paint.CmdText && c.Text != "" {
			if c.Rect.X < 100 || c.Rect.X+c.Rect.W > 220.5 {
				t.Errorf("文本与浮动重叠: %q rect=%+v", c.Text, c.Rect)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("未生成文本绘制指令")
	}
}

func TestP3Flexbox(t *testing.T) {
	const src = `<style>
		body { margin: 0; }
		.row { display: flex; width: 400px; height: 80px; justify-content: space-between; align-items: center; gap: 10px; }
		.a { width: 50px; height: 20px; }
		.grow { flex: 1; height: 20px; }
		.c { width: 50px; height: 20px; }
		.col { display: flex; flex-direction: column; width: 200px; height: 120px;
		       justify-content: flex-end; align-items: flex-start; gap: 5px; }
		.item1 { width: 100px; height: 20px; }
		.item2 { width: 80px; height: 20px; }
		.wrap { display: flex; flex-wrap: wrap; width: 220px; gap: 10px; }
		.w1 { width: 100px; height: 20px; order: 2; }
		.w2 { width: 100px; height: 20px; order: 1; }
		.w3 { width: 100px; height: 20px; order: 3; }
	</style>
	<div class="row"><div class="a"></div><div class="grow"></div><div class="c"></div></div>
	<div class="col"><div class="item1"></div><div class="item2"></div></div>
	<div class="wrap"><div class="w1"></div><div class="w2"></div><div class="w3"></div></div>`
	_, _, root := buildP3(t, src, 800, 600)
	row := boxByClass(root, "row")
	a := boxByClass(root, "a")
	grow := boxByClass(root, "grow")
	c := boxByClass(root, "c")
	if row == nil || a == nil || grow == nil || c == nil {
		t.Fatal("未找到 flex row 子项")
	}
	// row: 50 + 10 + grow + 10 + 50 = 400 => grow = 280
	if grow.Rect.W != 280 {
		t.Errorf("flex-grow 尺寸错误: %+v", grow.Rect)
	}
	if a.Rect.X != 0 || grow.Rect.X != 60 || c.Rect.X != 350 {
		t.Errorf("flex 主轴位置错误: a=%v grow=%v c=%v", a.Rect.X, grow.Rect.X, c.Rect.X)
	}
	// align-items: center => (80 - 20)/2 = 30
	if a.Rect.Y != 30 || grow.Rect.Y != 30 || c.Rect.Y != 30 {
		t.Errorf("align-items center 错误: a=%v grow=%v c=%v", a.Rect.Y, grow.Rect.Y, c.Rect.Y)
	}

	col := boxByClass(root, "col")
	item1 := boxByClass(root, "item1")
	item2 := boxByClass(root, "item2")
	if col == nil || item1 == nil || item2 == nil {
		t.Fatal("未找到 flex column 子项")
	}
	// column height 120, justify-content: flex-end => 底部对齐（相对容器内容起点）
	if item1.Rect.Y-col.Rect.Y != 75 || item2.Rect.Y-col.Rect.Y != 100 {
		t.Errorf("flex column flex-end 错误: col=%v item1=%v item2=%v", col.Rect, item1.Rect, item2.Rect)
	}
	if item1.Rect.X != 0 || item2.Rect.X != 0 {
		t.Errorf("align-items flex-start 错误: item1=%v item2=%v", item1.Rect, item2.Rect)
	}

	wrap := boxByClass(root, "wrap")
	if wrap == nil || len(wrap.Children) < 3 {
		t.Fatal("未找到 flex wrap 子项")
	}
	// order: w2(1), w1(2), w3(3)；width 220 + gap 10 只能每行两个
	if wrap.Children[0].Node.AttrValue("class") != "w2" ||
		wrap.Children[1].Node.AttrValue("class") != "w1" ||
		wrap.Children[2].Node.AttrValue("class") != "w3" {
		t.Errorf("order 排序错误: %v %v %v",
			wrap.Children[0].Node.AttrValue("class"),
			wrap.Children[1].Node.AttrValue("class"),
			wrap.Children[2].Node.AttrValue("class"))
	}
	if wrap.Children[1].Rect.X != 110 {
		t.Errorf("flex wrap 主轴 gap 错误: %+v", wrap.Children[1].Rect)
	}
	if wrap.Children[2].Rect.Y-wrap.Rect.Y != 30 {
		t.Errorf("flex wrap 换行错误: wrap=%+v child=%+v", wrap.Rect, wrap.Children[2].Rect)
	}
}
