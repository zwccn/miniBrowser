// Package css 负责 CSS 解析与 ComputedStyle 计算。
// 声明解析自研；选择器匹配交给 cascadia；
// 通过 dom.Node.HTMLNode() 访问原始 html 树，不引入额外 DOM 抽象。
package css

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

// Color 是 RGBA 颜色，各分量范围 [0,1]。
type Color struct {
	R, G, B, A float64
}

// ParseColor 解析 #rgb / #rgba / #rrggbb / #rrggbbaa / rgb() / rgba() /
// hsl() / hsla() / 148 个 CSS 具名色 / transparent。
func ParseColor(s string) (Color, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return Color{}, false
	}
	if s == "transparent" {
		return Color{0, 0, 0, 0}, true
	}
	if c, ok := colornames.Map[s]; ok {
		return Color{
			R: float64(c.R) / 255,
			G: float64(c.G) / 255,
			B: float64(c.B) / 255,
			A: float64(c.A) / 255,
		}, true
	}
	if strings.HasPrefix(s, "#") {
		hex := s[1:]
		switch len(hex) {
		case 3, 4:
			var b strings.Builder
			for _, ch := range hex {
				b.WriteByte(byte(ch))
				b.WriteByte(byte(ch))
			}
			hex = b.String()
		case 6, 8:
		default:
			return Color{}, false
		}
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return Color{}, false
		}
		var c Color
		if len(hex) == 8 {
			c = Color{
				R: float64((v>>24)&0xff) / 255,
				G: float64((v>>16)&0xff) / 255,
				B: float64((v>>8)&0xff) / 255,
				A: float64(v&0xff) / 255,
			}
		} else {
			c = Color{
				R: float64((v>>16)&0xff) / 255,
				G: float64((v>>8)&0xff) / 255,
				B: float64(v&0xff) / 255,
				A: 1,
			}
		}
		return c, true
	}
	if strings.HasPrefix(s, "rgb(") && strings.HasSuffix(s, ")") {
		return parseRGBFunc(s[4:len(s)-1], false)
	}
	if strings.HasPrefix(s, "rgba(") && strings.HasSuffix(s, ")") {
		return parseRGBFunc(s[5:len(s)-1], true)
	}
	if strings.HasPrefix(s, "hsl(") && strings.HasSuffix(s, ")") {
		return parseHSLFunc(s[4:len(s)-1], false)
	}
	if strings.HasPrefix(s, "hsla(") && strings.HasSuffix(s, ")") {
		return parseHSLFunc(s[5:len(s)-1], true)
	}
	return Color{}, false
}

