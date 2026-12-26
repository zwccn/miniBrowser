// Package layout 实现盒模型布局引擎。
// 通过 Measurer / StyledMeasurer 接口向渲染层索取文本度量，避免依赖具体图形库。
package layout

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"unicode"

	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

// Measurer 由渲染层实现，返回给定文本在指定字号下的宽高。
type Measurer interface {
	MeasureText(s string, fontSize float64, fontWeight int) (w, h float64)
}

// StyledMeasurer 是可选接口，支持斜体与等宽字体的精确度量。
type StyledMeasurer interface {
	MeasureTextStyled(s string, fontSize float64, fontWeight int, italic, mono bool) (w, h float64)
}

// FamilyStyledMeasurer 是可选接口，在 StyledMeasurer 基础上额外传入 font-family
// 列表，使布局度量与绘制选用同一字体族（否则系统字体下换行宽度会与绘制不符）。
type FamilyStyledMeasurer interface {
	MeasureTextFamily(s string, fontSize float64, fontWeight int, italic, mono bool, family string) (w, h float64)
}

// ImageProvider 是可选接口，为 <img> 提供图片与固有尺寸。
type ImageProvider interface {
	LoadImage(src string) (img image.Image, w, h float64, ok bool)
}

// Rect 是绝对坐标矩形（相对视口左上角）。
type Rect struct {
	X, Y, W, H float64
}

// ControlKind 标识表单控件类型（替换元素，不参与常规子节点流）。
type ControlKind uint8

const (
	ControlNone ControlKind = iota
	ControlText
	ControlPassword
	ControlButton
	ControlCheckbox
	ControlRadio
	ControlTextarea
	ControlSelect
)

// Box 是渲染树节点，一个 DOM 节点对应一个 Box。
type Box struct {
	Node             *dom.Node
	Parent           *Box // 父 Box，供事件冒泡与命中测试向上回溯
	Style            css.ComputedStyle
	Rect             Rect // 内容盒的绝对坐标与尺寸
	Margin           css.Rect
	Padding          css.Rect
	BorderWidth      float64
	BorderRadius     float64
	Text             string // 仅文本节点有值
	Children         []*Box
	Display          string // "block" | "inline" | "inline-block" | "list-item" | "none"
	MarkerText       string // 列表项标记
	MarkerX          float64
	MarkerY          float64
	Image            image.Image   // <img> 替换元素图片
	Background       image.Image   // CSS background-image: url(...)
	BackgroundImages []image.Image // 多背景各图层图片（按 BackgroundLayers 索引）
	ImageAlt         string        // 图片加载失败时的替代文本
	Control          ControlKind   // 表单控件类型
	ControlText      string        // 控件显示文本（value / 按钮文字 / 选中项文字）
	Placeholder      bool          // ControlText 为 ::placeholder 提示文本
	PaintOrder       int           // 文档序，供 paint 在同 z-index 时稳定排序
	Pseudo           string        // "before" | "after" | ""（合成伪元素盒，编号位于真实子节点之后）
	StackZ           int           // 所属 stacking context 的 z-index（简化模型）
	StaticX          float64       // 静态流位置（absolute 的 auto 偏移回退）
	StaticY          float64
	IsFlexItem       bool
	Modal            bool            // showModal() 打开的 <dialog>
	Backdrop         *Rect           // 模态遮罩区域（由布局阶段填充）
	Canvas           *canvas.Surface // <canvas> 2D 绘图表面

	// CSS 2.1 §17.6.2 折叠边框模型的单元格边框（上/右/下/左）
	CollapseMode    bool
	CollapseRect    Rect // 单元格外框（网格交叉点围成的矩形）
	CollapseBorders [4]BorderEdge

	// CSS 2.1 §11.1.1 Overflow 裁剪与滚动偏移
	Clip                   *Rect // padding box 裁剪区（nil 表示不裁剪）
	ScrollX, ScrollY       float64
	Scrollable             bool    // 可滚动容器（overflow != visible 或溢出的文档根）
	ContentW, ContentH     float64 // 内容尺寸（含 padding，相对 padding box 原点）
	ClientW, ClientH       float64 // 可见的 padding box 尺寸
	HasVScroll, HasHScroll bool    // 是否需要绘制纵向/横向滚动条
}

// BorderEdge 是折叠边框模型中单条已消解冲突的边框。
type BorderEdge struct {
	Width    float64
	Color    css.Color
	Priority int // 3=cell, 2=row, 1=table
	Draw     bool
}

// Engine 持有布局依赖。
// FontBaselineProvider 返回给定字体样式、字号的 hhea ascent 与 descent（像素），
// 供 inline-block 行内基线对齐使用；nil 时回退 0.85/0.2 倍字号近似。
type FontBaselineProvider func(family string, size float64, weight int, italic bool) (ascent, descent float64)

type Engine struct {
	Measurer     Measurer
	Images       ImageProvider
	PseudoStyles map[*dom.Node]css.PseudoStyles
	Baseline     FontBaselineProvider
}

// layoutSession 保存单次 Layout 的会话状态，避免把可变状态放在 Engine 上。
type layoutSession struct {
	*Engine
	viewportW, viewportH float64
	positioned           []*Box // 绝对/固定定位盒，常规流结束后统一摆放
	sticky               []*Box // sticky 盒，在常规流结束后按视口/约束矩形调整
	paintOrder           int
	skipTop              map[*Box]bool // 父子 margin-top 折叠链上需跳过自身 margin-top 的首子
	root                 *Box          // 根元素盒：根 margin 不与子代折叠（CSS 2.1 §8.3.1）
}

// Layout 从 DOM 树与 ComputedStyle 生成渲染树（Box 树）。
func (e *Engine) Layout(doc *dom.Document, styles map[*dom.Node]css.ComputedStyle, viewportW, viewportH float64) *Box {
	if doc == nil || doc.Root == nil {
		return nil
	}
	s := &layoutSession{Engine: e, viewportW: viewportW, viewportH: viewportH}
	root := s.buildBox(doc.Root, styles, nil, 0)
	if root == nil {
		return nil
	}
	s.root = root
	ctx := css.ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: viewportW, ViewportH: viewportH, ContainingW: viewportW}
	s.layoutBox(root, 0, 0, viewportW, viewportH, ctx)
	s.layoutPositioned(root, ctx)
	s.finalizeScroll(root, viewportW, viewportH)
	return root
}

