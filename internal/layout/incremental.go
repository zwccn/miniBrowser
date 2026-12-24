package layout

import (
	"reflect"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

// visualOnlyFields 列出不影响布局盒（尺寸、坐标、流、裁剪、滚动条）的纯绘制样式字段。
// 采用白名单：仅当两处样式的全部差异都落在此集合内时，才允许跳过 Layout、
// 直接刷新 Box.Style 后重绘。新增字段默认视为影响布局（保守安全）。
var visualOnlyFields = map[string]bool{
	"Color": true, "BackgroundColor": true, "Opacity": true,
	"TextDecoration": true, "Shadows": true, "TextShadows": true,
	"BackgroundSize": true, "BackgroundPos": true, "BackgroundRepeat": true,
	"BackgroundClip": true, "BackgroundOrigin": true,
	"OutlineStyle": true, "OutlineWidth": true, "OutlineColor": true, "OutlineOffset": true,
	"AccentColor": true, "HasAccentColor": true, "Cursor": true,
	"MixBlendMode": true, "Isolation": true, "Filter": true,
	"PlaceholderColor": true, "HasPlaceholderColor": true,
	"TransformBase": true, "TransTranslate": true, "TransRotate": true, "TransScale": true,
	"TransformOriginX": true, "TransformOriginY": true, "HasTransformOrigin": true,
	"CustomProps": true,
}

// StylesDifferLayout 报告两处样式的差异是否可能影响布局。
// 任一非纯绘制字段不同即返回 true。
func StylesDifferLayout(a, b css.ComputedStyle) bool {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	t := va.Type()
	for i := 0; i < va.NumField(); i++ {
		name := t.Field(i).Name
		if visualOnlyFields[name] {
			continue
		}
		if !reflect.DeepEqual(va.Field(i).Interface(), vb.Field(i).Interface()) {
			return true
		}
	}
	return false
}

// Invalidation 描述一次 DOM 变更对布局的影响级别。
type Invalidation struct {
	NeedLayout bool
	NeedPaint  bool
	// LayoutRoot 非 nil 时表示只需重排该隔离边界子树；
	// NeedLayout=true 且 LayoutRoot=nil 表示须全量重排。
	LayoutRoot *dom.Node
}

// Analyze 根据样式的实际变化决定布局影响级别。
// candidates 为样式发生变化的节点集合（通常取增量级联的失效子树）。
// oldStyles / newStyles 为变更前后两份完整样式表。
func Analyze(oldStyles, newStyles map[*dom.Node]css.ComputedStyle,
	oldPseudo, newPseudo map[*dom.Node]css.PseudoStyles,
	candidates map[*dom.Node]bool, docRoot *dom.Node) Invalidation {
	inv := Invalidation{NeedPaint: true}
	if docRoot == nil {
		inv.NeedLayout = true
		return inv
	}
	var layoutChanged []*dom.Node
	commonBoundary := (*dom.Node)(nil)
	boundaryConsistent := true
	for n := range candidates {
		if n == nil {
			continue
		}
		old, hadOld := oldStyles[n]
		cur, hasCur := newStyles[n]
		diff := !hadOld || !hasCur || StylesDifferLayout(old, cur) ||
			!reflect.DeepEqual(oldPseudo[n], newPseudo[n])
		if !diff {
			continue
		}
		layoutChanged = append(layoutChanged, n)
		b := findIsolationBoundary(n, oldStyles, newStyles)
		if b == nil {
			boundaryConsistent = false
		} else if commonBoundary == nil {
			commonBoundary = b
		} else if commonBoundary != b {
			boundaryConsistent = false
		}
	}
	if len(layoutChanged) == 0 {
		// 仅视觉属性变化（或无变化）：跳过 Layout，刷新 Box.Style 后重绘。
		return inv
	}
	inv.NeedLayout = true
	if boundaryConsistent && commonBoundary != nil {
		inv.LayoutRoot = commonBoundary
	}
	return inv
}

// findIsolationBoundary 从 n 向上回溯，寻找最近的布局隔离边界。
// 隔离边界要求：显式 height + overflow != visible（尺寸固定、建立 BFC、裁剪溢出），
// 边界自身样式未发生布局变化，且子树内无 absolute/fixed/sticky 元素
// （避免破坏全局 positioned/sticky 列表）。
func findIsolationBoundary(n *dom.Node, oldStyles, newStyles map[*dom.Node]css.ComputedStyle) *dom.Node {
	for p := n; p != nil; p = p.Parent {
		st, ok := newStyles[p]
		if !ok || st.Height.IsAuto() || st.Overflow == "visible" {
			continue
		}
		if StylesDifferLayout(oldStyles[p], st) {
			continue
		}
		if subtreeHasPositioned(p, newStyles) {
			return nil
		}
		return p
	}
	return nil
}

func subtreeHasPositioned(n *dom.Node, styles map[*dom.Node]css.ComputedStyle) bool {
	if n == nil {
		return false
	}
	if st, ok := styles[n]; ok {
		if st.Position == "absolute" || st.Position == "fixed" || st.Position == "sticky" {
			return true
		}
	}
	for _, c := range n.Children {
		if subtreeHasPositioned(c, styles) {
			return true
		}
	}
	return false
}

// ApplyVisualStyles 将新样式同步到旧 Box 树，供跳过 Layout 的视觉-only 变更使用。
// 布局盒坐标、裁剪、滚动状态均保持不变，仅更新绘制所需样式。
func ApplyVisualStyles(root *Box, styles map[*dom.Node]css.ComputedStyle) {
	if root == nil {
		return
	}
	if root.Node != nil {
		if st, ok := styles[root.Node]; ok {
			root.Style = st
		}
	}
	for _, c := range root.Children {
		ApplyVisualStyles(c, styles)
	}
}

// LayoutSubtree 在旧 Box 树上只重排 boundary 对应的子树，其余 Box 保持不变。
// 要求 boundary 满足 findIsolationBoundary 的隔离条件，从而其自身 Rect 与外层盒属性
// 与全量布局一致。返回 nil 表示无法安全局部重排，调用方须降级全量。
func (e *Engine) LayoutSubtree(prev *Box, doc *dom.Document,
	styles map[*dom.Node]css.ComputedStyle, boundary *dom.Node,
	viewportW, viewportH float64) *Box {
	if e == nil || prev == nil || boundary == nil || doc == nil || doc.Root == nil {
		return nil
	}
	index := make(map[*dom.Node]*Box)
	collectBoxIndex(prev, index)
	oldB, ok := index[boundary]
	if !ok || oldB.Parent == nil || oldB.Style.Overflow == "visible" || oldB.Style.Height.IsAuto() {
		return nil
	}
	if subtreeHasPositioned(boundary, styles) {
		return nil
	}

	s := &layoutSession{Engine: e, viewportW: viewportW, viewportH: viewportH}
	newB := s.buildBox(boundary, styles, oldB.Parent, oldB.StackZ)
	if newB == nil {
		return nil
	}
	// 边界自身的外层盒属性由父级决定，与子树内容无关，直接沿用。
	newB.Margin, newB.Padding = oldB.Margin, oldB.Padding
	newB.BorderWidth, newB.BorderRadius = oldB.BorderWidth, oldB.BorderRadius
	ctx := css.ResolveCtx{
		FontSize: oldB.Style.FontSize, RootFontSize: 16,
		ViewportW: viewportW, ViewportH: viewportH,
		ContainingW: oldB.Rect.W,
	}
	s.layoutBoxContent(newB, oldB.Rect.X, oldB.Rect.Y, oldB.Rect.W, viewportH, ctx, 0)
	newB.Clip = oldB.Clip
	newB.Scrollable, newB.ClientW, newB.ClientH = oldB.Scrollable, oldB.ClientW, oldB.ClientH
	newB.ContentW, newB.ContentH = oldB.ContentW, oldB.ContentH
	newB.HasVScroll, newB.HasHScroll = oldB.HasVScroll, oldB.HasHScroll

	p := oldB.Parent
	for i, c := range p.Children {
		if c == oldB {
			p.Children[i] = newB
			break
		}
	}
	// 复现全量 buildBox 的编号顺序，重排整棵树的 PaintOrder。
	renumberPaintOrder(prev)
	// 滚动内容尺寸只依赖 Box 树本身，重跑以与全量保持一致。
	s.finalizeScroll(prev, viewportW, viewportH)
	return prev
}

// renumberPaintOrder 按 buildBox 的先序编号规则（父 → 真实子节点 → 合成伪元素）
// 重排整棵 Box 树的 PaintOrder。同一 *dom.Node 的多个拆分文本盒共享编号，
// 与全量布局完全一致。
func renumberPaintOrder(root *Box) {
	order := 0
	seen := make(map[*dom.Node]int)
	var assign func(*Box)
	assign = func(b *Box) {
		if b == nil {
			return
		}
		if b.Node != nil {
			if po, ok := seen[b.Node]; ok {
				b.PaintOrder = po
			} else {
				order++
				seen[b.Node] = order
				b.PaintOrder = order
			}
		}
		for _, c := range b.Children {
			if c.Pseudo == "" {
				assign(c)
			}
		}
		for _, c := range b.Children {
			if c.Pseudo != "" {
				assign(c)
			}
		}
	}
	assign(root)
}

func collectBoxIndex(b *Box, out map[*dom.Node]*Box) {
	if b == nil {
		return
	}
	if b.Node != nil {
		out[b.Node] = b
	}
	for _, c := range b.Children {
		collectBoxIndex(c, out)
	}
}
