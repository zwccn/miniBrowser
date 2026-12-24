package css

import (
	"sort"
	"strings"
)

// CalcTerm 是 calc() 表达式线性组合中的一项：Val * Unit。
// Unit 为 "" 表示纯数字（按 px 参与最终求值）。
type CalcTerm struct {
	Val  float64
	Unit string
}

// ResolveVars 展开声明值中的 var(--name[, fallback]) 引用。
// 自定义属性按 CSS Custom Properties Level 1 沿 DOM 树继承；
// 循环引用或深度超过上限时停止展开，避免无限递归。
func ResolveVars(v string, vars map[string]string) string {
	if len(vars) == 0 || !strings.Contains(v, "var(") {
		return v
	}
	return resolveVarsDepth(v, vars, 0, make(map[string]bool))
}

func resolveVarsDepth(v string, vars map[string]string, depth int, seen map[string]bool) string {
	if depth >= 8 || !strings.Contains(v, "var(") {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); {
		idx := strings.Index(v[i:], "var(")
		if idx < 0 {
			b.WriteString(v[i:])
			break
		}
		start := i + idx
		b.WriteString(v[i:start])
		argStart := start + 4
		end := matchingParen(v, argStart-1)
		if end < 0 {
			b.WriteString(v[start:])
			break
		}
		name, fallback := splitVarArg(v[argStart:end])
		var replacement string
		found := false
		if name != "" && !seen[name] {
			if raw, ok := vars[name]; ok {
				found = true
				seen[name] = true
				replacement = resolveVarsDepth(raw, vars, depth+1, seen)
				delete(seen, name)
			}
		}
		if !found {
			replacement = resolveVarsDepth(fallback, vars, depth+1, seen)
		}
		b.WriteString(replacement)
		i = end + 1
	}
	return b.String()
}

