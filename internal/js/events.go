package js

import (
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
)

type jsListener struct {
	fn      *engine.Object
	id      uint64
	capture bool
	once    bool
}

type listenerKey struct {
	node *dom.Node
	typ  string
}

// SetDispatcher 绑定事件分发器，使元素 addEventListener 可以注册监听器。
func (e *MoeEngine) SetDispatcher(d *event.Dispatcher) {
	e.dispatcher = d
	if d != nil {
		d.OnSmoothScroll = e.smoothScroll
	}
}

func (e *MoeEngine) addEventListener(n *dom.Node, typ string, fn moejs.Value, options moejs.Value) {
	if e.dispatcher == nil || n == nil || typ == "" || !engine.IsCallable(fn) {
		return
	}
	obj := fn.AsObject()
	typ = strings.ToLower(typ)
	capture, once := e.parseListenerOptions(options)
	entry := jsListener{fn: obj, capture: capture, once: once}
	entry.id = e.dispatcher.AddListenerEx(n, typ, capture, func(ev *event.Event) {
		if once {
			e.removeEventListener(n, typ, fn, options)
		}
		e.callListener(obj, ev)
	})
	if entry.id == 0 {
		return
	}
	k := listenerKey{node: n, typ: typ}
	e.registrations[k] = append(e.registrations[k], entry)
}

func (e *MoeEngine) removeEventListener(n *dom.Node, typ string, fn moejs.Value, options moejs.Value) {
	if e.dispatcher == nil || n == nil || !fn.IsObject() {
		return
	}
	obj := fn.AsObject()
	typ = strings.ToLower(typ)
	capture, _ := e.parseListenerOptions(options)
	k := listenerKey{node: n, typ: typ}
	var kept []jsListener
	for _, entry := range e.registrations[k] {
		if entry.fn == obj && entry.capture == capture {
			e.dispatcher.RemoveListener(n, typ, entry.id)
		} else {
			kept = append(kept, entry)
		}
	}
	if len(kept) == 0 {
		delete(e.registrations, k)
	} else {
		e.registrations[k] = kept
	}
}

func (e *MoeEngine) parseListenerOptions(v moejs.Value) (capture, once bool) {
	if v.IsBool() {
		return v.AsBool(), false
	}
	if !v.IsObject() {
		return false, false
	}
	r := e.rt.Realm()
	o := v.AsObject()
	capture = objectBool(o, r, "capture")
	once = objectBool(o, r, "once")
	return capture, once
}

func (e *MoeEngine) callListener(fn *engine.Object, ev *event.Event) {
	r := e.rt.Realm()
	obj := r.NewObject()
	e.defineValue(obj, "type", moejs.String(ev.Type))
	e.defineValue(obj, "target", e.valueForNode(ev.Target))
	e.defineValue(obj, "currentTarget", e.valueForNode(ev.CurrentTarget))
	e.defineValue(obj, "clientX", engine.NumberValue(ev.ClientX))
	e.defineValue(obj, "clientY", engine.NumberValue(ev.ClientY))
	e.defineValue(obj, "button", engine.NumberValue(float64(ev.Button)))
	e.defineValue(obj, "key", moejs.String(ev.Key))
	e.defineValue(obj, "code", moejs.String(ev.Code))
	e.defineValue(obj, "ctrlKey", engine.Bool(ev.CtrlKey))
	e.defineValue(obj, "shiftKey", engine.Bool(ev.ShiftKey))
	e.defineValue(obj, "altKey", engine.Bool(ev.AltKey))
	e.defineValue(obj, "metaKey", engine.Bool(ev.MetaKey))
	e.defineValue(obj, "bubbles", engine.Bool(ev.Bubbles))
	e.defineValue(obj, "cancelable", engine.Bool(ev.Cancelable))
	e.defineValue(obj, "deltaX", engine.NumberValue(ev.DeltaX))
	e.defineValue(obj, "deltaY", engine.NumberValue(ev.DeltaY))
	e.defineValue(obj, "defaultPrevented", engine.Bool(ev.DefaultPrevented()))
	e.defineMethod(obj, "preventDefault", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.PreventDefault()
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "stopPropagation", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.StopPropagation()
		return moejs.Undefined(), nil
	})
	thisVal := e.valueForNode(ev.CurrentTarget)
	if _, err := r.Call(engine.ObjectValue(fn), thisVal, []moejs.Value{engine.ObjectValue(obj)}); err != nil {
		e.report(err)
	}
}

// IsInternalAttr 判断属性是否为内核内部状态属性（不对 JS 暴露）。
func IsInternalAttr(key string) bool {
	return strings.HasPrefix(strings.ToLower(key), "data-gb-")
}

// CleanInnerHTML 去掉内部的交互状态属性，避免泄漏到 innerHTML 序列化结果。
func CleanInnerHTML(s string) string {
	for _, attr := range []string{css.HoverAttr, css.ActiveAttr, css.FocusAttr} {
		s = strings.ReplaceAll(s, ` `+attr+`=""`, "")
	}
	return s
}
