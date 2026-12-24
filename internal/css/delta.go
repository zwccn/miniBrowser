package css

import (
	"strings"

	"gobrowser/internal/dom"
)

// hasRelationalSelector 报告选择器是否含跨节点依赖。
// 这类选择器下，单个节点的属性或结构变更可能改变其兄弟/祖先的匹配结果，
// 使得「只重算脏节点子树」不再等价，必须保守地全量重算样式。
func hasRelationalSelector(sel string) bool {
	s := strings.ToLower(sel)
	for _, p := range []string{
		":has(", ":haschild(",
		":nth-child", ":nth-last-child", ":nth-of-type", ":nth-last-of-type",
		":first-child", ":last-child", ":only-child",
		":first-of-type", ":last-of-type", ":only-of-type", ":empty",
	} {
		if strings.Contains(s, p) {
			return true
		}
	}
	// 顶层（不在 [] 或 () 内）的 + / ~ 为兄弟组合符。
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '(':
			depth++
		case ']', ')':
			if depth > 0 {
				depth--
			}
		case '+', '~':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// NeedsFullStyleRecalc 报告本样式表是否存在跨节点依赖选择器。
func (e *Engine) NeedsFullStyleRecalc() bool {
	return e != nil && e.relational
}

// CollectInvalidated 从变更目标节点集合计算需要重算样式的节点集合。
// 返回 nil 表示必须全量重算（存在跨节点选择器、脏节点游离于文档树、或无脏节点）。
func (e *Engine) CollectInvalidated(doc *dom.Document, dirtyRoots []*dom.Node) map[*dom.Node]bool {
	if e == nil || e.relational || doc == nil || doc.Root == nil || len(dirtyRoots) == 0 {
		return nil
	}
	inv := make(map[*dom.Node]bool)
	for _, root := range dirtyRoots {
		if root == nil {
			continue
		}
		if !inDocument(root, doc.Root) {
			return nil
		}
		markSubtree(root, inv)
	}
	if len(inv) == 0 {
		return nil
	}
	return inv
}

func inDocument(n, root *dom.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p == root {
			return true
		}
	}
	return false
}

func markSubtree(n *dom.Node, inv map[*dom.Node]bool) {
	if inv[n] {
		return // 已覆盖整棵子树，无需重复
	}
	inv[n] = true
	for _, c := range n.Children {
		markSubtree(c, inv)
	}
}

// ComputeDelta 在上一帧样式基础上只重算 invalidated 子树，其余节点直接复用 prev。
// invalidated 为 nil 时退化为全量 ComputeWithPseudo。
// 当每个失效节点的父节点样式在 prev 中有效时（由 CollectInvalidated 保证），
// 结果与 ComputeWithPseudo(doc, vw, vh) 严格等价；recalculated 返回实际重算的节点数。
func (e *Engine) ComputeDelta(doc *dom.Document, vw, vh float64,
	prev map[*dom.Node]ComputedStyle, prevPseudo map[*dom.Node]PseudoStyles,
	invalidated map[*dom.Node]bool) (map[*dom.Node]ComputedStyle, map[*dom.Node]PseudoStyles, int) {
	if e == nil || doc == nil || doc.Root == nil || prev == nil || invalidated == nil {
		s, p := e.computeWithPseudoSafe(doc, vw, vh)
		return s, p, countSubtreeNodes(doc.Root)
	}

	// 剔除已从文档树移除的旧节点，保留其余缓存。
	styles := make(map[*dom.Node]ComputedStyle, len(prev))
	pseudos := make(map[*dom.Node]PseudoStyles, len(prevPseudo))
	doc.Walk(func(n *dom.Node) {
		if st, ok := prev[n]; ok {
			styles[n] = st
		}
		if ps, ok := prevPseudo[n]; ok {
			pseudos[n] = ps
		}
	})

	// 取失效集合中的最高节点（父节点不在失效集合内），各自独立重算子树。
	// computeNodeVars 只依赖父节点的 ComputedStyle（含 CustomProps），因此从
	// 任一节点的父样式出发重算其子树，结果与从根全量级联完全一致。
	recalculated := 0
	for n := range invalidated {
		if n == nil || (n.Parent != nil && invalidated[n.Parent]) {
			continue
		}
		inherited := DefaultStyle()
		var vars map[string]string
		if n.Parent != nil {
			ps, ok := styles[n.Parent]
			if !ok {
				// 父样式缺失，无法安全增量，退化全量。
				s, p := e.computeWithPseudoSafe(doc, vw, vh)
				return s, p, countSubtreeNodes(doc.Root)
			}
			inherited = ps
			vars = ps.CustomProps
		}
		clearPseudoSubtree(n, pseudos)
		computeNodeVars(n, inherited, e.sheetRules, e.propertyRules, vw, vh, vars, styles, pseudos)
		recalculated += countSubtreeNodes(n)
	}
	return styles, pseudos, recalculated
}

func (e *Engine) computeWithPseudoSafe(doc *dom.Document, vw, vh float64) (map[*dom.Node]ComputedStyle, map[*dom.Node]PseudoStyles) {
	if e == nil {
		return map[*dom.Node]ComputedStyle{}, map[*dom.Node]PseudoStyles{}
	}
	return e.ComputeWithPseudo(doc, vw, vh)
}

func clearPseudoSubtree(n *dom.Node, pseudos map[*dom.Node]PseudoStyles) {
	if _, ok := pseudos[n]; ok {
		delete(pseudos, n)
	}
	for _, c := range n.Children {
		clearPseudoSubtree(c, pseudos)
	}
}

func countSubtreeNodes(n *dom.Node) int {
	if n == nil {
		return 0
	}
	c := 1
	for _, ch := range n.Children {
		c += countSubtreeNodes(ch)
	}
	return c
}
