package event

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

func boxOf(n *dom.Node, x, y, w, h float64) *layout.Box {
	return &layout.Box{
		Node:  n,
		Style: css.DefaultStyle(),
		Rect:  layout.Rect{X: x, Y: y, W: w, H: h},
	}
}

func TestHitTestBasic(t *testing.T) {
	doc, err := dom.Parse(`<html><body><div id="a"><span id="b">hi</span></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	a, b := doc.FindByID("a"), doc.FindByID("b")
	root := boxOf(doc.Root, 0, 0, 800, 600)
	ba := boxOf(a, 10, 10, 200, 100)
	bb := boxOf(b, 20, 20, 40, 20)
	ba.Children = []*layout.Box{bb}
	bb.Parent = ba
	ba.Parent = root
	root.Children = []*layout.Box{ba}

	d := NewDispatcher(doc)
	d.SetBoxTree(root)
	d.Viewport = &layout.Rect{X: 0, Y: 0, W: 800, H: 600}
	if got := d.HitTest(30, 30); got != b {
		t.Errorf("HitTest(30,30) = %v, want #b", got)
	}
	if got := d.HitTest(150, 50); got != a {
		t.Errorf("HitTest(150,50) = %v, want #a", got)
	}
	if got := d.HitTest(500, 500); got == a || got == b {
		t.Errorf("HitTest(500,500) unexpectedly hit inner node: %v", got)
	}
}

func TestHitTestVisibilityAndInert(t *testing.T) {
	doc, err := dom.Parse(`<html><body><div id="h"></div><div id="i"></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	h, i := doc.FindByID("h"), doc.FindByID("i")
	root := boxOf(doc.Root, 0, 0, 800, 600)
	bh, bi := boxOf(h, 10, 10, 100, 100), boxOf(i, 120, 10, 100, 100)
	bh.Style.Visibility = "hidden"
	bi.Style.Inert = true
	bh.Parent, bi.Parent = root, root
	root.Children = []*layout.Box{bh, bi}
	d := NewDispatcher(doc)
	d.SetBoxTree(root)
	if got := d.HitTest(50, 50); got == h {
		t.Errorf("hidden element was hit")
	}
	if got := d.HitTest(170, 50); got == i {
		t.Errorf("inert element was hit")
	}
}

// TestHitTestTransform 验证 2.1：CSS transform 命中测试使用绘制 CTM 的逆矩阵。
func TestHitTestTransform(t *testing.T) {
	doc, err := dom.Parse(`<html><body><div id="rot"></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	el := doc.FindByID("rot")
	root := boxOf(doc.Root, 0, 0, 800, 600)
	b := boxOf(el, 100, 100, 100, 50) // 中心 (150,125)
	b.Style.TransformBase = "rotate(90deg)"
	b.Parent = root
	root.Children = []*layout.Box{b}

	d := NewDispatcher(doc)
	d.SetBoxTree(root)
	d.Viewport = &layout.Rect{X: 0, Y: 0, W: 800, H: 600}

	// 旋转 90° 后视觉范围为 x∈[125,175], y∈[75,175]
	if got := d.HitTest(150, 90); got != el {
		t.Errorf("rotated upper point (150,90) = %v, want #rot", got)
	}
	// 原盒范围内、旋转后范围外，不应命中
	if got := d.HitTest(110, 125); got == el {
		t.Errorf("point (110,125) outside rotated box should not hit #rot")
	}
}

func TestDispatchCaptureBubbleAndStop(t *testing.T) {
	doc, err := dom.Parse(`<html><body><div id="parent"><span id="child"></span></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	parent, child := doc.FindByID("parent"), doc.FindByID("child")
	d := NewDispatcher(doc)
	var order []string
	d.AddListenerEx(parent, "click", true, func(*Event) { order = append(order, "parent-capture") })
	d.AddListener(child, "click", func(*Event) { order = append(order, "child") })
	d.AddListener(parent, "click", func(*Event) { order = append(order, "parent-bubble") })

	d.DispatchEvent(&Event{Type: "click", Target: child})
	want := "parent-capture,child,parent-bubble"
	if got := join(order); got != want {
		t.Errorf("dispatch order = %q, want %q", got, want)
	}

	order = nil
	d.AddListener(child, "click", func(ev *Event) { ev.StopPropagation() })
	d.DispatchEvent(&Event{Type: "click", Target: child})
	if got := join(order); got != "parent-capture,child" {
		t.Errorf("stopPropagation order = %q, want parent-capture,child", got)
	}
}

func TestDispatchPreventDefaultAndRemove(t *testing.T) {
	doc, err := dom.Parse(`<html><body><a id="link" href="/x"></a></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	link := doc.FindByID("link")
	d := NewDispatcher(doc)
	id := d.AddListener(link, "click", func(ev *Event) { ev.PreventDefault() })
	ev := &Event{Type: "click", Target: link}
	if d.DispatchEvent(ev) {
		t.Errorf("DispatchEvent should return false when prevented")
	}
	if !ev.DefaultPrevented() {
		t.Errorf("DefaultPrevented = false")
	}
	d.RemoveListener(link, "click", id)
	if !d.DispatchEvent(&Event{Type: "click", Target: link}) {
		t.Errorf("after RemoveListener, event should not be prevented")
	}
}

func TestSetHoverAndFocusInert(t *testing.T) {
	doc, err := dom.Parse(`<html><body><button id="btn"></button><button id="dis" inert></button></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	btn, dis := doc.FindByID("btn"), doc.FindByID("dis")
	d := NewDispatcher(doc)
	if !d.SetHover(btn, 0, 0) {
		t.Errorf("SetHover should report pseudo-class change")
	}
	if _, ok := btn.Attr[css.HoverAttr]; d.Hover != btn || !ok {
		t.Errorf("hover state not reflected")
	}
	if d.SetHover(btn, 0, 0) {
		t.Errorf("SetHover(same) should report no change")
	}
	// isInert 依据布局树的 Style.Inert（沿 DOM 祖先链继承）
	root := boxOf(doc.Root, 0, 0, 800, 600)
	bBtn, bDis := boxOf(btn, 0, 0, 50, 20), boxOf(dis, 60, 0, 50, 20)
	bDis.Style.Inert = true
	bBtn.Parent, bDis.Parent = root, root
	root.Children = []*layout.Box{bBtn, bDis}
	d.SetBoxTree(root)

	d.SetFocus(dis)
	if d.Focus == dis {
		t.Errorf("inert node must not receive focus")
	}
	if !d.SetFocus(btn) || d.Focus != btn {
		t.Errorf("SetFocus(btn) failed")
	}
	// 清理伪类属性
	d.SetHover(nil, 0, 0)
	d.SetFocus(nil)
}

func join(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}