// buildBox 把 DOM 树映射为 Box 树，跳过 display:none 的节点。
func (s *layoutSession) buildBox(n *dom.Node, styles map[*dom.Node]css.ComputedStyle, parent *Box, stackZ int) *Box {
	style := styles[n]
	if style.Display == "none" {
		return nil
	}
	// CSS 2.1 §9.7：absolute / fixed 定位使 display:inline 块化，
	// 以便 width/height 生效（如 position:fixed 的 HUD 四角装饰）。
	if (style.Position == "absolute" || style.Position == "fixed") && style.Display == "inline" {
		style.Display = "block"
	}
	z := stackZ
	if style.Position != "static" && !style.ZIndexAuto {
		z = style.ZIndex
	} else if style.Position == "sticky" {
		// sticky 在 z-index:auto 时仍应绘制于普通流内容之上（CSS 2.1 Appendix E）
		z = 1
	}
	_, modalAttr := n.Attr["data-gb-modal"]
	modal := n.Type == dom.ElementNode && n.Tag == "dialog" && modalAttr
	if modal {
		z = math.MaxInt32 / 2
		style.Position = "fixed"
	}
	s.paintOrder++
	b := &Box{
		Node:       n,
		Parent:     parent,
		Style:      style,
		Display:    style.Display,
		PaintOrder: s.paintOrder,
		StackZ:     z,
		Modal:      modal,
		ScrollX:    n.ScrollX,
		ScrollY:    n.ScrollY,
	}
	if n.Type == dom.TextNode {
		b.Text = n.Text
		return b
	}
	if ctrl, text := controlInfo(n); ctrl != ControlNone {
		b.Control, b.ControlText = ctrl, text
		if text == "" && (n.Tag == "input" || n.Tag == "textarea") {
			if ph := n.AttrValue("placeholder"); ph != "" {
				b.ControlText = ph
				b.Placeholder = true
			}
		}
		return b
	}
	if n.Tag == "canvas" {
		if n.Canvas == nil {
			w, h := canvasAttrSize(n)
			n.Canvas = canvas.New(w, h)
		}
		b.Canvas = n.Canvas
		return b // 后备内容在支持 canvas 时不渲染
	}
	if n.Tag == "svg" {
		// 内联 SVG 作为独立绘制表面，由 paint 层按 viewBox 与盒尺寸生成绘图命令。
		return b
	}
	for _, c := range n.Children {
		if cb := s.buildBox(c, styles, b, z); cb != nil {
			b.Children = append(b.Children, cb)
		}
	}
	// ::before / ::after 伪元素：以合成文本盒参与常规行内流。
	if ps, ok := s.PseudoStyles[n]; ok && n.Type == dom.ElementNode {
		replaced := b.Control != ControlNone || n.Tag == "img" || n.Tag == "canvas"
		if !replaced {
			var before, after *Box
			if ps.Before != nil {
				before = &Box{
					Node:       &dom.Node{Type: dom.TextNode, Text: ps.Before.PseudoContent},
					Parent:     b,
					Style:      *ps.Before,
					Display:    ps.Before.Display,
					Text:       ps.Before.PseudoContent,
					PaintOrder: s.paintOrder + 1,
					Pseudo:     "before",
					StackZ:     z,
				}
				s.paintOrder++
			}
			if ps.After != nil {
				after = &Box{
					Node:       &dom.Node{Type: dom.TextNode, Text: ps.After.PseudoContent},
					Parent:     b,
					Style:      *ps.After,
					Display:    ps.After.Display,
					Text:       ps.After.PseudoContent,
					PaintOrder: s.paintOrder + 1,
					Pseudo:     "after",
					StackZ:     z,
				}
				s.paintOrder++
			}
			if before != nil || after != nil {
				children := make([]*Box, 0, len(b.Children)+2)
				if before != nil {
					children = append(children, before)
				}
				children = append(children, b.Children...)
				if after != nil {
					children = append(children, after)
				}
				b.Children = children
			}
		}
	}
	return b
}

// flowCtx 是块级流与行内流共用的布局游标。
type flowCtx struct {
	x, y           float64            // 当前内容区起点（绝对坐标）
	contentW       float64            // 父内容盒宽度
	inlineX        float64            // 当前行内游标 x
	inlineY        float64            // 当前行内基线 y
	inlineMaxH     float64            // 当前行最大高度
	lineBoxes      []*Box             // 当前行已定位的原子盒（文本或 inline-block）
	wrappers       []*Box             // 当前行的行内包装盒（用于对齐后重算包围盒）
	baselineIt     []lineBaselineItem // 行内含 inline-block 时的基线对齐项
	hasInlineBlock bool               // 当前行是否含 inline-block（决定是否启用基线对齐）
	viewportH      float64
	ctx            css.ResolveCtx
	align          string // text-align
	floats         *floatContext

	prevBottomMargin float64 // 上一个块级子节点的下外边距（用于折叠）
	canCollapse      bool    // 当前容器是否允许与相邻子节点折叠
	indentDone       bool    // 当前行是否已应用 text-indent
}

// lineBaselineItem 记录行内一个原子盒的基线信息，供 flushInline 做 CSS 基线对齐。
type lineBaselineItem struct {
	box              *Box
	baselineFromTop  float64 // 基线相对行盒顶 fc.y 的距离（未平移前）
	offsetFromBoxTop float64 // 盒顶（margin box 顶）到基线的距离
	descent          float64 // 盒底到基线的距离
	va               string  // vertical-align
}

// lineBounds 返回当前行在浮动避让后的可用左右边界（绝对坐标）。
func (fc *flowCtx) lineBounds() (float64, float64) {
	if fc.floats == nil {
		return fc.x, fc.x + fc.contentW
	}
	y := fc.y + fc.inlineMaxH*0.5
	l, r := fc.floats.insetsAt(y)
	left := fc.x + l
	right := fc.x + fc.contentW - r
	if right < left {
		right = left
	}
	return left, right
}

// layoutBox 计算外层盒（margin/border/padding/width）并布局其内容。
func (s *layoutSession) layoutBox(b *Box, originX, originY, availW, viewportH float64, ctx css.ResolveCtx) {
	childCtx := ctx
	childCtx.ContainingW = availW
	// em 单位的 margin/padding 以元素自身字号为基准（CSS 规范），
	// 而非父级字号；否则 UA 的 h1/p 等 em 外边距会被算错。
	if b.Style.FontSize > 0 {
		childCtx.FontSize = b.Style.FontSize
	}
	mar := b.Style.Margin.Resolve(childCtx)
	// 父子 margin-top 折叠链上的首子已把 margin-top 让渡给祖先的 margin box。
	if s.skipTop[b] {
		mar.Top = 0
	}
	pad := b.Style.Padding.Resolve(childCtx)
	bw := b.Style.BorderWidth
	b.Margin = mar
	b.Padding = pad
	b.BorderWidth = bw
	b.BorderRadius = b.Style.BorderRadius

	outerX := originX + mar.Left
	outerY := originY + mar.Top
	outerW := availW - mar.Left - mar.Right
	if b.Canvas != nil && b.Style.Width.IsAuto() {
		outerW = float64(b.Canvas.Width) + pad.Left + pad.Right + bw*2
		if outerW > availW-mar.Left-mar.Right {
			outerW = availW - mar.Left - mar.Right
		}
	}
	if !b.Style.Width.IsAuto() {
		w := b.Style.Width.Resolve(childCtx)
		if b.Style.BoxSizing == "border-box" {
			outerW = w
		} else {
			outerW = w + pad.Left + pad.Right + bw*2
		}
		if outerW > availW-mar.Left-mar.Right {
			outerW = availW - mar.Left - mar.Right
		}
	}
	if !b.Style.MaxWidth.IsAuto() {
		maxW := b.Style.MaxWidth.Resolve(childCtx)
		if b.Style.BoxSizing == "border-box" {
			if maxW < outerW {
				outerW = maxW
			}
		} else if maxW+pad.Left+pad.Right+bw*2 < outerW {
			outerW = maxW + pad.Left + pad.Right + bw*2
		}
	}
	if !b.Style.MinWidth.IsAuto() {
		minW := b.Style.MinWidth.Resolve(childCtx)
		if b.Style.BoxSizing == "border-box" {
			if minW > outerW {
				outerW = minW
			}
		} else if minW+pad.Left+pad.Right+bw*2 > outerW {
			outerW = minW + pad.Left + pad.Right + bw*2
		}
	}
	if outerW < 0 {
		outerW = 0
	}
	contentX := outerX + bw + pad.Left
	contentY := outerY + bw + pad.Top
	contentW := outerW - pad.Left - pad.Right - bw*2
	if contentW < 0 {
		contentW = 0
	}
	// CSS 2.1 §8.3.1：无边框/内边距/未建立 BFC 的块盒，其 margin-top
	// 与首个 in-flow 块级子的 margin-top 折叠为 max，并沿首子链级联。
	// 抬高只在链的最顶端（未被跳过的盒）发生一次，链上首子跳过自身 margin-top。
	if b != s.root && !s.skipTop[b] {
		if chainTop, first := s.collapseTopChain(b, childCtx); first != nil && chainTop > mar.Top {
			mar.Top = chainTop
			b.Margin = mar
			contentY = originY + mar.Top + bw + pad.Top
		}
	}
	s.layoutBoxContent(b, contentX, contentY, contentW, viewportH, ctx, 0)
}

