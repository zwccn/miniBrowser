package css

import (
	"strconv"
	"strings"
)

// MediaEnv 是 @media 求值所需的媒体环境。
type MediaEnv struct {
	ViewportW, ViewportH float64
	DarkMode             bool
	ReducedMotion        bool
}

// DefaultMediaEnv 返回单元测试与无视口场景的默认媒体环境。
func DefaultMediaEnv() MediaEnv {
	return MediaEnv{ViewportW: 800, ViewportH: 600}
}

// MediaFeature 是一条媒体特性条件，如 ("min-width", "600px")。
type MediaFeature struct {
	Name  string
	Value string
}

// MediaQuery 是一条媒体查询（逗号分隔的列表为 OR，and 连接的特性为 AND）。
type MediaQuery struct {
	Not       bool
	MediaType string
	Features  []MediaFeature
}

// ParseMediaQueries 解析 @media 条件文本，返回 OR 列表。
func ParseMediaQueries(cond string) []MediaQuery {
	var out []MediaQuery
	for _, part := range splitCommas(cond) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		low := strings.ToLower(part)
		not := false
		if strings.HasPrefix(low, "not ") {
			not = true
			part = strings.TrimSpace(part[4:])
			low = strings.ToLower(part)
		}
		q := MediaQuery{Not: not}
		// 用 and 切分；注意特征括号内部不出现 and
		for _, token := range splitMediaAnd(part) {
			token = strings.TrimSpace(token)
			if token == "" {
				continue
			}
			if strings.HasPrefix(token, "(") && strings.HasSuffix(token, ")") {
				inner := strings.TrimSpace(token[1 : len(token)-1])
				if name, val, ok := strings.Cut(inner, ":"); ok {
					q.Features = append(q.Features, MediaFeature{
						Name:  strings.ToLower(strings.TrimSpace(name)),
						Value: strings.ToLower(strings.TrimSpace(val)),
					})
				}
				continue
			}
			lowTok := strings.ToLower(token)
			if q.MediaType == "" && (lowTok == "all" || lowTok == "screen" || lowTok == "print" || lowTok == "speech") {
				q.MediaType = lowTok
			}
		}
		out = append(out, q)
	}
	return out
}

func splitMediaAnd(s string) []string {
	var out []string
	depth := 0
	start := 0
	low := strings.ToLower(s)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && i+4 <= len(s) && low[i:i+4] == " and" &&
			(i+4 == len(s) || s[i+4] == ' ' || s[i+4] == '\t') {
			out = append(out, s[start:i])
			start = i + 4
			i += 3
		}
	}
	out = append(out, s[start:])
	return out
}

// Match 判断单条媒体查询是否命中当前环境。
func (q MediaQuery) Match(env MediaEnv) bool {
	ok := true
	switch q.MediaType {
	case "", "all", "screen":
	case "print", "speech":
		ok = false
	default:
		ok = false
	}
	for _, f := range q.Features {
		if !matchFeature(f, env) {
			ok = false
		}
	}
	if q.Not {
		return !ok
	}
	return ok
}

func matchFeature(f MediaFeature, env MediaEnv) bool {
	vw, vh := env.ViewportW, env.ViewportH
	if vw <= 0 {
		vw = 800
	}
	if vh <= 0 {
		vh = 600
	}
	switch f.Name {
	case "min-width":
		return vw >= parseMediaLen(f.Value, vw, vh)
	case "max-width":
		return vw <= parseMediaLen(f.Value, vw, vh)
	case "width":
		return vw == parseMediaLen(f.Value, vw, vh)
	case "min-height":
		return vh >= parseMediaLen(f.Value, vw, vh)
	case "max-height":
		return vh <= parseMediaLen(f.Value, vw, vh)
	case "height":
		return vh == parseMediaLen(f.Value, vw, vh)
	case "orientation":
		if f.Value == "portrait" {
			return vh >= vw
		}
		if f.Value == "landscape" {
			return vw > vh
		}
		return false
	case "prefers-color-scheme":
		if f.Value == "dark" {
			return env.DarkMode
		}
		if f.Value == "light" {
			return !env.DarkMode
		}
		return false
	case "prefers-reduced-motion":
		if f.Value == "reduce" {
			return env.ReducedMotion
		}
		if f.Value == "no-preference" {
			return !env.ReducedMotion
		}
		return false
	}
	// 未知特性按 CSS 规范视为 false，但为避免整块样式丢失，这里保守忽略。
	return true
}

func parseMediaLen(s string, vw, vh float64) float64 {
	l, ok := parseLength(s)
	if !ok {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
		return 0
	}
	return l.Resolve(ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: vw, ViewportH: vh, ContainingW: vw, ContainingH: vh})
}