func parseRGBFunc(body string, forceAlpha bool) (Color, bool) {
	hasSlash := strings.Contains(body, "/")
	body = strings.ReplaceAll(body, "/", " ")
	fields := strings.FieldsFunc(body, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	if len(fields) < 3 || len(fields) > 4 {
		return Color{}, false
	}
	if len(fields) == 4 && !forceAlpha && !hasSlash {
		return Color{}, false
	}
	var vals [4]float64
	vals[3] = 1
	for i := 0; i < len(fields); i++ {
		v, ok := parseCSSFloat(fields[i])
		if !ok {
			return Color{}, false
		}
		if strings.HasSuffix(fields[i], "%") {
			v = v * 255 / 100
		}
		vals[i] = v
	}
	if vals[0] < 0 || vals[0] > 255 || vals[1] < 0 || vals[1] > 255 || vals[2] < 0 || vals[2] > 255 {
		return Color{}, false
	}
	return Color{vals[0] / 255, vals[1] / 255, vals[2] / 255, clamp01(vals[3])}, true
}

func parseHSLFunc(body string, forceAlpha bool) (Color, bool) {
	body = strings.ReplaceAll(body, "/", " ")
	fields := strings.FieldsFunc(body, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	if len(fields) < 3 || len(fields) > 4 {
		return Color{}, false
	}
	if len(fields) == 4 && !forceAlpha {
		return Color{}, false
	}
	h, ok := parseCSSFloat(strings.TrimSuffix(fields[0], "deg"))
	if !ok {
		return Color{}, false
	}
	s, ok := parseCSSFloat(strings.TrimSuffix(fields[1], "%"))
	if !ok {
		return Color{}, false
	}
	l, ok := parseCSSFloat(strings.TrimSuffix(fields[2], "%"))
	if !ok {
		return Color{}, false
	}
	a := 1.0
	if len(fields) == 4 {
		a, ok = parseCSSFloat(fields[3])
		if !ok {
			return Color{}, false
		}
	}
	s /= 100
	l /= 100
	if s < 0 || s > 1 || l < 0 || l > 1 {
		return Color{}, false
	}
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return Color{r + m, g + m, b + m, clamp01(a)}, true
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Length 表示 CSS 长度值；Unit 为 "auto" 时由布局阶段决定。
// Calc 非空时按多单位线性组合求值（CSS Values Level 4 calc()）。
type Length struct {
	Val   float64
	Unit  string // auto | calc | clamp | px | em | rem | % | vw | vh | pt
	Calc  []CalcTerm
	Clamp []Length // clamp(min, val, max)：解析时保留三项，Resolve 时钳制
}

// ResolveCtx 是长度换算所需的上下文。
type ResolveCtx struct {
	FontSize, RootFontSize                    float64
	LineHeight, RootLineHeight                float64 // lh / rlh 单位基准（像素）
	ViewportW, ViewportH, ContainingW, ContainingH float64
}

// AutoLength 返回 auto 长度。
func AutoLength() Length { return Length{Unit: "auto"} }

// Px 返回像素长度。
func Px(v float64) Length { return Length{Val: v, Unit: "px"} }

// Em 返回以元素自身字号为基准的长度。
func Em(v float64) Length { return Length{Val: v, Unit: "em"} }

// IsAuto 判断是否为 auto 或未指定。
func (l Length) IsAuto() bool { return l.Unit == "auto" || l.Unit == "" }

// Resolve 把长度换算为像素（百分比按横轴 containing block 宽度解析）。
func (l Length) Resolve(c ResolveCtx) float64 {
	return l.resolve(c, false)
}

// ResolveY 按纵轴基准解析长度（百分比参照 containing block 高度，常用于 height/top/bottom）。
func (l Length) ResolveY(c ResolveCtx) float64 {
	return l.resolve(c, true)
}

func (l Length) resolve(c ResolveCtx, vertical bool) float64 {
	if l.IsAuto() {
		return 0
	}
	if len(l.Clamp) >= 3 {
		lo, mid, hi := l.Clamp[0].resolve(c, vertical), l.Clamp[1].resolve(c, vertical), l.Clamp[2].resolve(c, vertical)
		return math.Max(lo, math.Min(mid, hi))
	}
	if len(l.Calc) > 0 {
		sum := 0.0
		for _, t := range l.Calc {
			sum += (Length{Val: t.Val, Unit: t.Unit}).resolveSingle(c, vertical)
		}
		return sum
	}
	return l.resolveSingle(c, vertical)
}

func (l Length) resolveSingle(c ResolveCtx, vertical bool) float64 {
	root := c.RootFontSize
	if root <= 0 {
		root = 16
	}
	switch l.Unit {
	case "px", "", "calc":
		return l.Val
	case "pt":
		return l.Val * 96 / 72
	case "em":
		return l.Val * c.FontSize
	case "rem":
		return l.Val * root
	case "lh":
		if c.LineHeight > 0 {
			return l.Val * c.LineHeight
		}
		return l.Val * c.FontSize * 1.2
	case "rlh":
		if c.RootLineHeight > 0 {
			return l.Val * c.RootLineHeight
		}
		return l.Val * root * 1.2
	case "vw", "svw", "lvw", "dvw":
		return l.Val * c.ViewportW / 100
	case "vh", "svh", "lvh", "dvh":
		return l.Val * c.ViewportH / 100
	case "ch":
		// 数字 "0" 的字形宽度，近似 0.54em（Chrome 实测比例）。
		return l.Val * c.FontSize * 0.54
	case "ex":
		return l.Val * c.FontSize * 0.5
	case "%":
		if vertical {
			basis := c.ContainingH
			if basis <= 0 {
				basis = c.ViewportH
			}
			return l.Val * basis / 100
		}
		return l.Val * c.ContainingW / 100
	default:
		return l.Val
	}
}

// parseLength 解析 CSS 长度（含 calc()、em/rem/%/vw/vh/pt 与关键字）。
func parseLength(s string) (Length, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return Length{}, false
	}
	if strings.HasPrefix(s, "calc(") {
		if terms, ok := parseCalc(s); ok {
			return Length{Unit: "calc", Calc: terms}, true
		}
		return Length{}, false
	}
	if strings.HasPrefix(s, "clamp(") {
		if terms, ok := parseClamp(s); ok {
			return Length{Unit: "clamp", Clamp: terms}, true
		}
		return Length{}, false
	}
	if s == "auto" {
		return AutoLength(), true
	}
	if s == "thin" {
		return Px(1), true
	}
	if s == "medium" {
		return Px(3), true
	}
	if s == "thick" {
		return Px(5), true
	}
	if strings.HasSuffix(s, "px") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
		return Length{Val: v, Unit: "px"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "pt") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "pt"), 64)
		return Length{Val: v, Unit: "pt"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "em") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "em"), 64)
		return Length{Val: v, Unit: "em"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "rem") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "rem"), 64)
		return Length{Val: v, Unit: "rem"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "rlh") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "rlh"), 64)
		return Length{Val: v, Unit: "rlh"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "lh") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "lh"), 64)
		return Length{Val: v, Unit: "lh"}, err == nil && v >= 0
	}
	// 动态/大小/小视口单位（Chrome 108+）：须先于 vw/vh 判断，因其共享后缀。
	for _, u := range []string{"svh", "lvh", "dvh"} {
		if strings.HasSuffix(s, u) {
			v, err := strconv.ParseFloat(strings.TrimSuffix(s, u), 64)
			return Length{Val: v, Unit: "vh"}, err == nil && v >= 0
		}
	}
	for _, u := range []string{"svw", "lvw", "dvw"} {
		if strings.HasSuffix(s, u) {
			v, err := strconv.ParseFloat(strings.TrimSuffix(s, u), 64)
			return Length{Val: v, Unit: "vw"}, err == nil && v >= 0
		}
	}
	if strings.HasSuffix(s, "vw") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "vw"), 64)
		return Length{Val: v, Unit: "vw"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "vh") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "vh"), 64)
		return Length{Val: v, Unit: "vh"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "ch") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "ch"), 64)
		return Length{Val: v, Unit: "ch"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "ex") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "ex"), 64)
		return Length{Val: v, Unit: "ex"}, err == nil && v >= 0
	}
	if strings.HasSuffix(s, "%") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		return Length{Val: v, Unit: "%"}, err == nil && v >= 0
	}
	if v, ok := parseCSSFloat(s); ok && v == 0 {
		return Px(0), true
	}
	return Length{}, false
}

