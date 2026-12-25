package js

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"github.com/andybalholm/cascadia"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"golang.org/x/net/html"
)

// installDOMAPI 补齐高频 DOM 节点属性与操作（Chrome 109 / DOM Level 4 子集）。
func (e *MoeEngine) installDOMAPI(n *dom.Node, obj *engine.Object) {
	e.defineAccessor(obj, "firstChild",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if len(n.Children) == 0 {
				return moejs.Null(), nil
			}
			return e.valueForNode(n.Children[0]), nil
		}, noopSetter)
	e.defineAccessor(obj, "lastChild",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if len(n.Children) == 0 {
				return moejs.Null(), nil
			}
			return e.valueForNode(n.Children[len(n.Children)-1]), nil
		}, noopSetter)
	e.defineAccessor(obj, "nextSibling",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if n.Parent == nil {
				return moejs.Null(), nil
			}
			for i, c := range n.Parent.Children {
				if c == n && i+1 < len(n.Parent.Children) {
					return e.valueForNode(n.Parent.Children[i+1]), nil
				}
			}
			return moejs.Null(), nil
		}, noopSetter)
	e.defineAccessor(obj, "previousSibling",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if n.Parent == nil {
				return moejs.Null(), nil
			}
			for i, c := range n.Parent.Children {
				if c == n && i > 0 {
					return e.valueForNode(n.Parent.Children[i-1]), nil
				}
			}
			return moejs.Null(), nil
		}, noopSetter)
	e.defineAccessor(obj, "childNodes",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			vals := make([]moejs.Value, 0, len(n.Children))
			for _, c := range n.Children {
				vals = append(vals, e.valueForNode(c))
			}
			return engine.ObjectValue(e.rt.Realm().NewArrayFromSlice(vals)), nil
		}, noopSetter)
	e.defineAccessor(obj, "dataset",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return e.datasetValue(n), nil
		}, noopSetter)
	e.defineAccessor(obj, "offsetWidth",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.dispatcher != nil {
				if m, ok := e.dispatcher.Metrics(n); ok {
					return engine.NumberValue(m.Border.W), nil
				}
			}
			return engine.NumberValue(0), nil
		}, noopSetter)
	e.defineAccessor(obj, "offsetHeight",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.dispatcher != nil {
				if m, ok := e.dispatcher.Metrics(n); ok {
					return engine.NumberValue(m.Border.H), nil
				}
			}
			return engine.NumberValue(0), nil
		}, noopSetter)

	e.defineMethod(obj, "insertBefore", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) < 1 || e.doc == nil {
			return moejs.Null(), nil
		}
		child := e.nodeFromValue(args[0])
		if child == nil {
			return moejs.Null(), nil
		}
		var ref *dom.Node
		if len(args) > 1 && !args[1].IsNull() && !args[1].IsUndefined() {
			ref = e.nodeFromValue(args[1])
			if ref == nil {
				return moejs.Undefined(), nil
			}
		}
		if err := e.doc.InsertBefore(n, child, ref); err != nil {
			return moejs.Null(), nil
		}
		return args[0], nil
	})
	e.defineMethod(obj, "replaceChild", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) < 2 || e.doc == nil {
			return moejs.Null(), nil
		}
		newChild, oldChild := e.nodeFromValue(args[0]), e.nodeFromValue(args[1])
		if newChild == nil || oldChild == nil {
			return moejs.Null(), nil
		}
		if _, err := e.doc.ReplaceChild(n, newChild, oldChild); err != nil {
			return moejs.Null(), nil
		}
		return args[1], nil
	})
	e.defineMethod(obj, "remove", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		if e.doc != nil && n.Parent != nil {
			e.doc.RemoveChild(n.Parent, n)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "cloneNode", 0, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		deep := len(args) > 0 && engine.ToBoolean(args[0])
		return e.valueForNode(e.cloneDomNode(n, deep)), nil
	})
	e.defineMethod(obj, "matches", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 || n.Type != dom.ElementNode || n.HTMLNode() == nil {
			return engine.Bool(false), nil
		}
		sel, err := cascadia.Parse(css.RewriteDynamicPseudo(args[0].String()))
		if err != nil {
			return engine.Bool(false), nil
		}
		return engine.Bool(sel.Match(n.HTMLNode())), nil
	})
	e.defineMethod(obj, "closest", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		sel, err := cascadia.Parse(css.RewriteDynamicPseudo(args[0].String()))
		if err != nil {
			return moejs.Null(), nil
		}
		for cur := n; cur != nil; cur = cur.Parent {
			if cur.Type == dom.ElementNode && cur.HTMLNode() != nil && sel.Match(cur.HTMLNode()) {
				return e.valueForNode(cur), nil
			}
		}
		return moejs.Null(), nil
	})
	e.defineMethod(obj, "querySelector", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 || n.HTMLNode() == nil {
			return moejs.Null(), nil
		}
		sel, err := cascadia.Parse(css.RewriteDynamicPseudo(args[0].String()))
		if err != nil {
			return moejs.Null(), nil
		}
		var found *dom.Node
		walkDom(n, func(c *dom.Node) {
			if found != nil || c == n || c.Type != dom.ElementNode || c.HTMLNode() == nil {
				return
			}
			if sel.Match(c.HTMLNode()) {
				found = c
			}
		})
		return e.valueForNode(found), nil
	})
	e.defineMethod(obj, "querySelectorAll", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 || n.HTMLNode() == nil {
			return engine.ObjectValue(e.rt.Realm().NewArray()), nil
		}
		sel, err := cascadia.Parse(css.RewriteDynamicPseudo(args[0].String()))
		if err != nil {
			return engine.ObjectValue(e.rt.Realm().NewArray()), nil
		}
		var vals []moejs.Value
		walkDom(n, func(c *dom.Node) {
			if c == n || c.Type != dom.ElementNode || c.HTMLNode() == nil {
				return
			}
			if sel.Match(c.HTMLNode()) {
				vals = append(vals, e.valueForNode(c))
			}
		})
		return engine.ObjectValue(e.rt.Realm().NewArrayFromSlice(vals)), nil
	})
	e.defineMethod(obj, "getElementsByTagName", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return engine.ObjectValue(e.rt.Realm().NewArray()), nil
		}
		tag := strings.ToLower(args[0].String())
		var vals []moejs.Value
		walkDom(n, func(c *dom.Node) {
			if c != n && c.Type == dom.ElementNode && (tag == "*" || c.Tag == tag) {
				vals = append(vals, e.valueForNode(c))
			}
		})
		return engine.ObjectValue(e.rt.Realm().NewArrayFromSlice(vals)), nil
	})
	e.defineMethod(obj, "getElementsByClassName", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return engine.ObjectValue(e.rt.Realm().NewArray()), nil
		}
		want := strings.Fields(args[0].String())
		if len(want) == 0 {
			return engine.ObjectValue(e.rt.Realm().NewArray()), nil
		}
		var vals []moejs.Value
		walkDom(n, func(c *dom.Node) {
			if c == n || c.Type != dom.ElementNode || c.HTMLNode() == nil {
				return
			}
			sel, err := cascadia.Parse("." + strings.Join(want, "."))
			if err == nil && sel.Match(c.HTMLNode()) {
				vals = append(vals, e.valueForNode(c))
			}
		})
		return engine.ObjectValue(e.rt.Realm().NewArrayFromSlice(vals)), nil
	})
	e.defineMethod(obj, "dispatchEvent", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		return engine.Bool(e.dispatchJSEvent(n, args)), nil
	})
}

