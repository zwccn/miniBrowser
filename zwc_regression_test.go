package main

import (
	"strings"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
)

// TestViewportUnits 覆盖 svh/lvh/dvh/svw/lvw/dvw 动态视口单位（Chrome 108+）。
func TestViewportUnits(t *testing.T) {
	for _, tc := range []struct {
		decl string
		want float64
	}{
		{"height: 100svh", 600},
		{"height: 50dvh", 300},
		{"height: 25lvh", 150},
		{"width: 50svw", 400},
		{"width: 25dvw", 200},
	} {
		src := `<html><body><div id="b" style="` + tc.decl + `"></div></body></html>`
		doc, err := dom.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
		box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
		n := doc.FindByID("b")
		var found *layout.Box
		var walk func(*layout.Box)
		walk = func(b *layout.Box) {
			if b == nil {
				return
			}
			if b.Node == n {
				found = b
			}
			for _, c := range b.Children {
				walk(c)
			}
		}
		walk(box)
		if found == nil {
			t.Fatalf("%s: 未找到目标盒", tc.decl)
		}
		got := found.Rect.H
		if strings.HasPrefix(tc.decl, "width") {
			got = found.Rect.W
		}
		if got != tc.want {
			t.Errorf("%s: got %.0f, want %.0f", tc.decl, got, tc.want)
		}
	}
}

// TestColumnFlexStretchAndCenter 覆盖 column flex 交叉轴拉伸到容器宽、
// 主轴 flex:1 分配高度后 justify-content:center 垂直居中（zwc.cn 的核心布局）。
func TestColumnFlexStretchAndCenter(t *testing.T) {
	const src = `<html><body><div id="page" style="height:200px; display:flex; flex-direction:column; padding:20px">
		<div id="top" style="height:20px">top</div>
		<div id="core" style="flex:1; display:flex; flex-direction:column; align-items:center; justify-content:center">
			<div id="item" style="width:40px; height:20px">x</div>
		</div>
		<div id="bottom" style="height:20px">bottom</div>
	</div></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	boxes := map[string]*layout.Box{}
	var walk func(*layout.Box)
	walk = func(b *layout.Box) {
		if b == nil {
			return
		}
		if b.Node != nil {
			if id := b.Node.AttrValue("id"); id != "" {
				boxes[id] = b
			}
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(box)
	// page 内容宽 = 800-40 = 760，子项不得超出。
	for _, id := range []string{"top", "core", "bottom"} {
		if boxes[id].Rect.W > 760+0.5 {
			t.Errorf("%s 宽度 %.0f 超出容器内容宽 760", id, boxes[id].Rect.W)
		}
	}
	// bottom 应落在 page 内容区内（不得溢出 page 底部）。
	pageBottom := boxes["page"].Rect.Y + boxes["page"].Rect.H
	if boxes["bottom"].Rect.Y+boxes["bottom"].Rect.H > pageBottom+0.5 {
		t.Errorf("bottom 溢出 page: bottomEnd=%.0f pageEnd=%.0f",
			boxes["bottom"].Rect.Y+boxes["bottom"].Rect.H, pageBottom)
	}
	// item 在 core 内水平与垂直居中。
	core, item := boxes["core"], boxes["item"]
	centerX := core.Rect.X + core.Rect.W/2
	centerY := core.Rect.Y + core.Rect.H/2
	if itemCenter := item.Rect.X + item.Rect.W/2; itemCenter < centerX-1 || itemCenter > centerX+1 {
		t.Errorf("item 水平未居中: itemCenter=%.0f coreCenter=%.0f", itemCenter, centerX)
	}
	if itemCenter := item.Rect.Y + item.Rect.H/2; itemCenter < centerY-1 || itemCenter > centerY+1 {
		t.Errorf("item 垂直未居中: itemCenter=%.0f coreCenter=%.0f", itemCenter, centerY)
	}
}

// TestDocumentEventsAndVisibility 覆盖 document.addEventListener / hidden / visibilityState。
func TestDocumentEventsAndVisibility(t *testing.T) {
	const src = `<html><head><title>init</title></head><body><script>
		var log = [];
		document.addEventListener('visibilitychange', function(e){
			log.push(e.type + ':' + document.hidden + ':' + document.visibilityState);
			document.title = log.join(',');
		});
		document.title = 'init:' + document.hidden + ':' + document.visibilityState;
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	for _, sc := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(sc); err != nil {
			t.Fatal(err)
		}
	}
	if doc.Title() != "init:false:visible" {
		t.Fatalf("初始 visibility 异常: %s", doc.Title())
	}
	eng.SetDocumentHidden(true)
	if doc.Title() != "visibilitychange:true:hidden" {
		t.Fatalf("visibilitychange 未派发: %s", doc.Title())
	}
}