// canCollapseWithChildren 判断盒 b 是否允许与首/末 in-flow 块级子折叠垂直 margin：
// 无边框、无上下内边距、未建立 BFC（overflow != visible、flex/grid/inline-block 等）。
// 必须基于 Style 而非已解析的 b.Padding：折叠链在父布局阶段提前评估子盒，
// 此时子盒尚未 layoutBox，其 b.Padding 仍为零值。
func canCollapseWithChildren(b *Box, ctx css.ResolveCtx) bool {
	if b.Style.BorderWidth > 0 || b.Style.BorderStyle != "none" {
		return false
	}
	c := ctx
	if b.Style.FontSize > 0 {
		c.FontSize = b.Style.FontSize
	}
	if b.Style.Padding.Top.Resolve(c) > 0 || b.Style.Padding.Bottom.Resolve(c) > 0 {
		return false
	}
	if b.Style.Overflow != "visible" {
		return false
	}
	// float / absolute / fixed 建立 BFC，不与子折叠；inline-block 同理。
	if b.Style.Float != "none" || b.Style.Position == "absolute" || b.Style.Position == "fixed" {
		return false
	}
	switch b.Display {
	case "block", "list-item":
	default:
		return false
	}
	return true
}

// firstInFlowBlockChild 返回 b 的首个 in-flow 块级子；若首个可见内容之前有
// 行内文本、inline-block 或 clear 打断则返回 nil（纯空白文本节点不影响折叠）。
func (s *layoutSession) firstInFlowBlockChild(b *Box) *Box {
	for _, c := range b.Children {
		if c.Style.Position == "absolute" || c.Style.Position == "fixed" || c.Style.Float != "none" {
			continue
		}
		if c.Node != nil && c.Node.Type == dom.TextNode && strings.TrimSpace(c.Text) == "" {
			continue
		}
		if c.Style.Clear != "none" {
			return nil
		}
		switch c.Display {
		case "block", "list-item", "flex", "grid", "table":
			return c
		default:
			return nil
		}
	}
	return nil
}

// collapseTopChain 沿首 in-flow 块级子链收集可折叠的 margin-top，返回链上最大值
// 与首个块级子；同时把链上每个首子标记到 skipTop（布局时跳过其自身 margin-top）。
func (s *layoutSession) collapseTopChain(b *Box, ctx css.ResolveCtx) (float64, *Box) {
	if !canCollapseWithChildren(b, ctx) {
		return 0, nil
	}
	c := s.firstInFlowBlockChild(b)
	if c == nil {
		return 0, nil
	}
	if s.skipTop == nil {
		s.skipTop = make(map[*Box]bool)
	}
	s.skipTop[c] = true
	childCtx := ctx
	if c.Style.FontSize > 0 {
		childCtx.FontSize = c.Style.FontSize
	}
	best := c.Style.Margin.Top.Resolve(childCtx)
	if deeper, _ := s.collapseTopChain(c, childCtx); deeper > best {
		best = deeper
	}
	return best, c
}