// applyWebkitTextStroke 解析 -webkit-text-stroke 简写（<width> <color>，Chrome 109 支持）。
func applyWebkitTextStroke(s *ComputedStyle, v string, c ResolveCtx) {
	if strings.EqualFold(strings.TrimSpace(v), "none") {
		s.TextStrokeWidth, s.HasTextStroke = 0, false
		return
	}
	for _, f := range strings.Fields(v) {
		if l, ok := parseLength(f); ok {
			s.TextStrokeWidth = l.Resolve(c)
			s.HasTextStroke = s.TextStrokeWidth > 0
		} else if col, ok := ParseColor(f); ok {
			s.TextStrokeColor = col
		}
	}
}

// parseClamp 解析 clamp(min, val, max)（CSS Values Level 4，Chrome 79+）。
func parseClamp(s string) ([]Length, bool) {
	end := matchingParen(s, len("clamp"))
	if end != len(s)-1 {
		return nil, false
	}
	parts := splitCommas(s[len("clamp(") : len(s)-1])
	if len(parts) != 3 {
		return nil, false
	}
	out := make([]Length, 0, 3)
	for _, p := range parts {
		l, ok := parseLength(p)
		if !ok || l.IsAuto() {
			return nil, false
		}
		out = append(out, l)
	}
	return out, true
}