func noopSetter(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
	return moejs.Undefined(), nil
}

// installDocumentAPI 注册 document 级 API（getComputedStyle、事件、visibility 状态）。
func (e *MoeEngine) installDocumentAPI(obj *engine.Object) {
	e.defineMethod(obj, "getComputedStyle", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return e.computedStyleValue(nil), nil
		}
		return e.computedStyleValue(e.nodeFromValue(args[0])), nil
	})

	e.defineMethod(obj, "addEventListener", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 && engine.IsCallable(args[1]) {
			e.docListeners = append(e.docListeners, winListener{typ: lowerASCII(args[0].String()), fn: args[1].AsObject()})
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "removeEventListener", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 && args[1].IsObject() {
			typ := lowerASCII(args[0].String())
			target := args[1].AsObject()
			kept := e.docListeners[:0]
			for _, l := range e.docListeners {
				if l.typ != typ || l.fn != target {
					kept = append(kept, l)
				}
			}
			e.docListeners = kept
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "dispatchEvent", 1, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return engine.Bool(true), nil
	})

	e.defineAccessor(obj, "hidden",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.Bool(e.docHidden), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	e.defineAccessor(obj, "visibilityState",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.docHidden {
				return moejs.String("hidden"), nil
			}
			return moejs.String("visible"), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
}

// DispatchDocumentEvent 向 document 级监听器派发事件（如 visibilitychange）。
func (e *MoeEngine) DispatchDocumentEvent(typ string, ev *event.Event) {
	if ev == nil {
		ev = &event.Event{Type: typ}
	}
	typ = lowerASCII(typ)
	for _, l := range append([]winListener(nil), e.docListeners...) {
		if l.typ == typ {
			e.callDocumentListener(l.fn, ev)
		}
	}
}

func (e *MoeEngine) callDocumentListener(fn *engine.Object, ev *event.Event) {
	r := e.rt.Realm()
	obj := r.NewObject()
	e.defineValue(obj, "type", moejs.String(ev.Type))
	e.defineValue(obj, "target", engine.ObjectValue(e.docObj))
	e.defineValue(obj, "currentTarget", engine.ObjectValue(e.docObj))
	e.defineValue(obj, "bubbles", engine.Bool(ev.Bubbles))
	e.defineValue(obj, "cancelable", engine.Bool(ev.Cancelable))
	e.defineMethod(obj, "preventDefault", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.PreventDefault()
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "stopPropagation", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.StopPropagation()
		return moejs.Undefined(), nil
	})
	if _, err := r.Call(engine.ObjectValue(fn), engine.ObjectValue(e.docObj), []moejs.Value{engine.ObjectValue(obj)}); err != nil {
		e.report(err)
	}
}

func walkDom(n *dom.Node, fn func(*dom.Node)) {
	if n == nil {
		return
	}
	for _, c := range n.Children {
		fn(c)
		walkDom(c, fn)
	}
}

func (e *MoeEngine) cloneDomNode(n *dom.Node, deep bool) *dom.Node {
	if n == nil || e.doc == nil {
		return nil
	}
	var clone *dom.Node
	if n.Type == dom.TextNode {
		clone = e.doc.CreateTextNode(n.Text)
	} else {
		clone = e.doc.CreateElement(n.Tag)
		keys := make([]string, 0, len(n.Attr))
		for k := range n.Attr {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			clone.Attr[k] = n.Attr[k]
			if clone.HTMLNode() != nil {
				clone.HTMLNode().Attr = append(clone.HTMLNode().Attr, html.Attribute{Key: k, Val: n.Attr[k]})
			}
		}
	}
	if deep {
		for _, c := range n.Children {
			cc := e.cloneDomNode(c, true)
			if cc != nil {
				_ = e.doc.AppendChild(clone, cc)
			}
		}
	}
	return clone
}

// SetStyleProvider 注入当前帧的 ComputedStyle 查询回调，供 getComputedStyle 使用。
func (e *MoeEngine) SetStyleProvider(fn func(*dom.Node) (css.ComputedStyle, bool)) {
	e.styleProvider = fn
}

func (e *MoeEngine) computedStyleValue(n *dom.Node) moejs.Value {
	r := e.rt.Realm()
	obj := r.NewObject()
	st := css.DefaultStyle()
	if e.styleProvider != nil {
		if got, ok := e.styleProvider(n); ok {
			st = got
		}
	}
	ctx := css.ResolveCtx{FontSize: st.FontSize, RootFontSize: 16,
		LineHeight: st.FontSize * st.LineHeight, RootLineHeight: 16 * 1.2,
		ViewportW: 800, ViewportH: 600, ContainingW: 800, ContainingH: 600}
	lenStr := func(l css.Length) string {
		if l.IsAuto() {
			return "auto"
		}
		return fmt.Sprintf("%gpx", l.Resolve(ctx))
	}
	spacingStr := func(l css.Length) string {
		if l.IsAuto() {
			return "normal"
		}
		return lenStr(l)
	}
	props := map[string]string{
		"color":              colorStr(st.Color),
		"background-color":   colorStr(st.BackgroundColor),
		"background-image":   backgroundImageStr(st.BackgroundImage),
		"font-size":          fmt.Sprintf("%gpx", st.FontSize),
		"font-weight":        fmt.Sprintf("%d", st.FontWeight),
		"font-style":         st.FontStyle,
		"font-family":        st.FontFamily,
		"display":            st.Display,
		"visibility":         st.Visibility,
		"opacity":            fmt.Sprintf("%g", st.Opacity),
		"width":              lenStr(st.Width),
		"height":             lenStr(st.Height),
		"min-width":          lenStr(st.MinWidth),
		"max-width":          lenStr(st.MaxWidth),
		"min-height":         lenStr(st.MinHeight),
		"max-height":         lenStr(st.MaxHeight),
		"margin-top":         lenStr(st.Margin.Top),
		"margin-right":       lenStr(st.Margin.Right),
		"margin-bottom":      lenStr(st.Margin.Bottom),
		"margin-left":        lenStr(st.Margin.Left),
		"padding-top":        lenStr(st.Padding.Top),
		"padding-right":      lenStr(st.Padding.Right),
		"padding-bottom":     lenStr(st.Padding.Bottom),
		"padding-left":       lenStr(st.Padding.Left),
		"border-width":       fmt.Sprintf("%gpx", st.BorderWidth),
		"border-style":       st.BorderStyle,
		"border-color":       colorStr(st.BorderColor),
		"border-radius":      fmt.Sprintf("%gpx", st.BorderRadius),
		"line-height":        fmt.Sprintf("%g", st.LineHeight),
		"text-align":         st.TextAlign,
		"text-decoration":    st.TextDecoration,
		"text-indent":        lenStr(st.TextIndent),
		"letter-spacing":     spacingStr(st.LetterSpacing),
		"word-spacing":       spacingStr(st.WordSpacing),
		"text-overflow":      st.TextOverflow,
		"white-space":        st.WhiteSpace,
		"vertical-align":     st.VerticalAlign,
		"position":           st.Position,
		"top":                lenStr(st.Top),
		"right":              lenStr(st.Right),
		"bottom":             lenStr(st.Bottom),
		"left":               lenStr(st.Left),
		"z-index":            fmt.Sprintf("%d", st.ZIndex),
		"float":              st.Float,
		"clear":              st.Clear,
		"overflow":           st.Overflow,
		"flex-direction":     st.FlexDirection,
		"justify-content":    st.JustifyContent,
		"align-items":        st.AlignItems,
		"cursor":             st.Cursor,
		"box-shadow":         shadowStr(st.Shadows),
		"text-shadow":        shadowStr(st.TextShadows),
		"outline-width":      fmt.Sprintf("%gpx", st.OutlineWidth),
		"aspect-ratio":       fmt.Sprintf("%g", st.AspectRatio),
		"text-transform":     st.TextTransform,
		"word-break":         st.WordBreak,
		// P7-C 逻辑属性别名（水平书写模式）
		"inline-size":            lenStr(st.Width),
		"block-size":             lenStr(st.Height),
		"min-inline-size":        lenStr(st.MinWidth),
		"min-block-size":         lenStr(st.MinHeight),
		"max-inline-size":        lenStr(st.MaxWidth),
		"max-block-size":         lenStr(st.MaxHeight),
		"margin-inline-start":    lenStr(st.Margin.Left),
		"margin-inline-end":      lenStr(st.Margin.Right),
		"margin-block-start":     lenStr(st.Margin.Top),
		"margin-block-end":       lenStr(st.Margin.Bottom),
		"padding-inline-start":   lenStr(st.Padding.Left),
		"padding-inline-end":     lenStr(st.Padding.Right),
		"padding-block-start":    lenStr(st.Padding.Top),
		"padding-block-end":      lenStr(st.Padding.Bottom),
		"inset-inline-start":     lenStr(st.Left),
		"inset-inline-end":       lenStr(st.Right),
		"inset-block-start":      lenStr(st.Top),
		"inset-block-end":        lenStr(st.Bottom),
	}
	for k, v := range props {
		e.defineValue(obj, k, moejs.String(v))
		camel := cssCamel(k)
		if camel != k {
			e.defineValue(obj, camel, moejs.String(v))
		}
	}
	e.defineMethod(obj, "getPropertyValue", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.String(""), nil
		}
		key := strings.ToLower(strings.TrimSpace(args[0].String()))
		if strings.HasPrefix(key, "--") {
			if st.CustomProps != nil {
				if v, ok := st.CustomProps[key]; ok {
					return moejs.String(v), nil
				}
			}
			return moejs.String(""), nil
		}
		if v, ok := props[key]; ok {
			return moejs.String(v), nil
		}
		return moejs.String(""), nil
	})
	return engine.ObjectValue(obj)
}

