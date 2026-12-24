package css

import (
	"strconv"
	"strings"
)

// ConicGradient 描述 CSS conic-gradient(from <angle>, stop, ...)。
type ConicGradient struct {
	FromAngle float64 // 起始角度（度），0deg 指向上方，顺时针增加
	Stops     []GradientStop
}

// ParseConicGradient 解析 conic-gradient([from <angle>,] color stop, ...)。
func ParseConicGradient(s string) (*ConicGradient, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(strings.ToLower(s), "conic-gradient(") || !strings.HasSuffix(s, ")") {
		return nil, false
	}
	if matchingParen(s, len("conic-gradient")) != len(s)-1 {
		return nil, false
	}
	body := s[len("conic-gradient(") : len(s)-1]
	parts := splitCommas(body)
	if len(parts) < 2 {
		return nil, false
	}
	g := &ConicGradient{}
	start := 0
	head := strings.TrimSpace(strings.ToLower(parts[0]))
	if strings.HasPrefix(head, "from ") {
		raw := strings.TrimSpace(head[5:])
		if ang, ok := parseGradientAngle(raw); ok {
			g.FromAngle = ang
			start = 1
		} else if ang, err := strconv.ParseFloat(raw, 64); err == nil {
			g.FromAngle = ang
			start = 1
		}
	}
	for _, p := range parts[start:] {
		stop, ok := parseGradientStop(p)
		if !ok {
			return nil, false
		}
		g.Stops = append(g.Stops, stop)
	}
	g.Stops = distributeStops(g.Stops)
	if len(g.Stops) < 2 {
		return nil, false
	}
	return g, true
}

// distributeStops 为未指定位置的色标补齐偏移位置。
func distributeStops(stops []GradientStop) []GradientStop {
	if len(stops) == 0 {
		return stops
	}
	first, last := stops[0].Offset, stops[len(stops)-1].Offset
	if first < 0 {
		first = 0
		stops[0].Offset = 0
	}
	if last < 0 {
		last = 1
		stops[len(stops)-1].Offset = 1
	}
	for i := 1; i < len(stops); i++ {
		if stops[i].Offset >= 0 {
			continue
		}
		j := i
		for j < len(stops) && stops[j].Offset < 0 {
			j++
		}
		hi := 1.0
		if j < len(stops) {
			hi = stops[j].Offset
		}
		lo := stops[i-1].Offset
		for k := i; k < j; k++ {
			stops[k].Offset = lo + (hi-lo)*float64(k-i+1)/float64(j-i+1)
		}
		i = j - 1
	}
	return stops
}

// BackgroundLayer 是 CSS 多背景中的一个图层（CSS Backgrounds and Borders Level 3）。
type BackgroundLayer struct {
	Image   BackgroundImage
	Size    BackgroundSize
	Pos     BackgroundPosition
	Repeat  BackgroundRepeat
	Clip     string // border-box | padding-box | content-box
	Origin   string // border-box | padding-box | content-box
	Color    Color
	HasColor bool
	hasBox   bool
}

func defaultBackgroundLayer() BackgroundLayer {
	return BackgroundLayer{
		Image:  BackgroundImage{Kind: "none"},
		Size:   BackgroundSize{Kind: "auto"},
		Pos:    BackgroundPosition{X: Px(0), Y: Px(0)},
		Repeat: BackgroundRepeat{X: true, Y: true},
		Clip:   "border-box",
		Origin: "padding-box",
	}
}

func validBackgroundBox(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "border-box", "padding-box", "content-box":
		return true
	}
	return false
}

func backgroundBoxes(s string) (clip, origin string) {
	seen := 0
	for _, f := range strings.Fields(strings.ToLower(s)) {
		if !validBackgroundBox(f) {
			continue
		}
		seen++
		if seen == 1 {
			origin = f
			clip = f
		} else {
			clip = f
		}
	}
	return clip, origin
}

