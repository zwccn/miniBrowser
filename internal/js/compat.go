// P7-D 兼容性补强：CSSStyleDeclaration 方法、Range 几何、performance、document.fonts。
package js

import (
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	xhtml "golang.org/x/net/html"
)

// DocWriteItem 是 document.write 注入的一条可执行资源或样式。
type DocWriteItem struct {
	Kind string // "script" 或 "style"
	Src  string // 外链地址；非空时由宿主加载
	Code string // 内联脚本文本或内联样式文本
}

// SetDocumentWrite 注入 document.write 资源加载回调。
func (e *MoeEngine) SetDocumentWrite(fn func([]DocWriteItem)) { e.docWriter = fn }

// installDocumentWrite 注册 document.write / writeln：同步解析注入的 script/link/style 并交宿主执行。
func (e *MoeEngine) installDocumentWrite(docObj *engine.Object) {
	write := func(newline bool) moejs.NativeFunc {
		return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			var sb strings.Builder
			for _, a := range args {
				sb.WriteString(a.String())
			}
			if newline {
				sb.WriteByte('\n')
			}
			if e.docWriter != nil {
				if items := parseDocWriteHTML(sb.String()); len(items) > 0 {
					e.docWriter(items)
				}
			}
			return moejs.Undefined(), nil
		}
	}
	e.defineMethod(docObj, "write", 0, write(false))
	e.defineMethod(docObj, "writeln", 0, write(true))
}

func parseDocWriteHTML(s string) []DocWriteItem {
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), &xhtml.Node{
		Type: xhtml.ElementNode, Data: "body",
	})
	if err != nil {
		return nil
	}
	var items []DocWriteItem
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode {
			switch strings.ToLower(n.Data) {
			case "script":
				if src := attrOf(n, "src"); src != "" {
					items = append(items, DocWriteItem{Kind: "script", Src: src})
				} else {
					items = append(items, DocWriteItem{Kind: "script", Code: textOf(n)})
				}
				return
			case "link":
				rel := strings.ToLower(attrOf(n, "rel"))
				if href := attrOf(n, "href"); strings.Contains(rel, "stylesheet") && href != "" {
					items = append(items, DocWriteItem{Kind: "style", Src: href})
				}
				return
			case "style":
				items = append(items, DocWriteItem{Kind: "style", Code: textOf(n)})
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return items
}

func attrOf(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func textOf(n *xhtml.Node) string {
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.TextNode {
			sb.WriteString(c.Data)
		}
	}
	return sb.String()
}

// epoch 是 performance.now() 的时间原点（进程启动时刻）。
var epoch = time.Now()

// installStyleMethods 给 element.style 代理补上标准 CSSStyleDeclaration 方法。
func (e *MoeEngine) installStyleMethods(obj *engine.Object, el *dom.Node) {
	e.defineMethod(obj, "setProperty", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 && e.doc != nil {
			name := strings.TrimSpace(args[0].String())
			val := strings.TrimSpace(args[1].String())
			if name != "" {
				setStyleProp(e.doc, el, name, val)
			}
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "getPropertyValue", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.String(""), nil
		}
		return moejs.String(getStyleProp(el, strings.TrimSpace(args[0].String()))), nil
	})
	e.defineMethod(obj, "removeProperty", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 || e.doc == nil {
			return moejs.String(""), nil
		}
		key := cssPropName(strings.TrimSpace(args[0].String()))
		decls := css.ParseDeclarations(el.AttrValue("style"))
		kept := decls[:0]
		removed := ""
		for _, d := range decls {
			if d.Property == key {
				removed = d.Value
				continue
			}
			kept = append(kept, d)
		}
		parts := make([]string, 0, len(kept))
		for _, d := range kept {
			parts = append(parts, d.Property+": "+d.Value)
		}
		e.doc.SetAttribute(el, "style", strings.Join(parts, "; "))
		return moejs.String(removed), nil
	})
	e.defineAccessor(obj, "cssText",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(el.AttrValue("style")), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 && e.doc != nil {
				e.doc.SetAttribute(el, "style", args[0].String())
			}
			return moejs.Undefined(), nil
		})
}

// installPerformanceAPI 注册 window.performance 与全局 performance（now/timeOrigin）。
func (e *MoeEngine) installPerformanceAPI(win *engine.Object) {
	obj := e.rt.Realm().NewObject()
	e.defineMethod(obj, "now", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return engine.NumberValue(float64(time.Since(epoch).Microseconds()) / 1000), nil
	})
	e.defineValue(obj, "timeOrigin", engine.NumberValue(float64(epoch.UnixMilli())))
	e.defineValue(win, "performance", engine.ObjectValue(obj))
	_ = e.rt.SetGlobal("performance", engine.ObjectValue(obj))
}

// installFontsAPI 注册 document.fonts（FontFaceSet 最小子集：ready/check/load）。
// 页面字体在导航阶段已同步加载完成，故 ready 直接返回已兑现的 Promise。
func (e *MoeEngine) installFontsAPI(docObj *engine.Object) {
	obj := e.rt.Realm().NewObject()
	e.defineAccessor(obj, "ready",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			prom, resolve, _ := e.rt.NewPromise()
			_ = resolve(engine.ObjectValue(obj))
			return prom, nil
		}, noopSetter)
	e.defineValue(obj, "status", moejs.String("loaded"))
	e.defineValue(obj, "size", engine.NumberValue(0))
	e.defineMethod(obj, "check", 1, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return engine.Bool(true), nil
	})
	e.defineMethod(obj, "load", 1, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		prom, resolve, _ := e.rt.NewPromise()
		_ = resolve(engine.ObjectValue(e.rt.Realm().NewArray()))
		return prom, nil
	})
	e.defineMethod(obj, "add", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) > 0 {
			return args[0], nil
		}
		return moejs.Undefined(), nil
	})
	e.defineValue(docObj, "fonts", engine.ObjectValue(obj))
}

