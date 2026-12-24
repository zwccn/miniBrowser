// P4 现代 HTML 元素桥接：<details>/<summary>、<dialog>、<template>。
package js

import (
	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
)

const dialogModalAttr = "data-gb-modal"

// buildModernAPI 为特定元素补充 WHATWG HTML 标准属性与方法。
func (e *MoeEngine) buildModernAPI(n *dom.Node, obj *engine.Object) {
	switch n.Tag {
	case "details", "dialog":
		e.defineAccessor(obj, "open",
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				_, open := n.Attr["open"]
				return engine.Bool(open), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				truthy := len(args) > 0 && engine.ToBoolean(args[0])
				e.setOpen(n, truthy)
				return moejs.Undefined(), nil
			})
	case "canvas":
		e.buildCanvasAPI(n, obj)
	case "template":
		// <template>.content 的最小子集：可读写模板内容，内容在主文档中保持 inert。
		content := e.rt.Realm().NewObject()
		e.defineAccessor(content, "innerHTML",
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.String(CleanInnerHTML(n.InnerHTML())), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					if err := e.doc.SetInnerHTML(n, args[0].String()); err != nil {
						return moejs.Undefined(), err
					}
				}
				return moejs.Undefined(), nil
			})
		e.defineValue(obj, "content", engine.ObjectValue(content))
	}

	if n.Tag != "dialog" {
		return
	}
	e.defineMethod(obj, "show", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		e.doc.RemoveAttribute(n, dialogModalAttr)
		e.setOpen(n, true)
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "showModal", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		e.setOpen(n, true)
		e.doc.SetAttribute(n, dialogModalAttr, "")
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "close", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		e.doc.RemoveAttribute(n, dialogModalAttr)
		e.setOpen(n, false)
		if e.dispatcher != nil {
			e.dispatcher.Dispatch(&event.Event{Type: "close", Target: n})
		}
		return moejs.Undefined(), nil
	})
}

func (e *MoeEngine) setOpen(n *dom.Node, open bool) {
	if open {
		e.doc.SetAttribute(n, "open", "")
	} else {
		e.doc.RemoveAttribute(n, "open")
	}
}
