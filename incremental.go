package main

import (
	"strings"

	"gobrowser/internal/base"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

// frameResult 是增量管线一帧的输出。
type frameResult struct {
	Styles       map[*dom.Node]css.ComputedStyle
	Pseudos      map[*dom.Node]css.PseudoStyles
	Box          *layout.Box
	Mode         string // "full" | "style-delta" | "visual-only" | "subtree-layout"
	Recalculated int    // 本次增量重算的节点数（full 时为整树节点数）
}

// incrementalPipeline 维护样式表与上一帧的样式/布局缓存，按变更影响级别分层增量：
//   - 样式表变化 / 视口变化 / 关系选择器 / 动画激活 → 全量
//   - 仅视觉属性变化 → 跳过 Layout，仅刷新 Box.Style 后重绘
//   - 存在布局隔离边界 → 只重排受影响的子树
//   - 其余 → 全量重排，保证正确性
type incrementalPipeline struct {
	doc      *dom.Document
	loader   base.Loader
	baseRef  string
	Measurer layout.Measurer
	Images   layout.ImageProvider
	Baseline layout.FontBaselineProvider

	cssEngine  *css.Engine
	styleSig   string
	prevStyles map[*dom.Node]css.ComputedStyle
	prevPseudo map[*dom.Node]css.PseudoStyles
	prevBox    *layout.Box
	prevW      int
	prevH      int
}

// styleSignature 生成样式表内容签名，用于检测 <style>/<link> 的运行时变更。
func styleSignature(doc *dom.Document) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			return
		}
		switch n.Tag {
		case "style":
			b.WriteString("S:")
			b.WriteString(n.TextContent())
			b.WriteByte(';')
		case "link":
			rel := strings.ToLower(n.AttrValue("rel"))
			if strings.Contains(rel, "stylesheet") {
				b.WriteString("L:")
				b.WriteString(n.AttrValue("href"))
				b.WriteByte(';')
			}
		}
	})
	return b.String()
}

// Frame 计算一帧的样式与布局结果。applyAnim 在样式计算完成后施加动画/过渡，
// 返回 true 表示动画修改了样式（此时增量基线失效，自动降级全量）。
func (p *incrementalPipeline) Frame(w, h int, env css.MediaEnv,
	applyAnim func(map[*dom.Node]css.ComputedStyle) bool) frameResult {
	if p == nil || p.doc == nil || p.doc.Root == nil {
		return frameResult{Mode: "full"}
	}

	sig := styleSignature(p.doc)
	if p.cssEngine == nil || p.styleSig != sig {
		p.cssEngine = css.NewEngineWithEnv(p.doc, p.loader, p.baseRef, env)
		p.styleSig = sig
		p.prevStyles, p.prevPseudo, p.prevBox = nil, nil, nil
	}
	eng := p.cssEngine
	dirtyRoots := p.doc.TakeDirtyRoots()

	var styles map[*dom.Node]css.ComputedStyle
	var pseudos map[*dom.Node]css.PseudoStyles
	var inv map[*dom.Node]bool
	mode := "full"

	canDelta := p.prevStyles != nil && p.prevBox != nil && w == p.prevW && h == p.prevH && len(dirtyRoots) > 0
	if canDelta {
		inv = eng.CollectInvalidated(p.doc, dirtyRoots)
		if inv != nil {
			styles, pseudos, _ = eng.ComputeDelta(p.doc, float64(w), float64(h), p.prevStyles, p.prevPseudo, inv)
			mode = "style-delta"
		}
	}
	if mode == "full" {
		styles, pseudos = eng.ComputeWithPseudo(p.doc, float64(w), float64(h))
	}

	if applyAnim != nil && applyAnim(styles) && mode != "full" {
		// 动画改写了样式，增量基线不再有效，降级全量重算。
		styles, pseudos = eng.ComputeWithPseudo(p.doc, float64(w), float64(h))
		applyAnim(styles)
		mode = "full"
		inv = nil
	}

	lay := &layout.Engine{Measurer: p.Measurer, Images: p.Images, PseudoStyles: pseudos, Baseline: p.Baseline}
	var box *layout.Box
	if mode == "style-delta" {
		la := layout.Analyze(p.prevStyles, styles, p.prevPseudo, pseudos, inv, p.doc.Root)
		switch {
		case !la.NeedLayout:
			layout.ApplyVisualStyles(p.prevBox, styles)
			box = p.prevBox
			mode = "visual-only"
		case la.LayoutRoot != nil:
			box = lay.LayoutSubtree(p.prevBox, p.doc, styles, la.LayoutRoot, float64(w), float64(h))
			if box == nil {
				box = lay.Layout(p.doc, styles, float64(w), float64(h))
				mode = "full"
			} else {
				mode = "subtree-layout"
			}
		default:
			box = lay.Layout(p.doc, styles, float64(w), float64(h))
			mode = "full"
		}
	} else {
		box = lay.Layout(p.doc, styles, float64(w), float64(h))
	}

	p.prevStyles, p.prevPseudo, p.prevBox = styles, pseudos, box
	p.prevW, p.prevH = w, h
	rec := 0
	if mode == "full" {
		p.doc.Walk(func(*dom.Node) { rec++ })
	} else {
		rec = len(inv)
	}
	return frameResult{Styles: styles, Pseudos: pseudos, Box: box, Mode: mode, Recalculated: rec}
}