// layoutBoxContent 在已知内容盒位置与宽度的前提下布局子节点，并确定内容盒高度。
// forcedH > 0 时强制内容高度（用于绝对定位与 Flex 交叉轴 stretch）。
func (s *layoutSession) layoutBoxContent(b *Box, contentX, contentY, contentW, viewportH float64, ctx css.ResolveCtx, forcedH float64) {
	defer s.applyOverflowClip(b)
	defer s.applyRelativeOffset(b)
	defer s.finalizeBoxHeight(b, ctx)
	if s.Engine != nil && s.Engine.Images != nil {
		if b.Style.BackgroundImage.Kind == "url" {
			if img, _, _, ok := s.Engine.Images.LoadImage(b.Style.BackgroundImage.URL); ok {
				b.Background = img
			}
		}
		if len(b.Style.BackgroundLayers) > 1 {
			b.BackgroundImages = make([]image.Image, len(b.Style.BackgroundLayers))
			for i, layer := range b.Style.BackgroundLayers {
				if layer.Image.Kind == "url" {
					if img, _, _, ok := s.Engine.Images.LoadImage(layer.Image.URL); ok {
						b.BackgroundImages[i] = img
					}
				}
			}
		}
	}
	fc := &flowCtx{
		x: contentX, y: contentY, contentW: contentW,
		inlineX: contentX, inlineY: contentY,
		viewportH: viewportH,
		ctx:       css.ResolveCtx{FontSize: b.Style.FontSize, RootFontSize: ctx.RootFontSize, ViewportW: ctx.ViewportW, ViewportH: viewportH, ContainingW: contentW},
		align:     b.Style.TextAlign,
		floats:    newFloatContext(contentX, contentX+contentW),
		canCollapse: b.Style.BorderWidth == 0 && b.Padding.Top == 0 &&
			b.Padding.Bottom == 0 && b.Style.BorderStyle == "none",
	}
	b.Rect = Rect{X: contentX, Y: contentY, W: contentW, H: 0}

	// Flex 匿名文本项：文本节点作为 flex item 直接进入本函数（不再经过父级行内流），
	// 需自行应用 text-transform 与行盒高度；否则 H=0 会被渲染层裁剪判定丢弃。
	if b.Node != nil && b.Node.Type == dom.TextNode && b.Text != "" {
		switch b.Style.TextTransform {
		case "uppercase":
			b.Text = strings.ToUpper(b.Text)
		case "lowercase":
			b.Text = strings.ToLower(b.Text)
		case "capitalize":
			b.Text = capitalizeWords(b.Text)
		}
		b.Text = strings.TrimSpace(b.Text)
		lineH := forcedH
		if lineH <= 0 {
			lineH = b.Style.FontSize * b.Style.LineHeight
			if lineH <= 0 {
				lineH = b.Style.FontSize * 1.2
			}
		}
		b.Rect = Rect{X: contentX, Y: contentY, W: contentW, H: lineH}
		return
	}

	// 替换元素 <img>：按固有尺寸与属性/CSS 宽高计算显示尺寸
	if b.Node != nil && b.Node.Tag == "img" {
		s.applyImage(b, contentX, contentY, contentW, fc.ctx)
		if forcedH > 0 {
			b.Rect.H = forcedH
		}
		return
	}

	// 表格：CSS 2.1 §17 fixed 布局子集（支持 colspan/rowspan）
	if b.Display == "table" {
		s.layoutTable(b, contentX, contentY, contentW, viewportH, ctx, forcedH)
		return
	}

	// 替换元素 <canvas>：固有尺寸取 width/height 属性，CSS 宽高可覆盖
	if b.Canvas != nil {
		h := float64(b.Canvas.Height)
		if !b.Style.Height.IsAuto() {
			h = b.Style.Height.Resolve(fc.ctx)
		}
		if forcedH > 0 {
			h = forcedH
		}
		b.Rect = Rect{X: contentX, Y: contentY, W: contentW, H: h}
		return
	}

	// 列表项标记
	if b.Display == "list-item" && b.Style.ListStyle != "none" {
		b.MarkerText = s.listMarker(b, fc.ctx)
		b.MarkerX = contentX - 20
		b.MarkerY = contentY
	}

	// Flex 容器走独立的格式化上下文
	if b.Display == "flex" || b.Display == "inline-flex" {
		s.layoutFlex(b, contentX, contentY, contentW, viewportH, fc.ctx, forcedH)
		return
	}

	// CSS Grid 容器
	if b.Display == "grid" || b.Display == "inline-grid" {
		s.layoutGrid(b, contentX, contentY, contentW, viewportH, fc.ctx, forcedH)
		return
	}

	var laidOut []*Box
	for _, c := range b.Children {
		// absolute / fixed：脱离常规流，记录静态位置后由定位阶段统一摆放
		if c.Style.Position == "absolute" || c.Style.Position == "fixed" {
			flushInline(fc)
			c.StaticX, c.StaticY = fc.x, fc.y
			s.positioned = append(s.positioned, c)
			laidOut = append(laidOut, c)
			continue
		}
		if c.Style.Clear != "none" {
			if ny := fc.floats.clearBottom(fc.y, c.Style.Clear); ny > fc.y {
				flushInline(fc)
				fc.y = ny
			}
		}
		if c.Style.Float == "left" || c.Style.Float == "right" {
			flushInline(fc)
			s.layoutFloat(c, fc)
			laidOut = append(laidOut, c)
			continue
		}
		if c.Display == "block" || c.Display == "list-item" || c.Display == "flex" || c.Display == "table" ||
			c.Display == "grid" || c.Display == "inline-grid" {
			flushInline(fc)
			insetL, insetR := fc.floats.insetsAt(fc.y)
			avail := contentW - insetL - insetR
			if avail <= 0 {
				fc.y = fc.floats.bottom(fc.y)
				insetL, insetR = 0, 0
				avail = contentW
			}
			topCtx := fc.ctx
			if c.Style.FontSize > 0 {
				topCtx.FontSize = c.Style.FontSize
			}
			topMargin := c.Style.Margin.Top.Resolve(topCtx)
			// 相邻块级兄弟的垂直 margin 折叠与父容器是否有 padding/border 无关，
			// 仅受浮动占位与自身 BFC 影响（CSS 2.1 §8.3.1）。
			if insetL == 0 && insetR == 0 && fc.prevBottomMargin > 0 && topMargin > 0 {
				fc.y -= math.Min(fc.prevBottomMargin, topMargin)
			}
			s.layoutBox(c, fc.x+insetL, fc.y, avail, viewportH, fc.ctx)
			fc.y += c.totalHeight()
			fc.inlineX, fc.inlineY = fc.x, fc.y
			if insetL == 0 && insetR == 0 {
				fc.prevBottomMargin = c.Margin.Bottom
			} else {
				fc.prevBottomMargin = 0
			}
			laidOut = append(laidOut, c)
			continue
		}
		// 元素间的纯空白文本节点（如缩进/换行）不产生行盒，也不应打断
		// 相邻块级兄弟的垂直 margin 折叠；否则 h1 与 h2 之间会被清零成
		// margin-bottom + margin-top 相加，而非 CSS 规范的 max 折叠。
		if !(c.Node != nil && c.Node.Type == dom.TextNode && strings.TrimSpace(c.Text) == "") {
			fc.prevBottomMargin = 0
		}
		switch {
		case c.Node != nil && c.Node.Type == dom.TextNode:
			laidOut = append(laidOut, s.layoutTextInline(c, fc)...)
		case c.Display == "inline-block":
			s.layoutInlineBlock(c, fc)
			laidOut = append(laidOut, c)
		case c.Node != nil && c.Node.Tag == "br":
			flushInline(fc)
			fc.y += c.Style.FontSize * c.Style.LineHeight
			laidOut = append(laidOut, c)
		default:
			s.layoutInlineChildren(c, fc)
			laidOut = append(laidOut, c)
		}
	}
	b.Children = laidOut
	flushInline(fc)

	contentH := fc.y - contentY
	// 包含内部浮动（clearfix 近似，见整体设计.md P3 说明）
	if bottom := fc.floats.bottom(contentY); bottom-contentY > contentH {
		contentH = bottom - contentY
	}
	if !b.Style.Height.IsAuto() {
		h := b.Style.Height.Resolve(fc.ctx)
		if b.Style.BoxSizing == "border-box" {
			h -= b.Padding.Top + b.Padding.Bottom + b.BorderWidth*2
			if h < 0 {
				h = 0
			}
		}
		// overflow != visible 建立格式化上下文，显式高度严格生效并裁剪溢出内容
		if b.Style.Overflow != "visible" || h > contentH {
			contentH = h
		}
	}
	if forcedH > 0 {
		contentH = forcedH
	}
	if contentH < 0 {
		contentH = 0
	}
	b.Rect = Rect{X: contentX, Y: contentY, W: contentW, H: contentH}

	// Chrome fieldset + legend：首个图例盒 shrink-to-fit 宽度，并上移骑在顶边框上，
	// 其垂直中心对齐下移后的顶边框线（y0 + legendH/2）。内容流位置保持不变。
	if b.Node != nil && b.Node.Tag == "fieldset" && len(b.Children) > 0 {
		lg := b.Children[0]
		if lg.Node != nil && lg.Node.Tag == "legend" {
			lgBorderTop := lg.Rect.Y - lg.Padding.Top - lg.BorderWidth
			fieldsetBorderTop := b.Rect.Y - b.Padding.Top - b.BorderWidth
			shiftBoxTree(lg, fieldsetBorderTop-lgBorderTop)
			tw, _ := s.measure(lg.Node.TextContent(), lg.Style)
			lg.Rect.W = tw + lg.Padding.Left + lg.Padding.Right + lg.BorderWidth*2
		}
	}
}

// shiftBoxTree 递归平移盒及其后代（用于 fieldset legend 视觉上移与行内基线对齐，不改变内容流）。
func shiftBoxTree(b *Box, dy float64) {
	if b == nil || dy == 0 {
		return
	}
	b.Rect.Y += dy
	b.MarkerY += dy
	for _, c := range b.Children {
		shiftBoxTree(c, dy)
	}
}