func parseCSSFloat(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// Rect 是解析后的 margin / padding，顺序上右下左（像素）。
type Rect struct{ Top, Right, Bottom, Left float64 }

// Edges 是未完全解析的 margin / padding，顺序上右下左。
type Edges struct{ Top, Right, Bottom, Left Length }

// ZeroEdges 返回四条边均为 0 的 Edges。
func ZeroEdges() Edges {
	z := Px(0)
	return Edges{z, z, z, z}
}

// Resolve 把 Edges 换算为像素矩形。
func (e Edges) Resolve(c ResolveCtx) Rect {
	return Rect{
		Top:    e.Top.Resolve(c),
		Right:  e.Right.Resolve(c),
		Bottom: e.Bottom.Resolve(c),
		Left:   e.Left.Resolve(c),
	}
}

func parseEdges(vals []string) (Edges, bool) {
	var ls []Length
	for _, v := range vals {
		l, ok := parseLength(v)
		if !ok {
			return Edges{}, false
		}
		ls = append(ls, l)
	}
	switch len(ls) {
	case 1:
		return Edges{ls[0], ls[0], ls[0], ls[0]}, true
	case 2:
		return Edges{ls[0], ls[1], ls[0], ls[1]}, true
	case 3:
		return Edges{ls[0], ls[1], ls[2], ls[1]}, true
	case 4:
		return Edges{ls[0], ls[1], ls[2], ls[3]}, true
	default:
		return Edges{}, false
	}
}

// ComputedStyle 是布局与绘制所需的全部计算样式。
type ComputedStyle struct {
	Color           Color
	BackgroundColor Color
	FontSize        float64
	FontSizeMedium  bool // 字号仍为默认 medium（未被作者/UA 显式设定），供 monospace 默认固定字号判定
	FontWeight      int // 400 常规，700 粗体
	FontStyle       string // "normal" | "italic"
	FontFamily      string // "sans-serif" | "monospace"
	FontFamilyRaw   string // 原始 font-family 列表（用于 @font-face 匹配）
	Display         string // "block" | "inline" | "inline-block" | "list-item" | "none"
	Margin          Edges
	Padding         Edges
	Width           Length
	Height          Length
	MinWidth        Length
	MaxWidth        Length
	MinHeight       Length
	MaxHeight       Length
	BoxSizing       string // "content-box" | "border-box"
	BorderWidth     float64
	BorderStyle     string
	BorderColor        Color
	BorderSideWidth    [4]float64 // 上右下左独立边框宽度；BorderSidesSet 为 true 时优先于 BorderWidth
	BorderSideColor    [4]Color   // 上右下左独立边框颜色；BorderSideColorSet 为 true 时优先于 BorderColor
	BorderSideColorSet bool
	BorderSidesSet  bool
	BorderRadius    float64
	BorderRadiusPct float64 // border-radius 百分比值（如 50 表示 50%），>0 时按盒自身宽高解析
	AspectRatio     float64 // width / height，0 表示 auto
	LineHeight      float64 // 行高倍数
	LineHeightIsNormal bool // line-height: normal（可继承关键字，需按各元素自身字体度量解析）
	TextAlign       string // "left" | "center" | "right"
	TextDecoration  string // "none" | "underline" | "line-through" | "overline"
	WhiteSpace      string // "normal" | "nowrap" | "pre" | "pre-wrap"
	VerticalAlign   string // "baseline" | "sub" | "super" | "top" | "middle"
	Visibility      string // "visible" | "hidden"
	Opacity         float64
	ListStyle       string // "none" | "disc" | "circle" | "square" | "decimal" | ...

	// CSS Text / Background / Box Decoration（P7-A）
	TextIndent      Length
	LetterSpacing   Length
	WordSpacing     Length
	TextOverflow    string // "clip" | "ellipsis"
	TextTransform   string // "none" | "uppercase" | "lowercase" | "capitalize"
	WordBreak       string // "normal" | "break-all" | "keep-all"
	OverflowWrap    string // "normal" | "break-word" | "anywhere"
	Shadows         []Shadow // box-shadow
	TextShadows     []Shadow // text-shadow
	BackgroundImage BackgroundImage
	BackgroundSize  BackgroundSize
	BackgroundPos   BackgroundPosition
	BackgroundRepeat BackgroundRepeat
	BackgroundLayers []BackgroundLayer // 多背景图层（CSS Backgrounds L3）
	BackgroundClip   string            // border-box | padding-box | content-box
	BackgroundOrigin string            // border-box | padding-box | content-box
	MaskImage        BackgroundImage   // mask-image / -webkit-mask-image（径向/线性遮罩）
	MaskLinear       *LinearGradient   // mask-image: linear-gradient(...)（水平扫染遮罩）
	MaskSize         BackgroundSize    // mask-size
	MaskPos          BackgroundPosition // mask-position
	MaskRepeat       BackgroundRepeat  // mask-repeat
	TextStrokeWidth  float64           // -webkit-text-stroke-width
	TextStrokeColor  Color             // -webkit-text-stroke-color
	HasTextStroke    bool
	TextFillColor    Color             // -webkit-text-fill-color（覆盖 color 填充字形）
	HasTextFillColor bool
	OutlineStyle    string
	OutlineWidth    float64
	OutlineColor    Color
	OutlineOffset   float64
	AccentColor     Color
	HasAccentColor  bool
	Cursor          string

	// CSS 2.1 Positioned Layout / Float（均非继承）
	Position   string // "static" | "relative" | "absolute" | "fixed"
	Top        Length
	Right      Length
	Bottom     Length
	Left       Length
	ZIndex     int
	ZIndexAuto bool
	Float      string // "none" | "left" | "right"
	Clear      string // "none" | "left" | "right" | "both"

	// CSS Flexible Box Layout Level 1（均非继承）
	FlexDirection  string // "row" | "row-reverse" | "column" | "column-reverse"
	FlexWrap       string // "nowrap" | "wrap" | "wrap-reverse"
	JustifyContent string
	AlignItems     string
	AlignContent   string
	AlignSelf      string // "auto" | 对齐关键字
	FlexGrow       float64
	FlexShrink     float64
	FlexBasis      Length
	Order          int
	RowGap         Length
	ColumnGap      Length

	// CSS Grid Layout Module Level 1（P7-B）
	GridTemplateColumns string
	GridTemplateRows    string
	GridTemplateAreas   string
	GridAutoColumns     string
	GridAutoRows        string
	GridAutoFlow        string // "row" | "column"
	GridColumn          string
	GridRow             string
	JustifyItems        string // "normal" | "start" | "center" | "end" | "stretch"

	// CSS 2.1 §17 Tables（均非继承）
	TableLayout    string // "auto" | "fixed"
	BorderCollapse string // "separate" | "collapse"

	// CSS 2.1 §11.1.1 Overflow（非继承）
	Overflow string // "visible" | "hidden" | "auto" | "scroll"

	// CSS Scroll Snap Module Level 1（P7-B）
	ScrollBehavior  string // "auto" | "smooth"
	ScrollSnapType  string // "none" | "x|y|both proximity|mandatory"
	ScrollSnapAlign string // "none" | "start" | "center" | "end"
	ScrollPadding   Rect   // 滚动容器吸附内边距
	ScrollMargin    Rect   // 目标元素滚动外边距

	// CSS Transforms Level 1/2（P7-B）
	TransformBase      string   // transform 原始函数列表（布局期由元素尺寸解析）
	TransTranslate     string   // 独立 translate 属性
	TransRotate        string   // 独立 rotate 属性
	TransScale         string   // 独立 scale 属性
	TransformOriginX   Length   // transform-origin 水平分量
	TransformOriginY   Length   // transform-origin 垂直分量
	HasTransformOrigin bool

	// CSS Compositing and Blending / Filter Effects（P7-B）
	MixBlendMode string // normal | multiply | screen | overlay | darken | lighten
	Isolation    string // auto | isolate
	Filter       string // 滤镜函数列表

	// CSS Animations / Transitions（P7-B）
	AnimName, AnimDuration, AnimDelay       string // animation 简写与长手
	AnimIteration, AnimDirection, AnimFill  string
	AnimPlay, AnimTiming                    string
	TransProperty, TransDuration, TransDelay, TransTiming string

	// P7-B 伪元素与表单占位符
	PseudoContent       string // ::before / ::after 的 content 文本
	PlaceholderColor    Color  // ::placeholder 颜色
	HasPlaceholderColor bool

	// P7-C 自定义属性计算值快照（含 @property 注册初始值）
	CustomProps map[string]string

	// P7-C 滚动条外观（::-webkit-scrollbar*）与滚动行为
	ScrollbarWidth         float64 // 0 表示默认 10px
	ScrollbarTrackColor    Color
	ScrollbarThumbColor    Color
	HasScrollbarTrackColor bool
	HasScrollbarThumbColor bool
	ScrollbarTrackRadius   float64
	ScrollbarThumbRadius   float64
	ScrollbarGutter        string // "auto" | "stable" | "stable both-edges"
	OverscrollBehaviorX    string // "auto" | "contain" | "none"
	OverscrollBehaviorY    string
	Inert                  bool // HTML inert 属性（阻止命中与焦点）
}

// DefaultStyle 返回 UA 默认样式（继承属性在 compute 阶段填充）。
func DefaultStyle() ComputedStyle {
	return ComputedStyle{
		Color:          Color{0, 0, 0, 1},
		BorderColor:    Color{0, 0, 0, 1},
		FontSize:       16,
		FontSizeMedium: true,
		FontWeight:     400,
		FontStyle:      "normal",
		FontFamily:     "sans-serif",
		FontFamilyRaw:  "sans-serif",
		Display:        "inline",
		Margin:         ZeroEdges(),
		Padding:        ZeroEdges(),
		BoxSizing:      "content-box",
		BorderStyle:    "none",
		LineHeight:     1.2,
		LineHeightIsNormal: true,
		TextAlign:      "left",
		TextDecoration: "none",
		WhiteSpace:     "normal",
		VerticalAlign:  "baseline",
		Visibility:     "visible",
		Opacity:        1,
		ListStyle:      "disc",

		Position:       "static",
		Top:            AutoLength(),
		Right:          AutoLength(),
		Bottom:         AutoLength(),
		Left:           AutoLength(),
		ZIndexAuto:     true,
		Float:          "none",
		Clear:          "none",
		TableLayout:    "auto",
		BorderCollapse: "separate",
		GridAutoFlow:    "row",
		GridAutoColumns: "auto",
		GridAutoRows:    "auto",
		GridColumn:      "auto",
		GridRow:         "auto",
		JustifyItems:    "normal",
		Overflow:       "visible",
		ScrollBehavior: "auto",
		ScrollbarGutter: "auto",
		OverscrollBehaviorX: "auto",
		OverscrollBehaviorY: "auto",
		ScrollSnapType: "none",
		ScrollSnapAlign: "none",
		TransformOriginX: Length{Val: 50, Unit: "%"},
		TransformOriginY: Length{Val: 50, Unit: "%"},
		MixBlendMode:     "normal",
		Isolation:        "auto",
		TextOverflow:   "clip",
		TextTransform:  "none",
		WordBreak:      "normal",
		OverflowWrap:   "normal",
		BackgroundImage: BackgroundImage{Kind: "none"},
		BackgroundSize:  BackgroundSize{Kind: "auto"},
		BackgroundRepeat: BackgroundRepeat{X: true, Y: true},
		BackgroundClip:   "border-box",
		BackgroundOrigin: "padding-box",
		OutlineStyle:   "none",
		Cursor:         "auto",

		FlexDirection:  "row",
		FlexWrap:       "nowrap",
		JustifyContent: "flex-start",
		AlignItems:     "stretch",
		AlignContent:   "stretch",
		AlignSelf:      "auto",
		FlexGrow:       0,
		FlexShrink:     1,
		FlexBasis:      AutoLength(),
		Order:          0,
		RowGap:         Px(0),
		ColumnGap:      Px(0),
	}
}

// Declaration 是单条 CSS 声明。
type Declaration struct {
	Property  string
	Value     string
	Important bool
}

// Rule 是一条样式规则：selector + 声明列表。
// Layer 非空时表示该规则位于 @layer 级联层中；LayerOrder 为层在文档中的声明序号。
type Rule struct {
	Selector   string
	Decls      []Declaration
	Layer      string
	LayerOrder int
}

// ParseDeclarations 解析形如 "color: red; font-size: 24px" 的声明块。
func ParseDeclarations(src string) []Declaration {
	var out []Declaration
	for _, part := range splitSemicolons(src) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, ":", 2)
		if len(kv) != 2 {
			continue
		}
		val := strings.TrimSpace(kv[1])
		important := false
		if strings.HasSuffix(strings.ToLower(val), "!important") {
			important = true
			val = strings.TrimSpace(val[:len(val)-len("!important")])
		}
		out = append(out, Declaration{
			Property:  strings.TrimSpace(strings.ToLower(kv[0])),
			Value:     val,
			Important: important,
		})
	}
	return out
}