// MediaMatches 判断逗号分隔的媒体查询列表中是否至少一条命中。
func MediaMatches(cond string, env MediaEnv) bool {
	for _, q := range ParseMediaQueries(cond) {
		if q.Match(env) {
			return true
		}
	}
	return false
}

// FontFace 是一条 @font-face 规则。
type FontFace struct {
	Family string
	Src    string
	Weight int
	Style  string
}

// ParseFontFaces 从样式表中提取 @font-face 规则。
func ParseFontFaces(src string) []FontFace {
	src = stripComments(src)
	var faces []FontFace
	_, blocks := scanStyleBlocks(src)
	for _, blk := range blocks {
		head := strings.ToLower(strings.TrimSpace(blk.head))
		if strings.HasPrefix(head, "@media") {
			faces = append(faces, ParseFontFaces(blk.body)...)
			continue
		}
		if !strings.HasPrefix(head, "@font-face") {
			continue
		}
		decls := ParseDeclarations(blk.body)
		face := FontFace{Weight: 400, Style: "normal"}
		for _, d := range decls {
			v := strings.TrimSpace(d.Value)
			switch d.Property {
			case "font-family":
				face.Family = strings.Trim(strings.TrimSpace(v), `"'`)
			case "src":
				face.Src = extractFontURL(v)
			case "font-weight":
				if n, err := strconv.Atoi(v); err == nil {
					face.Weight = n
				} else if v == "bold" {
					face.Weight = 700
				}
			case "font-style":
				if v == "italic" || v == "oblique" {
					face.Style = "italic"
				}
			}
		}
		if face.Family != "" && face.Src != "" {
			faces = append(faces, face)
		}
	}
	return faces
}

func extractFontURL(v string) string {
	idx := strings.Index(strings.ToLower(v), "url(")
	if idx < 0 {
		return ""
	}
	start := idx + 4
	end := matchingParen(v, start-1)
	if end < 0 {
		return ""
	}
	raw := strings.TrimSpace(v[start:end])
	return strings.Trim(raw, `"'`)
}

type styleBlock struct {
	head string
	body string
}

// scanStyleBlocks 按成对大括号切分样式表顶层块，忽略字符串与注释。
func scanStyleBlocks(src string) ([]string, []styleBlock) {
	var blocks []styleBlock
	var preamble []string
	i := 0
	for i < len(src) {
		// 读取到下一个 '{' 或 ';'（忽略括号与引号内）
		start := i
		depth := 0
		quote := byte(0)
		term := byte(0)
		for ; i < len(src); i++ {
			ch := src[i]
			if quote != 0 {
				if ch == quote && (i == 0 || src[i-1] != '\\') {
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
			case '{', ';':
				if depth == 0 {
					term = ch
				}
			}
			if term != 0 {
				break
			}
		}
		head := strings.TrimSpace(src[start:i])
		if term == ';' {
			preamble = append(preamble, head)
			i++
			continue
		}
		if term != '{' {
			break
		}
		bodyStart := i + 1
		// 找匹配的 '}'
		bDepth := 1
		quote = 0
		i++
		for ; i < len(src) && bDepth > 0; i++ {
			ch := src[i]
			if quote != 0 {
				if ch == quote && (i == 0 || src[i-1] != '\\') {
					quote = 0
				}
				continue
			}
			switch ch {
			case '"', '\'':
				quote = ch
			case '{':
				bDepth++
			case '}':
				bDepth--
			}
		}
		bodyEnd := i - 1
		if bDepth != 0 {
			bodyEnd = len(src)
		}
		blocks = append(blocks, styleBlock{head: head, body: src[bodyStart:bodyEnd]})
	}
	return preamble, blocks
}

// ParseStylesheetWithEnv 解析样式表并按 env 过滤 @media 块；不支持的 @ 规则被忽略。
func ParseStylesheetWithEnv(src string, env MediaEnv) []Rule {
	src = stripComments(src)
	_, blocks := scanStyleBlocks(src)
	var rules []Rule
	for _, blk := range blocks {
		head := strings.TrimSpace(blk.head)
		if head == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(head), "@media") {
			cond := strings.TrimSpace(head[len("@media"):])
			if MediaMatches(cond, env) {
				rules = append(rules, ParseStylesheetWithEnv(blk.body, env)...)
			}
			continue
		}
		if strings.HasPrefix(head, "@") {
			continue
		}
		for _, sel := range splitCommas(head) {
			sel = strings.TrimSpace(sel)
			if sel != "" {
				rules = append(rules, Rule{Selector: sel, Decls: ParseDeclarations(blk.body)})
			}
		}
	}
	return rules
}