func fcResolve(b *Box, ctx css.ResolveCtx) css.ResolveCtx {
	return css.ResolveCtx{FontSize: b.Style.FontSize, RootFontSize: ctx.RootFontSize, ViewportW: ctx.ViewportW, ViewportH: ctx.ViewportH, ContainingW: ctx.ContainingW}
}

// layoutInlineChildren 让行内元素的内容直接参与父级行内流。
func (s *layoutSession) layoutInlineChildren(b *Box, fc *flowCtx) {
	fc.wrappers = append(fc.wrappers, b)
	var laidOut []*Box
	for _, c := range b.Children {
		if c.Style.Position == "absolute" || c.Style.Position == "fixed" {
			flushInline(fc)
			c.StaticX, c.StaticY = fc.inlineX, fc.inlineY
			s.positioned = append(s.positioned, c)
			laidOut = append(laidOut, c)
			continue
		}
		switch {
		case c.Style.Float == "left" || c.Style.Float == "right":
			flushInline(fc)
			s.layoutFloat(c, fc)
			laidOut = append(laidOut, c)
		case c.Display == "inline-flex":
			s.layoutInlineBlock(c, fc)
			laidOut = append(laidOut, c)
		case c.Node != nil && c.Node.Type == dom.TextNode:
			laidOut = append(laidOut, s.layoutTextInline(c, fc)...)
		case c.Display == "inline-block":
			s.layoutInlineBlock(c, fc)
			laidOut = append(laidOut, c)
		case c.Node != nil && c.Node.Tag == "br":
			flushInline(fc)
			fc.y += c.Style.FontSize * c.Style.LineHeight
			laidOut = append(laidOut, c)
		case c.Display == "block" || c.Display == "list-item" || c.Display == "flex":
			flushInline(fc)
			s.layoutBox(c, fc.x, fc.y, fc.contentW, fc.viewportH, fc.ctx)
			fc.y += c.totalHeight()
			fc.inlineX, fc.inlineY = fc.x, fc.y
			laidOut = append(laidOut, c)
		default:
			s.layoutInlineChildren(c, fc)
			laidOut = append(laidOut, c)
		}
	}
	b.Children = laidOut
}

// imageSize 计算 <img> 的显示宽高，支持 HTML 属性、CSS 宽高、等比缩放与可用宽度限制。
func (e *Engine) imageSize(b *Box, availW float64, ctx css.ResolveCtx) (w, h float64, img image.Image, ok bool) {
	return e.imageSizeWithDefer(b, availW, ctx, false)
}

func (e *Engine) imageSizeWithDefer(b *Box, availW float64, ctx css.ResolveCtx, deferLoad bool) (w, h float64, img image.Image, ok bool) {
	if e.Images == nil || b.Node == nil {
		return 0, 0, nil, false
	}
	var iw, ih float64
	if !deferLoad {
		img, iw, ih, ok = e.Images.LoadImage(selectImageSrc(b.Node, ctx))
		if ok {
			w, h = iw, ih
		}
	}
	attrW := b.Node.AttrValue("width")
	attrH := b.Node.AttrValue("height")
	wSpecified := !b.Style.Width.IsAuto() || attrW != ""
	hSpecified := !b.Style.Height.IsAuto() || attrH != ""
	if !b.Style.Width.IsAuto() {
		w = b.Style.Width.Resolve(ctx)
	} else if v, err := strconv.ParseFloat(attrW, 64); err == nil && v > 0 {
		w = v
	}
	if !b.Style.Height.IsAuto() {
		h = b.Style.Height.Resolve(ctx)
	} else if v, err := strconv.ParseFloat(attrH, 64); err == nil && v > 0 {
		h = v
	}
	if ok && iw > 0 && ih > 0 {
		if wSpecified && !hSpecified && w > 0 {
			h = w * ih / iw
		} else if !wSpecified && hSpecified && h > 0 {
			w = h * iw / ih
		}
	}
	if availW > 0 && w > availW {
		if ok && ih > 0 && w > 0 {
			h = h * availW / w
		}
		w = availW
	}
	return w, h, img, ok
}

func (e *Engine) applyImage(b *Box, x, y, availW float64, ctx css.ResolveCtx) {
	deferLoad := strings.EqualFold(b.Node.AttrValue("loading"), "lazy") && y > ctx.ViewportH*1.5
	w, h, img, ok := e.imageSizeWithDefer(b, availW, ctx, deferLoad)
	b.Image = img
	if !ok {
		b.ImageAlt = b.Node.AttrValue("alt")
		b.Text = b.ImageAlt
		w, h = e.measure(b.ImageAlt, b.Style)
	}
	b.Rect = Rect{X: x, Y: y, W: w, H: h}
}

func (s *layoutSession) layoutInlineBlock(b *Box, fc *flowCtx) {
	left, right := fc.lineBounds()
	if fc.inlineX < left {
		fc.inlineX = left
	}
	avail := right - fc.inlineX
	if avail <= 0 {
		flushInline(fc)
		left, right = fc.lineBounds()
		fc.inlineX = left
		avail = right - left
	}
	var desired float64
	if b.Node != nil && b.Node.Tag == "img" {
		w, _, _, _ := s.imageSize(b, avail, fc.ctx)
		pad := b.Style.Padding.Resolve(fc.ctx)
		mar := b.Style.Margin.Resolve(fc.ctx)
		desired = w + pad.Left + pad.Right + mar.Left + mar.Right + b.Style.BorderWidth*2
	} else if b.Canvas != nil {
		pad := b.Style.Padding.Resolve(fc.ctx)
		mar := b.Style.Margin.Resolve(fc.ctx)
		desired = float64(b.Canvas.Width) + pad.Left + pad.Right + mar.Left + mar.Right + b.Style.BorderWidth*2
	} else if !b.Style.Width.IsAuto() {
		pad := b.Style.Padding.Resolve(fc.ctx)
		desired = b.Style.Width.Resolve(fc.ctx)
		if b.Style.BoxSizing != "border-box" {
			desired += pad.Left + pad.Right + b.Style.BorderWidth*2
		}
		mar := b.Style.Margin.Resolve(fc.ctx)
		desired += mar.Left + mar.Right
	} else if b.Control == ControlButton {
		pad := b.Style.Padding.Resolve(fc.ctx)
		mar := b.Style.Margin.Resolve(fc.ctx)
		w, _ := s.measure(b.ControlText, b.Style)
		desired = w + pad.Left + pad.Right + mar.Left + mar.Right + b.Style.BorderWidth*2
	} else {
		desired, _ = s.inlineSize(b)
		pad := b.Style.Padding.Resolve(fc.ctx)
		mar := b.Style.Margin.Resolve(fc.ctx)
		desired += pad.Left + pad.Right + mar.Left + mar.Right + b.Style.BorderWidth*2
	}
	if desired > avail {
		desired = avail
	}
	if desired < 0 {
		desired = 0
	}
	s.layoutBox(b, fc.inlineX, fc.inlineY, desired, fc.viewportH, fc.ctx)
	fc.lineBoxes = append(fc.lineBoxes, b)
	fc.inlineX += b.outerWidth()
	if h := b.totalHeight(); h > fc.inlineMaxH {
		fc.inlineMaxH = h
	}
	fc.hasInlineBlock = true
	off := s.inlineBlockBaselineOffset(b, fc.ctx)
	fc.baselineIt = append(fc.baselineIt, lineBaselineItem{
		box:              b,
		baselineFromTop:  off,
		offsetFromBoxTop: off,
		descent:          b.totalHeight() - off,
		va:               b.Style.VerticalAlign,
	})
}