func splitSemicolons(s string) []string {
	var out []string
	depth := 0
	quote := byte(0)
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

// ParseStylesheet 解析 <style> 中的规则集（默认媒体环境）。
func ParseStylesheet(src string) []Rule {
	return ParseStylesheetWithEnv(src, DefaultMediaEnv())
}

func splitCommas(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func stripComments(s string) string {
	for {
		start := strings.Index(s, "/*")
		if start < 0 {
			return s
		}
		end := strings.Index(s[start+2:], "*/")
		if end < 0 {
			return s[:start]
		}
		s = s[:start] + s[start+2+end+2:]
	}
}

// splitTopLevel 按成对的 open/close 切分顶层块，忽略嵌套括号。
func splitTopLevel(s string, open, close byte) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case open:
			depth++
		case close:
			if depth > 0 {
				depth--
				if depth == 0 {
					out = append(out, s[start:i+1])
					start = i + 1
				}
			}
		}
	}
	return out
}

// Apply 使用默认上下文把声明应用到样式上。
func (s *ComputedStyle) Apply(decls []Declaration) {
	s.ApplyWith(ResolveCtx{FontSize: s.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: 800}, decls)
}

// ApplyWith 按给定上下文把声明应用到样式上。
func (s *ComputedStyle) ApplyWith(c ResolveCtx, decls []Declaration) {
	decls = normalizeLogicalDecls(decls)
	ctx := c
	for _, d := range decls {
		v := strings.TrimSpace(d.Value)
		switch d.Property {
		case "color":
			if col, ok := ParseColor(v); ok {
				s.Color = col
			}
		case "background":
			applyBackgroundProperty(s, "background", v)
			if v == "none" {
				s.BackgroundColor = Color{}
			} else if n := len(s.BackgroundLayers); n > 0 && s.BackgroundLayers[n-1].HasColor {
				s.BackgroundColor = s.BackgroundLayers[n-1].Color
			} else if col, ok := ParseColor(v); ok {
				s.BackgroundColor = col
			}
		case "background-color":
			if v == "none" {
				s.BackgroundColor = Color{}
			} else if col, ok := ParseColor(v); ok {
				s.BackgroundColor = col
			}
		case "mask-image", "-webkit-mask-image":
			s.MaskImage = ParseBackgroundImage(v)
			if s.MaskImage.Kind == "linear-gradient" {
				s.MaskLinear = s.MaskImage.Gradient
			} else {
				s.MaskLinear = nil
			}
		case "mask-size", "-webkit-mask-size":
			s.MaskSize = ParseBackgroundSize(v)
		case "mask-position", "-webkit-mask-position":
			s.MaskPos = ParseBackgroundPosition(v)
		case "mask-repeat", "-webkit-mask-repeat":
			s.MaskRepeat = ParseBackgroundRepeat(v)
		case "-webkit-text-stroke":
			applyWebkitTextStroke(s, v, ctx)
		case "-webkit-text-stroke-width":
			if l, ok := parseLength(v); ok {
				s.TextStrokeWidth = l.Resolve(ctx)
				s.HasTextStroke = s.TextStrokeWidth > 0
			}
		case "-webkit-text-stroke-color":
			if col, ok := ParseColor(v); ok {
				s.TextStrokeColor = col
			}
		case "-webkit-text-fill-color", "text-fill-color":
			if col, ok := ParseColor(v); ok {
				s.TextFillColor = col
				s.HasTextFillColor = true
			}
		case "font-size":
			if f, ok := parseFontSize(v, ctx); ok {
				s.FontSize = f
				s.FontSizeMedium = false
				ctx.FontSize = f
			}
		case "font-weight":
			switch strings.ToLower(v) {
			case "bold", "bolder":
				s.FontWeight = 700
			case "normal", "lighter":
				s.FontWeight = 400
			default:
				if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 1000 {
					s.FontWeight = n
				}
			}
		case "font-style":
			switch strings.ToLower(v) {
			case "italic", "oblique":
				s.FontStyle = "italic"
			case "normal":
				s.FontStyle = "normal"
			}
		case "font-family":
			s.FontFamilyRaw = v
			low := strings.ToLower(v)
			switch {
			case strings.Contains(low, "mono"), strings.Contains(low, "courier"), strings.Contains(low, "consolas"):
				s.FontFamily = "monospace"
			default:
				s.FontFamily = "sans-serif"
			}
		case "display":
			switch strings.ToLower(v) {
			case "block", "inline", "inline-block", "list-item", "none", "flex", "inline-flex", "grid", "inline-grid":
				s.Display = strings.ToLower(v)
			}
		case "visibility":
			if strings.EqualFold(v, "hidden") || strings.EqualFold(v, "collapse") {
				s.Visibility = "hidden"
			} else if strings.EqualFold(v, "visible") {
				s.Visibility = "visible"
			}
		case "opacity":
			if a, ok := parseCSSFloat(v); ok {
				s.Opacity = clamp01(a)
			}
		case "margin", "padding":
			if e, ok := parseEdges(strings.Fields(v)); ok {
				if d.Property == "margin" {
					s.Margin = e
				} else {
					s.Padding = e
				}
			}
		case "margin-top":
			s.Margin.Top = parseLenOrZero(v)
		case "margin-right":
			s.Margin.Right = parseLenOrZero(v)
		case "margin-bottom":
			s.Margin.Bottom = parseLenOrZero(v)
		case "margin-left":
			s.Margin.Left = parseLenOrZero(v)
		case "padding-top":
			s.Padding.Top = parseLenOrZero(v)
		case "padding-right":
			s.Padding.Right = parseLenOrZero(v)
		case "padding-bottom":
			s.Padding.Bottom = parseLenOrZero(v)
		case "padding-left":
			s.Padding.Left = parseLenOrZero(v)
		case "width":
			if l, ok := parseLength(v); ok {
				s.Width = l
			}
		case "height":
			if l, ok := parseLength(v); ok {
				s.Height = l
			}
		case "min-width":
			if l, ok := parseLength(v); ok {
				s.MinWidth = l
			}
		case "max-width":
			if l, ok := parseLength(v); ok {
				s.MaxWidth = l
			}
		case "box-sizing":
			if strings.EqualFold(v, "border-box") || strings.EqualFold(v, "content-box") {
				s.BoxSizing = strings.ToLower(v)
			}
		case "border":
			applyBorderShorthand(s, v)
		case "border-top", "border-right", "border-bottom", "border-left":
			applyBorderSide(s, d.Property, v, ctx)
		case "border-width":
			if l, ok := parseLength(strings.Fields(v)[0]); ok {
				s.BorderWidth = l.Resolve(ctx)
				if s.BorderStyle == "none" {
					s.BorderStyle = "solid"
				}
			}
		case "border-style":
			if validBorderStyle(v) {
				s.BorderStyle = v
			}
		case "border-color":
			if col, ok := ParseColor(v); ok {
				s.BorderColor = col
				s.BorderSideColorSet = false
			}
		case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
			if col, ok := ParseColor(v); ok {
				if !s.BorderSideColorSet {
					s.BorderSideColor = [4]Color{s.BorderColor, s.BorderColor, s.BorderColor, s.BorderColor}
					s.BorderSideColorSet = true
				}
				switch d.Property {
				case "border-top-color":
					s.BorderSideColor[0] = col
				case "border-right-color":
					s.BorderSideColor[1] = col
				case "border-bottom-color":
					s.BorderSideColor[2] = col
				case "border-left-color":
					s.BorderSideColor[3] = col
				}
			}
		case "border-radius":
			first := strings.Fields(v)
			if len(first) > 0 {
				if strings.HasSuffix(first[0], "%") {
					if pct, err := strconv.ParseFloat(strings.TrimSuffix(first[0], "%"), 64); err == nil && pct >= 0 {
						s.BorderRadiusPct = pct
						s.BorderRadius = 0
					}
				} else if l, ok := parseLength(first[0]); ok {
					s.BorderRadius = l.Resolve(ctx)
					s.BorderRadiusPct = 0
				}
			}
		case "table-layout":
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "auto", "fixed":
				s.TableLayout = strings.ToLower(strings.TrimSpace(v))
			}
		case "border-collapse":
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "separate", "collapse":
				s.BorderCollapse = strings.ToLower(strings.TrimSpace(v))
			}
		case "line-height":
			// line-height 自身的 lh 单位按 CSS Values 4 视为 1em，避免循环依赖。
			lhCtx := ctx
			lhCtx.LineHeight = ctx.FontSize
			if strings.EqualFold(v, "normal") {
				s.LineHeight = 1.2
				s.LineHeightIsNormal = true
			} else if l, ok := parseLength(v); ok {
				switch l.Unit {
				case "px", "pt":
					if s.FontSize > 0 {
						s.LineHeight = l.Resolve(lhCtx) / s.FontSize
						s.LineHeightIsNormal = false
					}
				default:
					if px := l.Resolve(lhCtx); px > 0 {
						s.LineHeight = px / s.FontSize
						s.LineHeightIsNormal = false
					}
				}
			} else if f, ok := parseCSSFloat(v); ok && f > 0 {
				s.LineHeight = f
				s.LineHeightIsNormal = false
			}
		case "scrollbar-gutter":
			low := strings.ToLower(v)
			switch low {
			case "auto", "stable", "stable both-edges":
				s.ScrollbarGutter = low
			}
		case "overscroll-behavior":
			fields := strings.Fields(strings.ToLower(v))
			if len(fields) >= 1 && validOverscroll(fields[0]) {
				s.OverscrollBehaviorX = fields[0]
				s.OverscrollBehaviorY = fields[0]
			}
			if len(fields) >= 2 && validOverscroll(fields[1]) {
				s.OverscrollBehaviorY = fields[1]
			}
		case "overscroll-behavior-x":
			if validOverscroll(strings.ToLower(v)) {
				s.OverscrollBehaviorX = strings.ToLower(v)
			}
		case "overscroll-behavior-y":
			if validOverscroll(strings.ToLower(v)) {
				s.OverscrollBehaviorY = strings.ToLower(v)
			}
		case "text-align":
			switch strings.ToLower(v) {
			case "left", "center", "right", "justify", "start", "end":
				s.TextAlign = strings.ToLower(v)
			}
		case "text-decoration", "text-decoration-line":
			low := strings.ToLower(v)
			switch {
			case strings.Contains(low, "line-through"):
				s.TextDecoration = "line-through"
			case strings.Contains(low, "underline"):
				s.TextDecoration = "underline"
			case strings.Contains(low, "overline"):
				s.TextDecoration = "overline"
			case low == "none":
				s.TextDecoration = "none"
			}
		case "white-space":
			switch strings.ToLower(v) {
			case "normal", "nowrap", "pre", "pre-wrap", "pre-line":
				s.WhiteSpace = strings.ToLower(v)
			}
		case "vertical-align":
			switch strings.ToLower(v) {
			case "baseline", "sub", "super", "top", "middle", "bottom":
				s.VerticalAlign = strings.ToLower(v)
			}
		case "list-style", "list-style-type":
			low := strings.ToLower(strings.Fields(v)[0])
			if low == "none" || low == "disc" || low == "circle" || low == "square" ||
				low == "decimal" || low == "lower-alpha" || low == "upper-alpha" ||
				low == "lower-roman" || low == "upper-roman" {
				s.ListStyle = low
			}
		}
		applyP3Property(s, d.Property, v, ctx)
		applyP7Property(s, d.Property, v, ctx)
		applyGridProperty(s, d.Property, v)
		applyAnimationProperty(s, d.Property, v)
	}
}

