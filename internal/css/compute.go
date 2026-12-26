package css

import (
	"log"
	"sort"
	"strconv"
	"strings"

	"github.com/andybalholm/cascadia"
	"gobrowser/internal/base"
	"gobrowser/internal/dom"
)

// 动态伪类映射到内部属性选择器：属性选择器与伪类同为 (0,1,0) 特异性，
// 且 cascadia 能正确处理 "button:hover span" 这类祖先伪类组合。
// 这些属性由 internal/event 在交互状态变化时设置/移除，不暴露给 JS getAttribute。
const (
	HoverAttr        = "data-gb-hover"
	ActiveAttr       = "data-gb-active"
	FocusAttr        = "data-gb-focus"
	FocusVisibleAttr = "data-gb-focus-visible"
	ValidAttr        = "data-gb-valid"
	InvalidAttr      = "data-gb-invalid"
)

var dynamicPseudoAttrs = strings.NewReplacer(
	":focus-visible", "["+FocusVisibleAttr+"]",
	":hover", "["+HoverAttr+"]",
	":active", "["+ActiveAttr+"]",
	":focus", "["+FocusAttr+"]",
	":invalid", "["+InvalidAttr+"]",
	":valid", "["+ValidAttr+"]",
)

// lineHeightProvider 由宿主注入，按元素自身字体返回 line-height: normal 的像素行高。
// Chrome 依据字体 hhea 指标计算 normal 行高，不同字体族倍数不同，需在样式计算阶段
// 结合该元素实际字体解析（normal 是可继承关键字，不能固定为一个全局倍数）。
var lineHeightProvider func(family string, size float64, weight int, italic bool) float64

// SetLineHeightProvider 注入 normal 行高提供方；传 nil 恢复默认 1.2 倍数。
func SetLineHeightProvider(fn func(family string, size float64, weight int, italic bool) float64) {
	lineHeightProvider = fn
}

// RewriteDynamicPseudo 把 :hover/:focus/:valid/:invalid 等动态伪类改写为内部属性选择器，
// 供 JS 的 matches/closest 等选择器 API 与样式计算保持一致。
func RewriteDynamicPseudo(sel string) string { return dynamicPseudoAttrs.Replace(sel) }

// compiledRule 是带优先级、级联层与源码顺序的已编译规则。
type compiledRule struct {
	sel        cascadia.Sel
	spec       cascadia.Specificity
	order      int
	decls      []Declaration
	isUA       bool
	pseudo     string // "" | "before" | "after" | "placeholder"
	layer      string
	layerOrder int
	layered    bool
}

// compileRules 把样式表中的选择器展开 :is()/:where() 并分离伪元素后编译。
func compileRules(rules []Rule, startOrder int, isUA bool) []compiledRule {
	var out []compiledRule
	order := startOrder
	for _, r := range rules {
		for _, sel := range expandSelectorGroups(rewriteRelativeHas(r.Selector)) {
			base, pseudo := splitPseudoSelector(sel)
			compiled, err := cascadia.Parse(dynamicPseudoAttrs.Replace(base))
			if err != nil {
				continue
			}
			out = append(out, compiledRule{
				sel:        compiled,
				spec:       compiled.Specificity(),
				order:      order,
				decls:      r.Decls,
				isUA:       isUA,
				pseudo:     pseudo,
				layer:      r.Layer,
				layerOrder: r.LayerOrder,
				layered:    r.Layer != "",
			})
			order++
		}
	}
	return out
}

// Engine 持有已解析的样式表，负责为整棵 DOM 树计算样式。
type Engine struct {
	sheetRules    []compiledRule
	fontFaces     []FontFace
	keyframes     map[string][]Keyframe
	propertyRules map[string]PropertyRule
	mediaEnv      MediaEnv
	// relational 表示样式表含跨节点依赖的选择器（:has / 兄弟组合符 / 结构伪类），
	// 此时单个节点的变更可能影响兄弟或祖先的样式，增量级联需保守退化为全量。
	relational bool
}

