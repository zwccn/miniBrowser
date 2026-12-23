package css

import (
	"sort"

	"github.com/andybalholm/cascadia"
	"gobrowser/internal/dom"
)

// compiledRule 是带优先级与源码顺序的已编译规则。
type compiledRule struct {
	sel          cascadia.Sel
	spec         cascadia.Specificity
	order        int
	decls        []Declaration
}

// Engine 持有已解析的样式表，负责为整棵 DOM 树计算样式。
type Engine struct {
	sheetRules []compiledRule
}

// NewEngine 从 DOM 树中收集所有 <style> 规则并编译选择器。
func NewEngine(doc *dom.Document) *Engine {
	e := &Engine{}
	order := 0
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			return
		}
		if n.Tag == "style" {
			var text string
			for _, c := range n.Children {
				if c.Type == dom.TextNode {
					text += c.Text
				}
			}
			for _, r := range ParseStylesheet(text) {
				sel, err := cascadia.Parse(r.Selector)
				if err != nil {
					continue
				}
				e.sheetRules = append(e.sheetRules, compiledRule{
					sel:   sel,
					spec:  sel.Specificity(),
					order: order,
					decls: r.Decls,
				})
				order++
			}
		}
	})
	return e
}

// Compute 为 DOM 树中每个节点计算 ComputedStyle。
// 层叠顺序：UA 默认 < 继承 < 样式表规则（按 specificity/顺序） < 内联 style。
func (e *Engine) Compute(doc *dom.Document) map[*dom.Node]ComputedStyle {
	result := make(map[*dom.Node]ComputedStyle)
	if doc == nil || doc.Root == nil {
		return result
	}
	computeNode(doc.Root, DefaultStyle(), e.sheetRules, result)
	return result
}

func computeNode(n *dom.Node, inherited ComputedStyle, rules []compiledRule, out map[*dom.Node]ComputedStyle) {
	// 1. 只有可继承属性（字体、颜色、行高）从父节点继承；
	// display / margin / padding / background 等非继承属性一律取 UA 初始值。
	style := DefaultStyle()
	style.Color = inherited.Color
	style.FontSize = inherited.FontSize
	style.FontWeight = inherited.FontWeight
	style.LineHeight = inherited.LineHeight
	if n.Type == dom.ElementNode {
		applyUA(&style, n.Tag)
	}

	// 2. 样式表规则，按 specificity 与源码顺序稳定排序
	if n.Type == dom.ElementNode && n.HTMLNode() != nil {
		var matched []compiledRule
		for _, r := range rules {
			if r.sel.Match(n.HTMLNode()) {
				matched = append(matched, r)
			}
		}
		sort.SliceStable(matched, func(i, j int) bool {
			if matched[i].spec != matched[j].spec {
				return matched[i].spec.Less(matched[j].spec)
			}
			return matched[i].order < matched[j].order
		})
		for _, r := range matched {
			style.Apply(r.decls)
		}
	}

	// 3. 内联 style 优先级最高
	if n.Type == dom.ElementNode {
		if raw := n.AttrValue("style"); raw != "" {
			style.Apply(ParseDeclarations(raw))
		}
	}

	out[n] = style
	for _, c := range n.Children {
		computeNode(c, style, rules, out)
	}
}

// applyUA 应用精简的浏览器默认样式。
func applyUA(s *ComputedStyle, tag string) {
	switch tag {
	case "html", "body", "div", "p", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "footer", "section", "article", "nav", "main", "ul", "ol", "li", "blockquote":
		s.Display = "block"
	case "style", "script", "head", "title", "meta", "link":
		s.Display = "none"
	}
	switch tag {
	case "h1":
		s.FontSize = 32
		s.FontWeight = 700
		s.Margin = Rect{Top: 21, Bottom: 21}
	case "h2":
		s.FontSize = 24
		s.FontWeight = 700
		s.Margin = Rect{Top: 20, Bottom: 20}
	case "h3":
		s.FontSize = 18
		s.FontWeight = 700
	case "p":
		s.Margin = Rect{Top: 16, Bottom: 16}
	case "body":
		s.Margin = Rect{8, 8, 8, 8}
	}
}
