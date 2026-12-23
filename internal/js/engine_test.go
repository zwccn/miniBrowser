package js

import (
	"strings"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

func TestJSBridgeTextContentAndTitle(t *testing.T) {
	const src = `<html><head><title>old</title></head><body>
		<p id="a">before</p>
		<script>
			document.title = "new title";
			document.getElementById("a").textContent = "after";
		</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	dirtyCount := 0
	doc.OnDirty = func() { dirtyCount++ }

	eng := NewMoeEngine(doc)
	for _, code := range ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatalf("Exec: %v", err)
		}
	}
	if doc.Title() != "new title" {
		t.Errorf("title = %q", doc.Title())
	}
	el := doc.FindByID("a")
	if el == nil || el.InnerHTML() != "after" {
		t.Errorf("textContent 未生效: %+v", el)
	}
	if dirtyCount < 2 {
		t.Errorf("期望至少 2 次脏标记，实际 %d", dirtyCount)
	}
}

func TestJSBridgeInnerHTMLAndStyle(t *testing.T) {
	const src = `<html><head><style>#box strong { color: red; }</style></head><body>
		<div id="box"></div>
		<script>
			var b = document.getElementById("box");
			b.innerHTML = "<strong>hello</strong>";
			b.style.fontSize = "30px";
		</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewMoeEngine(doc)
	for _, code := range ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatalf("Exec: %v", err)
		}
	}
	box := doc.FindByID("box")
	if box == nil || !strings.Contains(box.InnerHTML(), "<strong>hello</strong>") {
		t.Fatalf("innerHTML 未生效: %q", box.InnerHTML())
	}
	if box.AttrValue("style") != "font-size: 30px" {
		t.Errorf("style 未生效: %q", box.AttrValue("style"))
	}
	// 验证 cascadia 选择器对新插入的 <strong> 仍然有效
	styles := css.NewEngine(doc).Compute(doc)
	var found bool
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.Tag == "strong" {
			found = true
			st := styles[n]
			if st.Color.R != 1 || st.Color.G != 0 {
				t.Errorf("新节点样式未匹配: %+v", st.Color)
			}
			if st.FontSize != 30 {
				t.Errorf("继承 style 字号失败: %v", st.FontSize)
			}
		}
	})
	if !found {
		t.Fatal("新插入的 <strong> 节点未出现在 DOM 树")
	}
}

func TestJSBridgeES2015(t *testing.T) {
	const src = `<html><body><p id="out"></p><script>
		const nums = [1, 2, 3];
		let total = nums.reduce((a, b) => a + b, 0);
		class Greeter { constructor(name) { this.name = name; } hi() { return "hi " + this.name; } }
		document.getElementById("out").textContent = new Greeter("moejs").hi() + ":" + total;
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewMoeEngine(doc)
	for _, code := range ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatalf("Exec: %v", err)
		}
	}
	if got := doc.FindByID("out").InnerHTML(); got != "hi moejs:6" {
		t.Errorf("ES2015 脚本结果 = %q", got)
	}
}
