package css

import (
	"log"
	"sort"
	"strings"

	"github.com/andybalholm/cascadia"
	"gobrowser/internal/base"
	"gobrowser/internal/dom"
)

// 动态伪类映射到内部属性选择器：属性选择器与伪类同为 (0,1,0) 特异性，
// 且 cascadia 能正确处理 "button:hover span" 这类祖先伪类组合。
// 这些属性由 internal/event 在交互状态变化时设置/移除，不暴露给 JS getAttribute。
const (
	HoverAttr  = "data-gb-hover"
	ActiveAttr = "data-gb-active"
	FocusAttr  = "data-gb-focus"
)

var dynamicPseudoAttrs = strings.NewReplacer(
	":hover", "["+HoverAttr+"]",
	":active", "["+ActiveAttr+"]",
	":focus", "["+FocusAttr+"]",
)

// compiledRule 是带优先级与源码顺序的已编译规则。
type compiledRule struct {
	sel   cascadia.Sel
	spec  cascadia.Specificity
	order int
	decls []Declaration
	isUA  bool
}

// Engine 持有已解析的样式表，负责为整棵 DOM 树计算样式。
type Engine struct {
	sheetRules []compiledRule
	fontFaces  []FontFace
	mediaEnv   MediaEnv
}

// uaStylesheet 是 HTML 5.2 表单控件的 UA 默认样式，排在所有作者样式之前。
const uaStylesheet = `
input, textarea, select, button { font-size: 13px; color: #000000; margin: 0; }
input:not([type]), input[type=text], input[type=search], input[type=password],
input[type=email], input[type=url], input[type=tel], input[type=number] {
	display: inline-block; box-sizing: border-box; width: 177px; height: 22px;
	padding: 2px 4px; border: 1px solid #7f9db9; border-radius: 2px; background: #ffffff;
}
input[type=checkbox], input[type=radio] {
	display: inline-block; box-sizing: border-box; width: 14px; height: 14px;
	margin: 0 3px; border: 1px solid #666666; border-radius: 2px; background: #ffffff;
}
input[type=button], input[type=submit], input[type=reset], button {
	display: inline-block; box-sizing: border-box; height: 26px;
	padding: 2px 10px; border: 1px solid #767676; border-radius: 3px; background: #efefef;
}
textarea {
	display: inline-block; box-sizing: border-box; width: 200px; height: 72px;
	padding: 3px 4px; border: 1px solid #7f9db9; border-radius: 2px; background: #ffffff;
}
select {
	display: inline-block; box-sizing: border-box; width: 130px; height: 23px;
	padding: 1px 4px; border: 1px solid #7f9db9; border-radius: 2px; background: #ffffff;
}
option { display: none; }
input:disabled, button:disabled, textarea:disabled, select:disabled { opacity: 0.55; }
dialog[open] { padding: 1em; border: 1px solid #000000; background: #ffffff; }
`

// NewEngine 从 DOM 树中收集所有 <style> 规则并编译选择器。
func NewEngine(doc *dom.Document) *Engine {
	return NewEngineWithLoader(doc, nil, "")
}

// NewEngineWithLoader 按文档顺序收集 <link rel="stylesheet"> 与 <style> 规则，
// 支持 <base href> 与相对路径解析（默认媒体环境）。
func NewEngineWithLoader(doc *dom.Document, loader base.Loader, pageRef string) *Engine {
	return NewEngineWithEnv(doc, loader, pageRef, DefaultMediaEnv())
}

// NewEngineWithEnv 按给定媒体环境解析样式表，支持 @media 条件规则与 @font-face。
func NewEngineWithEnv(doc *dom.Document, loader base.Loader, pageRef string, env MediaEnv) *Engine {
	e := &Engine{mediaEnv: env}
	order := 0
	for _, r := range ParseStylesheet(uaStylesheet) {
		sel, err := cascadia.Parse(dynamicPseudoAttrs.Replace(r.Selector))
		if err != nil {
			continue
		}
		e.sheetRules = append(e.sheetRules, compiledRule{
			sel:   sel,
			spec:  sel.Specificity(),
			order: order,
			decls: r.Decls,
			isUA:  true,
		})
		order++
	}
	baseRef := pageRef
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.Tag == "base" && baseRef == pageRef {
			if href := n.AttrValue("href"); href != "" {
				baseRef = base.ResolveURL(pageRef, href)
			}
		}
	})
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			return
		}
		var text string
		switch n.Tag {
		case "style":
			text = nodeText(n)
		case "link":
			rel := strings.ToLower(n.AttrValue("rel"))
			href := n.AttrValue("href")
			if !strings.Contains(rel, "stylesheet") || href == "" || loader == nil {
				return
			}
			target := base.ResolveURL(baseRef, href)
			data, err := loader.Fetch(target)
			if err != nil {
				log.Printf("加载样式表失败 %s: %v", target, err)
				return
			}
			text = string(data)
		default:
			return
		}
		e.fontFaces = append(e.fontFaces, ParseFontFaces(text)...)
		for _, r := range ParseStylesheetWithEnv(text, env) {
			sel, err := cascadia.Parse(dynamicPseudoAttrs.Replace(r.Selector))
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
	})
	return e
}

