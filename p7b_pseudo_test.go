package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

func p7bCompute(t *testing.T, src string) (map[*dom.Node]css.ComputedStyle, map[*dom.Node]css.PseudoStyles) {
	t.Helper()
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	return css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).ComputeWithPseudo(doc, 800, 600)
}

func p7bFindBoxText(root *layout.Box, text string) *layout.Box {
	if root == nil {
		return nil
	}
	if root.Text == text || root.ControlText == text {
		return root
	}
	for _, c := range root.Children {
		if found := p7bFindBoxText(c, text); found != nil {
			return found
		}
	}
	return nil
}

func TestP7BPseudoElements(t *testing.T) {
	const src = `<html><head><style>
		.hint::before { content: ">> "; color: #ff0000; font-weight: bold; }
		.hint::after { content: " [" attr(data-tag) "]"; color: #0000ff; }
		.none::before { content: none; }
		.empty::after { content: ""; }
	</style></head><body>
		<p id="h" class="hint" data-tag="note">正文</p>
		<p id="n" class="none">A</p>
		<p id="e" class="empty">B</p>
	</body></html>`
	styles, pseudos := p7bCompute(t, src)
	h := pseudos[stylesToNode(styles, "h")]
	if h.Before == nil || h.Before.PseudoContent != ">> " || h.Before.Color.R < 0.9 {
		t.Fatalf("::before 解析异常: %+v", h.Before)
	}
	if h.After == nil || h.After.PseudoContent != " [note]" || h.After.Color.B < 0.9 {
		t.Fatalf("::after attr() 解析异常: %+v", h.After)
	}
	if p := pseudos[stylesToNode(styles, "n")]; p.Before != nil {
		t.Fatalf("content:none 不应生成伪元素: %+v", p.Before)
	}
	if p := pseudos[stylesToNode(styles, "e")]; p.After != nil {
		t.Fatalf("content:\"\" 不应生成伪元素: %+v", p.After)
	}
}

func stylesToNode(styles map[*dom.Node]css.ComputedStyle, id string) *dom.Node {
	for n := range styles {
		if n.AttrValue("id") == id {
			return n
		}
	}
	return nil
}

func TestP7BPseudoInLayout(t *testing.T) {
	const src = `<html><head><style>
		.tag::before { content: "PRE"; }
		.tag::after { content: "POST"; }
	</style></head><body><div id="x" class="tag">MID</div></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles, pseudos := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).ComputeWithPseudo(doc, 800, 600)
	root := (&layout.Engine{PseudoStyles: pseudos}).Layout(doc, styles, 800, 600)
	if p7bFindBoxText(root, "PRE") == nil || p7bFindBoxText(root, "POST") == nil {
		t.Fatal("伪元素文本未进入布局树")
	}
}

func TestP7BPlaceholder(t *testing.T) {
	const src = `<html><head><style>
		input::placeholder { color: #cc0000; }
	</style></head><body>
		<input id="a" placeholder="类型提示">
		<input id="b" placeholder="类型提示" value="已填写">
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles, _ := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).ComputeWithPseudo(doc, 800, 600)
	root := (&layout.Engine{}).Layout(doc, styles, 800, 600)

	a := p7bFindBoxText(root, "类型提示")
	if a == nil || !a.Placeholder || !styles[doc.FindByID("a")].HasPlaceholderColor {
		t.Fatalf("占位符未生效: %+v", a)
	}
	if c := styles[doc.FindByID("a")].PlaceholderColor; c.R < 0.7 || c.G > 0.1 {
		t.Fatalf("::placeholder 颜色异常: %+v", c)
	}
	if b := p7bFindBoxText(root, "已填写"); b == nil || b.Placeholder {
		t.Fatalf("已有值不应显示占位符: %+v", b)
	}
}

func TestP7BL4Selectors(t *testing.T) {
	const src = `<html><head><style>
		:is(.alpha, .beta) { color: #ff0000; }
		:where(.gamma, .delta) { font-size: 20px; }
		section:has(> .active) { border-width: 3px; }
		input:checked { width: 99px; }
		:focus-visible { outline-width: 4px; }
	</style></head><body>
		<span id="a" class="alpha"></span>
		<span id="b" class="beta"></span>
		<span id="c" class="gamma"></span>
		<section id="s"><span class="active"></span></section>
		<section id="s2"><span></span></section>
		<input id="cb" type="checkbox" checked>
		<button id="btn" data-gb-focus-visible></button>
	</body></html>`
	styles := p7Style(t, src, css.DefaultMediaEnv())
	byID := func(id string) css.ComputedStyle { return styles[docFind(styles, id)] }

	if byID("a").Color.R < 0.9 || byID("b").Color.R < 0.9 {
		t.Fatalf(":is() 未命中: a=%+v b=%+v", byID("a").Color, byID("b").Color)
	}
	if byID("c").FontSize != 20 {
		t.Fatalf(":where() 未命中: %v", byID("c").FontSize)
	}
	if byID("s").BorderWidth != 3 || byID("s2").BorderWidth == 3 {
		t.Fatalf(":has() 命中异常: s=%v s2=%v", byID("s").BorderWidth, byID("s2").BorderWidth)
	}
	if byID("cb").Width.Val != 99 {
		t.Fatalf(":checked 未命中: %+v", byID("cb").Width)
	}
	if byID("btn").OutlineWidth != 4 {
		t.Fatalf(":focus-visible 未命中: %v", byID("btn").OutlineWidth)
	}
}

func docFind(styles map[*dom.Node]css.ComputedStyle, id string) *dom.Node {
	return stylesToNode(styles, id)
}