func validOverscroll(s string) bool {
	return s == "auto" || s == "contain" || s == "none"
}

func validBorderStyle(s string) bool {
	switch strings.ToLower(s) {
	case "none", "hidden", "solid", "dashed", "dotted", "double":
		return true
	}
	return false
}

func applyBorderShorthand(s *ComputedStyle, v string) {
	fields := strings.Fields(v)
	if len(fields) == 0 {
		return
	}
	for _, f := range fields {
		low := strings.ToLower(f)
		if validBorderStyle(low) {
			s.BorderStyle = low
			continue
		}
		if col, ok := ParseColor(f); ok {
			s.BorderColor = col
			continue
		}
		if l, ok := parseLength(f); ok {
			s.BorderWidth = l.Resolve(ResolveCtx{FontSize: s.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: 800})
		}
	}
	if s.BorderWidth > 0 && s.BorderStyle == "none" {
		s.BorderStyle = "solid"
	}
	// 简写会重置四边为统一宽度/颜色，清除之前单边设置。
	s.BorderSideWidth = [4]float64{s.BorderWidth, s.BorderWidth, s.BorderWidth, s.BorderWidth}
	s.BorderSidesSet = false
	s.BorderSideColor = [4]Color{s.BorderColor, s.BorderColor, s.BorderColor, s.BorderColor}
	s.BorderSideColorSet = false
}

