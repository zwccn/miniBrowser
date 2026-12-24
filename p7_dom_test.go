package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
)

func setupP7(t *testing.T, src string) (*dom.Document, *event.Dispatcher, *js.MoeEngine) {
	t.Helper()
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	disp := event.NewDispatcher(doc)
	event.InstallFormDefaults(disp)
	eng := js.NewMoeEngine(doc)
	eng.SetDispatcher(disp)
	eng.SetViewport(func() (float64, float64) { return 800, 600 })
	styles := css.NewEngine(doc).ComputeWithViewport(doc, 800, 600)
	eng.SetStyleProvider(func(n *dom.Node) (css.ComputedStyle, bool) {
		st, ok := styles[n]
		return st, ok
	})
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	disp.Viewport = &layout.Rect{X: 0, Y: 0, W: 800, H: 600}
	disp.SetBoxTree(root)
	return doc, disp, eng
}

func evalP7(t *testing.T, eng *js.MoeEngine, expr string) string {
	t.Helper()
	v, err := eng.Exec(expr)
	if err != nil {
		t.Fatalf("执行 %q 失败: %v", expr, err)
	}
	return v
}

func TestP7GetComputedStyle(t *testing.T) {
	const src = `<html><head><style>#box { color: #ff0000; font-size: 20px; display: flex; letter-spacing: 2px; }</style></head>
		<body><div id="box"></div></body></html>`
	_, _, eng := setupP7(t, src)
	got := evalP7(t, eng, `(() => {
		const cs = getComputedStyle(document.getElementById('box'));
		return cs.color + '|' + cs.fontSize + '|' + cs.display + '|' + cs.getPropertyValue('letter-spacing');
	})()`)
	if got != "rgba(255, 0, 0, 1)|20px|flex|2px" {
		t.Fatalf("getComputedStyle 结果异常: %q", got)
	}
}

func TestP7DOMTraversalAndMutation(t *testing.T) {
	const src = `<html><body><div id="parent" class="panel box" data-user-id="42"><span id="a" class="item">A</span><span id="b" class="item">B</span></div></body></html>`
	_, _, eng := setupP7(t, src)
	got := evalP7(t, eng, `(() => {
		const p = document.getElementById('parent');
		const a = document.getElementById('a');
		const b = document.getElementById('b');
		const out = [];
		out.push(p.firstChild === a, p.lastChild === b);
		out.push(a.nextSibling === b, b.previousSibling === a);
		out.push(p.childNodes.length === 2);
		out.push(p.dataset.userId === '42', a.closest('.panel') === p, a.matches('span.item'));
		out.push(p.getElementsByTagName('span').length === 2);
		out.push(p.getElementsByClassName('item').length === 2);
		const c = a.cloneNode(true);
		p.insertBefore(c, b);
		out.push(p.childNodes.length === 3, p.childNodes[1] === c);
		p.replaceChild(document.createElement('em'), c);
		out.push(p.childNodes[1].tagName === 'EM');
		b.remove();
		out.push(p.childNodes.length === 2);
		p.dataset.userId = '99';
		out.push(p.getAttribute('data-user-id') === '99');
		return out.join(',');
	})()`)
	if got != "true,true,true,true,true,true,true,true,true,true,true,true,true,true,true" {
		t.Fatalf("DOM API 结果异常: %q", got)
	}
}

func TestP7EventConstructorDispatchCaptureAndOnce(t *testing.T) {
	const src = `<html><body><div id="outer"><button id="inner">go</button></div></body></html>`
	_, _, eng := setupP7(t, src)
	got := evalP7(t, eng, `(() => {
		const outer = document.getElementById('outer');
		const inner = document.getElementById('inner');
		const log = [];
		outer.addEventListener('ping', () => log.push('capture'), true);
		outer.addEventListener('ping', () => log.push('bubble'));
		inner.addEventListener('ping', (e) => log.push('target:' + e.bubbles), { once: true });
		const ev = new Event('ping', { bubbles: true, cancelable: true });
		const ok = inner.dispatchEvent(ev);
		inner.dispatchEvent(ev);
		return log.join('|') + '|' + ok + '|' + ev.defaultPrevented;
	})()`)
	if got != "capture|target:true|bubble|capture|bubble|true|false" {
		t.Fatalf("事件捕获/once/dispatchEvent 异常: %q", got)
	}
}
