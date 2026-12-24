package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
)

func TestP7BMutationObserver(t *testing.T) {
	const src = `<html><head><title>init</title></head><body><div id="box"></div><script>
		var log = [];
		var mo = new MutationObserver(function(records) {
			for (var i = 0; i < records.length; i++) {
				var r = records[i];
				log.push(r.type + ':' + r.attributeName + ':' + r.oldValue + ':' + r.addedNodes.length);
			}
			document.title = log.join('|');
		});
		mo.observe(document.body, {childList: true, attributes: true, subtree: true, attributeOldValue: true});
		var box = document.getElementById('box');
		box.setAttribute('data-k', '1');
		box.setAttribute('data-k', '2');
		box.appendChild(document.createElement('span'));
	</script></body></html>`
	doc, _, eng := setupP7(t, src)
	for _, code := range js.ExtractScripts(doc) {
		evalP7(t, eng, code)
	}
	want := "attributes:data-k:null:0|attributes:data-k:1:0|childList:null:null:1"
	if got := evalP7(t, eng, "document.title"); got != want {
		t.Fatalf("MutationObserver 记录异常:\n got=%s\nwant=%s", got, want)
	}
	evalP7(t, eng, "mo.disconnect(); box.setAttribute('data-k', '3');")
	if got := evalP7(t, eng, "document.title"); got != want {
		t.Fatalf("disconnect 后仍收到回调: %s", got)
	}
}

func TestP7BResizeObserver(t *testing.T) {
	const src = `<html><head><title>init</title><style>#box { width: 100px; height: 50px; }</style></head>
	<body><div id="box"></div><script>
		var sizes = [];
		var ro = new ResizeObserver(function(entries) {
			sizes.push(entries[0].borderBoxSize[0].inlineSize);
			document.title = sizes.join('|');
		});
		ro.observe(document.getElementById('box'));
	</script></body></html>`
	doc, disp, eng := setupP7(t, src)
	for _, code := range js.ExtractScripts(doc) {
		evalP7(t, eng, code)
	}
	if got := evalP7(t, eng, "document.title"); got != "100" {
		t.Fatalf("ResizeObserver 初始尺寸 = %q, want 100", got)
	}
	evalP7(t, eng, "document.getElementById('box').style.width = '200px';")
	relayoutP7(t, doc, disp, eng)
	eng.FlushObservers()
	if got := evalP7(t, eng, "document.title"); got != "100|200" {
		t.Fatalf("ResizeObserver 变化尺寸 = %q, want 100|200", got)
	}
}

func TestP7BIntersectionObserver(t *testing.T) {
	const src = `<html><head><title>init</title><style>body { margin: 0; } #box { margin-top: 700px; width: 50px; height: 50px; }</style></head>
	<body><div id="box"></div><script>
		var states = [];
		var io = new IntersectionObserver(function(entries) {
			states.push(entries[0].isIntersecting ? 'yes' : 'no');
			document.title = states.join('|');
		}, {threshold: 0.5});
		io.observe(document.getElementById('box'));
	</script></body></html>`
	_, disp, eng := setupP7(t, src)
	doc := disp.Doc
	for _, code := range js.ExtractScripts(doc) {
		evalP7(t, eng, code)
	}
	if got := evalP7(t, eng, "document.title"); got != "no" {
		t.Fatalf("IntersectionObserver 初始可见性 = %q, want no", got)
	}
	disp.SetScroll(disp.Doc.Root, 0, 200)
	eng.FlushObservers()
	if got := evalP7(t, eng, "document.title"); got != "no|yes" {
		t.Fatalf("IntersectionObserver 滚动后可见性 = %q, want no|yes", got)
	}
}

func relayoutP7(t *testing.T, doc *dom.Document, disp interface {
	SetBoxTree(*layout.Box)
}, eng interface{ SetStyleProvider(func(*dom.Node) (css.ComputedStyle, bool)) }) {
	t.Helper()
	styles := css.NewEngine(doc).ComputeWithViewport(doc, 800, 600)
	eng.SetStyleProvider(func(n *dom.Node) (css.ComputedStyle, bool) {
		st, ok := styles[n]
		return st, ok
	})
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	disp.SetBoxTree(root)
}
