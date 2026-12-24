package dom

import (
	"strings"
	"testing"
)

func TestParseAndTree(t *testing.T) {
	src := `<!doctype html><!-- a comment --><html><head><title>Hi &amp; Bye</title></head>` +
		`<body><div id="box" class="a  b"><p>Hello <span>world</span></p></div></body></html>`
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Root == nil || doc.Root.Tag != "html" {
		t.Fatalf("root = %v, want <html>", doc.Root)
	}
	if got := doc.Title(); got != "Hi & Bye" {
		t.Errorf("Title = %q, want %q", got, "Hi & Bye")
	}
	box := doc.FindByID("box")
	if box == nil || box.Tag != "div" {
		t.Fatalf("FindByID(box) = %v", box)
	}
	if got := strings.Join(box.ClassList(), ","); got != "a,b" {
		t.Errorf("ClassList = %q, want a,b", got)
	}
	sp := doc.QuerySelector("div#box p > span")
	if sp == nil || sp.TextContent() != "world" {
		t.Errorf("QuerySelector span = %v", sp)
	}
	// 注释与 doctype 不产生节点
	doc.Walk(func(n *Node) {
		if n.Tag == "" && n.Type == ElementNode {
			t.Errorf("unexpected empty-tag element")
		}
	})
	// 父子指针一致
	if sp.Parent == nil || sp.Parent.Tag != "p" || sp.Parent.Parent != box {
		t.Errorf("parent chain broken")
	}
}

func TestParseWhitespaceAndPre(t *testing.T) {
	doc, err := Parse("<pre>  a\n\n  b  </pre><p>  x   y  </p>")
	if err != nil {
		t.Fatal(err)
	}
	pre := doc.QuerySelector("pre")
	if pre == nil || !strings.Contains(pre.TextContent(), "  a\n\n  b  ") {
		t.Errorf("pre whitespace not preserved: %q", pre.TextContent())
	}
	p := doc.QuerySelector("p")
	if p == nil || p.TextContent() != " x y " {
		t.Errorf("p whitespace = %q, want %q", p.TextContent(), " x y ")
	}
}

func TestSetTextAndInnerHTML(t *testing.T) {
	doc, err := Parse(`<html><body><div id="d">old</div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	d := doc.FindByID("d")
	rev := doc.Revision
	dirty := 0
	doc.OnDirty = func() { dirty++ }

	doc.SetTextContent(d, "hello")
	if got := d.TextContent(); got != "hello" {
		t.Errorf("TextContent = %q", got)
	}
	if doc.Revision != rev+1 || dirty != 1 {
		t.Errorf("dirty not signaled: rev=%d dirty=%d", doc.Revision, dirty)
	}
	if rec := doc.TakeMutations(); len(rec) != 1 || rec[0].Type != "characterData" {
		t.Errorf("mutations = %+v", rec)
	}

	if err := doc.SetInnerHTML(d, `<b class="hi">bold</b><i>ital</i>`); err != nil {
		t.Fatal(err)
	}
	b := doc.QuerySelector("div#d b.hi")
	if b == nil || b.TextContent() != "bold" {
		t.Errorf("cascadia cannot match new innerHTML node: %v", b)
	}
	if got := d.InnerHTML(); got != `<b class="hi">bold</b><i>ital</i>` {
		t.Errorf("InnerHTML = %q", got)
	}
	if len(doc.TakeMutations()) != 1 {
		t.Errorf("expected one childList mutation")
	}
}

func TestAttributesAndSerialization(t *testing.T) {
	doc, err := Parse(`<html><body><p id="p" class="c" data-x="1">text</p></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	p := doc.FindByID("p")
	doc.SetAttribute(p, "CLASS", "c2")
	if got := p.AttrValue("class"); got != "c2" {
		t.Errorf("class = %q, want c2", got)
	}
	if doc.QuerySelector("p.c2") == nil {
		t.Errorf("cascadia did not see updated class")
	}
	doc.RemoveAttribute(p, "data-x")
	if p.AttrValue("data-x") != "" || doc.QuerySelector("p[data-x]") != nil {
		t.Errorf("attribute removal not synced to htmlNode")
	}
	outer := p.OuterHTML()
	if !strings.HasPrefix(outer, "<p ") || !strings.Contains(outer, `id="p"`) ||
		!strings.Contains(outer, `class="c2"`) || !strings.HasSuffix(outer, ">text</p>") {
		t.Errorf("OuterHTML = %q", outer)
	}
	if got := p.TagName(); got != "P" {
		t.Errorf("TagName = %q", got)
	}
	doc.TakeMutations()
}

func TestNodeMutationsAndCycles(t *testing.T) {
	doc, err := Parse(`<html><body><div id="host"></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	host := doc.FindByID("host")
	a := doc.CreateElement("A")
	b := doc.CreateElement("b")
	txt := doc.CreateTextNode("hi")
	doc.SetAttribute(a, "id", "a")

	if err := doc.AppendChild(host, a); err != nil {
		t.Fatal(err)
	}
	if err := doc.AppendChild(a, b); err != nil {
		t.Fatal(err)
	}
	if err := doc.AppendChild(b, txt); err != nil {
		t.Fatal(err)
	}
	if doc.QuerySelector("#host #a b") == nil {
		t.Errorf("appended subtree not visible to cascadia")
	}
	// 禁止把祖先追加到后代（环）
	if err := doc.AppendChild(b, a); err == nil {
		t.Errorf("expected cycle error")
	}
	// InsertBefore
	c := doc.CreateElement("c")
	if err := doc.InsertBefore(a, c, b); err != nil {
		t.Fatal(err)
	}
	if got := a.Children[0].Tag; got != "c" {
		t.Errorf("InsertBefore order = %q, want c", got)
	}
	// ReplaceChild
	d := doc.CreateElement("d")
	old, err := doc.ReplaceChild(a, d, c)
	if err != nil || old != c {
		t.Fatalf("ReplaceChild = %v, %v", old, err)
	}
	if c.Parent != nil || doc.QuerySelector("#a c") != nil {
		t.Errorf("replaced child still attached")
	}
	// RemoveChild
	doc.RemoveChild(a, d)
	if d.Parent != nil || doc.QuerySelector("#a d") != nil {
		t.Errorf("removed child still attached")
	}
	doc.TakeMutations()
}

func TestTemplateNotWalked(t *testing.T) {
	doc, err := Parse(`<html><body><template><div id="shadow">inner</div></template></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	if doc.FindByID("shadow") != nil {
		t.Errorf("template content should not participate in main document walk")
	}
}