// applyBackgroundProperty 解析多背景相关属性并同步到 ComputedStyle。
func applyBackgroundProperty(s *ComputedStyle, prop, raw string) {
	v := strings.TrimSpace(raw)
	if prop == "background" {
		layers := splitCommas(v)
		out := make([]BackgroundLayer, 0, len(layers))
		for _, part := range layers {
			layer := defaultBackgroundLayer()
			parseBackgroundShorthand(&layer, part)
			out = append(out, layer)
		}
		s.BackgroundLayers = out
		s.syncBackgroundLayers()
		return
	}
	parts := splitCommas(v)
	if len(s.BackgroundLayers) == 0 {
		s.BackgroundLayers = []BackgroundLayer{defaultBackgroundLayer()}
	}
	for len(s.BackgroundLayers) < len(parts) {
		s.BackgroundLayers = append(s.BackgroundLayers, defaultBackgroundLayer())
	}
	for i := range s.BackgroundLayers {
		p := parts[i%len(parts)]
		layer := &s.BackgroundLayers[i]
		switch prop {
		case "background-image":
			layer.Image = ParseBackgroundImage(p)
		case "background-size":
			layer.Size = ParseBackgroundSize(p)
		case "background-position":
			layer.Pos = ParseBackgroundPosition(p)
		case "background-repeat":
			layer.Repeat = ParseBackgroundRepeat(p)
		case "background-clip":
			if validBackgroundBox(p) {
				layer.Clip = strings.ToLower(p)
			}
		case "background-origin":
			if validBackgroundBox(p) {
				layer.Origin = strings.ToLower(p)
			}
		}
	}
	s.syncBackgroundLayers()
}

func (s *ComputedStyle) syncBackgroundLayers() {
	if len(s.BackgroundLayers) == 0 {
		return
	}
	first := s.BackgroundLayers[0]
	s.BackgroundImage = first.Image
	s.BackgroundSize = first.Size
	s.BackgroundPos = first.Pos
	s.BackgroundRepeat = first.Repeat
	s.BackgroundClip = first.Clip
	s.BackgroundOrigin = first.Origin
}

func parseBackgroundShorthand(l *BackgroundLayer, part string) {
	part = strings.TrimSpace(part)
	if part == "" || strings.EqualFold(part, "none") {
		return
	}
	// 颜色关键字（仅整层为纯颜色时）
	if col, ok := ParseColor(part); ok {
		l.Color = col
		l.HasColor = true
		return
	}
	// 提取 image 函数（允许其后跟随 position / size / repeat / box 等关键字）
	img, rest := extractBackgroundImage(part)
	if img.Kind != "none" {
		l.Image = img
		part = rest
	}
	before, after, hasSlash := splitBackgroundSlash(part)
	tokens := strings.Fields(strings.ToLower(before))
	var lengths []string
	for _, tok := range tokens {
		switch {
		case tok == "no-repeat", tok == "repeat", tok == "repeat-x", tok == "repeat-y", tok == "space", tok == "round":
			l.Repeat = ParseBackgroundRepeat(tok)
		case tok == "border-box", tok == "padding-box", tok == "content-box":
			if l.Clip == "border-box" && l.Origin == "padding-box" && !l.hasBox {
				l.Origin, l.Clip = tok, tok
			} else {
				l.Clip = tok
			}
			l.hasBox = true
		case tok == "cover", tok == "contain":
			l.Size = ParseBackgroundSize(tok)
		case tok == "left", tok == "right", tok == "center", tok == "top", tok == "bottom":
			lengths = append(lengths, tok)
		default:
			if _, ok := parseLength(tok); ok {
				lengths = append(lengths, tok)
			} else if col, ok := ParseColor(tok); ok {
				l.Color = col
				l.HasColor = true
			}
		}
	}
	if len(lengths) > 0 {
		l.Pos = ParseBackgroundPosition(strings.Join(lengths, " "))
	}
	if hasSlash {
		if size := ParseBackgroundSize(after); size.Kind != "auto" {
			l.Size = size
		}
	}
}

// splitBackgroundSlash 按顶层 "/" 拆分 background-position / background-size。
func splitBackgroundSlash(s string) (before, after string, ok bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
			}
		}
	}
	return s, "", false
}

// extractBackgroundImage 从简写值中提取首个图片函数（url/linear-gradient/conic-gradient），
// 返回解析后的图片与剩余关键字串。
func extractBackgroundImage(s string) (BackgroundImage, string) {
	low := strings.ToLower(s)
	bestIdx, bestEnd := -1, -1
	for _, name := range []string{"linear-gradient(", "conic-gradient(", "url("} {
		idx := strings.Index(low, name)
		if idx < 0 {
			continue
		}
		end := matchingParen(s, idx+len(name)-1)
		if end < 0 || end >= len(s) || s[end] != ')' {
			continue
		}
		if bestIdx < 0 || idx < bestIdx {
			bestIdx, bestEnd = idx, end
		}
	}
	if bestIdx < 0 {
		return BackgroundImage{Kind: "none"}, s
	}
	img := ParseBackgroundImage(s[bestIdx : bestEnd+1])
	return img, strings.TrimSpace(s[:bestIdx] + " " + s[bestEnd+1:])
}

func stripBackgroundImage(s string) string {
	_, rest := extractBackgroundImage(s)
	return rest
}
