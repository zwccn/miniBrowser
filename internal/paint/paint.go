// Package paint 把布局树转换为与具体图形库无关的绘制指令。
package paint

import (
	"image"
	"sort"

	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/layout"
)

// Rect 与绘制相关的矩形。
type Rect struct{ X, Y, W, H float64 }

// CommandKind 区分绘制指令类型。
type CommandKind uint8

const (
	CmdRect CommandKind = iota
	CmdText
	CmdLine
	CmdBorder
	CmdImage
	CmdControl
	CmdCanvas
	CmdScrollbar
	CmdShadow     // box-shadow
	CmdBackground // background-image (url / linear-gradient)
	CmdOutline    // outline
	CmdTextShadow // text-shadow
	CmdSelectPopup
)

// Command 是一条绘制指令。
type Command struct {
	Kind       CommandKind
	Rect       Rect
	Text       string
	Color      css.Color
	FontSize   float64
	Bold       bool
	Italic     bool
	Mono       bool
	Opacity    float64
	LineWidth  float64
	Radius     float64
	Image      image.Image
	Canvas     *canvas.Surface
	Control    layout.ControlKind
	Checked    bool
	Focused    bool
	ZIndex     int   // 所属 stacking context 的 z-index
	PaintOrder int   // 同 z-index 时的文档序
	SubOrder   int   // 0=背景/边框，1=负 z-index 后代，2=常规内容
	Clip       *Rect // 祖先 overflow 裁剪区（nil 表示不裁剪）

	// CmdScrollbar 专用字段
	Vertical bool    // true=纵向滚动条，false=横向
	ThumbLen float64 // 滑块长度
	ThumbPos float64 // 滑块相对轨道起点的偏移

	HheaBaseline bool // 文本盒由布局层度量，启用 Chrome hhea 基线对齐

	// CmdControl 专用：控件的 border-box 矩形（Rect 为 content box）。
	// 勾选态的蓝底、select 箭头、textarea resize 手柄需贴齐 border-box。
	BorderRect Rect

	// P7-A 视觉属性
	Shadows            []css.Shadow
	LetterSpacing      float64
	FontFamily         string
	AccentColor        css.Color
	HasAccent          bool
	OutlineWidth       float64
	OutlineOffset      float64
	OutlineColor       css.Color
	OutlineStyle       string
	BorderStyle        string       // "dashed" | "dotted" | "solid" | ...
	BorderColors       [4]css.Color // 上右下左独立边框颜色
	BorderMultiColor   bool         // true 时按 BorderColors 逐边绘制
	TopGapX1, TopGapX2 float64      // CmdBorder 顶边在 [X1,X2] 区间断开（fieldset legend 骑边框）
	HasTopGap          bool
	BackgroundKind     string // "none" | "url" | "linear-gradient" | "conic-gradient"
	BackgroundGrad     *css.LinearGradient
	BgConic            *css.ConicGradient
	BgRadial           *css.RadialGradient
	MaskRadial         *css.RadialGradient // mask-image: radial-gradient(...)
	TextStrokeWidth    float64
	TextStrokeColor    css.Color
	HasTextStroke      bool
	TextFillLayers     []css.BackgroundLayer // background-clip: text 的渐变填充层（顶层在前）
	TextFillRect       Rect                  // 渐变填充的坐标区域
	MaskLinear         *css.LinearGradient   // mask-image: linear-gradient(...) 水平扫染遮罩
	MaskRect           Rect                  // mask 参照盒（border box）
	MaskSize           css.BackgroundSize
	MaskPos            css.BackgroundPosition
	BgClipRect         *Rect // background-clip 区域（nil 表示不额外裁剪）
	BackgroundSize     css.BackgroundSize
	BackgroundPos      css.BackgroundPosition
	BackgroundRepeat   css.BackgroundRepeat

	// P7-B 表单占位符
	Placeholder         bool
	PlaceholderColor    css.Color
	HasPlaceholderColor bool

	// CmdSelectPopup 下拉弹层
	SelectOptions      []string
	SelectSelected     int
	SelectItemH        float64
	SelectScrollOffset int
	SelectTotal        int

	// CSS transform（P7-B）
	Transform    [6]float64
	HasTransform bool
	BlendMode    string // mix-blend-mode: normal | multiply | screen | overlay
	Filter       string // filter 函数列表

	// P7-C ::-webkit-scrollbar 外观
	ScrollbarTrackColor    css.Color
	ScrollbarThumbColor    css.Color
	HasScrollbarTrackColor bool
	HasScrollbarThumbColor bool
	ScrollbarTrackRadius   float64
	ScrollbarThumbRadius   float64
}

