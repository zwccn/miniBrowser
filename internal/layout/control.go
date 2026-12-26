package layout

import (
	"strings"

	"gobrowser/internal/dom"
)

// controlInfo 返回表单控件的类型与显示文本。
func controlInfo(n *dom.Node) (ControlKind, string) {
	if n == nil || n.Type != dom.ElementNode {
		return ControlNone, ""
	}
	typ := strings.ToLower(n.AttrValue("type"))
	switch n.Tag {
	case "button":
		return ControlButton, n.TextContent()
	case "textarea":
		if v, ok := n.Attr["value"]; ok {
			return ControlTextarea, v
		}
		return ControlTextarea, n.TextContent()
	case "select":
		return ControlSelect, selectedOptionText(n)
	case "input":
		switch typ {
		case "", "text", "search", "email", "url", "tel", "number":
			return ControlText, n.AttrValue("value")
		case "password":
			return ControlPassword, maskPassword(n.AttrValue("value"))
		case "checkbox":
			return ControlCheckbox, ""
		case "radio":
			return ControlRadio, ""
		case "button":
			v := n.AttrValue("value")
			if v == "" {
				v = "Button"
			}
			return ControlButton, v
		case "submit":
			v := n.AttrValue("value")
			if v == "" {
				v = "Submit"
			}
			return ControlButton, v
		case "reset":
			v := n.AttrValue("value")
			if v == "" {
				v = "Reset"
			}
			return ControlButton, v
		}
	}
	return ControlNone, ""
}

func selectedOptionText(selectNode *dom.Node) string {
	var first string
	for _, c := range selectNode.Children {
		if c.Type != dom.ElementNode || c.Tag != "option" {
			continue
		}
		text := c.TextContent()
		if first == "" {
			first = text
		}
		if _, sel := c.Attr["selected"]; sel {
			return text
		}
	}
	return first
}

func maskPassword(s string) string {
	return strings.Repeat("\u2022", len([]rune(s)))
}