// inlineBlockBaselineOffset 返回 inline-block 盒从 margin box 顶到其基线的距离。
// 依据 Chrome 109 实测：单行文本控件（label/input/select/button）的基线为
// 内部文本基线；textarea/checkbox/radio 为 margin box 底边（Chrome 将其视为
// 替换型控件，基线取底边）。
func (s *layoutSession) inlineBlockBaselineOffset(b *Box, ctx css.ResolveCtx) float64 {
	h := b.totalHeight()
	switch b.Control {
	case ControlTextarea, ControlCheckbox, ControlRadio:
		// 基线取 border-box 底边（不含下外边距）。
		return h - b.Margin.Bottom
	}
	size := b.Style.FontSize
	if size <= 0 {
		size = ctx.FontSize
	}
	if size <= 0 {
		size = 16
	}
	ascent, descent := 0.85*size, 0.2*size
	if s.Engine != nil && s.Engine.Baseline != nil {
		ascent, descent = s.Engine.Baseline(b.Style.FontFamilyRaw, size, b.Style.FontWeight, b.Style.FontStyle == "italic")
	}
	// 内部单行文本基线：border + padding + 垂直居中的文本行盒 + (ascent-descent)/2
	// 等价于 border + padding + contentH/2 + (ascent-descent)/2。
	return b.Margin.Top + b.BorderWidth + b.Padding.Top + b.Rect.H/2 + (ascent-descent)/2
}

// textBaselineOffset 返回文本片段盒从盒顶到基线的距离，与渲染层 textBaselineY 一致。
func (s *layoutSession) textBaselineOffset(st css.ComputedStyle, ggH float64) float64 {
	size := st.FontSize
	if size <= 0 {
		size = 16
	}
	ascent, descent := 0.85*size, 0.2*size
	if s.Engine != nil && s.Engine.Baseline != nil {
		ascent, descent = s.Engine.Baseline(st.FontFamilyRaw, size, st.FontWeight, st.FontStyle == "italic")
	}
	return ascent + (ggH-ascent-descent)/2
}

// layoutTextInline 把文本按可用宽度断行并放入行内流，返回本节点生成的文本盒列表。
func (s *layoutSession) layoutTextInline(tb *Box, fc *flowCtx) []*Box {
	if tb.Text == "" {
		return nil
	}
	// text-overflow 作用于块容器，需从父盒继承至文本节点供截断判断。
	if tb.Parent != nil && tb.Style.TextOverflow == "clip" {
		tb.Style.TextOverflow = tb.Parent.Style.TextOverflow
	}
	switch tb.Style.TextTransform {
	case "uppercase":
		tb.Text = strings.ToUpper(tb.Text)
	case "lowercase":
		tb.Text = strings.ToLower(tb.Text)
	case "capitalize":
		tb.Text = capitalizeWords(tb.Text)
	}
	lineH := tb.Style.FontSize * tb.Style.LineHeight
	if lineH <= 0 {
		lineH = tb.Style.FontSize * 1.2
	}
	preserve := tb.Style.WhiteSpace == "pre" || tb.Style.WhiteSpace == "pre-wrap"
	nowrap := tb.Style.WhiteSpace == "nowrap" || tb.Style.WhiteSpace == "pre"
	left, right := fc.lineBounds()
	if !preserve && strings.TrimSpace(tb.Text) == "" && fc.inlineX <= left {
		return nil
	}

	var pieces []*Box
	if tb.Style.WhiteSpace == "pre" {
		lines := strings.Split(tb.Text, "\n")
		for i, line := range lines {
			if i > 0 {
				flushInline(fc)
			}
			if line == "" {
				flushInline(fc)
				fc.y += lineH
				continue
			}
			if p := s.placeTextPiece(tb, line, fc, lineH, len(pieces) == 0); p != nil {
				pieces = append(pieces, p)
			}
		}
		return pieces
	}

	// text-indent 仅作用于块内首行首个文本片段
	if !fc.indentDone && len(fc.lineBoxes) == 0 && fc.inlineX <= left {
		if indent := tb.Style.TextIndent.Resolve(fc.ctx); indent > 0 {
			fc.inlineX += indent
		}
		fc.indentDone = true
	}
	chunks := splitTextChunks(tb.Text, preserve)
	if tb.Style.WordBreak == "break-all" {
		var split []string
		for _, ch := range chunks {
			if strings.TrimSpace(ch) == "" {
				split = append(split, ch)
				continue
			}
			for _, r := range ch {
				split = append(split, string(r))
			}
		}
		chunks = split
	}
	var pending string
	emitPending := func() {
		if pending == "" {
			return
		}
		if p := s.placeTextPiece(tb, pending, fc, lineH, len(pieces) == 0); p != nil {
			pieces = append(pieces, p)
		}
		pending = ""
	}
	for _, chunk := range chunks {
		left, right = fc.lineBounds()
		if fc.inlineX < left {
			fc.inlineX = left
		}
		if !preserve && strings.TrimSpace(chunk) == "" && fc.inlineX <= left && pending == "" {
			continue
		}
		avail := right - fc.inlineX
		pendingW, _ := s.measure(pending, tb.Style)
		chunkW, _ := s.measure(chunk, tb.Style)
		if !nowrap && pending != "" && pendingW+chunkW > avail+0.5 {
			emitPending()
			flushInline(fc)
			left, right = fc.lineBounds()
			fc.inlineX = left
			avail = right - left
			chunkW, _ = s.measure(chunk, tb.Style)
		}
		if !nowrap && chunkW > avail+0.5 {
			// 单个词/连续汉字超宽：按 rune 拆分
			emitPending()
			for _, piece := range splitLongChunk(chunk, avail, tb.Style, s.Engine) {
				if len(pieces) > 0 {
					flushInline(fc)
					left, right = fc.lineBounds()
					fc.inlineX = left
				}
				if p := s.placeTextPiece(tb, piece, fc, lineH, len(pieces) == 0); p != nil {
					pieces = append(pieces, p)
				}
			}
			continue
		}
		pending += chunk
	}
	emitPending()
	return pieces
}