// Shift 将指令几何信息整体平移（如为窗口模式地址栏预留顶部空间）。
func (c *Command) Shift(dx, dy float64) {
	c.Rect.X += dx
	c.Rect.Y += dy
	if c.Clip != nil {
		c.Clip.X += dx
		c.Clip.Y += dy
	}
}

// Build 遍历布局树，生成绘制指令。
// 按 (z-index, 文档序, 层级) 稳定排序，保证定位元素与负层级正确叠放。
// viewport 为可选视口矩形，供 fixed 定位元素重置裁剪与滚动偏移。
func Build(root *layout.Box, viewport ...Rect) []Command {
	var cmds []Command
	if root == nil {
		return cmds
	}
	vp := Rect{X: 0, Y: 0, W: root.Rect.W, H: root.Rect.H}
	if len(viewport) > 0 {
		vp = viewport[0]
	}
	// CSS 2.1 §14.2：html 背景透明时，body 背景传播到画布（覆盖整个视口）。
	if root.Node != nil && root.Node.Tag == "html" &&
		root.Style.BackgroundColor.A == 0 && root.Style.BackgroundImage.Kind == "none" {
		for _, child := range root.Children {
			if child.Node != nil && child.Node.Tag == "body" && child.Style.BackgroundColor.A > 0 {
				cmds = append(cmds, Command{
					Kind:       CmdRect,
					Rect:       Rect{X: 0, Y: 0, W: vp.W, H: vp.H},
					Color:      child.Style.BackgroundColor,
					Opacity:    1,
					ZIndex:     -1 << 29,
					PaintOrder: -1,
					SubOrder:   -1,
				})
				break
			}
		}
	}
	visit(root, &cmds, visitCtx{
		opacity:   1,
		viewport:  &vp,
		blendMode: "normal",
	})
	sort.SliceStable(cmds, func(i, j int) bool {
		if cmds[i].ZIndex != cmds[j].ZIndex {
			return cmds[i].ZIndex < cmds[j].ZIndex
		}
		if cmds[i].PaintOrder != cmds[j].PaintOrder {
			return cmds[i].PaintOrder < cmds[j].PaintOrder
		}
		return cmds[i].SubOrder < cmds[j].SubOrder
	})
	return cmds
}

func withOpacity(c css.Color, opacity float64) css.Color {
	c.A *= opacity
	if c.A < 0 {
		c.A = 0
	}
	if c.A > 1 {
		c.A = 1
	}
	return c
}

// visitCtx 保存递归遍历中的累积裁剪与滚动状态。
type visitCtx struct {
	opacity          float64
	clip             *Rect   // 祖先 overflow 裁剪区（视口坐标）
	viewport         *Rect   // 视口裁剪区，fixed 元素使用
	scrollX, scrollY float64 // 祖先累积滚动偏移（不含当前盒）
	transform        css.Matrix2D
	hasTransform     bool
	blendMode        string
	filter           string
}

