package main

import (
	"testing"

	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/layout"
)

func findBoxByNode(b *layout.Box, n *dom.Node) *layout.Box {
	if b == nil {
		return nil
	}
	if b.Node == n {
		return b
	}
	for _, c := range b.Children {
		if got := findBoxByNode(c, n); got != nil {
			return got
		}
	}
	return nil
}

func TestScrollbarThumbDragAndTrackClick(t *testing.T) {
	const src = `<html><body><div style="height:1600px">LONG</div></body></html>`
	doc, disp, _, root := setupP6(t, src, 400, 300)
	if root.Clip == nil {
		t.Fatal("文档溢出时未建立视口裁剪区")
	}
	sbX := 395.0 // 视口右侧 10px overlay 滚动条
	vertical, ok := disp.ScrollbarCursor(sbX, 20)
	if !ok || !vertical {
		t.Fatalf("滚动条光标命中失败: vertical=%v ok=%v", vertical, ok)
	}
	if _, ok := disp.ScrollbarCursor(380, 20); ok {
		t.Fatal("页面内容区域不应命中滚动条")
	}

	// 滑块拖动：按下顶部后拖到轨道中点
	if !disp.HandleScrollbarPointerDown(sbX, 20) {
		t.Fatal("未命中纵向滚动条滑块")
	}
	if !disp.IsScrollDragging() {
		t.Fatal("按下滑块后未进入拖动状态")
	}
	_, maxY := disp.ScrollRange(doc.Root)
	thumbH := 300.0 * 300.0 / root.ContentH
	want := (150.0 - 20.0) / (300.0 - thumbH) * maxY
	if !disp.HandleScrollbarPointerMove(sbX, 150) {
		t.Fatal("拖动滑块未产生滚动")
	}
	if got := doc.Root.ScrollY; got < want-2 || got > want+2 {
		t.Fatalf("滑块拖动滚动量异常: got=%v want≈%v", got, want)
	}
	if !disp.HandleScrollbarPointerUp() || disp.IsScrollDragging() {
		t.Fatal("抬起后未结束拖动")
	}

	// 点击滑块下方轨道：翻页滚动
	before := doc.Root.ScrollY
	if !disp.HandleScrollbarPointerDown(sbX, 280) {
		t.Fatal("未命中轨道下半段")
	}
	if doc.Root.ScrollY <= before {
		t.Fatalf("点击轨道未向下翻页: before=%v after=%v", before, doc.Root.ScrollY)
	}
	disp.HandleScrollbarPointerUp()

	// 点击滑块上方轨道：向上翻页
	before = doc.Root.ScrollY
	disp.HandleScrollbarPointerDown(sbX, 2)
	if doc.Root.ScrollY >= before {
		t.Fatalf("点击轨道未向上翻页: before=%v after=%v", before, doc.Root.ScrollY)
	}
	disp.HandleScrollbarPointerUp()

	// 滚动条点击不应派发 DOM click，避免误触链接/按钮
	clicked := false
	disp.AddListener(doc.Body(), "click", func(*event.Event) { clicked = true })
	disp.HandleScrollbarPointerDown(sbX, 20)
	disp.HandleScrollbarPointerUp()
	if clicked {
		t.Fatal("滚动条点击误派发了 DOM click")
	}
}

func TestScrollbarNestedContainerPriority(t *testing.T) {
	const src = `<html><body>
		<div id="inner" style="width:200px;height:100px;overflow:auto"><div style="height:600px">INNER</div></div>
		<div style="height:1200px">OUTER</div>
	</body></html>`
	doc, disp, _, root := setupP6(t, src, 400, 300)
	var innerNode *dom.Node
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.AttrValue("id") == "inner" {
			innerNode = n
		}
	})
	if innerNode == nil {
		t.Fatal("未找到 inner 节点")
	}
	innerBox := findBoxByNode(root, innerNode)
	if innerBox == nil || innerBox.Clip == nil || !innerBox.HasVScroll {
		t.Fatalf("inner 未形成可滚动裁剪区")
	}
	// 点击 inner 右侧滚动条，应优先滚动内层容器而非文档根。
	sbX := innerBox.Clip.X + innerBox.Clip.W - 5
	sbY := innerBox.Clip.Y + 10
	vertical, ok := disp.ScrollbarCursor(sbX, sbY)
	if !ok || !vertical {
		t.Fatalf("未命中内层滚动条: vertical=%v ok=%v", vertical, ok)
	}
	if !disp.HandleScrollbarPointerDown(sbX, sbY) {
		t.Fatal("内层滚动条按下未消费")
	}
	disp.HandleScrollbarPointerMove(sbX, sbY+40)
	disp.HandleScrollbarPointerUp()
	if innerNode.ScrollY <= 0 {
		t.Fatalf("内层容器未滚动: %v", innerNode.ScrollY)
	}
	if doc.Root.ScrollY != 0 {
		t.Fatalf("内层滚动条带动了外层文档滚动: %v", doc.Root.ScrollY)
	}
}

func TestScrollbarHorizontalDrag(t *testing.T) {
	// 当前布局会把显式宽度钳制到可用宽度，直接构造带横向溢出的盒以验证滚动条交互。
	doc, err := dom.Parse(`<html><body></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	disp := event.NewDispatcher(doc)
	rootBox := &layout.Box{
		Node: doc.Root, Clip: &layout.Rect{X: 0, Y: 0, W: 400, H: 300},
		Scrollable: true, ClientW: 400, ClientH: 300, ContentW: 2000, ContentH: 300,
		HasHScroll: true,
	}
	rootBox.Children = []*layout.Box{{Node: doc.Body(), Rect: layout.Rect{X: 0, Y: 0, W: 400, H: 300}}}
	disp.Viewport = &layout.Rect{X: 0, Y: 0, W: 400, H: 300}
	disp.SetBoxTree(rootBox)

	sbY := 295.0 // 视口底部 10px 横向滚动条
	vertical, ok := disp.ScrollbarCursor(20, sbY)
	if !ok || vertical {
		t.Fatalf("横向滚动条光标命中失败: vertical=%v ok=%v", vertical, ok)
	}
	if !disp.HandleScrollbarPointerDown(20, sbY) {
		t.Fatal("未命中横向滚动条滑块")
	}
	if !disp.HandleScrollbarPointerMove(200, sbY) {
		t.Fatal("拖动横向滑块未产生滚动")
	}
	want := (200.0 - 20.0) / (400.0 - 80.0) * 1600.0
	if got := doc.Root.ScrollX; got < want-2 || got > want+2 {
		t.Fatalf("横向滚动偏移异常: got=%v want≈%v", got, want)
	}
	disp.HandleScrollbarPointerUp()
}
