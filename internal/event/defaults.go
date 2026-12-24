package event

import (
	"strings"

	"gobrowser/internal/dom"
)

// InstallFormDefaults 安装 HTML 5.2 表单控件的默认交互行为：
// 复选框/单选框切换、文本输入、按钮提交与重置。
func InstallFormDefaults(d *Dispatcher) {
	if d.Doc != nil {
		d.Doc.Walk(func(n *dom.Node) {
			if n.Type != dom.ElementNode {
				return
			}
			switch n.Tag {
			case "input":
				d.defaultValues[n] = n.AttrValue("value")
			case "textarea":
				d.defaultValues[n] = n.TextContent()
			case "select":
				d.defaultValues[n] = selectedOptionValue(n)
			}
		})
	}
	d.OnDefaultAction = func(ev *Event) {
		if ev == nil || ev.Target == nil || d.Doc == nil {
			return
		}
		n := ev.Target
		if _, disabled := n.Attr["disabled"]; disabled {
			return
		}
		switch ev.Type {
		case "click":
			d.handleClick(n)
		case "default-edit":
			d.handleEdit(n, ev)
		}
	}
	d.SyncValidity()
}

func (d *Dispatcher) handleClick(n *dom.Node) {
	// <a href> 点击导航（锚点或页面跳转）
	if a := closestTag(n, "a"); a != nil && d.OnLinkClick != nil {
		if href := a.AttrValue("href"); href != "" {
			d.OnLinkClick(href)
			return
		}
	}
	// <summary> 点击切换祖先 <details> 的 open 状态（WHATWG HTML §4.11.1）
	if sum := closestTag(n, "summary"); sum != nil {
		d.toggleDetails(sum)
		return
	}
	if n.Type == dom.ElementNode && n.Tag == "select" {
		d.ToggleSelect(n)
		return
	}
	if n.Type != dom.ElementNode {
		return
	}
	typ := strings.ToLower(n.AttrValue("type"))
	switch {
	case n.Tag == "input" && typ == "checkbox":
		if _, checked := n.Attr["checked"]; checked {
			d.Doc.RemoveAttribute(n, "checked")
		} else {
			d.Doc.SetAttribute(n, "checked", "")
		}
		d.Dispatch(&Event{Type: "change", Target: n})
	case n.Tag == "input" && typ == "radio":
		name := n.AttrValue("name")
		if name != "" && n.Parent != nil {
			for _, sib := range n.Parent.Children {
				if sib.Type == dom.ElementNode && sib.Tag == "input" &&
					strings.ToLower(sib.AttrValue("type")) == "radio" &&
					sib.AttrValue("name") == name && sib != n {
					d.Doc.RemoveAttribute(sib, "checked")
				}
			}
		}
		d.Doc.SetAttribute(n, "checked", "")
		d.Dispatch(&Event{Type: "change", Target: n})
	case n.Tag == "button" || (n.Tag == "input" && (typ == "button" || typ == "submit" || typ == "reset")):
		form := closestForm(n)
		if form == nil {
			return
		}
		if typ == "reset" || (n.Tag == "button" && strings.ToLower(n.AttrValue("type")) == "reset") {
			d.resetForm(form)
			return
		}
		if typ == "submit" || (n.Tag == "button" && strings.ToLower(n.AttrValue("type")) == "submit") {
			d.SubmitForm(form)
		}
	}
}

func (d *Dispatcher) handleEdit(n *dom.Node, ev *Event) {
	if n.Type != dom.ElementNode {
		return
	}
	typ := strings.ToLower(n.AttrValue("type"))
	var value string
	isTextarea := n.Tag == "textarea"
	isText := n.Tag == "input" && (typ == "" || typ == "text" || typ == "search" ||
		typ == "password" || typ == "email" || typ == "url" || typ == "tel" || typ == "number")
	if !isTextarea && !isText {
		return
	}
	if isTextarea {
		value = n.TextContent()
	} else {
		value = n.AttrValue("value")
	}
	runes := []rune(value)
	changed := false
	switch {
	case ev.Char != 0:
		runes = append(runes, ev.Char)
		changed = true
	case ev.Key == "Backspace" && len(runes) > 0:
		runes = runes[:len(runes)-1]
		changed = true
	case ev.Key == "Enter" && isTextarea:
		runes = append(runes, '\n')
		changed = true
	case ev.Key == "Enter" && isText:
		if form := closestForm(n); form != nil {
			d.SubmitForm(form)
		}
	}
	if !changed {
		return
	}
	newVal := string(runes)
	if isTextarea {
		d.Doc.SetTextContent(n, newVal)
	} else {
		d.Doc.SetAttribute(n, "value", newVal)
	}
	d.SyncValidity()
}

// ResetForm 把表单内的输入控件恢复为页面加载时的初始值。
func (d *Dispatcher) ResetForm(form *dom.Node) {
	d.resetForm(form)
}

func (d *Dispatcher) resetForm(form *dom.Node) {
	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		if n.Type == dom.ElementNode && n != form {
			switch n.Tag {
			case "input":
				typ := strings.ToLower(n.AttrValue("type"))
				if typ == "checkbox" || typ == "radio" {
					if _, checked := n.Attr["checked"]; checked {
						d.Doc.RemoveAttribute(n, "checked")
					}
				} else {
					d.Doc.SetAttribute(n, "value", d.defaultValues[n])
				}
			case "textarea":
				d.Doc.SetTextContent(n, d.defaultValues[n])
			case "select":
				val := d.defaultValues[n]
				for _, o := range n.Children {
					if o.Type != dom.ElementNode || o.Tag != "option" {
						continue
					}
					ov := o.AttrValue("value")
					if ov == "" {
						ov = o.TextContent()
					}
					if ov == val {
						d.Doc.SetAttribute(o, "selected", "")
					} else {
						d.Doc.RemoveAttribute(o, "selected")
					}
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(form)
	d.SyncValidity()
}

func closestForm(n *dom.Node) *dom.Node {
	return closestTag(n, "form")
}

func closestTag(n *dom.Node, tag string) *dom.Node {
	for p := n; p != nil; p = p.Parent {
		if p.Type == dom.ElementNode && p.Tag == tag {
			return p
		}
	}
	return nil
}

func (d *Dispatcher) toggleDetails(sum *dom.Node) {
	details := sum.Parent
	if details == nil || details.Type != dom.ElementNode || details.Tag != "details" {
		return
	}
	if _, open := details.Attr["open"]; open {
		d.Doc.RemoveAttribute(details, "open")
	} else {
		d.Doc.SetAttribute(details, "open", "")
	}
	d.Dispatch(&Event{Type: "toggle", Target: details})
}