func visit(b *layout.Box, cmds *[]Command, ctx visitCtx) {
	if b == nil || b.Style.Visibility == "hidden" {
		return
	}
	start := len(*cmds)
	opacity := ctx.opacity * b.Style.Opacity
	if opacity < 0 {
		opacity = 0
	}
	if opacity > 1 {
		opacity = 1
	}
	z, order, sub := b.StackZ, b.PaintOrder, 2
	// 负 z-index 的 stacking context 应绘制在建立它的祖先背景之上、
	// 祖先常规流内容之下（CSS 2.1 Appendix E）。
	if z < 0 {
		if p := nearestStackParent(b); p != nil {
			z, order = p.StackZ, p.PaintOrder
		} else {
			z, order = 0, 0
		}
		sub = 1
	}
	bgSub, fgSub := 0, sub
	if sub == 1 {
		bgSub = 1
	}

	// 模态对话框遮罩：盖住此前所有绘制内容，但位于对话框自身之下。
	if b.Backdrop != nil {
		*cmds = append(*cmds, Command{
			Kind:       CmdRect,
			Rect:       Rect{X: b.Backdrop.X, Y: b.Backdrop.Y, W: b.Backdrop.W, H: b.Backdrop.H},
			Color:      css.Color{R: 0, G: 0, B: 0, A: 0.25},
			ZIndex:     z,
			PaintOrder: order,
			SubOrder:   -1,
		})
	}

	bgRect := Rect{
		X: b.Rect.X - b.Padding.Left - b.BorderWidth,
		Y: b.Rect.Y - b.Padding.Top - b.BorderWidth,
		W: b.Rect.W + b.Padding.Left + b.Padding.Right + b.BorderWidth*2,
		H: b.Rect.H + b.Padding.Top + b.Padding.Bottom + b.BorderWidth*2,
	}
	if b.CollapseMode {
		bgRect = Rect{X: b.CollapseRect.X, Y: b.CollapseRect.Y, W: b.CollapseRect.W, H: b.CollapseRect.H}
	}
	// background-clip: text 的渐变层不画成矩形，转交文本绘制按字形裁切
	var textFillLayers []css.BackgroundLayer
	// box-shadow 位于元素背景之下
	if len(b.Style.Shadows) > 0 && opacity > 0 {
		*cmds = append(*cmds, Command{
			Kind:       CmdShadow,
			Rect:       bgRect,
			Shadows:    b.Style.Shadows,
			Radius:     b.BorderRadius,
			Opacity:    opacity,
			ZIndex:     z,
			PaintOrder: order,
			SubOrder:   bgSub,
		})
	}
	// 背景色（含 padding 与 border 区），须遵守 border-radius 圆角裁剪。
	bg := withOpacity(b.Style.BackgroundColor, opacity)
	if bg.A > 0 {
		*cmds = append(*cmds, Command{
			Kind:       CmdRect,
			Rect:       bgRect,
			Color:      bg,
			Radius:     b.BorderRadius,
			Opacity:    opacity,
			ZIndex:     z,
			PaintOrder: order,
			SubOrder:   bgSub,
		})
	}
	// 背景图 / 渐变（覆盖纯色背景，位于边框之下；多背景按 CSS 规范首层在上）
	if opacity > 0 && !b.CollapseMode {
		layers := b.Style.BackgroundLayers
		if len(layers) == 0 && b.Style.BackgroundImage.Kind != "none" {
			layers = []css.BackgroundLayer{{
				Image: b.Style.BackgroundImage, Size: b.Style.BackgroundSize,
				Pos: b.Style.BackgroundPos, Repeat: b.Style.BackgroundRepeat,
				Clip: b.Style.BackgroundClip, Origin: b.Style.BackgroundOrigin,
			}}
		}
		multi := len(layers) > 1
		for i := len(layers) - 1; i >= 0; i-- {
			layer := layers[i]
			if layer.Image.Kind == "none" {
				continue
			}
			if layer.Clip == "text" {
				textFillLayers = append(textFillLayers, layer)
				continue
			}
			img := b.Background
			if multi && len(b.BackgroundImages) > i {
				img = b.BackgroundImages[i]
			}
			rect := bgRect
			var clipRect *Rect
			if multi || layer.Clip != "border-box" || layer.Origin == "border-box" || layer.Origin == "content-box" || layer.Image.Kind == "conic-gradient" {
				rect = backgroundBoxRect(bgRect, b.BorderWidth, b.Padding, layer.Origin)
				if layer.Clip != "border-box" {
					cr := backgroundBoxRect(bgRect, b.BorderWidth, b.Padding, layer.Clip)
					clipRect = &cr
				}
			}
			*cmds = append(*cmds, Command{
				Kind:             CmdBackground,
				Rect:             rect,
				Image:            img,
				BackgroundKind:   layer.Image.Kind,
				BackgroundGrad:   layer.Image.Gradient,
				BgConic:          layer.Image.Conic,
				BgRadial:         layer.Image.Radial,
				MaskRadial:       b.Style.MaskImage.Radial,
				BgClipRect:       clipRect,
				BackgroundSize:   layer.Size,
				BackgroundPos:    layer.Pos,
				BackgroundRepeat: layer.Repeat,
				Radius:           b.BorderRadius,
				Opacity:          opacity,
				ZIndex:           z,
				PaintOrder:       order,
				SubOrder:         bgSub,
			})
		}
	}
	// 折叠边框（CSS 2.1 §17.6.2）：按冲突消解后的样式逐边绘制矩形条
	if b.CollapseMode && opacity > 0 {
		r := b.CollapseRect
		for i, edge := range b.CollapseBorders {
			if !edge.Draw || edge.Width <= 0 {
				continue
			}
			var er Rect
			switch i {
			case 0: // top
				er = Rect{X: r.X, Y: r.Y, W: r.W, H: edge.Width}
			case 1: // right
				er = Rect{X: r.X + r.W - edge.Width, Y: r.Y, W: edge.Width, H: r.H}
			case 2: // bottom
				er = Rect{X: r.X, Y: r.Y + r.H - edge.Width, W: r.W, H: edge.Width}
			case 3: // left
				er = Rect{X: r.X, Y: r.Y, W: edge.Width, H: r.H}
			}
			*cmds = append(*cmds, Command{
				Kind:       CmdRect,
				Rect:       er,
				Color:      withOpacity(edge.Color, opacity),
				Opacity:    opacity,
				ZIndex:     z,
				PaintOrder: order,
				SubOrder:   bgSub,
			})
		}
	} else if b.Style.BorderStyle != "none" && opacity > 0 {
		sides := b.Style.BorderSideWidth
		if !b.Style.BorderSidesSet {
			sides = [4]float64{b.BorderWidth, b.BorderWidth, b.BorderWidth, b.BorderWidth}
		}
		if b.Style.BorderSidesSet && (sides[0] != sides[1] || sides[0] != sides[2] || sides[0] != sides[3]) {
			// 四边宽度不等（含单边为 0 的 HUD 四角 L 形）：逐边绘制填充条。
			col := withOpacity(b.Style.BorderColor, opacity)
			bx, by, bw, bh := bgRect.X, bgRect.Y, bgRect.W, bgRect.H
			edges := []Rect{
				{X: bx, Y: by, W: bw, H: sides[0]},
				{X: bx + bw - sides[1], Y: by, W: sides[1], H: bh},
				{X: bx, Y: by + bh - sides[2], W: bw, H: sides[2]},
				{X: bx, Y: by, W: sides[3], H: bh},
			}
			for _, er := range edges {
				if er.W <= 0 || er.H <= 0 {
					continue
				}
				*cmds = append(*cmds, Command{
					Kind: CmdRect, Rect: er, Color: col, Opacity: opacity,
					ZIndex: z, PaintOrder: order, SubOrder: bgSub,
				})
			}
		} else if b.BorderWidth > 0 {
			bc := Command{
				Kind: CmdBorder,
				Rect: Rect{
					X: b.Rect.X - b.Padding.Left - b.BorderWidth/2,
					Y: b.Rect.Y - b.Padding.Top - b.BorderWidth/2,
					W: b.Rect.W + b.Padding.Left + b.Padding.Right + b.BorderWidth,
					H: b.Rect.H + b.Padding.Top + b.Padding.Bottom + b.BorderWidth,
				},
				Color:       withOpacity(b.Style.BorderColor, opacity),
				LineWidth:   b.BorderWidth,
				Radius:      b.BorderRadius,
				BorderStyle: b.Style.BorderStyle,
				Opacity:     opacity,
				ZIndex:      z,
				PaintOrder:  order,
				SubOrder:    bgSub,
			}
			// fieldset 的首个 legend 盒骑在顶边框上：顶边在 legend 水平区间断开，
			// 边框矩形顶边下移到 legend 垂直中心（Chrome 实测 legend 中线即顶边框线）。
			if b.Node != nil && b.Node.Tag == "fieldset" && len(b.Children) > 0 {
				lg := b.Children[0]
				if lg.Node != nil && lg.Node.Tag == "legend" {
					lgTop := lg.Rect.Y - lg.Padding.Top - lg.BorderWidth
					lgH := lg.Rect.H + lg.Padding.Top + lg.Padding.Bottom + lg.BorderWidth*2
					shift := lgTop + lgH/2 - bc.Rect.Y
					bc.Rect.Y += shift
					bc.Rect.H -= shift
					if bc.Rect.H < 0 {
						bc.Rect.H = 0
					}
					bc.HasTopGap = true
					bc.TopGapX1 = lg.Rect.X - lg.Padding.Left - lg.BorderWidth - 3
					bc.TopGapX2 = lg.Rect.X + lg.Rect.W + lg.Padding.Right + lg.BorderWidth + 3
				}
			}
			if b.Style.BorderSideColorSet {
				bc.BorderMultiColor = true
				for i := 0; i < 4; i++ {
					bc.BorderColors[i] = withOpacity(b.Style.BorderSideColor[i], opacity)
				}
			}
			*cmds = append(*cmds, bc)
		}
	}
	// outline（不占布局空间，绘制于边框之外）
	if b.Style.OutlineStyle != "none" && b.Style.OutlineWidth > 0 && opacity > 0 {
		off := b.Style.OutlineOffset + b.Style.OutlineWidth/2
		*cmds = append(*cmds, Command{
			Kind: CmdOutline,
			Rect: Rect{
				X: bgRect.X - off,
				Y: bgRect.Y - off,
				W: bgRect.W + off*2,
				H: bgRect.H + off*2,
			},
			Color:        withOpacity(b.Style.OutlineColor, opacity),
			LineWidth:    b.Style.OutlineWidth,
			Radius:       b.BorderRadius + off,
			OutlineStyle: b.Style.OutlineStyle,
			Opacity:      opacity,
			ZIndex:       z,
			PaintOrder:   order,
			SubOrder:     bgSub,
		})
	}
	// 内联 SVG：按 viewBox 与盒尺寸生成 Canvas 2D 绘图命令
	if b.Node != nil && b.Node.Tag == "svg" && b.Rect.W > 0 && b.Rect.H > 0 && opacity > 0 {
		surf := BuildSVG(b.Node, b.Rect.W, b.Rect.H, withOpacity(b.Style.Color, opacity))
		*cmds = append(*cmds, Command{
			Kind: CmdCanvas, Canvas: surf,
			Rect:       Rect{X: b.Rect.X, Y: b.Rect.Y, W: b.Rect.W, H: b.Rect.H},
			Opacity:    opacity,
			ZIndex:     z,
			PaintOrder: order,
			SubOrder:   fgSub,
		})
	}
	// 替换元素图片
	if b.Image != nil && opacity > 0 {
		*cmds = append(*cmds, Command{
			Kind:       CmdImage,
			Rect:       Rect{X: b.Rect.X, Y: b.Rect.Y, W: b.Rect.W, H: b.Rect.H},
			Image:      b.Image,
			Opacity:    opacity,
			ZIndex:     z,
			PaintOrder: order,
			SubOrder:   fgSub,
		})
	}
	// <canvas> 2D 绘图表面
	if b.Canvas != nil && opacity > 0 {
		*cmds = append(*cmds, Command{
			Kind:       CmdCanvas,
			Rect:       Rect{X: b.Rect.X, Y: b.Rect.Y, W: b.Rect.W, H: b.Rect.H},
			Canvas:     b.Canvas,
			Opacity:    opacity,
			ZIndex:     z,
			PaintOrder: order,
			SubOrder:   fgSub,
		})
	}
	// 表单控件：背景与边框已由通用逻辑生成，此处绘制控件内部视觉。
	if b.Control != layout.ControlNone && opacity > 0 {
		checked, focused := false, false
		if b.Node != nil {
			_, checked = b.Node.Attr["checked"]
			_, focused = b.Node.Attr[css.FocusAttr]
		}
		*cmds = append(*cmds, Command{
			Kind:                CmdControl,
			Rect:                Rect{X: b.Rect.X, Y: b.Rect.Y, W: b.Rect.W, H: b.Rect.H},
			BorderRect:          bgRect,
			Text:                b.ControlText,
			Color:               withOpacity(b.Style.Color, opacity),
			FontSize:            b.Style.FontSize,
			Bold:                b.Style.FontWeight >= 600,
			Italic:              b.Style.FontStyle == "italic",
			Mono:                b.Style.FontFamily == "monospace",
			FontFamily:          b.Style.FontFamilyRaw,
			AccentColor:         b.Style.AccentColor,
			HasAccent:           b.Style.HasAccentColor,
			Opacity:             opacity,
			Control:             b.Control,
			Checked:             checked,
			Focused:             focused,
			Placeholder:         b.Placeholder,
			PlaceholderColor:    b.Style.PlaceholderColor,
			HasPlaceholderColor: b.Style.HasPlaceholderColor,
			ZIndex:              z,
			PaintOrder:          order,
			SubOrder:            fgSub,
		})
		return
	}
	// 列表项标记
	if b.MarkerText != "" {
		*cmds = append(*cmds, Command{
			Kind:       CmdText,
			Rect:       Rect{X: b.MarkerX, Y: b.MarkerY, W: b.Style.FontSize * 2, H: b.Style.FontSize * b.Style.LineHeight},
			Text:       b.MarkerText,
			Color:      withOpacity(b.Style.Color, opacity),
			FontSize:   b.Style.FontSize,
			Bold:       b.Style.FontWeight >= 600,
			Italic:     b.Style.FontStyle == "italic",
			Mono:       b.Style.FontFamily == "monospace",
			Opacity:    opacity,
			ZIndex:     z,
			PaintOrder: order,
			SubOrder:   fgSub,
		})
	}
	// 文本节点（color:transparent 但带 -webkit-text-stroke 时仍需绘制描边）
	fillCol := b.Style.Color
	if b.Style.HasTextFillColor {
		fillCol = b.Style.TextFillColor
	}
	if b.Text != "" && (fillCol.A > 0 || b.Style.HasTextStroke || len(textFillLayers) > 0) {
		col := withOpacity(fillCol, opacity)
		if len(b.Style.TextShadows) > 0 {
			*cmds = append(*cmds, Command{
				Kind:         CmdTextShadow,
				Rect:         Rect{X: b.Rect.X, Y: b.Rect.Y, W: b.Rect.W, H: b.Rect.H},
				HheaBaseline: true,
				Text:         b.Text,
				Shadows:      b.Style.TextShadows,
				FontSize:     b.Style.FontSize,
				Bold:         b.Style.FontWeight >= 600,
				Italic:       b.Style.FontStyle == "italic",
				Mono:         b.Style.FontFamily == "monospace",
				FontFamily:   b.Style.FontFamilyRaw,
				Opacity:      opacity,
				ZIndex:       z,
				PaintOrder:   order,
				SubOrder:     fgSub,
			})
		}
		*cmds = append(*cmds, Command{
			Kind:         CmdText,
			Rect:         Rect{X: b.Rect.X, Y: b.Rect.Y, W: b.Rect.W, H: b.Rect.H},
			HheaBaseline: true,
			Text:         b.Text,
			Color:        col,
			FontSize:     b.Style.FontSize,
			Bold:         b.Style.FontWeight >= 600,
			Italic:       b.Style.FontStyle == "italic",
			Mono:         b.Style.FontFamily == "monospace",
			FontFamily:   b.Style.FontFamilyRaw,
			LetterSpacing: b.Style.LetterSpacing.Resolve(css.ResolveCtx{
				FontSize: b.Style.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600,
			}),
			TextStrokeWidth: b.Style.TextStrokeWidth,
			TextStrokeColor: withOpacity(b.Style.TextStrokeColor, opacity),
			HasTextStroke:   b.Style.HasTextStroke,
			TextFillLayers:  textFillLayers,
			TextFillRect:    bgRect,
			MaskLinear:      b.Style.MaskLinear,
			MaskRect:        bgRect,
			MaskSize:        b.Style.MaskSize,
			MaskPos:         b.Style.MaskPos,
			Opacity:         opacity,
			ZIndex:          z,
			PaintOrder:      order,
			SubOrder:        fgSub,
		})
		appendDecoration(cmds, b, col, opacity, z, order, fgSub)
	}

	// 计算本盒贡献的滚动偏移与后代生效的累积裁剪区。
	// 每个盒只应用自身相对祖先的 delta，祖先偏移已在祖先的递归中传递。
	deltaX, deltaY := b.ScrollX, b.ScrollY
	childCtx := ctx
	childCtx.opacity = opacity
	childCtx.scrollX = ctx.scrollX + b.ScrollX
	childCtx.scrollY = ctx.scrollY + b.ScrollY
	childCtx.clip = ctx.clip
	if b.Style.Position == "fixed" {
		// fixed 定位相对视口，不受任何祖先滚动与 overflow 裁剪影响。
		deltaX, deltaY = -ctx.scrollX, -ctx.scrollY
		childCtx.scrollX, childCtx.scrollY = 0, 0
		childCtx.clip = ctx.viewport
	}
	if b.Clip != nil {
		childCtx.clip = intersectClip(childCtx.clip, &Rect{X: b.Clip.X, Y: b.Clip.Y, W: b.Clip.W, H: b.Clip.H})
	}
	// CSS transform：围绕 border-box 的 transform-origin 合成 2D 仿射矩阵。
	if m, ok := b.Style.TransformMatrix(bgRect.W, bgRect.H); ok {
		ox, oy := b.Style.TransformOrigin(bgRect.W, bgRect.H)
		local := m.AroundOrigin(bgRect.X+ox, bgRect.Y+oy)
		if ctx.hasTransform {
			childCtx.transform = ctx.transform.Mul(local)
		} else {
			childCtx.transform = local
		}
		childCtx.hasTransform = true
	}
	if b.Style.MixBlendMode != "" && b.Style.MixBlendMode != "normal" {
		childCtx.blendMode = b.Style.MixBlendMode
	} else if b.Style.Isolation == "isolate" {
		childCtx.blendMode = "normal"
	}
	childCtx.filter = b.Style.Filter

	for _, c := range b.Children {
		visit(c, cmds, childCtx)
	}
	// 容器自身的 overflow 裁剪与滚动偏移只作用于后代命令，保留自身背景/边框完整。
	for i := start; i < len(*cmds); i++ {
		cmd := &(*cmds)[i]
		cmd.Rect.X -= deltaX
		cmd.Rect.Y -= deltaY
		if childCtx.clip != nil {
			// 与祖先已设置的裁剪区取交集，避免外层覆盖内层更紧的裁剪。
			cmd.Clip = intersectClip(cmd.Clip, childCtx.clip)
		}
		if childCtx.hasTransform && cmd.Kind != CmdScrollbar && cmd.Kind != CmdSelectPopup {
			cmd.Transform = [6]float64(childCtx.transform)
			cmd.HasTransform = true
		}
		if childCtx.blendMode != "" && childCtx.blendMode != "normal" {
			cmd.BlendMode = childCtx.blendMode
		}
		if childCtx.filter != "" {
			cmd.Filter = childCtx.filter
		}
	}
	appendScrollbars(cmds, b, childCtx.clip, opacity, z, fgSub)
}

