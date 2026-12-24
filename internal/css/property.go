package css

import (
	"strconv"
	"strings"
)

// PropertyRule 是一条 @property 注册规则（CSS Properties and Values API Level 1）。
type PropertyRule struct {
	Name         string // 自定义属性名，形如 "--accent"
	Syntax       string // "<color>" / "<length>" / "<number>" / "<*>" 等
	Inherits     bool
	InitialValue string
}

// ParsePropertyRules 从样式表中提取 @property 规则（含 @media / @layer 内嵌）。
func ParsePropertyRules(src string) []PropertyRule {
	src = stripComments(src)
	_, blocks := scanStyleBlocks(src)
	var out []PropertyRule
	for _, blk := range blocks {
		head := strings.ToLower(strings.TrimSpace(blk.head))
		if strings.HasPrefix(head, "@media") || strings.HasPrefix(head, "@layer") {
			out = append(out, ParsePropertyRules(blk.body)...)
			continue
		}
		if !strings.HasPrefix(head, "@property") {
			continue
		}
		name := strings.TrimSpace(blk.head[len("@property"):])
		if !strings.HasPrefix(name, "--") {
			continue
		}
		rule := PropertyRule{Name: name, Syntax: "<*>"}
		for _, d := range ParseDeclarations(blk.body) {
			v := strings.TrimSpace(strings.Trim(strings.TrimSpace(d.Value), `"'`))
			switch d.Property {
			case "syntax":
				rule.Syntax = v
			case "inherits":
				rule.Inherits = strings.EqualFold(v, "true")
			case "initial-value":
				rule.InitialValue = v
			}
		}
		// 非通用语法必须提供合法的 initial-value，否则注册无效。
		if !rule.isUniversal() && (rule.InitialValue == "" || !rule.Valid(rule.InitialValue)) {
			continue
		}
		out = append(out, rule)
	}
	return out
}

func (p PropertyRule) isUniversal() bool {
	s := strings.TrimSpace(p.Syntax)
	return s == "" || s == "*" || s == "<*>"
}

// Valid 按注册的 syntax 校验已展开 var() 的自定义属性值。
func (p PropertyRule) Valid(v string) bool {
	if p.isUniversal() {
		return true
	}
	v = strings.TrimSpace(v)
	if v == "" || strings.Contains(v, "var(") {
		return false
	}
	for _, part := range splitCommas(p.Syntax) {
		if matchPropertySyntax(strings.TrimSpace(part), v) {
			return true
		}
	}
	return false
}

func matchPropertySyntax(syntax, v string) bool {
	low := strings.ToLower(strings.TrimSpace(syntax))
	low = strings.TrimSuffix(low, "+")
	switch low {
	case "*", "<*>":
		return true
	case "<color>":
		_, ok := ParseColor(v)
		return ok
	case "<length>":
		l, ok := parseLength(v)
		return ok && !l.IsAuto() && l.Unit != "%"
	case "<length-percentage>":
		l, ok := parseLength(v)
		return ok && !l.IsAuto()
	case "<percentage>":
		if !strings.HasSuffix(v, "%") {
			return false
		}
		_, ok := parseCSSFloat(strings.TrimSuffix(v, "%"))
		return ok
	case "<number>":
		_, ok := parseCSSFloat(v)
		return ok
	case "<integer>":
		_, err := strconv.Atoi(v)
		return err == nil
	case "<angle>":
		lowVal := strings.ToLower(v)
		for _, unit := range []string{"deg", "rad", "grad", "turn"} {
			if strings.HasSuffix(lowVal, unit) {
				_, ok := parseCSSFloat(strings.TrimSuffix(lowVal, unit))
				return ok
			}
		}
		return false
	}
	return false
}

// ParsePropertyMap 把样式表列表解析为 名称 -> 注册规则 的映射（后者覆盖前者）。
func ParsePropertyMap(sources ...string) map[string]PropertyRule {
	out := make(map[string]PropertyRule)
	for _, src := range sources {
		for _, r := range ParsePropertyRules(src) {
			out[r.Name] = r
		}
	}
	return out
}
