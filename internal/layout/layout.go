// Package layout 实现精简的盒模型布局引擎。
// 通过 Measurer 接口向渲染层索取文本度量，避免依赖具体图形库。
package layout

import (
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

// Measurer 由渲染层实现，返回给定文本在指定字号下的宽高。
type Measurer interface {
	MeasureText(s string, fontSize float64, fontWeight int) (w, h float64)
}

// Rect 是绝对坐标矩形（相对视口左上角）。
type Rect struct {
	X, Y, W, H float64
}

// Box 是渲染树节点，一个 DOM 节点对应一个 Box。
type Box struct {
	Node     *dom.Node
	Style    css.ComputedStyle
	Rect     Rect // 内容盒的绝对坐标与尺寸
	Text     string // 仅文本节点有值
	Children []*Box
	Display  string // "block" | "inline" | "none"
}

// Engine 持有布局依赖。
type Engine struct {
	Measurer Measurer
}

// Layout 从 DOM 树与 ComputedStyle 生成渲染树（Box 树）。
func (e *Engine) Layout(doc *dom.Document, styles map[*dom.Node]css.ComputedStyle, viewportW, viewportH float64) *Box {
	if doc == nil || doc.Root == nil {
		return nil
	}
	root := e.buildBox(doc.Root, styles)
	if root == nil {
		return nil
	}
	// 自顶向下计算绝对坐标
	e.layoutBox(root, 0, 0, viewportW)
	return root
}

// buildBox 把 DOM 树映射为 Box 树，跳过 display:none 的节点。
func (e *Engine) buildBox(n *dom.Node, styles map[*dom.Node]css.ComputedStyle) *Box {
	style := styles[n]
	if style.Display == "none" {
		return nil
	}
	b := &Box{
		Node:    n,
		Style:   style,
		Display: style.Display,
	}
	if n.Type == dom.TextNode {
		b.Text = n.Text
		return b
	}
	for _, c := range n.Children {
		if cb := e.buildBox(c, styles); cb != nil {
			b.Children = append(b.Children, cb)
		}
	}
	return b
}

// flowCtx 是块级流布局的游标。
type flowCtx struct {
	x, y       float64 // 当前内容区起点（绝对坐标）
	contentW   float64 // 父内容盒宽度
	inlineX    float64 // 当前行内游标 x
	inlineY    float64 // 当前行内基线 y
	inlineMaxH float64 // 当前行最大高度
}

// layoutBox 计算以 (originX, originY) 为内容起点、可用宽 availW 的 Box 子树布局。
func (e *Engine) layoutBox(b *Box, originX, originY, availW float64) {
	// 内容盒起点 = 父内容起点 + margin + padding
	x := originX + b.Style.Margin.Left + b.Style.Padding.Left
	y := originY + b.Style.Margin.Top + b.Style.Padding.Top
	contentW := availW - b.Style.Margin.Left - b.Style.Margin.Right -
		b.Style.Padding.Left - b.Style.Padding.Right
	if contentW < 0 {
		contentW = 0
	}

	if b.Node != nil && b.Node.Type == dom.TextNode {
		w, h := e.measure(b.Text, b.Style)
		b.Rect = Rect{X: x, Y: y, W: w, H: h}
		return
	}

	// 块级盒子：高度由子节点累积
	fc := &flowCtx{x: x, y: y, contentW: contentW, inlineX: x, inlineY: y}
	for _, c := range b.Children {
		if c.Display == "block" {
			flushInline(fc)
			// 块级子节点占据父内容盒整行，其自身 margin/padding 由递归内部处理
			e.layoutBox(c, x, fc.y, contentW)
			fc.y += c.totalHeight()
		} else {
			// 行内盒子：先测尺寸，放行内流，超宽则换行
			w, h := e.inlineSize(c)
			if fc.inlineX > fc.x && fc.inlineX+w > fc.x+contentW {
				flushInline(fc)
			}
			e.layoutBox(c, fc.inlineX, fc.inlineY, w)
			fc.inlineX += w
			if h > fc.inlineMaxH {
				fc.inlineMaxH = h
			}
		}
	}
	flushInline(fc)

	contentH := fc.y - y
	b.Rect = Rect{X: x, Y: y, W: contentW, H: contentH}
}

func flushInline(fc *flowCtx) {
	if fc.inlineMaxH > 0 {
		fc.y += fc.inlineMaxH
		fc.inlineMaxH = 0
	}
	fc.inlineX = fc.x
	fc.inlineY = fc.y
}

// inlineSize 预估行内盒的宽度（供换行判断）。
func (e *Engine) inlineSize(b *Box) (float64, float64) {
	if b.Node != nil && b.Node.Type == dom.TextNode {
		return e.measure(b.Text, b.Style)
	}
	var w, h float64
	for _, c := range b.Children {
		cw, ch := e.inlineSize(c)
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
	if e.Measurer == nil {
		return float64(len(s)) * st.FontSize * 0.5, st.FontSize * st.LineHeight
	}
	return e.Measurer.MeasureText(s, st.FontSize, st.FontWeight)
}

func (b *Box) totalHeight() float64 {
	return b.Style.Margin.Top + b.Style.Padding.Top +
		b.Rect.H +
		b.Style.Padding.Bottom + b.Style.Margin.Bottom
}
