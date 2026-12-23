// Package css 负责 CSS 解析与 ComputedStyle 计算。
// 声明解析自研；选择器匹配交给 cascadia；
// 通过 dom.Node.HTMLNode() 访问原始 html 树，不引入额外 DOM 抽象。
package css

import (
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

// Color 是 RGBA 颜色，各分量范围 [0,1]。
type Color struct {
	R, G, B, A float64
}

// ParseColor 解析 #rgb / #rrggbb / rgb(r,g,b) / CSS 具名颜色（148 色）。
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
		if len(hex) == 3 {
			hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
		}
		if len(hex) != 6 {
			return Color{}, false
		}
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return Color{}, false
		}
		return Color{
			R: float64((v >> 16) & 0xff) / 255,
			G: float64((v >> 8) & 0xff) / 255,
			B: float64(v & 0xff) / 255,
			A: 1,
		}, true
	}
	if strings.HasPrefix(s, "rgb(") && strings.HasSuffix(s, ")") {
		parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(s, "rgb("), ")"), ",")
		if len(parts) != 3 {
			return Color{}, false
		}
		var c Color
		for i, p := range parts {
			v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
			if err != nil {
				return Color{}, false
			}
			switch i {
			case 0:
				c.R = v / 255
			case 1:
				c.G = v / 255
			case 2:
				c.B = v / 255
			}
		}
		c.A = 1
		return c, true
	}
	return Color{}, false
}

// Rect 用于 margin / padding，顺序上右下左。
type Rect struct{ Top, Right, Bottom, Left float64 }

// ComputedStyle 是布局与绘制所需的全部计算样式。
type ComputedStyle struct {
	Color           Color
	BackgroundColor Color
	FontSize        float64
	FontWeight      int // 400 常规，700 粗体
	Display         string // "block" | "inline" | "none"
	Margin          Rect
	Padding         Rect
	LineHeight      float64
}

// DefaultStyle 返回 UA 默认样式（继承属性在 compute 阶段填充）。
func DefaultStyle() ComputedStyle {
	return ComputedStyle{
		Color:      Color{0, 0, 0, 1},
		FontSize:   16,
		FontWeight: 400,
		Display:    "inline",
		LineHeight: 1.2,
	}
}

// Declaration 是单条 CSS 声明。
type Declaration struct {
	Property string
	Value    string
}

// Rule 是一条样式规则：selector + 声明列表。
type Rule struct {
	Selector string
	Decls    []Declaration
}

// ParseDeclarations 解析形如 "color: red; font-size: 24px" 的声明块。
func ParseDeclarations(src string) []Declaration {
	var out []Declaration
	for _, part := range strings.Split(src, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, ":", 2)
		if len(kv) != 2 {
			continue
		}
		out = append(out, Declaration{
			Property: strings.TrimSpace(strings.ToLower(kv[0])),
			Value:    strings.TrimSpace(kv[1]),
		})
	}
	return out
}

// ParseStylesheet 解析 <style> 中的规则集，忽略 @ 规则与注释。
func ParseStylesheet(src string) []Rule {
	src = stripComments(src)
	var rules []Rule
	for _, block := range splitTopLevel(src, '{', '}') {
		head, body, ok := strings.Cut(block, "{")
		if !ok {
			continue
		}
		head = strings.TrimSpace(head)
		if head == "" || strings.HasPrefix(head, "@") {
			continue
		}
		body = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), "}"))
		for _, sel := range strings.Split(head, ",") {
			sel = strings.TrimSpace(sel)
			if sel != "" {
				rules = append(rules, Rule{Selector: sel, Decls: ParseDeclarations(body)})
			}
		}
	}
	return rules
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

// Apply 把声明应用到样式上，返回是否识别了任何属性。
func (s *ComputedStyle) Apply(decls []Declaration) {
	for _, d := range decls {
		switch d.Property {
		case "color":
			if c, ok := ParseColor(d.Value); ok {
				s.Color = c
			}
		case "background", "background-color":
			if c, ok := ParseColor(d.Value); ok {
				s.BackgroundColor = c
			}
		case "font-size":
			if v, ok := parseLength(d.Value); ok {
				s.FontSize = v
			}
		case "font-weight":
			switch d.Value {
			case "bold", "bolder":
				s.FontWeight = 700
			case "normal", "lighter":
				s.FontWeight = 400
			default:
				if v, err := strconv.Atoi(d.Value); err == nil {
					s.FontWeight = v
				}
			}
		case "display":
			switch d.Value {
			case "block", "inline", "none", "inline-block":
				s.Display = d.Value
			}
		case "margin":
			s.Margin = parseBox(d.Value, s.Margin)
		case "margin-top":
			s.Margin.Top = parseLenOrZero(d.Value)
		case "margin-right":
			s.Margin.Right = parseLenOrZero(d.Value)
		case "margin-bottom":
			s.Margin.Bottom = parseLenOrZero(d.Value)
		case "margin-left":
			s.Margin.Left = parseLenOrZero(d.Value)
		case "padding":
			s.Padding = parseBox(d.Value, s.Padding)
		case "padding-top":
			s.Padding.Top = parseLenOrZero(d.Value)
		case "padding-right":
			s.Padding.Right = parseLenOrZero(d.Value)
		case "padding-bottom":
			s.Padding.Bottom = parseLenOrZero(d.Value)
		case "padding-left":
			s.Padding.Left = parseLenOrZero(d.Value)
		case "line-height":
			if v, err := strconv.ParseFloat(d.Value, 64); err == nil {
				s.LineHeight = v
			}
		}
	}
}

func parseLength(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64); err == nil && v >= 0 {
		return v, true
	}
	return 0, false
}

func parseLenOrZero(s string) float64 {
	v, _ := parseLength(s)
	return v
}

// parseBox 解析 1~4 值的 margin/padding 简写。
func parseBox(s string, base Rect) Rect {
	parts := strings.Fields(s)
	vals := make([]float64, 0, 4)
	for _, p := range parts {
		if v, ok := parseLength(p); ok {
			vals = append(vals, v)
		}
	}
	switch len(vals) {
	case 1:
		return Rect{vals[0], vals[0], vals[0], vals[0]}
	case 2:
		return Rect{vals[0], vals[1], vals[0], vals[1]}
	case 3:
		return Rect{vals[0], vals[1], vals[2], vals[1]}
	case 4:
		return Rect{vals[0], vals[1], vals[2], vals[3]}
	default:
		return base
	}
}