// jsRange 是 document.createRange() 返回的 Range 最小实现，
// 支持同文本节点内 offset 范围的 getBoundingClientRect / getClientRects。
type jsRange struct {
	startNode *dom.Node
	startOff  int
	endNode   *dom.Node
	endOff    int
}

func (e *MoeEngine) installRangeAPI(docObj *engine.Object) {
	e.defineMethod(docObj, "createRange", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return engine.ObjectValue(e.buildRange(&jsRange{})), nil
	})
}

func (e *MoeEngine) buildRange(r *jsRange) *engine.Object {
	obj := e.rt.Realm().NewObject()
	e.defineAccessor(obj, "startContainer",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return e.valueForNode(r.startNode), nil
		}, noopSetter)
	e.defineAccessor(obj, "startOffset",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(float64(r.startOff)), nil
		}, noopSetter)
	e.defineAccessor(obj, "endContainer",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return e.valueForNode(r.endNode), nil
		}, noopSetter)
	e.defineAccessor(obj, "endOffset",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(float64(r.endOff)), nil
		}, noopSetter)
	e.defineAccessor(obj, "collapsed",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.Bool(r.startNode == r.endNode && r.startOff == r.endOff), nil
		}, noopSetter)

	e.defineMethod(obj, "setStart", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 {
			r.startNode = e.nodeFromValue(args[0])
			r.startOff = clampOffset(int(args[1].AsNumber()), r.startNode)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "setEnd", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 {
			r.endNode = e.nodeFromValue(args[0])
			r.endOff = clampOffset(int(args[1].AsNumber()), r.endNode)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "selectNodeContents", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 1 {
			n := e.nodeFromValue(args[0])
			r.startNode, r.endNode = n, n
			if n != nil {
				c := len(n.Children)
				if n.Type == dom.TextNode {
					c = len([]rune(n.Text))
				}
				r.startOff, r.endOff = 0, c
			}
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "selectNode", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 1 {
			n := e.nodeFromValue(args[0])
			if n != nil && n.Parent != nil {
				p := n.Parent
				idx := 0
				for i, c := range p.Children {
					if c == n {
						idx = i
						break
					}
				}
				r.startNode, r.startOff = p, idx
				r.endNode, r.endOff = p, idx+1
			}
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "collapse", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		toStart := len(args) > 0 && engine.ToBoolean(args[0])
		if toStart {
			r.endNode, r.endOff = r.startNode, r.startOff
		} else {
			r.startNode, r.startOff = r.endNode, r.endOff
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "detach", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "getClientRects", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		rect := e.rangeRect(r)
		return engine.ObjectValue(e.rt.Realm().NewArrayFromSlice([]moejs.Value{rect})), nil
	})
	e.defineMethod(obj, "getBoundingClientRect", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return e.rangeRect(r), nil
	})
	return obj
}

func clampOffset(off int, n *dom.Node) int {
	if off < 0 {
		return 0
	}
	if n == nil {
		return off
	}
	max := len(n.Children)
	if n.Type == dom.TextNode {
		max = len([]rune(n.Text))
	}
	if off > max {
		return max
	}
	return off
}

// rangeRect 估算 Range 的视口矩形：以文本节点父元素 border box 为基准，
// 结合当前字体度量累加前缀/选中子串宽度，供逐字歌词扫染定位使用。
func (e *MoeEngine) rangeRect(r *jsRange) moejs.Value {
	rr := e.rt.Realm()
	obj := rr.NewObject()
	n := r.startNode
	if n == nil || e.dispatcher == nil {
		return engine.ObjectValue(obj)
	}
	host := n
	if n.Type == dom.TextNode {
		host = n.Parent
	}
	if host == nil {
		return engine.ObjectValue(obj)
	}
	m, ok := e.dispatcher.Metrics(host)
	if !ok {
		return engine.ObjectValue(obj)
	}
	x, y := m.Border.X, m.Border.Y
	if !m.Fixed {
		for p := host.Parent; p != nil; p = p.Parent {
			if pm, ok := e.dispatcher.Metrics(p); ok {
				x -= pm.ScrollX
				y -= pm.ScrollY
			}
		}
	}
	fontSize, fontWeight := 16.0, 400
	if e.styleProvider != nil {
		if st, ok := e.styleProvider(host); ok {
			if st.FontSize > 0 {
				fontSize = st.FontSize
			}
			if st.FontWeight > 0 {
				fontWeight = st.FontWeight
			}
		}
	}
	measure := func(s string) float64 {
		if s == "" || e.textMeasurer == nil {
			return float64(len([]rune(s))) * fontSize
		}
		return e.textMeasurer(s, fontSize, fontWeight)
	}
	var w float64
	if n.Type == dom.TextNode && r.startNode == r.endNode {
		runes := []rune(n.Text)
		a, b := clampOffset(r.startOff, n), clampOffset(r.endOff, n)
		if a > b {
			a, b = b, a
		}
		if a > 0 {
			x += measure(string(runes[:a]))
		}
		w = measure(string(runes[a:b]))
	} else {
		w = 0
	}
	h := fontSize * 1.2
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

// SetTextMeasurer 注入文本宽度度量回调（供 Range 几何使用）。
func (e *MoeEngine) SetTextMeasurer(fn func(s string, fontSize float64, fontWeight int) float64) {
	e.textMeasurer = fn
}
