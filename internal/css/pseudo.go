package css

import (
	"strings"

	"gobrowser/internal/dom"
)

// PseudoStyles 保存元素 ::before / ::after 伪元素的计算样式。
type PseudoStyles struct {
	Before *ComputedStyle
	After  *ComputedStyle
}

// splitPseudoSelector 从选择器末尾分离伪元素，返回基础选择器与伪元素名
// （before/after/placeholder/webkit-scrollbar/webkit-scrollbar-track/webkit-scrollbar-thumb）。
func splitPseudoSelector(sel string) (base, pseudo string) {
	low := strings.ToLower(strings.TrimSpace(sel))
	for _, name := range []string{
		"::-webkit-scrollbar-thumb", "::-webkit-scrollbar-track", "::-webkit-scrollbar",
		"::before", "::after", "::placeholder",
		":before", ":after", ":placeholder",
	} {
		if strings.HasSuffix(low, name) {
			b := strings.TrimSpace(sel[:len(sel)-len(name)])
			p := strings.TrimPrefix(name, "::")
			if p == name {
				p = strings.TrimPrefix(name, ":")
			}
			p = strings.TrimPrefix(p, "-") // ::-webkit-scrollbar -> webkit-scrollbar
			return b, p
		}
	}
	return strings.TrimSpace(sel), ""
}

// rewriteRelativeHas 把 :has(> X) 改写为 cascadia 的 :haschild(X)，
// 使其按 CSS Selectors L4 仅匹配直接子元素。
func rewriteRelativeHas(sel string) string {
	for i := 0; i+5 <= len(sel); i++ {
		if !strings.HasPrefix(strings.ToLower(sel[i:]), ":has(") {
			continue
		}
		open := i + 4
		close := matchingParen(sel, open)
		if close <= open+1 {
			continue
		}
		inner := strings.TrimSpace(sel[open+1 : close])
		if strings.HasPrefix(inner, ">") {
			inner = strings.TrimSpace(inner[1:])
			return sel[:i] + ":haschild(" + inner + sel[close:]
		}
	}
	return sel
}

// expandSelectorGroups 展开 :is(...) / :where(...) 参数为等价选择器列表。
// 特异性按展开后的各分支单独计算（近似：规范取参数中最高特异性，:where 为 0）。
func expandSelectorGroups(sel string) []string {
	start, open, close := findFunctionalPseudo(sel, "is", "where")
	if start < 0 {
		return []string{sel}
	}
	inner := sel[open+1 : close]
	prefix, suffix := sel[:start], sel[close+1:]
	var out []string
	for _, arg := range splitCommas(inner) {
		arg = strings.TrimSpace(arg)
		if arg == "" {
			continue
		}
		for _, expanded := range expandSelectorGroups(prefix + arg + suffix) {
			out = append(out, expanded)
		}
	}
	if len(out) == 0 {
		return []string{sel}
	}
	return out
}

func findFunctionalPseudo(sel string, names ...string) (start, open, close int) {
	for i := 0; i+1 < len(sel); i++ {
		if sel[i] != ':' {
			continue
		}
		for _, name := range names {
			if !strings.HasPrefix(sel[i+1:], name+"(") {
				continue
			}
			depth := 1
			j := i + 1 + len(name) + 1
			for ; j < len(sel) && depth > 0; j++ {
				switch sel[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			if depth == 0 {
				return i, i + 1 + len(name), j - 1
			}
		}
	}
	return -1, -1, -1
}

// resolveContent 解析 ::before / ::after 的 content 值，支持字符串与 attr() 的任意组合。
func resolveContent(v string, n *dom.Node) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "none") || strings.EqualFold(v, "normal") {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(v); {
		if v[i] == '"' || v[i] == '\'' {
			quote := v[i]
			j := i + 1
			for j < len(v) && v[j] != quote {
				if v[j] == '\\' {
					j++
				}
				j++
			}
			if j < len(v) {
				b.WriteString(unescapeCSSString(v[i+1 : j]))
				i = j + 1
				continue
			}
			i = j
			continue
		}
		if strings.HasPrefix(strings.ToLower(v[i:]), "attr(") {
			close := strings.IndexByte(v[i:], ')')
			if close > 0 {
				attr := strings.Trim(strings.TrimSpace(v[i+5:i+close]), "\"'")
				if n != nil {
					b.WriteString(n.AttrValue(attr))
				}
				i += close + 1
				continue
			}
		}
		i++
	}
	return b.String()
}

func unescapeCSSString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// inheritForPseudo 构造伪元素样式时从宿主元素继承可继承属性。
func inheritForPseudo(host ComputedStyle) ComputedStyle {
	s := DefaultStyle()
	s.Color = host.Color
	s.FontSize = host.FontSize
	s.FontWeight = host.FontWeight
	s.FontStyle = host.FontStyle
	s.FontFamily = host.FontFamily
	s.FontFamilyRaw = host.FontFamilyRaw
	s.LineHeight = host.LineHeight
	s.TextAlign = host.TextAlign
	s.TextDecoration = host.TextDecoration
	s.WhiteSpace = host.WhiteSpace
	s.Visibility = host.Visibility
	s.ListStyle = host.ListStyle
	s.TextIndent = host.TextIndent
	s.LetterSpacing = host.LetterSpacing
	s.WordSpacing = host.WordSpacing
	s.TextTransform = host.TextTransform
	s.WordBreak = host.WordBreak
	s.OverflowWrap = host.OverflowWrap
	s.TextShadows = host.TextShadows
	s.TextStrokeWidth = host.TextStrokeWidth
	s.TextStrokeColor = host.TextStrokeColor
	s.HasTextStroke = host.HasTextStroke
	s.Cursor = host.Cursor
	return s
}