// appendScrollbars 在可滚动容器的右侧/底部追加 overlay 滚动条指令。
func appendScrollbars(cmds *[]Command, b *layout.Box, clip *Rect, opacity float64, z, sub int) {
	geoms := b.Scrollbars((*layout.Rect)(clip))
	if len(geoms) == 0 {
		return
	}
	order := 1 << 29 // 同 z-index 下绘制于容器内容之上
	for _, g := range geoms {
		pos, length := g.Thumb.Y-g.Track.Y, g.Thumb.H
		if !g.Vertical {
			pos, length = g.Thumb.X-g.Track.X, g.Thumb.W
		}
		*cmds = append(*cmds, Command{
			Kind:                   CmdScrollbar,
			Vertical:               g.Vertical,
			ThumbLen:               length,
			ThumbPos:               pos,
			Rect:                   Rect(g.Track),
			Opacity:                opacity,
			ZIndex:                 z,
			PaintOrder:             order,
			SubOrder:               sub,
			Clip:                   clip,
			ScrollbarTrackColor:    g.TrackColor,
			ScrollbarThumbColor:    g.ThumbColor,
			HasScrollbarTrackColor: g.HasTrackColor,
			HasScrollbarThumbColor: g.HasThumbColor,
			ScrollbarTrackRadius:   g.TrackRadius,
			ScrollbarThumbRadius:   g.ThumbRadius,
		})
	}
}

