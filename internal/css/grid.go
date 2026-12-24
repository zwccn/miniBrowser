package css

import (
	"math"
	"strconv"
	"strings"
)

// GridTrack 表示 CSS Grid 的单个轨道尺寸定义。
type GridTrack struct {
	Kind    string // "fixed" | "percent" | "fr" | "auto" | "minmax" | "min-content" | "max-content"
	Val     float64
	Min     *GridTrack
	Max     *GridTrack
	HasMin  bool
	HasMax  bool
}

func autoTrack() GridTrack { return GridTrack{Kind: "auto"} }

func parseTrackSize(s string) GridTrack {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "auto" {
		return autoTrack()
	}
	if strings.HasPrefix(s, "minmax(") && strings.HasSuffix(s, ")") {
		parts := splitCommaArgs(s[len("minmax(") : len(s)-1])
		if len(parts) >= 2 {
			lo, hi := parseTrackSize(parts[0]), parseTrackSize(parts[1])
			return GridTrack{Kind: "minmax", Min: &lo, Max: &hi, HasMin: true, HasMax: true}
		}
	}
	if s == "min-content" || s == "max-content" {
		return GridTrack{Kind: s}
	}
	if strings.HasSuffix(s, "fr") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(s, "fr"), 64); err == nil && v > 0 {
			return GridTrack{Kind: "fr", Val: v}
		}
	}
	if strings.HasSuffix(s, "%") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64); err == nil {
			return GridTrack{Kind: "percent", Val: v / 100}
		}
	}
	if l, ok := parseLength(s); ok {
		return GridTrack{Kind: "fixed", Val: l.Val}
	}
	return autoTrack()
}

// ParseGridTracks 解析 grid-template-columns / grid-template-rows 轨道列表，
// 支持 repeat(n, ...)、minmax()、fr、长度/百分比与 auto。
func ParseGridTracks(s string) []GridTrack {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") {
		return nil
	}
	var tracks []GridTrack
	for _, item := range splitTrackTokens(s) {
		low := strings.ToLower(item)
		if strings.HasPrefix(low, "repeat(") && strings.HasSuffix(low, ")") {
			inner := item[len("repeat(") : len(item)-1]
			parts := splitCommaArgs(inner)
			if len(parts) >= 2 {
				n, err := strconv.Atoi(strings.TrimSpace(parts[0]))
				if err == nil && n > 0 && n <= 1000 {
					sub := ParseGridTracks(strings.Join(parts[1:], ","))
					for i := 0; i < n; i++ {
						tracks = append(tracks, sub...)
					}
				}
			}
			continue
		}
		tracks = append(tracks, parseTrackSize(item))
	}
	return tracks
}