// uaStylesheet 是 HTML 5.2 表单控件的 UA 默认样式，排在所有作者样式之前。
const uaStylesheet = `
input, textarea, select, button { font-size: 13px; color: #000000; margin: 0; }
input:not([type]), input[type=text], input[type=search], input[type=password],
input[type=email], input[type=url], input[type=tel], input[type=number] {
	display: inline-block; box-sizing: border-box; width: 178px; height: 22px;
	padding: 1px 2px; border: 1px solid #767676; border-radius: 0; background: #ffffff;
}
input[type=checkbox], input[type=radio] {
	display: inline-block; box-sizing: border-box; width: 13px; height: 13px;
	margin: 3px 3px 3px 4px; border: 1px solid #767676; border-radius: 2px; background: #ffffff;
}
input[type=radio] { border-radius: 50%; }
input[type=button], input[type=submit], input[type=reset], button {
	display: inline-block; box-sizing: border-box; height: 26px;
	padding: 2px 10px; border: 1px solid #767676; border-radius: 2px; background: #f0f0f0;
}
input[type=button], input[type=submit], input[type=reset] {
	height: 21px; padding: 1px 6px; font-size: 13.3333px;
}
textarea {
	display: inline-block; box-sizing: border-box; width: 161px;
	padding: 2px 2px; border: 1px solid #767676; border-radius: 0; background: #ffffff;
}
select {
	display: inline-block; box-sizing: border-box; width: 86px; height: 20px;
	padding: 0 16px 0 0; border: 1px solid #767676; border-radius: 0; background: #ffffff;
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

// NewEngineWithEnv 按给定媒体环境解析样式表，支持 @media / @layer / @font-face / @property。
func NewEngineWithEnv(doc *dom.Document, loader base.Loader, pageRef string, env MediaEnv) *Engine {
	e := &Engine{
		mediaEnv:      env,
		keyframes:     make(map[string][]Keyframe),
		propertyRules: make(map[string]PropertyRule),
	}
	order := 0
	e.sheetRules = append(e.sheetRules, compileRules(ParseStylesheet(uaStylesheet), order, true)...)
	order += len(e.sheetRules)
	baseRef := pageRef
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.Tag == "base" && baseRef == pageRef {
			if href := n.AttrValue("href"); href != "" {
				baseRef = base.ResolveURL(pageRef, href)
			}
		}
	})
	var sources []string
	var authorRules []Rule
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
		sources = append(sources, text)
		e.fontFaces = append(e.fontFaces, ParseFontFaces(text)...)
		for name, frames := range ParseKeyframes(text) {
			e.keyframes[name] = frames
		}
		authorRules = append(authorRules, ParseStylesheetWithEnv(text, env)...)
	})
	// 级联层顺序在整份文档内全局共享（跨 <style> 与 <link>）。
	layerOrder := make(map[string]int)
	nextLayer := 0
	for _, r := range authorRules {
		if r.Layer == "" {
			continue
		}
		if _, ok := layerOrder[r.Layer]; !ok {
			layerOrder[r.Layer] = nextLayer
			nextLayer++
		}
	}
	for i := range authorRules {
		if authorRules[i].Layer != "" {
			authorRules[i].LayerOrder = layerOrder[authorRules[i].Layer]
		}
	}
	e.propertyRules = ParsePropertyMap(sources...)
	for _, r := range authorRules {
		if hasRelationalSelector(r.Selector) {
			e.relational = true
			break
		}
	}
	e.sheetRules = append(e.sheetRules, compileRules(authorRules, order, false)...)
	return e
}

// AppendStyleText 在现有样式表之后追加一段作者样式（供 document.write 与动态 <style> 使用）。
// 追加的规则拥有更高的级联顺序，与原样式表保持同一 @layer 次序。
func (e *Engine) AppendStyleText(text string) {
	if e == nil || strings.TrimSpace(text) == "" {
		return
	}
	e.fontFaces = append(e.fontFaces, ParseFontFaces(text)...)
	for name, frames := range ParseKeyframes(text) {
		e.keyframes[name] = frames
	}
	for k, v := range ParsePropertyMap(text) {
		e.propertyRules[k] = v
	}
	rules := ParseStylesheetWithEnv(text, e.mediaEnv)
	layerOrder := make(map[string]int)
	order := len(e.sheetRules)
	for _, r := range rules {
		if r.Layer != "" {
			if _, ok := layerOrder[r.Layer]; !ok {
				layerOrder[r.Layer] = order
				order++
			}
		}
		if hasRelationalSelector(r.Selector) {
			e.relational = true
		}
	}
	for i := range rules {
		if rules[i].Layer != "" {
			rules[i].LayerOrder = layerOrder[rules[i].Layer]
		}
	}
	e.sheetRules = append(e.sheetRules, compileRules(rules, len(e.sheetRules), false)...)
}

// PropertyRules 返回样式表中声明的 @property 注册规则。
func (e *Engine) PropertyRules() map[string]PropertyRule {
	if e == nil {
		return nil
	}
	return e.propertyRules
}

// FontFaces 返回样式表中声明的 @font-face 规则。
func (e *Engine) FontFaces() []FontFace {
	if e == nil {
		return nil
	}
	return e.fontFaces
}

// Keyframes 返回样式表中声明的 @keyframes 规则（名称 → 关键帧列表）。
func (e *Engine) Keyframes() map[string][]Keyframe {
	if e == nil {
		return nil
	}
	return e.keyframes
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
	styles, _ := e.ComputeWithPseudo(doc, viewportW, viewportH)
	return styles
}

// ComputeWithPseudo 同时计算 DOM 节点样式与 ::before / ::after 伪元素样式。
func (e *Engine) ComputeWithPseudo(doc *dom.Document, viewportW, viewportH float64) (map[*dom.Node]ComputedStyle, map[*dom.Node]PseudoStyles) {
	result := make(map[*dom.Node]ComputedStyle)
	pseudos := make(map[*dom.Node]PseudoStyles)
	if doc == nil || doc.Root == nil {
		return result, pseudos
	}
	computeNode(doc.Root, DefaultStyle(), e.sheetRules, e.propertyRules, viewportW, viewportH, result, pseudos)
	return result, pseudos
}

func computeNode(n *dom.Node, inherited ComputedStyle, rules []compiledRule, props map[string]PropertyRule, vw, vh float64, out map[*dom.Node]ComputedStyle, pseudos map[*dom.Node]PseudoStyles) {
	computeNodeVars(n, inherited, rules, props, vw, vh, nil, out, pseudos)
}

// sortRules 按 CASCADE 顺序排列普通声明：UA -> 分层作者（按层顺序）-> 未分层作者，
// 同级内按 specificity 与源码顺序。
func sortRules(matched []compiledRule) {
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		// UA 样式先应用，作者样式后应用并始终覆盖（无论特异性）。
		if a.isUA != b.isUA {
			return a.isUA
		}
		if a.layered != b.layered {
			return a.layered // 分层规则先应用，未分层规则覆盖所有层
		}
		if a.layered && a.layerOrder != b.layerOrder {
			return a.layerOrder < b.layerOrder
		}
		if a.spec != b.spec {
			return a.spec.Less(b.spec)
		}
		return a.order < b.order
	})
}

// sortRulesImportant 按 !important 声明的级联顺序排列：分层 !important 覆盖未分层，
// 且层顺序反转（先声明的层在 !important 中优先级更高）。
func sortRulesImportant(matched []compiledRule) {
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i], matched[j]
		if a.isUA != b.isUA {
			return a.isUA
		}
		if a.layered != b.layered {
			return !a.layered // 未分层先应用，分层 !important 后应用
		}
		if a.layered && a.layerOrder != b.layerOrder {
			return a.layerOrder > b.layerOrder
		}
		if a.spec != b.spec {
			return a.spec.Less(b.spec)
		}
		return a.order < b.order
	})
}

func computeNodeVars(n *dom.Node, inherited ComputedStyle, rules []compiledRule, props map[string]PropertyRule, vw, vh float64, inheritedVars map[string]string, out map[*dom.Node]ComputedStyle, pseudoOut map[*dom.Node]PseudoStyles) {
	// 1. 只有可继承属性从父节点继承；盒模型等非继承属性取 UA 初始值。
	style := DefaultStyle()
	style.Color = inherited.Color
	style.FontSize = inherited.FontSize
	style.FontSizeMedium = inherited.FontSizeMedium
	style.FontWeight = inherited.FontWeight
	style.FontStyle = inherited.FontStyle
	style.FontFamily = inherited.FontFamily
	style.FontFamilyRaw = inherited.FontFamilyRaw
	style.LineHeight = inherited.LineHeight
	style.LineHeightIsNormal = inherited.LineHeightIsNormal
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
	style.TextStrokeWidth = inherited.TextStrokeWidth
	style.TextStrokeColor = inherited.TextStrokeColor
	style.HasTextStroke = inherited.HasTextStroke
	style.Cursor = inherited.Cursor
	style.Inert = inherited.Inert
	if n.Type == dom.ElementNode {
		applyUA(&style, n.Tag)
		_, hidden := n.Attr["hidden"]
		_, dialogOpen := n.Attr["open"]
		_, inert := n.Attr["inert"]
		if inert {
			style.Inert = true
		}
		if hidden || (n.Tag == "dialog" && !dialogOpen) {
			style.Display = "none"
		}
	}

	ctx := ResolveCtx{
		FontSize: style.FontSize, RootFontSize: 16,
		LineHeight: style.FontSize * style.LineHeight, RootLineHeight: 16 * 1.2,
		ViewportW: vw, ViewportH: vh, ContainingW: vw, ContainingH: vh,
	}
	vars := make(map[string]string, len(inheritedVars)+len(props))
	for k, v := range inheritedVars {
		// @property inherits: false 的自定义属性不向子节点继承。
		if p, ok := props[k]; ok && !p.Inherits {
			continue
		}
		vars[k] = v
	}
	for name, p := range props {
		if _, ok := vars[name]; !ok && p.InitialValue != "" {
			vars[name] = p.InitialValue
		}
	}

	// 2. 样式表规则，按 specificity 与源码顺序稳定排序；!important 最后覆盖。
	var matched, beforeRules, afterRules, placeholderRules, scrollbarRules []compiledRule
	var importantMatched, importantPlaceholder, importantScrollbar []compiledRule
	if n.Type == dom.ElementNode && n.HTMLNode() != nil {
		for _, r := range rules {
			if !r.sel.Match(n.HTMLNode()) {
				continue
			}
			switch r.pseudo {
			case "before":
				beforeRules = append(beforeRules, r)
			case "after":
				afterRules = append(afterRules, r)
			case "placeholder":
				placeholderRules = append(placeholderRules, r)
			default:
				if strings.HasPrefix(r.pseudo, "webkit-scrollbar") {
					scrollbarRules = append(scrollbarRules, r)
				} else {
					matched = append(matched, r)
				}
			}
		}
		sortRules(matched)
		sortRules(beforeRules)
		sortRules(afterRules)
		sortRules(placeholderRules)
		sortRules(scrollbarRules)
		importantMatched = append([]compiledRule(nil), matched...)
		sortRulesImportant(importantMatched)
		importantPlaceholder = append([]compiledRule(nil), placeholderRules...)
		sortRulesImportant(importantPlaceholder)
		importantScrollbar = append([]compiledRule(nil), scrollbarRules...)
		sortRulesImportant(importantScrollbar)
		for _, r := range matched {
			applyDecls(&style, &ctx, vars, props, normalDecls(r.decls))
		}
	}

	// 3. 内联 style 覆盖普通样式表规则；!important 中分层规则优先于内联。
	var inlineDecls []Declaration
	if n.Type == dom.ElementNode {
		if raw := n.AttrValue("style"); raw != "" {
			inlineDecls = ParseDeclarations(raw)
			applyDecls(&style, &ctx, vars, props, normalDecls(inlineDecls))
		}
	}
	if n.Type == dom.ElementNode && n.HTMLNode() != nil {
		for _, r := range importantMatched {
			if !r.layered {
				applyDecls(&style, &ctx, vars, props, importantDecls(r.decls))
			}
		}
		if len(inlineDecls) > 0 {
			applyDecls(&style, &ctx, vars, props, importantDecls(inlineDecls))
		}
		for _, r := range importantMatched {
			if r.layered {
				applyDecls(&style, &ctx, vars, props, importantDecls(r.decls))
			}
		}
	}

	// <template> 内容以及关闭的 <details> 中除首个 <summary> 外的后代不参与渲染。
	if n.Type == dom.ElementNode && (n.Tag == "template" || hiddenInClosedDetails(n)) {
		style.Display = "none"
	}

	// 4. 伪元素与 ::placeholder 样式（继承宿主的最终可继承属性）。
	if n.Type == dom.ElementNode && n.HTMLNode() != nil && pseudoOut != nil {
		if len(beforeRules) > 0 {
			if ps := computePseudoStyle(style, vars, props, beforeRules, vw, vh, n, "before"); ps != nil {
				p := pseudoOut[n]
				p.Before = ps
				pseudoOut[n] = p
			}
		}
		if len(afterRules) > 0 {
			if ps := computePseudoStyle(style, vars, props, afterRules, vw, vh, n, "after"); ps != nil {
				p := pseudoOut[n]
				p.After = ps
				pseudoOut[n] = p
			}
		}
		if len(placeholderRules) > 0 && placeholderColorDeclared(placeholderRules) {
			ps := inheritForPseudo(style)
			pctx := ResolveCtx{FontSize: ps.FontSize, RootFontSize: 16,
				LineHeight: ps.FontSize * ps.LineHeight, RootLineHeight: 16 * 1.2,
				ViewportW: vw, ViewportH: vh, ContainingW: vw, ContainingH: vh}
			for _, r := range placeholderRules {
				applyDecls(&ps, &pctx, cloneVars(vars), props, normalDecls(r.decls))
			}
			for _, r := range importantPlaceholder {
				applyDecls(&ps, &pctx, cloneVars(vars), props, importantDecls(r.decls))
			}
			style.PlaceholderColor = ps.Color
			style.HasPlaceholderColor = true
		}
	}

	if len(scrollbarRules) > 0 {
		applyScrollbarPseudoStyles(&style, scrollbarRules, importantScrollbar, vars, props, vw, vh)
	}
	// line-height: normal 按元素自身字体度量解析为倍数（继承时保留 normal 关键字，
	// 因此子元素字号/字体族变化时能重新计算，与 Chrome 一致）。
	if style.LineHeightIsNormal && lineHeightProvider != nil && style.FontSize > 0 {
		// 与 render.normalizeFamily 一致：取逗号分隔的首个族名，去引号并小写。
		fam := style.FontFamilyRaw
		if idx := strings.IndexByte(fam, ','); idx >= 0 {
			fam = fam[:idx]
		}
		fam = strings.ToLower(strings.Trim(strings.TrimSpace(fam), `"'`))
		if lh := lineHeightProvider(fam, style.FontSize, style.FontWeight, style.FontStyle == "italic"); lh > 0 {
			style.LineHeight = lh / style.FontSize
		}
	}
	// textarea 的 rows 属性决定默认高度（HTML 标准默认 rows=2；Chrome UA：
	// rows × 行高 + 上下内边距与边框）。作者显式 height 优先，故仅在 height:auto 时计算。
	// 注意 padding/border 取作者样式覆盖后的实际值（UA 默认 padding:2px 2px 的 +6 不再适用）。
	if n.Type == dom.ElementNode && n.Tag == "textarea" && style.Height.IsAuto() {
		rows := 2
		if r, err := strconv.Atoi(n.AttrValue("rows")); err == nil && r >= 1 && r <= 100 {
			rows = r
		}
		lineH := style.FontSize * 1.15
		contentH := float64(rows) * lineH
		if style.BoxSizing == "content-box" {
			style.Height = Px(contentH)
		} else {
			padV := style.Padding.Top.Resolve(ctx) + style.Padding.Bottom.Resolve(ctx)
			borderV := style.BorderSideWidth[0] + style.BorderSideWidth[2]
			style.Height = Px(contentH + padV + borderV)
		}
	}
	style.CustomProps = cloneVars(vars)
	out[n] = style
	for _, c := range n.Children {
		computeNodeVars(c, style, rules, props, vw, vh, vars, out, pseudoOut)
	}
}

