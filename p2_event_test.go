package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
)

func TestP2PseudoClassHoverActiveFocus(t *testing.T) {
	const src = `<html><head><style>
		button { color: #000000; }
		button:hover { color: #ff0000; }
		button:active { color: #00ff00; }
		button:focus { border-width: 3px; }
	</style></head><body><button id="b">OK</button></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	engine := css.NewEngine(doc)
	btn := doc.FindByID("b")
	if btn == nil {
		t.Fatal("未找到 button")
	}
	styles := engine.Compute(doc)
	if styles[btn].Color.R > 0.01 {
		t.Fatalf("默认颜色应为黑色，实际 %+v", styles[btn].Color)
	}
	doc.SetAttribute(btn, css.HoverAttr, "")
	styles = engine.Compute(doc)
	if styles[btn].Color.R < 0.9 {
		t.Fatalf(":hover 未生效: %+v", styles[btn].Color)
	}
	doc.SetAttribute(btn, css.ActiveAttr, "")
	styles = engine.Compute(doc)
	if styles[btn].Color.G < 0.9 {
		t.Fatalf(":active 未生效: %+v", styles[btn].Color)
	}
	doc.SetAttribute(btn, css.FocusAttr, "")
	styles = engine.Compute(doc)
	if styles[btn].BorderWidth != 3 {
		t.Fatalf(":focus 未生效: border-width=%v", styles[btn].BorderWidth)
	}
}

func TestP2HitTestAndBubbling(t *testing.T) {
	const src = `<html><body><div id="outer" style="width:200px;height:100px;padding:0;margin:0">
		<button id="inner" style="width:60px;height:30px;padding:0;margin:0">Go</button>
	</div></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	disp := event.NewDispatcher(doc)
	disp.SetBoxTree(root)

	inner := doc.FindByID("inner")
	outer := doc.FindByID("outer")
	if inner == nil || outer == nil {
		t.Fatal("未找到测试节点")
	}
	// 找到 button 的实际坐标，再用命中测试验证。
	var bx, by float64
	var walk func(*layout.Box)
	walk = func(b *layout.Box) {
		if b.Node == inner && b.Node.Type == dom.ElementNode {
			bx, by = b.Rect.X+b.Rect.W/2, b.Rect.Y+b.Rect.H/2
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	if bx == 0 && by == 0 {
		t.Fatal("button 未参与布局")
	}
	hit := disp.HitTest(bx, by)
	if hit != inner {
		t.Fatalf("命中节点错误: got %v, want button", hit)
	}

	var order []string
	disp.AddListener(inner, "click", func(ev *event.Event) { order = append(order, "inner:"+ev.Type) })
	disp.AddListener(outer, "click", func(ev *event.Event) { order = append(order, "outer:"+ev.Type) })
	disp.HandlePointerDown(bx, by, 0, event.Modifiers{})
	disp.HandlePointerUp(bx, by, 0, event.Modifiers{})
	if len(order) != 2 || order[0] != "inner:click" || order[1] != "outer:click" {
		t.Fatalf("冒泡顺序错误: %v", order)
	}
	if disp.Hover != inner {
		t.Fatalf("hover 状态未更新: %v", disp.Hover)
	}
	if disp.Active != nil {
		t.Fatalf("抬起后 active 未清除: %v", disp.Active)
	}
}

func TestP2JSAddEventListenerAndStopPropagation(t *testing.T) {
	const src = `<html><body><div id="outer"><button id="btn">Click</button></div><script>
		window.__log = [];
		document.getElementById('btn').addEventListener('click', function(e) {
			window.__log.push('btn:' + e.type + ':' + e.currentTarget.tagName);
			e.stopPropagation();
		});
		document.getElementById('outer').addEventListener('click', function(e) {
			window.__log.push('outer');
		});
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	disp := event.NewDispatcher(doc)
	disp.SetBoxTree(root)
	eng := js.NewMoeEngine(doc)
	eng.SetDispatcher(disp)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	var bx, by float64
	btn := doc.FindByID("btn")
	var walk func(*layout.Box)
	walk = func(b *layout.Box) {
		if b.Node == btn && b.Node.Type == dom.ElementNode {
			bx, by = b.Rect.X+b.Rect.W/2, b.Rect.Y+b.Rect.H/2
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	disp.HandlePointerDown(bx, by, 0, event.Modifiers{})
	disp.HandlePointerUp(bx, by, 0, event.Modifiers{})
	res, err := eng.Exec("window.__log.join('|')")
	if err != nil {
		t.Fatal(err)
	}
	if res != "btn:click:BUTTON" {
		t.Fatalf("事件回调结果不符: %q", res)
	}
	if _, err := eng.Exec("if (document.getElementById('btn').getAttribute('" + css.HoverAttr + "') !== null) throw new Error('internal attr leaked');"); err != nil {
		t.Fatalf("内部属性泄漏: %v", err)
	}
}
