package js

import (
	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
)

// installScrollAPI 为元素安装滚动尺寸与几何查询接口。
func (e *MoeEngine) installScrollAPI(n *dom.Node, obj *engine.Object) {
	for _, prop := range []struct {
		name string
		get  func(m event.Metrics) float64
	}{
		{"scrollWidth", func(m event.Metrics) float64 { return m.ContentW }},
		{"scrollHeight", func(m event.Metrics) float64 { return m.ContentH }},
		{"clientWidth", func(m event.Metrics) float64 { return m.ClientW }},
		{"clientHeight", func(m event.Metrics) float64 { return m.ClientH }},
	} {
		p := prop
		e.defineAccessor(obj, p.name,
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				if e.dispatcher != nil {
					if m, ok := e.dispatcher.Metrics(n); ok {
						return engine.NumberValue(p.get(m)), nil
					}
				}
				return engine.NumberValue(0), nil
			},
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.Undefined(), nil
			})
	}

	e.defineMethod(obj, "scrollIntoView", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		if e.dispatcher != nil {
			e.dispatcher.ScrollIntoView(n)
		}
		return moejs.Undefined(), nil
	})

	e.defineMethod(obj, "getBoundingClientRect", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return e.rectValue(n), nil
	})
}

// rectValue 构造 DOMRect 风格对象（已扣除祖先累计滚动偏移）。
func (e *MoeEngine) rectValue(n *dom.Node) moejs.Value {
	r := e.rt.Realm()
	obj := r.NewObject()
	if e.dispatcher == nil {
		return engine.ObjectValue(obj)
	}
	m, ok := e.dispatcher.Metrics(n)
	if !ok {
		return engine.ObjectValue(obj)
	}
	x, y := m.Border.X, m.Border.Y
	if !m.Fixed {
		for p := n.Parent; p != nil; p = p.Parent {
			if pm, ok := e.dispatcher.Metrics(p); ok {
				x -= pm.ScrollX
				y -= pm.ScrollY
			}
		}
	}
	w, h := m.Border.W, m.Border.H
	e.defineValue(obj, "x", engine.NumberValue(x))
	e.defineValue(obj, "y", engine.NumberValue(y))
	e.defineValue(obj, "top", engine.NumberValue(y))
	e.defineValue(obj, "left", engine.NumberValue(x))
	e.defineValue(obj, "width", engine.NumberValue(w))
	e.defineValue(obj, "height", engine.NumberValue(h))
	e.defineValue(obj, "right", engine.NumberValue(x+w))
	e.defineValue(obj, "bottom", engine.NumberValue(y+h))
	return engine.ObjectValue(obj)
}

// installWindowAPI 安装 window 级视口/滚动/动画帧 API 与 location/history 对象。
func (e *MoeEngine) installWindowAPI(win *engine.Object) {
	e.defineAccessor(win, "innerWidth",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			w, _ := e.currentViewport()
			return engine.NumberValue(w), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	e.defineAccessor(win, "innerHeight",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			_, h := e.currentViewport()
			return engine.NumberValue(h), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	e.defineAccessor(win, "devicePixelRatio",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			dpr := e.devicePixelRatio
			if dpr <= 0 {
				dpr = 1
			}
			return engine.NumberValue(dpr), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })

	for _, name := range []string{"scrollX", "pageXOffset"} {
		e.defineAccessor(win, name,
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return engine.NumberValue(e.docScrollX()), nil
			},
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	}
	for _, name := range []string{"scrollY", "pageYOffset"} {
		e.defineAccessor(win, name,
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return engine.NumberValue(e.docScrollY()), nil
			},
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	}

	e.defineMethod(win, "scrollTo", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		e.scrollWindow(args, false)
		return moejs.Undefined(), nil
	})
	e.defineMethod(win, "scroll", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		e.scrollWindow(args, false)
		return moejs.Undefined(), nil
	})
	e.defineMethod(win, "scrollBy", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		e.scrollWindow(args, true)
		return moejs.Undefined(), nil
	})

	rafFn := e.rt.Function("requestAnimationFrame", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 || !engine.IsCallable(args[0]) {
			return engine.NumberValue(0), nil
		}
		fn := args[0].AsObject()
		call := func() {
			if _, err := e.rt.Realm().Call(engine.ObjectValue(fn), engine.ObjectValue(e.windowObj), nil); err != nil {
				e.report(err)
			}
		}
		e.nextRAF++
		id := e.nextRAF
		if e.frameScheduler != nil {
			e.frameScheduler(call)
		} else {
			tid := e.addTimer([]moejs.Value{args[0], engine.NumberValue(16)}, false)
			e.rafTimers[id] = tid
		}
		return engine.NumberValue(float64(id)), nil
	})
	e.defineValue(win, "requestAnimationFrame", rafFn)
	_ = e.rt.SetGlobal("requestAnimationFrame", rafFn)

	cafFn := e.rt.Function("cancelAnimationFrame", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) > 0 && args[0].IsNumber() {
			if tid, ok := e.rafTimers[int(args[0].AsNumber())]; ok {
				e.ClearTimer(tid)
				delete(e.rafTimers, int(args[0].AsNumber()))
			}
		}
		return moejs.Undefined(), nil
	})
	e.defineValue(win, "cancelAnimationFrame", cafFn)
	_ = e.rt.SetGlobal("cancelAnimationFrame", cafFn)

	e.defineMethod(win, "addEventListener", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 && engine.IsCallable(args[1]) {
			e.addWindowListener(args[0].String(), args[1].AsObject())
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(win, "removeEventListener", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 && args[1].IsObject() {
			e.removeWindowListener(args[0].String(), args[1].AsObject())
		}
		return moejs.Undefined(), nil
	})

	e.defineMethod(win, "getComputedStyle", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return e.computedStyleValue(nil), nil
		}
		return e.computedStyleValue(e.nodeFromValue(args[0])), nil
	})
	_ = e.rt.SetGlobal("getComputedStyle", e.rt.Function("getComputedStyle", 1,
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) == 0 {
				return e.computedStyleValue(nil), nil
			}
			return e.computedStyleValue(e.nodeFromValue(args[0])), nil
		}))

	e.installLocation(win)
	e.installHistory(win)
	e.installMatchMedia(win)
}

