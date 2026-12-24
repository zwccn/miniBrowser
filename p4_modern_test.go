package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

func TestP4DetailsAndTemplate(t *testing.T) {
	const src = `<html><body>
		<details id="d"><summary id="s">标题</summary><p id="body">内容</p></details>
		<template id="tpl"><p id="hidden">模板内容</p></template>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	if styles[doc.FindByID("s")].Display == "none" {
		t.Fatal("summary 应当可见")
	}
	if styles[doc.FindByID("body")].Display != "none" {
		t.Fatal("关闭的 details 内容应隐藏")
	}
	if doc.FindByID("hidden") != nil || len(doc.QuerySelectorAll("#hidden")) != 0 {
		t.Fatal("template 内容不应被主文档选择器命中")
	}
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	if containsBoxText(root, "内容") {
		t.Fatal("渲染树不应包含隐藏的 details 内容")
	}
	if containsBoxText(root, "模板内容") {
		t.Fatal("渲染树不应包含 template 内容")
	}

	// 点击 summary 切换 open，派发 toggle 事件
	disp := event.NewDispatcher(doc)
	event.InstallFormDefaults(disp)
	disp.SetBoxTree(root)
	toggled := 0
	disp.AddListener(doc.FindByID("d"), "toggle", func(*event.Event) { toggled++ })
	clicked := 0
	disp.AddListener(doc.FindByID("s"), "click", func(*event.Event) { clicked++ })
	sumBox := findNodeBox(root, doc.FindByID("s"))
	if sumBox == nil {
		t.Fatal("未找到 summary 的布局盒")
	}
	cx := sumBox.Rect.X + sumBox.Rect.W/2
	cy := sumBox.Rect.Y + sumBox.Rect.H/2
	disp.HandlePointerDown(cx, cy, 0, event.Modifiers{})
	disp.HandlePointerUp(cx, cy, 0, event.Modifiers{})
	if clicked != 1 || toggled != 1 {
		t.Fatalf("事件计数错误: click=%d toggle=%d", clicked, toggled)
	}
	if _, open := doc.FindByID("d").Attr["open"]; !open {
		t.Fatal("点击 summary 后 details 应展开")
	}
	styles = css.NewEngine(doc).Compute(doc)
	if styles[doc.FindByID("body")].Display == "none" {
		t.Fatal("展开后 details 内容应可见")
	}
}

func TestP4DialogModal(t *testing.T) {
	const src = `<html><body>
		<p>页面正文</p>
		<dialog id="dlg"><p id="msg">对话框内容</p></dialog>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	if _, err := eng.Exec(`
		var d = document.getElementById('dlg');
		if (d.open) throw new Error('dialog 默认应关闭');
		d.showModal();
		if (!d.open) throw new Error('showModal 后应打开');
	`); err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	if styles[doc.FindByID("dlg")].Display == "none" {
		t.Fatal("showModal 后 dialog 应显示")
	}
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	cmds := paint.Build(root)
	backdrop := false
	for _, c := range cmds {
		if c.SubOrder == -1 && c.Rect.W == 800 && c.Rect.H == 600 {
			backdrop = true
		}
	}
	if !backdrop {
		t.Fatal("showModal 应生成全屏遮罩指令")
	}
	if _, err := eng.Exec(`document.getElementById('dlg').close()`); err != nil {
		t.Fatal(err)
	}
	styles = css.NewEngine(doc).Compute(doc)
	if styles[doc.FindByID("dlg")].Display != "none" {
		t.Fatal("close 后 dialog 应隐藏")
	}
}

func findNodeBox(b *layout.Box, n *dom.Node) *layout.Box {
	if b == nil {
		return nil
	}
	if b.Node == n {
		return b
	}
	for _, c := range b.Children {
		if found := findNodeBox(c, n); found != nil {
			return found
		}
	}
	return nil
}

func containsBoxText(b *layout.Box, text string) bool {
	if b == nil {
		return false
	}
	if b.Text == text || b.ControlText == text {
		return true
	}
	for _, c := range b.Children {
		if containsBoxText(c, text) {
			return true
		}
	}
	return false
}