func (s *layoutSession) placeTextPiece(tb *Box, text string, fc *flowCtx, lineH float64, reuse bool) *Box {
	if text == "" {
		return nil
	}
	w, h := s.measure(text, tb.Style)
	left, right := fc.lineBounds()
	if fc.inlineX < left {
		fc.inlineX = left
	}
	// text-overflow: ellipsis 在 nowrap 单行溢出时截断并追加省略号
	if tb.Style.TextOverflow == "ellipsis" && (tb.Style.WhiteSpace == "nowrap" || tb.Style.WhiteSpace == "pre") {
		avail := right - fc.inlineX
		if w > avail+0.5 && avail > 0 {
			ellipsisW, _ := s.measure("…", tb.Style)
			limit := avail - ellipsisW
			runes := []rune(text)
			cut := len(runes)
			for cut > 0 {
				cw, _ := s.measure(string(runes[:cut]), tb.Style)
				if cw <= limit {
					break
				}
				cut--
			}
			text = string(runes[:cut]) + "…"
			w, h = s.measure(text, tb.Style)
		}
	}
	if !reuse && fc.inlineX > left && fc.inlineX+w > right {
		flushInline(fc)
		left, right = fc.lineBounds()
		fc.inlineX = left
	}
	y := fc.inlineY + (lineH-h)/2
	switch tb.Style.VerticalAlign {
	case "sub":
		y += tb.Style.FontSize * 0.35
	case "super":
		y -= tb.Style.FontSize * 0.35
	}
	// 始终生成新的文本片段盒，绝不改写 tb.Text：同一 Box 树可能被
	// flex 测量与最终摆放重复布局，就地改写原始文本会导致二次断行逐字破碎。
	piece := &Box{
		Node: tb.Node, Style: tb.Style, Display: tb.Display,
		Text:       text,
		PaintOrder: tb.PaintOrder,
		StackZ:     tb.StackZ,
	}
	piece.Rect = Rect{X: fc.inlineX, Y: y, W: w, H: h}
	fc.inlineX += w
	fc.lineBoxes = append(fc.lineBoxes, piece)
	bo := s.textBaselineOffset(tb.Style, h)
	fc.baselineIt = append(fc.baselineIt, lineBaselineItem{
		box:              piece,
		baselineFromTop:  (lineH-h)/2 + bo,
		offsetFromBoxTop: bo,
		descent:          h - bo,
		va:               tb.Style.VerticalAlign,
	})
	// 行盒高度由 CSS line-height 决定，而非字形墨迹高度 h（否则 line-height:1.9 失效）。
	if lineH > fc.inlineMaxH {
		fc.inlineMaxH = lineH
	}
	return piece
}

