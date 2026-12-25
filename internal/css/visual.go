package css

import (
	"math"
	"strconv"
	"strings"
)

// Shadow 描述一条 box-shadow 或 text-shadow。
type Shadow struct {
	Color               Color
	OffsetX, OffsetY    float64
	Blur, Spread        float64
	Inset               bool
}

// ParseShadows 解析逗号分隔的阴影列表（支持 offset-x offset-y [blur] [spread] [color]，
// 颜色可出现在首尾，inset 关键字可出现在任意位置）。
func ParseShadows(s string) []Shadow {
	var out []Shadow
	for _, part := range splitCommas(s) {
		part = strings.TrimSpace(part)
		if part == "" || strings.EqualFold(part, "none") {
			continue
		}
		fields := strings.Fields(part)
		sh := Shadow{Color: Color{0, 0, 0, 0.35}}
		var lengths []Length
		for _, f := range fields {
			low := strings.ToLower(f)
			if low == "inset" {
				sh.Inset = true
				continue
			}
			if col, ok := ParseColor(f); ok {
				sh.Color = col
				continue
			}
			if l, ok := parseSignedLength(low); ok && !l.IsAuto() {
				lengths = append(lengths, l)
			}
		}
		if len(lengths) < 2 || len(lengths) > 4 {
			continue
		}
		ctx := ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: 800, ViewportH: 600}
		sh.OffsetX = lengths[0].Resolve(ctx)
		sh.OffsetY = lengths[1].Resolve(ctx)
		if len(lengths) >= 3 {
			sh.Blur = math.Max(0, lengths[2].Resolve(ctx))
		}
		if len(lengths) >= 4 {
			sh.Spread = lengths[3].Resolve(ctx)
		}
		out = append(out, sh)
	}
	return out
}

// GradientStop 是渐变色标。
type GradientStop struct {
	Offset float64 // 0..1
	Color  Color
	HasLen bool   // true 时色标位置为绝对长度（如 1px），需在光栅化时按渐变线长度换算
	Len    Length // 绝对长度色标位置
}

// LinearGradient 描述 CSS linear-gradient()。
type LinearGradient struct {
	Angle float64 // CSS 角度：0deg = 向上，90deg = 向右
	Stops []GradientStop
}

// ParseLinearGradient 解析 linear-gradient([angle|to side], color stop, ...)。
func ParseLinearGradient(s string) (*LinearGradient, bool) {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	if !strings.HasPrefix(low, "linear-gradient(") || !strings.HasSuffix(s, ")") {
		return nil, false
	}
	closePos := matchingParen(s, len("linear-gradient"))
	if closePos != len(s)-1 {
		return nil, false
	}
	body := s[len("linear-gradient(") : len(s)-1]
	parts := splitCommas(body)
	if len(parts) < 2 {
		return nil, false
	}
	g := &LinearGradient{Angle: 180} // 默认自上而下
	start := 0
	head := strings.TrimSpace(strings.ToLower(parts[0]))
	if angle, ok := parseGradientAngle(head); ok {
		g.Angle = angle
		start = 1
	}
	for _, p := range parts[start:] {
		stop, ok := parseGradientStop(p)
		if !ok {
			return nil, false
		}
		g.Stops = append(g.Stops, stop)
	}
	if len(g.Stops) < 2 {
		return nil, false
	}
	// 含绝对长度色标时，偏移需按渐变线像素长度换算，留到光栅化阶段处理。
	for _, st := range g.Stops {
		if st.HasLen {
			return g, true
		}
	}
	// 补齐未指定位置的色标（CSS Images Level 3 §3.4.1）
	first := g.Stops[0].Offset
	last := g.Stops[len(g.Stops)-1].Offset
	if first == -1 {
		first = 0
		g.Stops[0].Offset = 0
	}
	if last == -1 {
		last = 1
		g.Stops[len(g.Stops)-1].Offset = 1
	}
	for i := 1; i < len(g.Stops); i++ {
		if g.Stops[i].Offset < 0 {
			// 找到下一个已定位色标，均分位置
			j := i
			for j < len(g.Stops) && g.Stops[j].Offset < 0 {
				j++
			}
			hi := 1.0
			if j < len(g.Stops) {
				hi = g.Stops[j].Offset
			}
			lo := g.Stops[i-1].Offset
			for k := i; k < j; k++ {
				g.Stops[k].Offset = lo + (hi-lo)*float64(k-i+1)/float64(j-i+1)
			}
			i = j - 1
		}
	}
	return g, true
}

func parseGradientAngle(s string) (float64, bool) {
	if strings.HasSuffix(s, "deg") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "deg")), 64)
		return v, err == nil
	}
	if strings.HasPrefix(s, "to ") {
		dir := strings.TrimSpace(s[3:])
		parts := strings.Fields(dir)
		vert, horiz := "", ""
		for _, p := range parts {
			switch p {
			case "top", "bottom":
				vert = p
			case "left", "right":
				horiz = p
			}
		}
		switch vert + " " + horiz {
		case "top ":
			return 0, true
		case "right":
			return 90, true
		case "bottom ":
			return 180, true
		case "left":
			return 270, true
		case "top right":
			return 45, true
		case "bottom right":
			return 135, true
		case "bottom left":
			return 225, true
		case "top left":
			return 315, true
		}
	}
	return 0, false
}