func intersectClip(a, b *Rect) *Rect {
	if a == nil {
		cp := *b
		return &cp
	}
	x := mathMax(a.X, b.X)
	y := mathMax(a.Y, b.Y)
	r := mathMin(a.X+a.W, b.X+b.W)
	bottom := mathMin(a.Y+a.H, b.Y+b.H)
	return &Rect{X: x, Y: y, W: mathMax(0, r-x), H: mathMax(0, bottom-y)}
}

func mathMax(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func mathMin(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func appendDecoration(cmds *[]Command, b *layout.Box, col css.Color, opacity float64, z, order, sub int) {
	deco := b.Style.TextDecoration
	if deco == "none" || b.Text == "" {
		return
	}
	thick := b.Style.FontSize * 0.06
	if thick < 1 {
		thick = 1
	}
	var y float64
	switch deco {
	case "underline":
		y = b.Rect.Y + b.Style.FontSize*0.98
	case "line-through":
		y = b.Rect.Y + b.Style.FontSize*0.52
	case "overline":
		y = b.Rect.Y + b.Style.FontSize*0.12
	default:
		return
	}
	*cmds = append(*cmds, Command{
		Kind:       CmdLine,
		Rect:       Rect{X: b.Rect.X, Y: y, W: b.Rect.W, H: thick},
		Color:      col,
		LineWidth:  thick,
		Opacity:    opacity,
		ZIndex:     z,
		PaintOrder: order,
		SubOrder:   sub,
	})
}

// backgroundBoxRect 返回 border-box / padding-box / content-box 对应的矩形。
func backgroundBoxRect(base Rect, borderW float64, pad css.Rect, box string) Rect {
	switch box {
	case "padding-box":
		w := base.W - 2*borderW - pad.Left - pad.Right
		h := base.H - 2*borderW - pad.Top - pad.Bottom
		if w < 0 {
			w = 0
		}
		if h < 0 {
			h = 0
		}
		return Rect{X: base.X + borderW, Y: base.Y + borderW, W: w, H: h}
	case "content-box":
		x := base.X + borderW + pad.Left
		y := base.Y + borderW + pad.Top
		w := base.W - 2*borderW - pad.Left - pad.Right
		h := base.H - 2*borderW - pad.Top - pad.Bottom
		if w < 0 {
			w = 0
		}
		if h < 0 {
			h = 0
		}
		return Rect{X: x, Y: y, W: w, H: h}
	default:
		return base
	}
}

// nearestStackParent 返回 b 所属负层级上下文的建立者（最近的 StackZ 不同的祖先）。
func nearestStackParent(b *layout.Box) *layout.Box {
	for p := b.Parent; p != nil; p = p.Parent {
		if p.StackZ != b.StackZ {
			return p
		}
	}
	return nil
}