func colorStr(c css.Color) string {
	return fmt.Sprintf("rgba(%d, %d, %d, %g)", int(c.R*255+0.5), int(c.G*255+0.5), int(c.B*255+0.5), c.A)
}

func backgroundImageStr(img css.BackgroundImage) string {
	switch img.Kind {
	case "url":
		return fmt.Sprintf("url(%q)", img.URL)
	case "linear-gradient":
		if img.Gradient == nil {
			return "none"
		}
		var stops []string
		for _, s := range img.Gradient.Stops {
			stops = append(stops, fmt.Sprintf("%s %g%%", colorStr(s.Color), s.Offset*100))
		}
		return fmt.Sprintf("linear-gradient(%gdeg, %s)", img.Gradient.Angle, strings.Join(stops, ", "))
	default:
		return "none"
	}
}

func shadowStr(sh []css.Shadow) string {
	if len(sh) == 0 {
		return "none"
	}
	var parts []string
	for _, s := range sh {
		parts = append(parts, fmt.Sprintf("%gpx %gpx %gpx %s", s.OffsetX, s.OffsetY, s.Blur, colorStr(s.Color)))
	}
	return strings.Join(parts, ", ")
}

func cssCamel(prop string) string {
	var b strings.Builder
	upper := false
	for _, r := range prop {
		if r == '-' {
			upper = true
			continue
		}
		if upper {
			b.WriteRune(unicode.ToUpper(r))
			upper = false
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// installEventConstructor 注册 window.Event 与全局 Event 构造函数。
func (e *MoeEngine) installEventConstructor(win *engine.Object) {
	r := e.rt.Realm()
	ctor := r.NewNativeConstructor(r.InternGoString("Event"), 2, nil,
		func(_ *engine.Realm, args []moejs.Value, _ *engine.Object) (moejs.Value, error) {
			return e.constructJSEvent(args), nil
		})
	e.defineValue(win, "Event", engine.ObjectValue(ctor))
	_ = e.rt.SetGlobal("Event", engine.ObjectValue(ctor))
}

func (e *MoeEngine) constructJSEvent(args []moejs.Value) moejs.Value {
	r := e.rt.Realm()
	obj := r.NewObject()
	typ := ""
	if len(args) > 0 && !args[0].IsUndefined() {
		typ = args[0].String()
	}
	bubbles, cancelable := false, false
	if len(args) > 1 && args[1].IsObject() {
		o := args[1].AsObject()
		bubbles = objectBool(o, r, "bubbles")
		cancelable = objectBool(o, r, "cancelable")
	}
	ev := &event.Event{Type: typ, Bubbles: bubbles, Cancelable: cancelable}
	e.defineValue(obj, "type", moejs.String(typ))
	e.defineValue(obj, "bubbles", engine.Bool(bubbles))
	e.defineValue(obj, "cancelable", engine.Bool(cancelable))
	e.defineValue(obj, "defaultPrevented", engine.Bool(false))
	e.defineValue(obj, "target", moejs.Null())
	e.defineValue(obj, "currentTarget", moejs.Null())
	e.defineMethod(obj, "preventDefault", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.PreventDefault()
		e.defineValue(obj, "defaultPrevented", engine.Bool(true))
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "stopPropagation", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		ev.StopPropagation()
		return moejs.Undefined(), nil
	})
	if e.customEvents == nil {
		e.customEvents = make(map[*engine.Object]*event.Event)
	}
	e.customEvents[obj] = ev
	return engine.ObjectValue(obj)
}

func objectBool(o *engine.Object, r *engine.Realm, key string) bool {
	v, err := o.Get(r, r.KeyFromGoString(key), engine.ObjectValue(o))
	if err != nil || !v.IsBool() {
		return false
	}
	return v.AsBool()
}

// dispatchJSEvent 支持 dispatchEvent(new Event('foo', {...})) 与自定义事件对象。
func (e *MoeEngine) dispatchJSEvent(n *dom.Node, args []moejs.Value) bool {
	if e.dispatcher == nil || n == nil || len(args) == 0 || !args[0].IsObject() {
		return true
	}
	obj := args[0].AsObject()
	r := e.rt.Realm()
	var ev *event.Event
	if custom, ok := e.customEvents[obj]; ok && custom != nil {
		copyEv := *custom
		copyEv.Target = n
		ev = &copyEv
	} else {
		typVal, err := obj.Get(r, r.KeyFromGoString("type"), engine.ObjectValue(obj))
		if err != nil || typVal.IsUndefined() || typVal.IsNull() {
			return true
		}
		ev = &event.Event{Type: typVal.String(), Target: n, Bubbles: true, Cancelable: true}
	}
	ok := e.dispatcher.DispatchEvent(ev)
	e.defineValue(obj, "defaultPrevented", engine.Bool(ev.DefaultPrevented()))
	e.defineValue(obj, "target", e.valueForNode(ev.Target))
	return ok
}
