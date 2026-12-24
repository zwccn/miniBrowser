package js

import (
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
)

// buildFormAPI 为表单元素与控件挂载常用 DOM 属性与方法。
func (e *MoeEngine) buildFormAPI(n *dom.Node, obj *engine.Object) {
	if n.Type != dom.ElementNode {
		return
	}
	typ := strings.ToLower(n.AttrValue("type"))
	switch n.Tag {
	case "input", "textarea", "select", "button", "option", "form":
		e.defineAccessor(obj, "type",
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.String(n.AttrValue("type")), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					e.doc.SetAttribute(n, "type", args[0].String())
				}
				return moejs.Undefined(), nil
			})
		e.defineAccessor(obj, "name",
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.String(n.AttrValue("name")), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					e.doc.SetAttribute(n, "name", args[0].String())
				}
				return moejs.Undefined(), nil
			})
		getDisabled, setDisabled := boolAccessor(e.doc, n, "disabled")
		e.defineAccessor(obj, "disabled", getDisabled, setDisabled)
	}

	if n.Tag == "input" || n.Tag == "textarea" || n.Tag == "select" || n.Tag == "button" || n.Tag == "option" {
		e.defineAccessor(obj, "value",
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.String(formValue(n)), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					setFormValue(e.doc, n, args[0].String())
				}
				return moejs.Undefined(), nil
			})
		e.defineAccessor(obj, "placeholder",
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.String(n.AttrValue("placeholder")), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					e.doc.SetAttribute(n, "placeholder", args[0].String())
				}
				return moejs.Undefined(), nil
			})
	}

	if n.Tag == "input" && (typ == "checkbox" || typ == "radio") {
		e.defineAccessor(obj, "checked",
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				_, ok := n.Attr["checked"]
				return engine.Bool(ok), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					if engine.ToBoolean(args[0]) {
						e.doc.SetAttribute(n, "checked", "")
					} else {
						e.doc.RemoveAttribute(n, "checked")
					}
				}
				return moejs.Undefined(), nil
			})
	}

	if n.Tag == "form" {
		e.defineMethod(obj, "submit", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.dispatcher != nil {
				e.dispatcher.Dispatch(&event.Event{Type: "submit", Target: n, Cancelable: true})
			}
			return moejs.Undefined(), nil
		})
		e.defineMethod(obj, "reset", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.dispatcher != nil {
				e.dispatcher.ResetForm(n)
			}
			return moejs.Undefined(), nil
		})
	}

	switch n.Tag {
	case "input", "button", "textarea", "select", "a":
		e.defineMethod(obj, "focus", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.dispatcher != nil {
				e.dispatcher.SetFocus(n)
			}
			return moejs.Undefined(), nil
		})
		e.defineMethod(obj, "blur", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.dispatcher != nil && e.dispatcher.Focus == n {
				e.dispatcher.SetFocus(nil)
			}
			return moejs.Undefined(), nil
		})
		e.defineMethod(obj, "click", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.dispatcher != nil {
				ev := &event.Event{Type: "click", Target: n, Cancelable: true}
				e.dispatcher.Dispatch(ev)
				if !ev.DefaultPrevented() && e.dispatcher.OnDefaultAction != nil {
					e.dispatcher.OnDefaultAction(ev)
				}
			}
			return moejs.Undefined(), nil
		})
	}
}

func boolAccessor(doc *dom.Document, n *dom.Node, key string) (moejs.NativeFunc, moejs.NativeFunc) {
	get := func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		_, ok := n.Attr[key]
		return engine.Bool(ok), nil
	}
	set := func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) > 0 {
			if engine.ToBoolean(args[0]) {
				doc.SetAttribute(n, key, "")
			} else {
				doc.RemoveAttribute(n, key)
			}
		}
		return moejs.Undefined(), nil
	}
	return get, set
}

func formValue(n *dom.Node) string {
	switch n.Tag {
	case "textarea":
		return n.TextContent()
	case "select":
		for _, c := range n.Children {
			if c.Type == dom.ElementNode && c.Tag == "option" {
				if _, sel := c.Attr["selected"]; sel {
					if v, ok := c.Attr["value"]; ok {
						return v
					}
					return c.TextContent()
				}
			}
		}
		return ""
	default:
		return n.AttrValue("value")
	}
}

func setFormValue(doc *dom.Document, n *dom.Node, v string) {
	if n.Tag == "textarea" {
		doc.SetTextContent(n, v)
		return
	}
	doc.SetAttribute(n, "value", v)
}
