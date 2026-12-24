package css

import (
	"reflect"
	"testing"

	"gobrowser/internal/dom"
)

const deltaTestHTML = `<!doctype html><html><head><style>
@property --gap { syntax: "<length>"; inherits: true; initial-value: 4px; }
:root { --accent: #1a6dbb; }
.box { color: var(--accent); padding: var(--gap); }
.box::after { content: "!"; color: red; }
.hi { font-weight: bold; font-size: 20px; }
</style></head><body>
<div id="a" class="box" style="margin-left: 6px;">
  <p id="b">Hello <span id="c" class="hi">World</span></p>
  <div id="d" class="box">inner</div>
</div>
<div id="e">tail</div>
</body></html>`

func assertStylesEqual(t *testing.T, doc *dom.Document, got, want map[*dom.Node]ComputedStyle, gp, wp map[*dom.Node]PseudoStyles) {
	t.Helper()
	var checked int
	doc.Walk(func(n *dom.Node) {
		checked++
		if !reflect.DeepEqual(got[n], want[n]) {
			t.Errorf("style mismatch at %s#%s:\n got=%+v\nwant=%+v", n.Tag, n.ID(), got[n], want[n])
		}
		if !reflect.DeepEqual(gp[n], wp[n]) {
			t.Errorf("pseudo mismatch at %s#%s:\n got=%+v\nwant=%+v", n.Tag, n.ID(), gp[n], wp[n])
		}
	})
	if len(got) != len(want) || len(gp) != len(wp) {
		t.Errorf("map len mismatch: styles %d vs %d, pseudos %d vs %d; checked %d nodes",
			len(got), len(want), len(gp), len(wp), checked)
	}
}

func TestComputeDeltaEquivalence(t *testing.T) {
	doc, err := dom.Parse(deltaTestHTML)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(doc)
	if eng.NeedsFullStyleRecalc() {
		t.Fatal("测试样式表不应含跨节点选择器")
	}
	prev, prevPseudo := eng.ComputeWithPseudo(doc, 800, 600)

	mutations := []struct {
		name string
		apply func()
		roots func() []*dom.Node
	}{
		{
			name: "inline style color",
			apply: func() {
				doc.SetAttribute(doc.FindByID("c"), "style", "color: rgb(10,20,30); font-size: 24px;")
			},
			roots: func() []*dom.Node { return []*dom.Node{doc.FindByID("c")} },
		},
		{
			name: "inherit font-size via parent style",
			apply: func() {
				doc.SetAttribute(doc.FindByID("a"), "style", "font-size: 28px; --accent: #ff0000;")
			},
			roots: func() []*dom.Node { return []*dom.Node{doc.FindByID("a")} },
		},
		{
			name: "class toggle",
			apply: func() {
				doc.SetAttribute(doc.FindByID("e"), "class", "hi")
			},
			roots: func() []*dom.Node { return []*dom.Node{doc.FindByID("e")} },
		},
		{
			name: "textContent replacement",
			apply: func() {
				doc.SetTextContent(doc.FindByID("b"), "Replaced text")
			},
			roots: func() []*dom.Node { return []*dom.Node{doc.FindByID("b")} },
		},
		{
			name: "innerHTML insertion",
			apply: func() {
				_ = doc.SetInnerHTML(doc.FindByID("d"), `<span id="new1" class="hi">Added</span><em style="color:green">x</em>`)
			},
			roots: func() []*dom.Node { return []*dom.Node{doc.FindByID("d")} },
		},
		{
			name: "remove child",
			apply: func() {
				doc.RemoveChild(doc.FindByID("a"), doc.FindByID("d"))
			},
			roots: func() []*dom.Node { return []*dom.Node{doc.FindByID("a")} },
		},
	}

	for _, m := range mutations {
		t.Run(m.name, func(t *testing.T) {
			m.apply()
			roots := m.roots()
			inv := eng.CollectInvalidated(doc, roots)
			if inv == nil {
				t.Fatal("CollectInvalidated unexpectedly returned nil (full recalc)")
			}
			deltaStyles, deltaPseudo, recalculated := eng.ComputeDelta(doc, 800, 600, prev, prevPseudo, inv)
			wantStyles, wantPseudo := eng.ComputeWithPseudo(doc, 800, 600)
			assertStylesEqual(t, doc, deltaStyles, wantStyles, deltaPseudo, wantPseudo)
			if recalculated >= countSubtreeNodes(doc.Root) {
				t.Logf("note: recalculated %d nodes (full=%d)", recalculated, countSubtreeNodes(doc.Root))
			}
			prev, prevPseudo = deltaStyles, deltaPseudo
		})
	}
}

func TestCollectInvalidatedRelationalFallback(t *testing.T) {
	doc, err := dom.Parse(`<html><head><style>.a:has(.b) { color: red; }</style></head><body><div id="x" class="a"><span class="b">hi</span></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(doc)
	if !eng.NeedsFullStyleRecalc() {
		t.Fatal("expected relational flag for :has()")
	}
	if inv := eng.CollectInvalidated(doc, []*dom.Node{doc.FindByID("x")}); inv != nil {
		t.Fatal("expected nil (full recalc) for relational stylesheet")
	}
}

func TestHasRelationalSelectorCases(t *testing.T) {
	cases := []struct {
		sel  string
		want bool
	}{
		{".a .b", false},
		{"div#id.cls", false},
		{`input[type="text"]`, false},
		{`[data-x~="a"]`, false},
		{"div:nth-child(2n+1)", true},
		{".a:has(> .b)", true},
		{"h1 + p", true},
		{"h1~p", true},
		{".a:empty", true},
		{".a:first-child", true},
	}
	for _, c := range cases {
		if got := hasRelationalSelector(c.sel); got != c.want {
			t.Errorf("hasRelationalSelector(%q) = %v, want %v", c.sel, got, c.want)
		}
	}
}