func (e *MoeEngine) currentViewport() (float64, float64) {
	if e.viewport != nil {
		return e.viewport()
	}
	return 800, 600
}

func (e *MoeEngine) docScrollX() float64 {
	if e.doc != nil && e.doc.Root != nil {
		return e.doc.Root.ScrollX
	}
	return 0
}

func (e *MoeEngine) docScrollY() float64 {
	if e.doc != nil && e.doc.Root != nil {
		return e.doc.Root.ScrollY
	}
	return 0
}

func (e *MoeEngine) scrollWindow(args []moejs.Value, relative bool) {
	if e.dispatcher == nil || e.doc == nil || e.doc.Root == nil {
		return
	}
	var x, y float64
	if len(args) > 0 && args[0].IsObject() {
		r := e.rt.Realm()
		o := args[0].AsObject()
		if v, err := o.Get(r, r.KeyFromGoString("left"), args[0]); err == nil && v.IsNumber() {
			x = v.AsNumber()
		}
		if v, err := o.Get(r, r.KeyFromGoString("top"), args[0]); err == nil && v.IsNumber() {
			y = v.AsNumber()
		}
	} else {
		if len(args) > 0 && args[0].IsNumber() {
			x = args[0].AsNumber()
		}
		if len(args) > 1 && args[1].IsNumber() {
			y = args[1].AsNumber()
		}
	}
	if relative {
		x += e.docScrollX()
		y += e.docScrollY()
	}
	e.dispatcher.ScrollTo(e.doc.Root, x, y)
}

type winListener struct {
	typ string
	fn  *engine.Object
}

func (e *MoeEngine) addWindowListener(typ string, fn *engine.Object) {
	typ = lowerASCII(typ)
	for _, l := range e.winListeners {
		if l.typ == typ && l.fn == fn {
			return
		}
	}
	e.winListeners = append(e.winListeners, winListener{typ: typ, fn: fn})
}

func (e *MoeEngine) removeWindowListener(typ string, fn *engine.Object) {
	typ = lowerASCII(typ)
	var kept []winListener
	for _, l := range e.winListeners {
		if l.typ != typ || l.fn != fn {
			kept = append(kept, l)
		}
	}
	e.winListeners = kept
}

// DispatchWindowEvent 向 window 级监听器派发事件（load/DOMContentLoaded/hashchange/scroll/resize）。
func (e *MoeEngine) DispatchWindowEvent(typ string, ev *event.Event) {
	if ev == nil {
		ev = &event.Event{Type: typ}
	}
	for _, l := range append([]winListener(nil), e.winListeners...) {
		if l.typ == lowerASCII(typ) {
			e.callWindowListener(l.fn, ev)
		}
	}
}

func (e *MoeEngine) callWindowListener(fn *engine.Object, ev *event.Event) {
	r := e.rt.Realm()
	obj := r.NewObject()
	e.defineValue(obj, "type", moejs.String(ev.Type))
	e.defineValue(obj, "target", engine.ObjectValue(e.windowObj))
	e.defineValue(obj, "currentTarget", engine.ObjectValue(e.windowObj))
	e.defineValue(obj, "clientX", engine.NumberValue(ev.ClientX))
	e.defineValue(obj, "clientY", engine.NumberValue(ev.ClientY))
	e.defineValue(obj, "deltaX", engine.NumberValue(ev.DeltaX))
	e.defineValue(obj, "deltaY", engine.NumberValue(ev.DeltaY))
	e.defineValue(obj, "deltaMode", engine.NumberValue(float64(ev.DeltaMode)))
	e.defineValue(obj, "defaultPrevented", engine.Bool(ev.DefaultPrevented()))
	e.defineMethod(obj, "preventDefault", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.PreventDefault()
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "stopPropagation", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.StopPropagation()
		return moejs.Undefined(), nil
	})
	if _, err := r.Call(engine.ObjectValue(fn), engine.ObjectValue(e.windowObj), []moejs.Value{engine.ObjectValue(obj)}); err != nil {
		e.report(err)
	}
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
