package layout

import (
	"reflect"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

type dummyMeasurer struct{}

func (dummyMeasurer) MeasureText(s string, fontSize float64, _ int) (float64, float64) {
	return float64(len([]rune(s))) * fontSize * 0.5, fontSize * 1.2
}

const subtreeHTML = `<html><body>
<p id="before">Before paragraph</p>
<div id="box" style="height: 120px; overflow: hidden; border: 1px solid #000;">
  <div id="inner" style="color: #123456;">Original text</div>
  <p id="inner2">Second line</p>
</div>
<p id="after">After paragraph</p>
</body></html>`

func assertBoxTreeEqual(t *testing.T, got, want *Box) {
	t.Helper()
	if got == nil || want == nil {
		if got != want {
			t.Fatalf("nil mismatch: got=%v want=%v", got != nil, want != nil)
		}
		return
	}
	tag := "text"
	if want.Node != nil && want.Node.Type == dom.ElementNode {
		tag = want.Node.Tag
	}
	if got.Rect != want.Rect {
		t.Errorf("<%s>#%s Rect: got=%+v want=%+v", tag, idOf(want.Node), got.Rect, want.Rect)
	}
	if got.Margin != want.Margin || got.Padding != want.Padding {
		t.Errorf("<%s>#%s box metrics: got=(%v,%v) want=(%v,%v)", tag, idOf(want.Node),
			got.Margin, got.Padding, want.Margin, want.Padding)
	}
	if got.Display != want.Display || got.Text != want.Text || got.MarkerText != want.MarkerText {
		t.Errorf("<%s>#%s content: got=(%s,%q) want=(%s,%q)", tag, idOf(want.Node),
			got.Display, got.Text, want.Display, want.Text)
	}
	if got.StackZ != want.StackZ {
		t.Errorf("<%s>#%s stackZ: got=%d want=%d", tag, idOf(want.Node), got.StackZ, want.StackZ)
	}
	if !reflect.DeepEqual(got.Clip, want.Clip) || got.Scrollable != want.Scrollable ||
		got.ContentW != want.ContentW || got.ContentH != want.ContentH {
		t.Errorf("<%s>#%s scroll/clip: got=(%v,%v,%v,%v) want=(%v,%v,%v,%v)", tag, idOf(want.Node),
			got.Clip, got.Scrollable, got.ContentW, got.ContentH,
			want.Clip, want.Scrollable, want.ContentW, want.ContentH)
	}
	if len(got.Children) != len(want.Children) {
		t.Errorf("<%s>#%s children len: got=%d want=%d", tag, idOf(want.Node), len(got.Children), len(want.Children))
		return
	}
	for i := range got.Children {
		assertBoxTreeEqual(t, got.Children[i], want.Children[i])
	}
}

func idOf(n *dom.Node) string {
	if n == nil {
		return ""
	}
	return n.ID()
}

// paintOrderSequence 返回按 PaintOrder 稳定排序后的节点指针序列，
// 用于验证绘制顺序与全量一致（绝对编号因布局丢弃节点而不同，相对顺序才具语义）。
type orderEntry struct {
	order int
	node  *dom.Node
	text  string
}

func paintOrderSequence(root *Box) []orderEntry {
	var seq []orderEntry
	var walk func(*Box)
	walk = func(b *Box) {
		if b == nil {
			return
		}
		seq = append(seq, orderEntry{b.PaintOrder, b.Node, b.Text})
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	// 稳定排序：PaintOrder 相同时保持遍历顺序
	for i := 1; i < len(seq); i++ {
		v := seq[i]
		j := i - 1
		for j >= 0 && seq[j].order > v.order {
			seq[j+1] = seq[j]
			j--
		}
		seq[j+1] = v
	}
	return seq
}

func applyAndCheck(t *testing.T, doc *dom.Document, mut func(), dirtyRoots func() []*dom.Node) {
	t.Helper()
	eng := css.NewEngine(doc)
	oldStyles, oldPseudo := eng.ComputeWithPseudo(doc, 800, 600)
	lay := &Engine{Measurer: dummyMeasurer{}}
	base := lay.Layout(doc, oldStyles, 800, 600)

	mut()
	newStyles, newPseudo := eng.ComputeWithPseudo(doc, 800, 600)
	want := lay.Layout(doc, newStyles, 800, 600)

	// 模拟增量：直接给 Analyze 传全文档节点作为候选（等价于失效子树）
	candidates := make(map[*dom.Node]bool)
	doc.Walk(func(n *dom.Node) { candidates[n] = true })
	inv := Analyze(oldStyles, newStyles, oldPseudo, newPseudo, candidates, doc.Root)
	var got *Box
	switch {
	case !inv.NeedLayout:
		ApplyVisualStyles(base, newStyles)
		got = base
	case inv.LayoutRoot != nil:
		got = lay.LayoutSubtree(base, doc, newStyles, inv.LayoutRoot, 800, 600)
		if got == nil {
			t.Fatalf("LayoutSubtree returned nil for boundary %q", inv.LayoutRoot.ID())
		}
	default:
		t.Log("degraded to full layout")
		got = want
	}
	assertBoxTreeEqual(t, got, want)
	gs, ws := paintOrderSequence(got), paintOrderSequence(want)
	if len(gs) != len(ws) {
		t.Fatalf("paint order sequence len: got=%d want=%d", len(gs), len(ws))
	}
	for i := range gs {
		if gs[i].node != ws[i].node || gs[i].text != ws[i].text {
			t.Errorf("paint order sequence mismatch at %d: got=(%p,%q) want=(%p,%q)",
				i, gs[i].node, gs[i].text, ws[i].node, ws[i].text)
			break
		}
	}
	_ = dirtyRoots
}

func TestLayoutSubtreeEquivalence(t *testing.T) {
	cases := []struct {
		name string
		mut  func(doc *dom.Document)
	}{
		{
			name: "change text inside isolated container",
			mut: func(doc *dom.Document) {
				doc.SetTextContent(doc.FindByID("inner"), "Much longer replacement text here")
			},
		},
		{
			name: "change inner element style",
			mut: func(doc *dom.Document) {
				doc.SetAttribute(doc.FindByID("inner"), "style", "color: #000; font-size: 20px; margin-top: 4px;")
			},
		},
		{
			name: "visual-only color change",
			mut: func(doc *dom.Document) {
				doc.SetAttribute(doc.FindByID("inner"), "style", "color: #abcdef;")
			},
		},
		{
			name: "insert nested child",
			mut: func(doc *dom.Document) {
				_ = doc.SetInnerHTML(doc.FindByID("inner"), `<span style="font-weight:bold">A</span><em>B</em>`)
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, err := dom.Parse(subtreeHTML)
			if err != nil {
				t.Fatal(err)
			}
			applyAndCheck(t, doc, func() { c.mut(doc) }, func() []*dom.Node { return doc.TakeDirtyRoots() })
		})
	}
}

func TestStylesDifferLayout(t *testing.T) {
	a := css.DefaultStyle()
	b := a
	b.Color = css.Color{R: 1, G: 0, B: 0, A: 1}
	b.TransformBase = "rotate(10deg)"
	if StylesDifferLayout(a, b) {
		t.Fatal("color + transform should be visual-only")
	}
	c := b
	c.FontSize = 20
	if !StylesDifferLayout(a, c) {
		t.Fatal("font-size must be layout-affecting")
	}
	d := b
	d.Margin.Left = css.Length{Val: 10, Unit: "px"}
	if !StylesDifferLayout(a, d) {
		t.Fatal("margin must be layout-affecting")
	}
}