func parseGradientStop(s string) (GradientStop, bool) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return GradientStop{}, false
	}
	stop := GradientStop{Offset: -1}
	var colorStr string
	for _, f := range fields {
		if strings.HasSuffix(f, "%") {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(f, "%"), 64); err == nil {
				stop.Offset = clamp01(v / 100)
				continue
			}
		}
		if v, ok := parseCSSFloat(f); ok && v >= 0 && v <= 1 {
			stop.Offset = v
			continue
		}
		if col, ok := ParseColor(f); ok {
			stop.Color = col
			colorStr = f
			continue
		}
		// CSS Images Level 3 允许绝对长度色标位置（如 rgba(...) 1px, transparent 1px）。
		if l, ok := parseLength(f); ok && !l.IsAuto() {
			stop.HasLen, stop.Len = true, l
		}
	}
	if colorStr == "" {
		return GradientStop{}, false
	}
	return stop, true
}

// BackgroundImage 描述 CSS background-image。
type BackgroundImage struct {
	Kind     string // "none" | "url" | "linear-gradient" | "conic-gradient" | "radial-gradient"
	URL      string
	Gradient *LinearGradient
	Conic    *ConicGradient
	Radial   *RadialGradient
}

// ParseBackgroundImage 解析 background-image 属性值（支持 url() 与 linear/conic-gradient()）。
func ParseBackgroundImage(s string) BackgroundImage {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") {
		return BackgroundImage{Kind: "none"}
	}
	if strings.HasPrefix(strings.ToLower(s), "linear-gradient(") {
		if g, ok := ParseLinearGradient(s); ok {
			return BackgroundImage{Kind: "linear-gradient", Gradient: g}
		}
	}
	if strings.HasPrefix(strings.ToLower(s), "conic-gradient(") {
		if g, ok := ParseConicGradient(s); ok {
			return BackgroundImage{Kind: "conic-gradient", Conic: g}
		}
	}
	if strings.HasPrefix(strings.ToLower(s), "radial-gradient(") {
		if g, ok := ParseRadialGradient(s); ok {
			return BackgroundImage{Kind: "radial-gradient", Radial: g}
		}
	}
	low := strings.ToLower(s)
	if idx := strings.Index(low, "url("); idx >= 0 {
		start := idx + 4
		if end := matchingParen(s, start-1); end >= 0 {
			return BackgroundImage{Kind: "url", URL: strings.Trim(strings.TrimSpace(s[start:end]), `"'`)}
		}
	}
	return BackgroundImage{Kind: "none"}
}

// BackgroundSize 描述 background-size。
type BackgroundSize struct {
	Kind   string // "auto" | "cover" | "contain" | "explicit"
	W, H   Length
}

// ParseBackgroundSize 解析 background-size 值。
func ParseBackgroundSize(s string) BackgroundSize {
	low := strings.ToLower(strings.TrimSpace(s))
	switch low {
	case "cover", "contain":
		return BackgroundSize{Kind: low}
	case "auto", "":
		return BackgroundSize{Kind: "auto"}
	}
	parts := splitStyleTokens(low)
	if len(parts) == 1 {
		if l, ok := parseLength(parts[0]); ok {
			return BackgroundSize{Kind: "explicit", W: l, H: AutoLength()}
		}
	}
	if len(parts) == 2 {
		w, ok1 := parseLength(parts[0])
		h, ok2 := parseLength(parts[1])
		if ok1 && ok2 {
			return BackgroundSize{Kind: "explicit", W: w, H: h}
		}
	}
	return BackgroundSize{Kind: "auto"}
}

// BackgroundPosition 描述 background-position。
type BackgroundPosition struct {
	X, Y Length
}

// ParseBackgroundPosition 解析 background-position 值（百分比/长度与关键字）。
func ParseBackgroundPosition(s string) BackgroundPosition {
	parts := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	pos := BackgroundPosition{X: Px(0), Y: Px(0)}
	if len(parts) == 0 {
		return pos
	}
	if len(parts) == 1 {
		parts = append(parts, "center")
	}
	pos.X = parsePositionComponent(parts[0], true)
	pos.Y = parsePositionComponent(parts[1], false)
	return pos
}

func parsePositionComponent(s string, horizontal bool) Length {
	switch s {
	case "left", "top":
		return Px(0)
	case "center":
		return Length{Val: 50, Unit: "%"}
	case "right", "bottom":
		return Length{Val: 100, Unit: "%"}
	}
	if l, ok := parseLength(s); ok {
		return l
	}
	return Px(0)
}

// BackgroundRepeat 描述 background-repeat 两个轴向的重复行为。
type BackgroundRepeat struct {
	X, Y bool
}

// ParseBackgroundRepeat 解析 background-repeat 值。
func ParseBackgroundRepeat(s string) BackgroundRepeat {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "no-repeat":
		return BackgroundRepeat{}
	case "repeat-x":
		return BackgroundRepeat{X: true}
	case "repeat-y":
		return BackgroundRepeat{Y: true}
	case "space", "round":
		return BackgroundRepeat{X: true, Y: true}
	default:
		return BackgroundRepeat{X: true, Y: true}
	}
}