func cloneVars(vars map[string]string) map[string]string {
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		out[k] = v
	}
	return out
}

func computePseudoStyle(host ComputedStyle, vars map[string]string, props map[string]PropertyRule, rules []compiledRule, vw, vh float64, n *dom.Node, kind string) *ComputedStyle {
	ps := inheritForPseudo(host)
	pctx := ResolveCtx{FontSize: ps.FontSize, RootFontSize: 16,
		LineHeight: ps.FontSize * ps.LineHeight, RootLineHeight: 16 * 1.2,
		ViewportW: vw, ViewportH: vh, ContainingW: vw, ContainingH: vh}
	importantRules := append([]compiledRule(nil), rules...)
	sortRulesImportant(importantRules)
	for _, r := range rules {
		applyDecls(&ps, &pctx, cloneVars(vars), props, normalDecls(r.decls))
	}
	for _, r := range importantRules {
		applyDecls(&ps, &pctx, cloneVars(vars), props, importantDecls(r.decls))
	}
	if ps.Display == "none" || ps.Visibility == "hidden" {
		return nil
	}
	content := pseudoContent(rules, n)
	if content == "" {
		return nil
	}
	ps.PseudoContent = content
	return &ps
}

func pseudoContent(rules []compiledRule, n *dom.Node) string {
	content := ""
	for _, r := range rules {
		for _, d := range normalDecls(r.decls) {
			if d.Property == "content" {
				content = resolveContent(d.Value, n)
			}
		}
	}
	for _, r := range rules {
		for _, d := range importantDecls(r.decls) {
			if d.Property == "content" {
				content = resolveContent(d.Value, n)
			}
		}
	}
	return content
}

