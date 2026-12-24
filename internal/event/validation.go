package event

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

// Validity 是 HTML 表单约束校验结果（HTML 5.2 §4.10.5）。
type Validity struct {
	Valid           bool
	ValueMissing    bool
	PatternMismatch bool
	TooShort        bool
	TooLong         bool
	TypeMismatch    bool
	CustomError     bool
	Message         string
}

// ValidateControl 按 HTML 约束校验单个控件。
func (d *Dispatcher) ValidateControl(n *dom.Node) Validity {
	v := Validity{Valid: true}
	if n == nil || n.Type != dom.ElementNode {
		return v
	}
	if _, disabled := n.Attr["disabled"]; disabled {
		return v
	}
	if _, ro := n.Attr["readonly"]; ro {
		return v
	}
	typ := strings.ToLower(n.AttrValue("type"))
	switch n.Tag {
	case "input":
		if typ == "button" || typ == "submit" || typ == "reset" || typ == "hidden" || typ == "image" {
			return v
		}
	case "textarea", "select":
	default:
		return v
	}

	var value string
	if n.Tag == "textarea" {
		value = n.TextContent()
	} else if n.Tag == "select" {
		value = selectedOptionValue(n)
	} else if typ == "checkbox" || typ == "radio" {
		if _, checked := n.Attr["checked"]; checked {
			value = "on"
		}
	} else {
		value = n.AttrValue("value")
	}

	if _, required := n.Attr["required"]; required && value == "" {
		v.ValueMissing = true
		v.Message = "请填写此字段"
	}
	if value != "" {
		if raw := n.AttrValue("pattern"); raw != "" {
			if re, err := regexp.Compile("^(?:" + raw + ")$"); err == nil && !re.MatchString(value) {
				v.PatternMismatch = true
				v.Message = "格式不匹配"
			}
		}
		if raw := n.AttrValue("minlength"); raw != "" {
			if min, ok := parseLen(raw); ok && utf8.RuneCountInString(value) < min {
				v.TooShort = true
				v.Message = "内容过短"
			}
		}
		if raw := n.AttrValue("maxlength"); raw != "" {
			if max, ok := parseLen(raw); ok && utf8.RuneCountInString(value) > max {
				v.TooLong = true
				v.Message = "内容过长"
			}
		}
		switch typ {
		case "email":
			at := strings.IndexByte(value, '@')
			if at <= 0 || at == len(value)-1 || strings.ContainsAny(value, " \t\n") {
				v.TypeMismatch = true
				v.Message = "请输入有效的邮箱地址"
			}
		case "url":
			if !strings.Contains(value, "://") && !strings.HasPrefix(value, "http:") {
				v.TypeMismatch = true
				v.Message = "请输入有效的网址"
			}
		}
	}
	if d != nil {
		if msg := d.CustomValidity(n); msg != "" {
			v.CustomError = true
			v.Message = msg
		}
	}
	v.Valid = !(v.ValueMissing || v.PatternMismatch || v.TooShort || v.TooLong || v.TypeMismatch || v.CustomError)
	return v
}

func parseLen(s string) (int, bool) {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

func selectedOptionValue(sel *dom.Node) string {
	var first string
	hasFirst := false
	for _, c := range sel.Children {
		if c.Type != dom.ElementNode || c.Tag != "option" {
			continue
		}
		val := c.AttrValue("value")
		if val == "" {
			val = c.TextContent()
		}
		if !hasFirst {
			first, hasFirst = val, true
		}
		if _, ok := c.Attr["selected"]; ok {
			return val
		}
	}
	if !hasFirst {
		return ""
	}
	return first
}

// ValidateForm 返回表单中第一个未通过约束校验的控件，全部通过时返回 nil。
func (d *Dispatcher) ValidateForm(form *dom.Node) *dom.Node {
	if form == nil {
		return nil
	}
	var invalid *dom.Node
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		if invalid != nil || n == nil {
			return
		}
		if n.Type == dom.ElementNode && n != form {
			switch n.Tag {
			case "input", "textarea", "select":
				if !d.ValidateControl(n).Valid {
					invalid = n
					return
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(form)
	return invalid
}

// SetCustomValidity 设置/清除控件的自定义校验错误。
func (d *Dispatcher) SetCustomValidity(n *dom.Node, msg string) {
	if d == nil || n == nil || d.Doc == nil {
		return
	}
	if d.customValidity == nil {
		d.customValidity = make(map[*dom.Node]string)
	}
	if msg == "" {
		delete(d.customValidity, n)
	} else {
		d.customValidity[n] = msg
	}
	d.SyncValidity()
}

// CustomValidity 返回控件的自定义校验消息。
func (d *Dispatcher) CustomValidity(n *dom.Node) string {
	if d == nil || d.customValidity == nil {
		return ""
	}
	return d.customValidity[n]
}

// SyncValidity 把校验结果同步到 data-gb-valid / data-gb-invalid 属性，
// 供 CSS :valid / :invalid 伪类映射使用；仅在变化时标脏。
func (d *Dispatcher) SyncValidity() {
	if d == nil || d.Doc == nil {
		return
	}
	d.Doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			return
		}
		switch n.Tag {
		case "input", "textarea", "select", "form":
		default:
			return
		}
		valid := true
		if n.Tag == "form" {
			valid = d.ValidateForm(n) == nil
		} else {
			valid = d.ValidateControl(n).Valid
		}
		d.setAttrState(n, css.ValidAttr, valid)
		d.setAttrState(n, css.InvalidAttr, !valid)
	})
}

// ReportValidity 校验表单，失败时派发 invalid 事件并返回 false。
func (d *Dispatcher) ReportValidity(form *dom.Node) bool {
	if d == nil || form == nil {
		return false
	}
	d.SyncValidity()
	if bad := d.ValidateForm(form); bad != nil {
		d.Dispatch(&Event{Type: "invalid", Target: bad, Cancelable: true})
		if d.OnInvalid != nil {
			d.OnInvalid(bad)
		}
		return false
	}
	return true
}

// SubmitForm 校验表单并派发 submit 事件；校验失败时派发 invalid 并返回 false。
func (d *Dispatcher) SubmitForm(form *dom.Node) bool {
	if d == nil || form == nil {
		return false
	}
	if !d.ReportValidity(form) {
		return false
	}
	ev := &Event{Type: "submit", Target: form, Cancelable: true}
	d.Dispatch(ev)
	return !ev.DefaultPrevented()
}
