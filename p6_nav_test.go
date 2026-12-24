package main

import (
	"testing"

	"gobrowser/internal/event"
	"gobrowser/internal/js"
)

func TestP6LinkClickAndAnchorNavigation(t *testing.T) {
	const src = `<html><body>
		<a id="link" href="#sec2">go</a>
		<div style="height:1000px">LONG</div>
		<div id="sec2" style="height:40px">SECTION 2</div>
		<a id="ext" href="page2.html">next</a>
	</body></html>`
	doc, disp, eng, _ := setupP6(t, src, 600, 300)
	var clicked []string
	disp.OnLinkClick = func(href string) { clicked = append(clicked, href) }
	eng.SetLocation("C:/tmp/index.html")

	// 命中 <a> 并点击 -> 触发默认链接行为（锚点由宿主处理）
	link := doc.FindByID("link")
	r := findNodeBox(disp.Root, link).Rect
	t.Logf("link rect=%v hit=%v", r, disp.HitTest(r.X+2, r.Y+2))
	disp.HandlePointerDown(r.X+2, r.Y+2, 0, event.Modifiers{})
	disp.HandlePointerUp(r.X+2, r.Y+2, 0, event.Modifiers{})
	if len(clicked) != 1 || clicked[0] != "#sec2" {
		t.Fatalf("链接点击未触发默认行为: %v", clicked)
	}

	// 锚点查找与滚动
	anchor := js.FindAnchor(doc, "sec2")
	if anchor == nil || anchor != doc.FindByID("sec2") {
		t.Fatal("FindAnchor 未找到目标元素")
	}
	if !disp.ScrollIntoView(anchor) {
		t.Fatal("ScrollIntoView 未滚动到锚点")
	}

	// location.hash 更新、滚动与 hashchange 事件
	if _, err := eng.Exec(`
		window.addEventListener('load', () => { window.__loaded = true; });
		window.addEventListener('DOMContentLoaded', () => { window.__dcl = true; });
		window.addEventListener('hashchange', () => { window.__hash = location.hash; });
		location.hash = '#sec2';
	`); err != nil {
		t.Fatal(err)
	}
	eng.DispatchWindowEvent("DOMContentLoaded", nil)
	eng.DispatchWindowEvent("load", nil)
	if v, err := eng.Exec("window.__loaded && window.__dcl"); err != nil || v != "true" {
		t.Fatalf("load/DOMContentLoaded 事件未派发: %q err=%v", v, err)
	}
	if v, err := eng.Exec("window.__hash"); err != nil || v != "#sec2" {
		t.Fatalf("hashchange 事件或 location.hash 异常: %q err=%v", v, err)
	}
	if v, err := eng.Exec("location.pathname"); err != nil || v != "/tmp/index.html" {
		t.Fatalf("location.pathname 异常: %q err=%v", v, err)
	}
}

func TestP6HistoryAndSamePageFragment(t *testing.T) {
	if _, ok := samePageFragment("C:/tmp/a.html", "C:/tmp/a.html#sec"); !ok {
		t.Fatal("本地同页锚点未被识别")
	}
	if _, ok := samePageFragment("C:/tmp/a.html", "C:/tmp/b.html"); ok {
		t.Fatal("不同本地页面误判为同页")
	}
	if frag, ok := samePageFragment("https://example.com/a.html?x=1", "https://example.com/a.html?x=1#top"); !ok || frag != "top" {
		t.Fatalf("HTTP 同页锚点识别失败: %q %v", frag, ok)
	}
	if _, ok := samePageFragment("https://example.com/a.html", "https://example.org/a.html#top"); ok {
		t.Fatal("不同主机误判为同页")
	}

	doc, _, eng, _ := setupP6(t, `<html><body></body></html>`, 800, 600)
	var ops []string
	eng.SetNavigator(nil, func(op, url string, arg int) int {
		ops = append(ops, op)
		return 3
	})
	if _, err := eng.Exec(`
		history.back();
		history.forward();
		history.go(-1);
		history.pushState({}, '', 'b.html');
		history.replaceState({}, '', 'c.html');
	`); err != nil {
		t.Fatal(err)
	}
	want := []string{"back", "forward", "go", "push", "replace"}
	if len(ops) != len(want) {
		t.Fatalf("history 回调次数异常: %v", ops)
	}
	for i := range want {
		if ops[i] != want[i] {
			t.Fatalf("history 操作 %d 期望 %s 实际 %s", i, want[i], ops[i])
		}
	}
	if v, err := eng.Exec("history.length"); err != nil || v != "3" {
		t.Fatalf("history.length 异常: %q err=%v", v, err)
	}
	_ = doc
}
