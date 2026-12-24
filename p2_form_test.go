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

func findBoxCenter(root *layout.Box, target *dom.Node) (float64, float64, bool) {
	var found bool
	var x, y float64
	var walk func(*layout.Box)
	walk = func(b *layout.Box) {
		if b.Node == target && b.Node.Type == dom.ElementNode {
			x, y, found = b.Rect.X+b.Rect.W/2, b.Rect.Y+b.Rect.H/2, true
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	return x, y, found
}

func clickNode(t *testing.T, disp *event.Dispatcher, root *layout.Box, n *dom.Node) {
	t.Helper()
	x, y, ok := findBoxCenter(root, n)
	if !ok {
		t.Fatalf("节点未参与布局: %s", n.TagName())
	}
	disp.HandlePointerDown(x, y, 0, event.Modifiers{})
	disp.HandlePointerUp(x, y, 0, event.Modifiers{})
}

func TestP2FormCheckboxRadioSubmit(t *testing.T) {
	const src = `<html><body><form id="f">
		<input id="cb" type="checkbox">
		<input id="r1" type="radio" name="p" checked>
		<input id="r2" type="radio" name="p">
		<input id="txt" type="text" value="Hi">
		<button id="ok" type="submit">Go</button>
		</form><script>
		window.__log = [];
		document.getElementById('cb').addEventListener('change', function() { window.__log.push('cb-change'); });
		document.getElementById('f').addEventListener('submit', function(e) {
			e.preventDefault();
			window.__log.push('submit:' + document.getElementById('txt').value);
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
	event.InstallFormDefaults(disp)
	eng := js.NewMoeEngine(doc)
	eng.SetDispatcher(disp)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}

	cb := doc.FindByID("cb")
	clickNode(t, disp, root, cb)
	if _, checked := cb.Attr["checked"]; !checked {
		t.Fatal("checkbox 未选中")
	}
	clickNode(t, disp, root, cb)
	if _, checked := cb.Attr["checked"]; checked {
		t.Fatal("checkbox 未取消选中")
	}

	r1, r2 := doc.FindByID("r1"), doc.FindByID("r2")
	clickNode(t, disp, root, r2)
	if _, checked := r2.Attr["checked"]; !checked {
		t.Fatal("radio r2 未选中")
	}
	if _, checked := r1.Attr["checked"]; checked {
		t.Fatal("radio r1 未取消选中")
	}

	// 文本输入：聚焦、输入字符、退格
	txt := doc.FindByID("txt")
	disp.SetFocus(txt)
	disp.HandleChar('!')
	if got := txt.AttrValue("value"); got != "Hi!" {
		t.Fatalf("文本输入结果错误: %q", got)
	}
	disp.HandleKeyDown("Backspace", "Backspace", event.Modifiers{})
	if got := txt.AttrValue("value"); got != "Hi" {
		t.Fatalf("退格结果错误: %q", got)
	}

	clickNode(t, disp, root, doc.FindByID("ok"))
	res, err := eng.Exec("window.__log.join('|')")
	if err != nil {
		t.Fatal(err)
	}
	want := "cb-change|cb-change|submit:Hi"
	if res != want {
		t.Fatalf("事件序列错误: got %q, want %q", res, want)
	}
}

func TestP2TextareaAndSelectRendering(t *testing.T) {
	const src = `<html><body><textarea>line1
line2</textarea><select><option>A</option><option selected>B</option></select></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	var texts []string
	for _, c := range paint.Build(root) {
		if c.Kind == paint.CmdControl {
			texts = append(texts, c.Text)
		}
	}
	if len(texts) != 2 || texts[0] != "line1\nline2" || texts[1] != "B" {
		t.Fatalf("控件绘制文本错误: %q", texts)
	}
}