// matchingParen 返回 openPos 处 '(' 对应的 ')' 下标，忽略引号内字符。
func matchingParen(s string, openPos int) int {
	if openPos < 0 || openPos >= len(s) || s[openPos] != '(' {
		return -1
	}
	depth := 0
	quote := byte(0)
	for i := openPos; i < len(s); i++ {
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
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitVarArg(arg string) (name, fallback string) {
	depth := 0
	for i := 0; i < len(arg); i++ {
		switch arg[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				return strings.TrimSpace(arg[:i]), strings.TrimSpace(arg[i+1:])
			}
		}
	}
	return strings.TrimSpace(arg), ""
}

// parseCalc 解析 calc(...) 内容为多单位线性组合。
// 支持 + - * /、括号嵌套与 px/pt/em/rem/%/vw/vh/纯数字混合。
func parseCalc(s string) ([]CalcTerm, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if !strings.HasPrefix(s, "calc(") || !strings.HasSuffix(s, ")") {
		return nil, false
	}
	// var() 展开后可能得到嵌套 calc(...)，统一把 calc( 规约为 ( 再解析。
	s = unwrapCalc(s)
	if !strings.HasPrefix(s, "(") || !strings.HasSuffix(s, ")") {
		return nil, false
	}
	closePos := matchingParen(s, 0)
	if closePos != len(s)-1 {
		return nil, false
	}
	p := &calcParser{s: s, pos: 1}
	terms, ok := p.parseExpr()
	if !ok {
		return nil, false
	}
	p.skipWS()
	if p.pos != len(s)-1 {
		return nil, false
	}
	return termsToSlice(terms), true
}

func unwrapCalc(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if strings.HasPrefix(strings.ToLower(s[i:]), "calc(") {
			b.WriteByte('(')
			i += 5
		} else {
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

var calcUnitOrder = []string{"px", "pt", "em", "rem", "lh", "rlh", "%", "vw", "vh", ""}

func termsToSlice(m map[string]float64) []CalcTerm {
	var out []CalcTerm
	for _, u := range calcUnitOrder {
		if v, ok := m[u]; ok && v != 0 {
			out = append(out, CalcTerm{Val: v, Unit: u})
		}
	}
	// 兜底：保留 map 中其他单位（正常情况下不会出现）
	var extra []string
	for u := range m {
		found := false
		for _, k := range calcUnitOrder {
			if k == u {
				found = true
				break
			}
		}
		if !found {
			extra = append(extra, u)
		}
	}
	sort.Strings(extra)
	for _, u := range extra {
		if v := m[u]; v != 0 {
			out = append(out, CalcTerm{Val: v, Unit: u})
		}
	}
	return out
}

type calcParser struct {
	s   string
	pos int
}

func (p *calcParser) skipWS() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t' || p.s[p.pos] == '\n' || p.s[p.pos] == '\r') {
		p.pos++
	}
}

func (p *calcParser) parseExpr() (map[string]float64, bool) {
	left, ok := p.parseTerm()
	if !ok {
		return nil, false
	}
	for {
		p.skipWS()
		if p.pos >= len(p.s) || (p.s[p.pos] != '+' && p.s[p.pos] != '-') {
			return left, true
		}
		op := p.s[p.pos]
		// 避免把 "10px -20px" 中的 "-20px" 误判为减号：只有空格后的 +/- 才是二元运算符
		p.pos++
		p.skipWS()
		right, ok := p.parseTerm()
		if !ok {
			return nil, false
		}
		sign := 1.0
		if op == '-' {
			sign = -1
		}
		for u, v := range right {
			left[u] += sign * v
		}
	}
}

func (p *calcParser) parseTerm() (map[string]float64, bool) {
	left, ok := p.parseFactor()
	if !ok {
		return nil, false
	}
	for {
		p.skipWS()
		if p.pos >= len(p.s) || (p.s[p.pos] != '*' && p.s[p.pos] != '/') {
			return left, true
		}
		op := p.s[p.pos]
		p.pos++
		p.skipWS()
		right, ok := p.parseFactor()
		if !ok {
			return nil, false
		}
		if op == '/' {
			v, ok := right[""]
			if !ok || v == 0 {
				return nil, false
			}
			out := make(map[string]float64, len(left))
			for u, c := range left {
				out[u] = c / v
			}
			left = out
			continue
		}
		// 乘法：只允许一边为纯数字标量
		lv, lok := left[""]
		rv, rok := right[""]
		switch {
		case lok && len(left) == 1:
			out := make(map[string]float64, len(right))
			for u, c := range right {
				out[u] = lv * c
			}
			left = out
		case rok && len(right) == 1:
			out := make(map[string]float64, len(left))
			for u, c := range left {
				out[u] = c * rv
			}
			left = out
		default:
			return nil, false
		}
	}
}

func (p *calcParser) parseFactor() (map[string]float64, bool) {
	p.skipWS()
	if p.pos >= len(p.s) {
		return nil, false
	}
	sign := 1.0
	if p.s[p.pos] == '+' || p.s[p.pos] == '-' {
		if p.s[p.pos] == '-' {
			sign = -1
		}
		p.pos++
		p.skipWS()
	}
	if p.pos < len(p.s) && p.s[p.pos] == '(' {
		p.pos++
		inner, ok := p.parseExpr()
		if !ok {
			return nil, false
		}
		p.skipWS()
		if p.pos >= len(p.s) || p.s[p.pos] != ')' {
			return nil, false
		}
		p.pos++
		if sign != 1 {
			for u := range inner {
				inner[u] *= sign
			}
		}
		return inner, true
	}
	start := p.pos
	for p.pos < len(p.s) {
		ch := p.s[p.pos]
		if (ch >= '0' && ch <= '9') || ch == '.' || ch == 'e' || ch == 'E' ||
			((ch == '+' || ch == '-') && p.pos > start && (p.s[p.pos-1] == 'e' || p.s[p.pos-1] == 'E')) {
			p.pos++
			continue
		}
		break
	}
	if start == p.pos {
		return nil, false
	}
	num, ok := parseCSSFloat(p.s[start:p.pos])
	if !ok {
		return nil, false
	}
	unitStart := p.pos
	for p.pos < len(p.s) {
		ch := p.s[p.pos]
		if (ch >= 'a' && ch <= 'z') || ch == '%' {
			p.pos++
			continue
		}
		break
	}
	unit := p.s[unitStart:p.pos]
	switch unit {
	case "", "px", "pt", "em", "rem", "lh", "rlh", "vw", "vh", "%":
	default:
		return nil, false
	}
	return map[string]float64{unit: num * sign}, true
}