// FontFaces 返回样式表中声明的 @font-face 规则。
func (e *Engine) FontFaces() []FontFace {
	if e == nil {
		return nil
	}
	return e.fontFaces
}

// MediaEnv 返回引擎使用的媒体环境。
func (e *Engine) MediaEnv() MediaEnv {
	if e == nil {
		return DefaultMediaEnv()
	}
	return e.mediaEnv
}

func nodeText(n *dom.Node) string {
	var b strings.Builder
	for _, c := range n.Children {
		if c.Type == dom.TextNode {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// Compute 为 DOM 树中每个节点计算 ComputedStyle（默认视口 800x600）。
func (e *Engine) Compute(doc *dom.Document) map[*dom.Node]ComputedStyle {
	return e.ComputeWithViewport(doc, 800, 600)
}

// ComputeWithViewport 按视口尺寸计算 ComputedStyle。
func (e *Engine) ComputeWithViewport(doc *dom.Document, viewportW, viewportH float64) map[*dom.Node]ComputedStyle {
	result := make(map[*dom.Node]ComputedStyle)
	if doc == nil || doc.Root == nil {
		return result
	}
	computeNode(doc.Root, DefaultStyle(), e.sheetRules, viewportW, viewportH, result)
	return result
}

func computeNode(n *dom.Node, inherited ComputedStyle, rules []compiledRule, vw, vh float64, out map[*dom.Node]ComputedStyle) {
	computeNodeVars(n, inherited, rules, vw, vh, nil, out)
}

func computeNodeVars(n *dom.Node, inherited ComputedStyle, rules []compiledRule, vw, vh float64, inheritedVars map[string]string, out map[*dom.Node]ComputedStyle) {
	// 1. 只有可继承属性从父节点继承；盒模型等非继承属性取 UA 初始值。
	style := DefaultStyle()
	style.Color = inherited.Color
	style.FontSize = inherited.FontSize
	style.FontWeight = inherited.FontWeight
	style.FontStyle = inherited.FontStyle
	style.FontFamily = inherited.FontFamily
	style.FontFamilyRaw = inherited.FontFamilyRaw
	style.LineHeight = inherited.LineHeight
	style.TextAlign = inherited.TextAlign
	style.TextDecoration = inherited.TextDecoration
	style.WhiteSpace = inherited.WhiteSpace
	style.Visibility = inherited.Visibility
	style.ListStyle = inherited.ListStyle
	style.TextIndent = inherited.TextIndent
	style.LetterSpacing = inherited.LetterSpacing
	style.WordSpacing = inherited.WordSpacing
	style.TextTransform = inherited.TextTransform
	style.WordBreak = inherited.WordBreak
	style.OverflowWrap = inherited.OverflowWrap
	style.TextShadows = inherited.TextShadows
	style.Cursor = inherited.Cursor
	if n.Type == dom.ElementNode {
		applyUA(&style, n.Tag)
		_, hidden := n.Attr["hidden"]
		_, dialogOpen := n.Attr["open"]
		if hidden || (n.Tag == "dialog" && !dialogOpen) {
			style.Display = "none"
		}
	}

	ctx := ResolveCtx{FontSize: style.FontSize, RootFontSize: 16, ViewportW: vw, ViewportH: vh, ContainingW: vw, ContainingH: vh}
	vars := make(map[string]string, len(inheritedVars))
	for k, v := range inheritedVars {
		vars[k] = v
	}

	// 2. 样式表规则，按 specificity 与源码顺序稳定排序；!important 最后覆盖。
	var matched []compiledRule
	if n.Type == dom.ElementNode && n.HTMLNode() != nil {
		for _, r := range rules {
			if r.sel.Match(n.HTMLNode()) {
				matched = append(matched, r)
			}
		}
		sort.SliceStable(matched, func(i, j int) bool {
			// UA 样式先应用，作者样式后应用并始终覆盖（无论特异性）。
			if matched[i].isUA != matched[j].isUA {
				return matched[i].isUA
			}
			if matched[i].spec != matched[j].spec {
				return matched[i].spec.Less(matched[j].spec)
			}
			return matched[i].order < matched[j].order
		})
		for _, r := range matched {
			applyDecls(&style, &ctx, vars, normalDecls(r.decls))
		}
	}

	// 3. 内联 style 覆盖普通样式表规则；!important 规则优先于普通内联。
	var inlineDecls []Declaration
	if n.Type == dom.ElementNode {
		if raw := n.AttrValue("style"); raw != "" {
			inlineDecls = ParseDeclarations(raw)
			applyDecls(&style, &ctx, vars, normalDecls(inlineDecls))
		}
	}
	if n.Type == dom.ElementNode && n.HTMLNode() != nil {
		for _, r := range matched {
			applyDecls(&style, &ctx, vars, importantDecls(r.decls))
		}
		if len(inlineDecls) > 0 {
			applyDecls(&style, &ctx, vars, importantDecls(inlineDecls))
		}
	}

	// <template> 内容以及关闭的 <details> 中除首个 <summary> 外的后代不参与渲染。
	if n.Type == dom.ElementNode && (n.Tag == "template" || hiddenInClosedDetails(n)) {
		style.Display = "none"
	}

	// 若 font-size 已变更，重新按最终字号解析 em 相关的边框与圆角。
	out[n] = style
	for _, c := range n.Children {
		computeNodeVars(c, style, rules, vw, vh, vars, out)
	}
}

// applyDecls 先收集自定义属性，再对其余声明展开 var() 并应用。
func applyDecls(s *ComputedStyle, ctx *ResolveCtx, vars map[string]string, decls []Declaration) {
	for _, d := range decls {
		if strings.HasPrefix(d.Property, "--") {
			vars[d.Property] = strings.TrimSpace(d.Value)
		}
	}
	resolved := make([]Declaration, 0, len(decls))
	for _, d := range decls {
		if strings.HasPrefix(d.Property, "--") {
			continue
		}
		d.Value = ResolveVars(d.Value, vars)
		resolved = append(resolved, d)
	}
	s.ApplyWith(*ctx, resolved)
	for i := len(resolved) - 1; i >= 0; i-- {
		if resolved[i].Property == "font-size" {
			if f, ok := parseFontSize(resolved[i].Value, *ctx); ok {
				ctx.FontSize = f
			}
			break
		}
	}
}

func normalDecls(decls []Declaration) []Declaration {
	var out []Declaration
	for _, d := range decls {
		if !d.Important {
			out = append(out, d)
		}
	}
	return out
}

func importantDecls(decls []Declaration) []Declaration {
	var out []Declaration
	for _, d := range decls {
		if d.Important {
			out = append(out, d)
		}
	}
	return out
}

// applyUA 应用精简的浏览器默认样式（参考 HTML 5.2 UA stylesheet）。
func applyUA(s *ComputedStyle, tag string) {
	// 1. display
	switch tag {
	case "html", "body", "div", "p", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "footer", "section", "article", "nav", "main", "aside", "hgroup",
		"ul", "ol", "dl", "dt", "dd", "blockquote", "figure", "figcaption",
		"address", "pre", "form", "fieldset", "legend", "details", "dialog", "hr",
		"menu", "dir", "center":
		s.Display = "block"
	case "li", "summary":
		s.Display = "list-item"
	case "table":
		s.Display = "table"
	case "caption":
		s.Display = "table-caption"
	case "thead", "tbody", "tfoot", "colgroup":
		s.Display = "table-row-group"
	case "tr":
		s.Display = "table-row"
	case "td", "th":
		s.Display = "table-cell"
	case "col":
		s.Display = "table-column"
	case "style", "script", "head", "title", "meta", "link", "base", "template", "noscript":
		s.Display = "none"
	case "img", "canvas":
		s.Display = "inline-block"
	}

	// 2. 文本样式
	switch tag {
	case "a":
		s.Color = Color{0, 0, 0.933, 1}
		s.TextDecoration = "underline"
	case "strong", "b", "th":
		s.FontWeight = 700
	case "em", "i", "cite", "dfn", "var":
		s.FontStyle = "italic"
	case "u", "ins":
		s.TextDecoration = "underline"
	case "s", "del", "strike":
		s.TextDecoration = "line-through"
	case "mark":
		s.BackgroundColor = Color{1, 1, 0, 1}
	case "small":
		s.FontSize *= 0.83
	case "sub":
		s.FontSize *= 0.83
		s.VerticalAlign = "sub"
	case "sup":
		s.FontSize *= 0.83
		s.VerticalAlign = "super"
	case "code", "kbd", "samp", "pre":
		s.FontFamily = "monospace"
	}

	// 3. 盒模型与列表
	switch tag {
	case "hr":
		s.Margin = Edges{Px(8), Px(0), Px(8), Px(0)}
		s.BorderStyle = "solid"
		s.BorderWidth = 1
		s.BorderColor = Color{0.5, 0.5, 0.5, 1}
		s.Height = Px(0)
	case "ul", "menu", "dir":
		s.Margin = Edges{Px(16), Px(0), Px(16), Px(0)}
		s.Padding = Edges{Px(0), Px(0), Px(0), Px(40)}
		s.ListStyle = "disc"
	case "ol":
		s.Margin = Edges{Px(16), Px(0), Px(16), Px(0)}
		s.Padding = Edges{Px(0), Px(0), Px(0), Px(40)}
		s.ListStyle = "decimal"
	case "dl":
		s.Margin = Edges{Px(16), Px(0), Px(16), Px(0)}
	case "dd":
		s.Padding = Edges{Px(0), Px(0), Px(0), Px(40)}
	case "blockquote", "figure":
		s.Margin = Edges{Px(16), Px(40), Px(16), Px(40)}
	case "pre":
		s.WhiteSpace = "pre"
		s.Margin = Edges{Px(16), Px(0), Px(16), Px(0)}
	case "fieldset":
		s.Margin = Edges{Px(0), Px(2), Px(0), Px(2)}
		s.Padding = Edges{Px(4), Px(12), Px(8), Px(12)}
		s.BorderStyle = "solid"
		s.BorderWidth = 2
		s.BorderColor = Color{0.75, 0.75, 0.75, 1}
	case "legend":
		s.Padding = Edges{Px(0), Px(2), Px(0), Px(2)}
	case "td", "th":
		s.Padding = Edges{Px(1), Px(1), Px(1), Px(1)}
		if tag == "th" {
			s.TextAlign = "center"
		}
	}

	// 4. 标题、段落、body 的字号与外边距
	switch tag {
	case "h1":
		s.FontSize = 32
		s.FontWeight = 700
		s.Margin = Edges{Px(21), Px(0), Px(21), Px(0)}
	case "h2":
		s.FontSize = 24
		s.FontWeight = 700
		s.Margin = Edges{Px(20), Px(0), Px(20), Px(0)}
	case "h3":
		s.FontSize = 18
		s.FontWeight = 700
		s.Margin = Edges{Px(16), Px(0), Px(16), Px(0)}
	case "h4":
		s.FontSize = 16
		s.FontWeight = 700
		s.Margin = Edges{Px(14), Px(0), Px(14), Px(0)}
	case "h5":
		s.FontSize = 13
		s.FontWeight = 700
		s.Margin = Edges{Px(12), Px(0), Px(12), Px(0)}
	case "h6":
		s.FontSize = 11
		s.FontWeight = 700
		s.Margin = Edges{Px(10), Px(0), Px(10), Px(0)}
	case "p":
		s.Margin = Edges{Px(16), Px(0), Px(16), Px(0)}
	case "body":
		s.Margin = Edges{Px(8), Px(8), Px(8), Px(8)}
	}
}

// hiddenInClosedDetails 判断节点是否位于未展开 <details> 的隐藏内容中。
// 关闭状态下仅 <details> 的第一个 <summary> 子元素及其后代可见。
func hiddenInClosedDetails(n *dom.Node) bool {
	if n == nil || n.Type != dom.ElementNode {
		return false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type != dom.ElementNode || p.Tag != "details" {
			continue
		}
		if _, open := p.Attr["open"]; open {
			continue
		}
		if !withinFirstSummary(n, p) {
			return true
		}
	}
	return false
}

func withinFirstSummary(n, details *dom.Node) bool {
	var summary *dom.Node
	for _, c := range details.Children {
		if c.Type == dom.ElementNode && c.Tag == "summary" {
			summary = c
			break
		}
	}
	if summary == nil {
		return false
	}
	for cur := n; cur != nil; cur = cur.Parent {
		if cur == summary {
			return true
		}
		if cur == details {
			return false
		}
	}
	return false
}