// capitalizeWords 将每个单词首字母转为大写（text-transform: capitalize 近似）。
func capitalizeWords(s string) string {
	var b strings.Builder
	start := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			start = true
			b.WriteRune(r)
			continue
		}
		if start {
			b.WriteRune(unicode.ToUpper(r))
			start = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// splitTextChunks 按空白边界切分文本，空白保留在前一个词尾。
func splitTextChunks(s string, preserve bool) []string {
	var out []string
	var cur strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) {
			if preserve {
				cur.WriteRune(r)
				continue
			}
			cur.WriteByte(' ')
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// splitLongChunk 把超宽单词按 rune 拆成适配行宽的多段。
func splitLongChunk(chunk string, avail float64, st css.ComputedStyle, e *Engine) []string {
	var out []string
	var cur strings.Builder
	for _, r := range chunk {
		cur.WriteRune(r)
		w, _ := e.measure(cur.String(), st)
		if w > avail && cur.Len() > 1 {
			runes := []rune(cur.String())
			last := string(runes[:len(runes)-1])
			out = append(out, last)
			cur.Reset()
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func flushInline(fc *flowCtx) {
	// 行内对齐：调整本行原子盒的 x 坐标
	if len(fc.lineBoxes) > 0 && (fc.ctx.FontSize > 0) {
		align := "left"
		if boxAlign := currentAlign(fc); boxAlign != "" {
			align = boxAlign
		}
		if align == "center" || align == "right" {
			minX, maxX := math.Inf(1), math.Inf(-1)
			for _, b := range fc.lineBoxes {
				if b.Rect.X < minX {
					minX = b.Rect.X
				}
				if b.Rect.X+b.Rect.W > maxX {
					maxX = b.Rect.X + b.Rect.W
				}
			}
			left, right := fc.lineBounds()
			used := maxX - minX
			if avail := right - left; used < avail {
				shift := left + avail - used - minX
				if align == "center" {
					shift = left + (avail-used)/2 - minX
				}
				for _, b := range fc.lineBoxes {
					b.Rect.X += shift
				}
			}
		}
	}
	// 行内含 inline-block 时按 CSS 基线对齐（vertical-align: baseline 默认）：
	// 行盒基线 = 行盒顶 + max(各原子盒的 ascent)，各盒按自身基线偏移平移到基线上。
	// 纯文本行保持原有 half-leading 逻辑，避免影响已收敛的普通文本行高。
	if fc.hasInlineBlock && len(fc.baselineIt) > 0 {
		maxAscent, maxDescent := 0.0, 0.0
		for _, it := range fc.baselineIt {
			if it.va == "baseline" || it.va == "" || it.va == "sub" || it.va == "super" {
				if it.baselineFromTop > maxAscent {
					maxAscent = it.baselineFromTop
				}
				if it.descent > maxDescent {
					maxDescent = it.descent
				}
			}
		}
		lineH := maxAscent + maxDescent
		baseline := fc.y + maxAscent
		for _, it := range fc.baselineIt {
			var top float64
			boxH := it.offsetFromBoxTop + it.descent
			switch it.va {
			case "top":
				top = fc.y
			case "bottom":
				top = fc.y + lineH - boxH
			case "middle":
				top = fc.y + (lineH-boxH)/2
			case "sub":
				top = baseline - it.offsetFromBoxTop + fc.ctx.FontSize*0.35
			case "super":
				top = baseline - it.offsetFromBoxTop - fc.ctx.FontSize*0.35
			default:
				top = baseline - it.offsetFromBoxTop
			}
			curTop := it.box.Rect.Y - it.box.Padding.Top - it.box.BorderWidth - it.box.Margin.Top
			shiftBoxTree(it.box, top-curTop)
		}
		if lineH > fc.inlineMaxH {
			fc.inlineMaxH = lineH
		}
	}
	// 重算行内包装盒的包围矩形
	for _, w := range fc.wrappers {
		updateInlineRect(w)
	}
	fc.lineBoxes = nil
	fc.wrappers = nil
	fc.baselineIt = nil
	fc.hasInlineBlock = false
	fc.indentDone = false
	if fc.inlineMaxH > 0 {
		fc.y += fc.inlineMaxH
		fc.inlineMaxH = 0
	}
	fc.inlineX = fc.x
	fc.inlineY = fc.y
}

// currentAlign 通过流式上下文暂存的样式获取 text-align（由 layoutBlock 设置）。
func currentAlign(fc *flowCtx) string { return fc.align }

func updateInlineRect(b *Box) {
	if len(b.Children) == 0 {
		return
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, c := range b.Children {
		if c.Rect.W == 0 && c.Rect.H == 0 && len(c.Children) == 0 {
			continue
		}
		if c.Rect.X < minX {
			minX = c.Rect.X
		}
		if c.Rect.Y < minY {
			minY = c.Rect.Y
		}
		if c.Rect.X+c.Rect.W > maxX {
			maxX = c.Rect.X + c.Rect.W
		}
		if c.Rect.Y+c.Rect.H > maxY {
			maxY = c.Rect.Y + c.Rect.H
		}
	}
	if minX < math.Inf(1) {
		b.Rect = Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
	}
}

func (e *Engine) inlineSize(b *Box) (float64, float64) {
	if b.Node != nil && b.Node.Type == dom.TextNode {
		return e.measure(b.Text, b.Style)
	}
	// 替换元素（SVG/canvas/img）不含文本子节点，其固有尺寸由 CSS 宽高或属性决定；
	// 否则 inlineSize 会把 .brand 里的 SVG 图标算成 0 宽，导致相邻文本被错误断行。
	if b.Node != nil && b.Node.Type == dom.ElementNode {
		switch b.Node.Tag {
		case "svg", "canvas", "img":
			cc := css.ResolveCtx{FontSize: b.Style.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600}
			var w, h float64
			if !b.Style.Width.IsAuto() {
				w = b.Style.Width.Resolve(cc)
			} else if b.Canvas != nil {
				w = float64(b.Canvas.Width)
			}
			if !b.Style.Height.IsAuto() {
				h = b.Style.Height.Resolve(cc)
			} else if b.Canvas != nil {
				h = float64(b.Canvas.Height)
			}
			if w > 0 || h > 0 {
				return w, h
			}
		}
	}
	var w, h float64
	gap := b.Style.ColumnGap.Resolve(css.ResolveCtx{FontSize: b.Style.FontSize, RootFontSize: 16})
	isFlex := b.Display == "flex" || b.Display == "inline-flex"
	for i, c := range b.Children {
		cw, ch := e.inlineSize(c)
		// 盒的固有宽度需计入子盒的边距/边框/内边距（子盒此时尚未布局，从样式解析）。
		if c.Node != nil && c.Node.Type != dom.TextNode {
			cc := css.ResolveCtx{FontSize: c.Style.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600}
			pad := c.Style.Padding.Resolve(cc)
			mar := c.Style.Margin.Resolve(cc)
			cw += pad.Left + pad.Right + mar.Left + mar.Right + c.Style.BorderWidth*2
			ch += pad.Top + pad.Bottom + mar.Top + mar.Bottom + c.Style.BorderWidth*2
		}
		if isFlex && i > 0 {
			w += gap
		}
		w += cw
		if ch > h {
			h = ch
		}
	}
	if h == 0 {
		h = b.Style.FontSize * b.Style.LineHeight
	}
	return w, h
}

func (e *Engine) measure(s string, st css.ComputedStyle) (float64, float64) {
	var w, h float64
	if fm, ok := e.Measurer.(FamilyStyledMeasurer); ok {
		w, h = fm.MeasureTextFamily(s, st.FontSize, st.FontWeight, st.FontStyle == "italic", st.FontFamily == "monospace", st.FontFamilyRaw)
	} else if sm, ok := e.Measurer.(StyledMeasurer); ok {
		w, h = sm.MeasureTextStyled(s, st.FontSize, st.FontWeight, st.FontStyle == "italic", st.FontFamily == "monospace")
	} else if e.Measurer == nil {
		w, h = float64(len(s))*st.FontSize*0.5, st.FontSize*st.LineHeight
	} else {
		w, h = e.Measurer.MeasureText(s, st.FontSize, st.FontWeight)
	}
	if !st.LetterSpacing.IsAuto() || !st.WordSpacing.IsAuto() {
		ctx := css.ResolveCtx{FontSize: st.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600}
		extra := float64(len([]rune(s))) * st.LetterSpacing.Resolve(ctx)
		extra += float64(strings.Count(s, " ")) * st.WordSpacing.Resolve(ctx)
		w += extra
	}
	return w, h
}

// finalizeBoxHeight 在内容布局完成后应用 aspect-ratio 与 min/max-height 约束。
func (s *layoutSession) finalizeBoxHeight(b *Box, ctx css.ResolveCtx) {
	// border-radius 百分比按盒自身短边解析（CSS Backgrounds L3 §5.5），
	// 50% 即正圆；CSS 解析阶段无法预知盒尺寸，故在布局定稿时换算。
	if b.Style.BorderRadiusPct > 0 {
		b.BorderRadius = math.Min(b.Rect.W, b.Rect.H) * b.Style.BorderRadiusPct / 100
	}
	if b.Style.AspectRatio > 0 && b.Style.Height.IsAuto() && b.Rect.W > 0 {
		b.Rect.H = b.Rect.W / b.Style.AspectRatio
	}
	if !b.Style.MinHeight.IsAuto() {
		if h := b.Style.MinHeight.ResolveY(ctx); h > b.Rect.H {
			b.Rect.H = h
		}
	}
	if !b.Style.MaxHeight.IsAuto() {
		if h := b.Style.MaxHeight.ResolveY(ctx); h < b.Rect.H {
			b.Rect.H = h
		}
	}
}

func (b *Box) outerWidth() float64 {
	return b.Rect.W + b.Margin.Left + b.Margin.Right + b.Padding.Left + b.Padding.Right + b.BorderWidth*2
}

func (b *Box) totalHeight() float64 {
	return b.Margin.Top + b.Padding.Top + b.BorderWidth +
		b.Rect.H +
		b.Padding.Bottom + b.BorderWidth + b.Margin.Bottom
}

func (e *Engine) listMarker(b *Box, ctx css.ResolveCtx) string {
	style := b.Style.ListStyle
	if style == "none" {
		return ""
	}
	// <summary> 的展开/折叠指示符（WHATWG HTML §4.11.1 UA 样式）
	if b.Node != nil && b.Node.Type == dom.ElementNode && b.Node.Tag == "summary" {
		for p := b.Node.Parent; p != nil; p = p.Parent {
			if p.Type == dom.ElementNode && p.Tag == "details" {
				if _, open := p.Attr["open"]; open {
					return "▼"
				}
				return "►"
			}
		}
	}
	idx := 1
	if b.Node != nil && b.Node.Parent != nil {
		for _, sib := range b.Node.Parent.Children {
			if sib == b.Node {
				break
			}
			if sib.Type == dom.ElementNode && sib.Tag == "li" {
				idx++
			}
		}
	}
	switch style {
	case "disc":
		return "•"
	case "circle":
		return "○"
	case "square":
		return "▪"
	case "decimal":
		return fmt.Sprintf("%d.", idx)
	case "lower-alpha":
		return lowerAlpha(idx) + "."
	case "upper-alpha":
		return strings.ToUpper(lowerAlpha(idx)) + "."
	case "lower-roman":
		return lowerRoman(idx) + "."
	case "upper-roman":
		return strings.ToUpper(lowerRoman(idx)) + "."
	default:
		return "•"
	}
}

func lowerAlpha(n int) string {
	var s string
	for n > 0 {
		n--
		s = string(rune('a'+n%26)) + s
		n /= 26
	}
	if s == "" {
		return "a"
	}
	return s
}

func lowerRoman(n int) string {
	table := []struct {
		v int
		s string
	}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"},
		{50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}}
	var b strings.Builder
	for _, t := range table {
		for n >= t.v {
			b.WriteString(t.s)
			n -= t.v
		}
	}
	return b.String()
}

func canvasAttrSize(n *dom.Node) (int, int) {
	w, h := 300, 150
	if raw := n.AttrValue("width"); raw != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && v > 0 {
			w = v
		}
	}
	if raw := n.AttrValue("height"); raw != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && v > 0 {
			h = v
		}
	}
	return w, h
}