func placeholderColorDeclared(rules []compiledRule) bool {
	for _, r := range rules {
		for _, d := range r.decls {
			if d.Property == "color" {
				return true
			}
		}
	}
	return false
}

// applyDecls 先收集自定义属性（按 @property 校验类型），再对其余声明展开 var() 并应用。
func applyDecls(s *ComputedStyle, ctx *ResolveCtx, vars map[string]string, props map[string]PropertyRule, decls []Declaration) {
	for _, d := range decls {
		if strings.HasPrefix(d.Property, "--") {
			val := ResolveVars(strings.TrimSpace(d.Value), vars)
			if p, ok := props[d.Property]; ok && !p.Valid(val) {
				if p.InitialValue == "" {
					continue
				}
				val = p.InitialValue
			}
			vars[d.Property] = val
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
	// lh 单位以当前元素计算后的字号与行高为基准。
	ctx.LineHeight = ctx.FontSize * s.LineHeight
	if ctx.RootLineHeight <= 0 {
		ctx.RootLineHeight = 16 * 1.2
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
		// Chrome 对默认 medium 字号的等宽族应用 13px 默认固定字号（font-size: medium 时）；
		// 若祖先已显式设定字号则继承该值，不套用 13px。
		if s.FontSizeMedium {
			s.FontSize = 13
			s.FontSizeMedium = false
		}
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
		s.Margin = Edges{Em(1), Px(0), Em(1), Px(0)}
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
		s.FontSizeMedium = false
		s.FontSize = 32
		s.FontWeight = 700
		s.Margin = Edges{Em(0.67), Px(0), Em(0.67), Px(0)}
	case "h2":
		s.FontSizeMedium = false
		s.FontSize = 24
		s.FontWeight = 700
		s.Margin = Edges{Em(0.83), Px(0), Em(0.83), Px(0)}
	case "h3":
		s.FontSizeMedium = false
		s.FontSize = 18.72 // Chrome UA 1.17em
		s.FontWeight = 700
		s.Margin = Edges{Em(1), Px(0), Em(1), Px(0)}
	case "h4":
		s.FontSizeMedium = false
		s.FontSize = 16
		s.FontWeight = 700
		s.Margin = Edges{Em(1.33), Px(0), Em(1.33), Px(0)}
	case "h5":
		s.FontSizeMedium = false
		s.FontSize = 13.28 // Chrome UA 0.83em
		s.FontWeight = 700
		s.Margin = Edges{Em(1.67), Px(0), Em(1.67), Px(0)}
	case "h6":
		s.FontSizeMedium = false
		s.FontSize = 12 // Chrome UA 0.75em
		s.FontWeight = 700
		s.Margin = Edges{Em(2.33), Px(0), Em(2.33), Px(0)}
	case "p":
		s.Margin = Edges{Em(1), Px(0), Em(1), Px(0)}
	case "body":
		s.Margin = Edges{Px(8), Px(8), Px(8), Px(8)}
	}
}

// applyScrollbarPseudoStyles 应用 ::-webkit-scrollbar / -track / -thumb 外观声明。
func applyScrollbarPseudoStyles(style *ComputedStyle, normal, important []compiledRule, vars map[string]string, props map[string]PropertyRule, vw, vh float64) {
	for _, kind := range []string{"webkit-scrollbar", "webkit-scrollbar-track", "webkit-scrollbar-thumb"} {
		var nr, ir []compiledRule
		for _, r := range normal {
			if r.pseudo == kind {
				nr = append(nr, r)
			}
		}
		for _, r := range important {
			if r.pseudo == kind {
				ir = append(ir, r)
			}
		}
		if len(nr) == 0 && len(ir) == 0 {
			continue
		}
		sb := DefaultStyle()
		ctx := ResolveCtx{
			FontSize: style.FontSize, RootFontSize: 16,
			LineHeight: style.FontSize * style.LineHeight, RootLineHeight: 16 * 1.2,
			ViewportW: vw, ViewportH: vh, ContainingW: vw, ContainingH: vh,
		}
		for _, r := range nr {
			applyDecls(&sb, &ctx, cloneVars(vars), props, normalDecls(r.decls))
		}
		for _, r := range ir {
			applyDecls(&sb, &ctx, cloneVars(vars), props, importantDecls(r.decls))
		}
		switch kind {
		case "webkit-scrollbar":
			w := sb.Width.Resolve(ctx)
			if w <= 0 {
				w = sb.Height.Resolve(ctx)
			}
			if w > 0 && w <= 64 {
				style.ScrollbarWidth = w
			}
		case "webkit-scrollbar-track":
			style.ScrollbarTrackColor = sb.BackgroundColor
			style.HasScrollbarTrackColor = hasBackgroundDecl(nr, ir)
			style.ScrollbarTrackRadius = sb.BorderRadius
		case "webkit-scrollbar-thumb":
			style.ScrollbarThumbColor = sb.BackgroundColor
			style.HasScrollbarThumbColor = hasBackgroundDecl(nr, ir)
			style.ScrollbarThumbRadius = sb.BorderRadius
		}
	}
}

func hasBackgroundDecl(rules ...[]compiledRule) bool {
	for _, group := range rules {
		for _, r := range group {
			for _, d := range r.decls {
				if d.Property == "background" || d.Property == "background-color" {
					return true
				}
			}
		}
	}
	return false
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