// splitCommaArgs 按顶层逗号切分函数参数（忽略括号内的逗号）。
func splitCommaArgs(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

// splitTrackTokens 按空白切分轨道列表，忽略圆括号内的空白。
func splitTrackTokens(s string) []string {
	var out []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r':
			if depth == 0 {
				if start >= 0 {
					out = append(out, s[start:i])
					start = -1
				}
				continue
			}
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

// ResolveTrack 在主尺寸已知时计算轨道像素值；fr 轨道由调用方统一分配剩余空间。
func ResolveTrack(t GridTrack, avail float64, ctx ResolveCtx) float64 {
	switch t.Kind {
	case "fixed":
		return t.Val
	case "percent":
		return t.Val * avail
	case "fr":
		return 0
	case "minmax":
		if t.Max != nil {
			return ResolveTrack(*t.Max, avail, ctx)
		}
		return 0
	default:
		return 0
	}
}

// GridPlacement 描述 grid-column / grid-row 的起止网格线（0 表示 auto，-1 表示 auto/span 结束）。
type GridPlacement struct {
	Start, End int // 1-based 网格线；0 表示 auto
	Span       int // 显式 span 数
}

// ParseGridPlacement 解析 grid-column / grid-row 的 auto / N / N / M / span N / N / span M。
func ParseGridPlacement(s string) GridPlacement {
	p := GridPlacement{}
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "auto" {
		return p
	}
	parts := strings.Split(s, "/")
	parseLine := func(tok string) (int, int) {
		tok = strings.TrimSpace(tok)
		if strings.HasPrefix(tok, "span ") {
			if n, err := strconv.Atoi(strings.TrimSpace(tok[5:])); err == nil && n > 0 {
				return 0, n
			}
			return 0, 0
		}
		if n, err := strconv.Atoi(tok); err == nil {
			return n, 0
		}
		return 0, 0
	}
	if len(parts) == 1 {
		p.Start, p.Span = parseLine(parts[0])
		return p
	}
	p.Start, p.Span = parseLine(parts[0])
	var endSpan int
	p.End, endSpan = parseLine(parts[1])
	if endSpan > 0 {
		p.Span = endSpan
	}
	return p
}

func spanOf(p GridPlacement) int {
	if p.Span > 0 {
		return p.Span
	}
	if p.Start > 0 && p.End > p.Start {
		return p.End - p.Start
	}
	return 1
}

// applyGridProperty 处理 CSS Grid L1 属性。
func applyGridProperty(s *ComputedStyle, prop, v string) {
	switch prop {
	case "grid-template-columns":
		s.GridTemplateColumns = v
	case "grid-template-rows":
		s.GridTemplateRows = v
	case "grid-template-areas":
		s.GridTemplateAreas = v
	case "grid-template":
		// 支持仅含轨道定义的简写（跳过带命名区域的形式）
		if !strings.Contains(v, `"`) && !strings.Contains(v, "'") {
			parts := splitTopLevel(v, '/', ' ')
			if len(parts) >= 1 {
				s.GridTemplateColumns = strings.TrimSpace(parts[0])
			}
			if len(parts) >= 2 {
				s.GridTemplateRows = strings.TrimSpace(parts[1])
			}
		}
	case "grid-auto-columns":
		s.GridAutoColumns = v
	case "grid-auto-rows":
		s.GridAutoRows = v
	case "grid-auto-flow":
		low := strings.ToLower(v)
		if strings.Contains(low, "column") {
			s.GridAutoFlow = "column"
		} else {
			s.GridAutoFlow = "row"
		}
	case "grid-column", "grid-column-start", "grid-column-end":
		s.GridColumn = mergeGridLonghand(s.GridColumn, prop, v)
	case "grid-row", "grid-row-start", "grid-row-end":
		s.GridRow = mergeGridLonghand(s.GridRow, prop, v)
	case "grid-area":
		parts := strings.Split(v, "/")
		if len(parts) >= 4 {
			s.GridRow = strings.TrimSpace(parts[0]) + " / " + strings.TrimSpace(parts[1])
			s.GridColumn = strings.TrimSpace(parts[2]) + " / " + strings.TrimSpace(parts[3])
		}
	case "grid-gap", "gap":
		fields := strings.Fields(v)
		if len(fields) >= 1 {
			if l, ok := parseLength(fields[0]); ok {
				s.RowGap = l
			}
		}
		if len(fields) >= 2 {
			if l, ok := parseLength(fields[1]); ok {
				s.ColumnGap = l
			}
		} else if len(fields) == 1 {
			s.ColumnGap = s.RowGap
		}
	case "place-items":
		// place-items: <align-items> <justify-items>?（单值同时作用于两轴）
		fields := strings.Fields(strings.ToLower(v))
		if len(fields) >= 1 {
			s.AlignItems = alignKeyword(fields[0])
			s.JustifyItems = justifyKeyword(fields[0])
		}
		if len(fields) >= 2 {
			s.JustifyItems = justifyKeyword(fields[1])
		}
	case "justify-items":
		if kw := justifyKeyword(strings.ToLower(v)); kw != "" {
			s.JustifyItems = kw
		}
	case "justify-content":
		s.JustifyContent = strings.ToLower(v)
	case "align-content":
		s.AlignContent = strings.ToLower(v)
	}
}

func mergeGridLonghand(cur, prop, v string) string {
	parts := []string{"auto", "auto"}
	if cur != "" {
		sp := strings.Split(cur, "/")
		if len(sp) == 2 {
			parts[0], parts[1] = strings.TrimSpace(sp[0]), strings.TrimSpace(sp[1])
		}
	}
	switch prop {
	case "grid-column-start", "grid-row-start":
		parts[0] = strings.TrimSpace(v)
	case "grid-column-end", "grid-row-end":
		parts[1] = strings.TrimSpace(v)
	default:
		return strings.TrimSpace(v)
	}
	return parts[0] + " / " + parts[1]
}

// GridTrackSum 辅助计算轨道总长（供布局层使用）。
func GridTrackSum(tracks []GridTrack, avail float64, ctx ResolveCtx) float64 {
	sum := 0.0
	for _, t := range tracks {
		sum += ResolveTrack(t, avail, ctx)
	}
	return sum
}

// FrWeight 返回轨道的 fr 权重（非 fr 轨道返回 0）。
func (t GridTrack) FrWeight() float64 {
	if t.Kind == "fr" {
		return clampGridFr(t.Val)
	}
	if t.Kind == "minmax" && t.Max != nil && t.Max.Kind == "fr" {
		return clampGridFr(t.Max.Val)
	}
	return 0
}

// GridFrTotal 返回 fr 权重之和。
func GridFrTotal(tracks []GridTrack) float64 {
	total := 0.0
	for _, t := range tracks {
		total += t.FrWeight()
	}
	return total
}

func clampGridFr(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	return v
}

// alignKeyword 校验 place-items 的 align-items 分量。
func alignKeyword(v string) string {
	if validAlign(v) {
		return v
	}
	return "stretch"
}

// justifyKeyword 校验 place-items / justify-items 的对齐关键字。
func justifyKeyword(v string) string {
	switch v {
	case "start", "center", "end", "stretch", "normal", "flex-start", "flex-end":
		return v
	}
	return ""
}