// applyBorderSide 解析 border-top/right/bottom/left 单边属性（含 0 / none 隐藏某边）。
func applyBorderSide(s *ComputedStyle, prop, v string, ctx ResolveCtx) {
	idx := 0
	switch prop {
	case "border-top":
		idx = 0
	case "border-right":
		idx = 1
	case "border-bottom":
		idx = 2
	case "border-left":
		idx = 3
	}
	if !s.BorderSidesSet {
		w := s.BorderWidth
		s.BorderSideWidth = [4]float64{w, w, w, w}
		s.BorderSidesSet = true
	}
	if !s.BorderSideColorSet {
		s.BorderSideColor = [4]Color{s.BorderColor, s.BorderColor, s.BorderColor, s.BorderColor}
		s.BorderSideColorSet = true
	}
	for _, f := range strings.Fields(v) {
		low := strings.ToLower(f)
		if validBorderStyle(low) {
			if low == "none" || low == "hidden" {
				s.BorderSideWidth[idx] = 0
			}
			continue
		}
		if col, ok := ParseColor(f); ok {
			s.BorderSideColor[idx] = col
			continue
		}
		if l, ok := parseLength(f); ok {
			s.BorderSideWidth[idx] = l.Resolve(ctx)
		}
	}
}

func parseFontSize(v string, c ResolveCtx) (float64, bool) {
	low := strings.ToLower(v)
	switch low {
	case "xx-small":
		return 9, true
	case "x-small":
		return 10, true
	case "small":
		return 13, true
	case "medium":
		return 16, true
	case "large":
		return 18, true
	case "x-large":
		return 24, true
	case "xx-large":
		return 32, true
	case "smaller":
		return c.FontSize / 1.2, true
	case "larger":
		return c.FontSize * 1.2, true
	}
	if l, ok := parseLength(low); ok {
		if l.Unit == "%" {
			return c.FontSize * l.Val / 100, true
		}
		px := l.Resolve(ResolveCtx{FontSize: c.FontSize, RootFontSize: c.RootFontSize, ViewportW: c.ViewportW, ViewportH: c.ViewportH})
		if px > 0 {
			return px, true
		}
	}
	return 0, false
}

func parseLenOrZero(s string) Length {
	l, _ := parseLength(s)
	return l
}
