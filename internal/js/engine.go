// Package js 提供 JS 引擎抽象与 moejs 实现，桥接 DOM API。
// 通过 Engine 接口与内核解耦，后续可替换为其他纯 Go JS 引擎。
package js

import (
	"image"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
)

// Engine 是 JS 引擎的抽象接口。
type Engine interface {
	// Exec 执行一段经典脚本，返回完成值字符串。
	Exec(source string) (string, error)
	// SetOnScriptError 设置脚本异常回调。
	SetOnScriptError(fn func(error))
}

// MoeEngine 基于纯 Go 的 moejs 实现 JS 执行与 DOM 桥接。
type MoeEngine struct {
	doc       *dom.Document
	rt        *moejs.Runtime
	onError       func(error)
	nodeToObj     map[*dom.Node]*engine.Object
	objToNode     map[*engine.Object]*dom.Node
	dispatcher    *event.Dispatcher
	registrations map[listenerKey][]jsListener
	timers         []*timer
	nextTimerID    int
	clock          func() time.Time
	canvasContexts   map[*dom.Node]*engine.Object
	ImageResolver    func(src string) image.Image            // 供 Canvas 2D drawImage 加载 <img> 位图
	CanvasRasterizer func(*canvas.Surface) image.Image       // 供 getImageData / toDataURL 光栅化命令序列
	Fetcher          FetchFunc                               // 供 fetch / XMLHttpRequest 发起资源请求

	windowObj      *engine.Object
	docObj         *engine.Object
	winListeners   []winListener
	docListeners   []winListener     // document 级事件监听器（如 visibilitychange）
	docHidden      bool              // document.hidden 状态，默认可见
	devicePixelRatio float64         // window.devicePixelRatio，默认 1
	mediaLists     []*mediaQueryList // matchMedia 返回的 MediaQueryList，用于视口变化时派发 change
	locationURL    string
	viewport       func() (float64, float64)
	mediaEnv       func() css.MediaEnv // 供 matchMedia 求值的媒体环境（含 DarkMode/ReducedMotion）
	navigate       func(href string)
	historyControl func(op, url string, arg int) int
	frameScheduler func(func())
	nextRAF        int
	rafTimers      map[int]int

	styleProvider       func(*dom.Node) (css.ComputedStyle, bool)
	textMeasurer        func(s string, fontSize float64, fontWeight int) float64 // 供 Range 几何使用
	docWriter           func([]DocWriteItem)                                    // document.write 资源回调
	datasetObjs         map[*dom.Node]*engine.Object
	datasetProxyFactory moejs.Value // DOMStringMap Proxy 工厂
	customEvents  map[*engine.Object]*event.Event

	Store     StorageBackend    // 可选：localStorage / cookie 持久化后端
	CookieJar http.CookieJar    // 可选：与 HTTP 加载器共享的 Cookie 存储
	cookies   map[string]cookieEntry // document.cookie 内存表（未设 CookieJar 时使用）

	observers  []*observerState   // P7-B：Mutation / Resize / Intersection Observer
	smoothJobs []*smoothScrollJob // P7-B：scroll-behavior: smooth 插值任务

	moduleLoader  func(ref string) (string, error) // P7-B：ES Module 源码加载
	moduleEntries map[string]moduleEntry           // 虚拟 specifier -> 入口模块源码
	moduleCache   map[string]*moejs.Module         // 绝对 URL -> 已编译模块
	moduleByPtr   map[*moejs.Module]string         // 已编译模块 -> 绝对 URL
	importMap     importMap                        // <script type="importmap">
}

// NewMoeEngine 创建引擎并注入 document / window / console 全局对象。
func NewMoeEngine(doc *dom.Document) *MoeEngine {
	e := &MoeEngine{
		doc:           doc,
		nodeToObj:     make(map[*dom.Node]*engine.Object),
		objToNode:     make(map[*engine.Object]*dom.Node),
		registrations: make(map[listenerKey][]jsListener),
		rafTimers:     make(map[int]int),
		moduleEntries: make(map[string]moduleEntry),
		moduleCache:   make(map[string]*moejs.Module),
		moduleByPtr:   make(map[*moejs.Module]string),
	}
	e.rt = moejs.NewRuntime(moejs.Options{Importer: e.newModuleImporter()})
	docObj := e.buildDocument()
	e.docObj = docObj
	e.installDocumentAPI(docObj)
	e.installFontsAPI(docObj)
	e.installRangeAPI(docObj)
	e.installDocumentWrite(docObj)
	_ = e.rt.SetGlobal("document", docObj)
	_ = e.rt.SetGlobal("console", e.buildConsole())
	// window 指向全局对象本身，使 window.foo = x 与裸标识符 foo 互通（浏览器语义）。
	winObj := e.rt.Realm().Global
	e.defineValue(winObj, "document", engine.ObjectValue(docObj))
	e.defineValue(winObj, "console", engine.ObjectValue(e.buildConsole()))
	_ = e.rt.SetGlobal("window", engine.ObjectValue(winObj))
	e.windowObj = winObj
	e.installPerformanceAPI(winObj)
	e.installWindowTimers(winObj)
	e.installWindowAPI(winObj)
	e.installEventConstructor(winObj)
	e.installStorageAPI(winObj, docObj)
	e.installObservers(winObj)
	e.installFetchAPI(winObj)
	e.installDatasetProxy()
	return e
}

// SetViewport 设置视口尺寸查询回调（供 window.innerWidth/innerHeight）。
func (e *MoeEngine) SetViewport(fn func() (float64, float64)) { e.viewport = fn }

// SetMediaEnv 设置媒体环境查询回调（供 window.matchMedia 求值）。
func (e *MoeEngine) SetMediaEnv(fn func() css.MediaEnv) { e.mediaEnv = fn }

// SetDocumentHidden 设置 document.hidden 状态并派发 visibilitychange 事件。
func (e *MoeEngine) SetDocumentHidden(hidden bool) {
	if e.docHidden == hidden {
		return
	}
	e.docHidden = hidden
	e.DispatchDocumentEvent("visibilitychange", nil)
}

// SetNavigator 设置页面导航与历史控制回调。
func (e *MoeEngine) SetNavigator(nav func(href string), history func(op, url string, arg int) int) {
	e.navigate = nav
	e.historyControl = history
}

// SetFrameScheduler 设置 requestAnimationFrame 调度回调。
func (e *MoeEngine) SetFrameScheduler(fn func(func())) { e.frameScheduler = fn }

// SetLocation 更新当前页面的基准 URL（供 location 对象解析）。
func (e *MoeEngine) SetLocation(ref string) {
	e.locationURL = ref
}

// SetOnScriptError 设置异常回调。
func (e *MoeEngine) SetOnScriptError(fn func(error)) { e.onError = fn }

// Exec 编译并执行经典脚本。
func (e *MoeEngine) Exec(source string) (string, error) {
	return e.ExecNamed("inline.js", source)
}

// ExecNamed 以指定文件名编译并执行经典脚本（用于外链脚本的错误定位）。
func (e *MoeEngine) ExecNamed(name, source string) (string, error) {
	if name == "" {
		name = "inline.js"
	}
	script, err := moejs.CompileScript(name, source)
	if err != nil {
		e.report(err)
		return "", err
	}
	res, err := e.rt.RunScript(script)
	if err != nil {
		e.report(err)
		return "", err
	}
	e.FlushObservers()
	return res.String(), nil
}

func (e *MoeEngine) report(err error) {
	if e.onError != nil {
		e.onError(err)
	}
}

func (e *MoeEngine) defineAccessor(obj *engine.Object, name string, getter, setter moejs.NativeFunc) {
	r := e.rt.Realm()
	g := e.rt.Function("get "+name, 0, getter).AsObject()
	s := e.rt.Function("set "+name, 1, setter).AsObject()
	_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString(name), engine.AccessorDescriptor(g, s, 0))
}

func (e *MoeEngine) defineMethod(obj *engine.Object, name string, arity int, fn moejs.NativeFunc) {
	r := e.rt.Realm()
	f := e.rt.Function(name, arity, fn).AsObject()
	_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString(name), engine.DataDescriptor(engine.ObjectValue(f), 0))
}

func (e *MoeEngine) defineValue(obj *engine.Object, name string, val moejs.Value) {
	r := e.rt.Realm()
	_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString(name), engine.DataDescriptor(val, 0))
}

func (e *MoeEngine) buildConsole() *engine.Object {
	obj := e.rt.Realm().NewObject()
	e.defineMethod(obj, "log", 0, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		parts := make([]string, 0, len(args))
		for _, a := range args {
			parts = append(parts, a.String())
		}
		log.Print(strings.Join(parts, " "))
		return moejs.Undefined(), nil
	})
	return obj
}

// buildDocument 构造 document 全局对象。
func (e *MoeEngine) buildDocument() *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()

	e.defineAccessor(obj, "title",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.String(e.doc.Title()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				e.doc.SetTitle(args[0].String())
			}
			return moejs.Undefined(), nil
		})

	e.defineMethod(obj, "getElementById", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		return e.valueForNode(e.doc.FindByID(args[0].String())), nil
	})

	e.defineMethod(obj, "querySelector", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		return e.valueForNode(e.doc.QuerySelector(args[0].String())), nil
	})

	e.defineMethod(obj, "querySelectorAll", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return engine.ObjectValue(r.NewArray()), nil
		}
		nodes := e.doc.QuerySelectorAll(args[0].String())
		vals := make([]moejs.Value, 0, len(nodes))
		for _, n := range nodes {
			vals = append(vals, e.valueForNode(n))
		}
		return engine.ObjectValue(r.NewArrayFromSlice(vals)), nil
	})

	e.defineMethod(obj, "createElement", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		return e.valueForNode(e.doc.CreateElement(args[0].String())), nil
	})

	e.defineMethod(obj, "createTextNode", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		return e.valueForNode(e.doc.CreateTextNode(args[0].String())), nil
	})

	for _, field := range []struct {
		name string
		get  func() *dom.Node
	}{
		{"body", e.doc.Body},
		{"head", e.doc.Head},
		{"documentElement", func() *dom.Node { return e.doc.Root }},
		{"scrollingElement", func() *dom.Node { return e.doc.Root }},
	} {
		f := field
		e.defineAccessor(obj, f.name,
			func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
				return e.valueForNode(f.get()), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
				return moejs.Undefined(), nil
			})
	}
	return obj
}

// valueForNode 返回节点对应的 JS 代理对象（带身份缓存）。
func (e *MoeEngine) valueForNode(n *dom.Node) moejs.Value {
	if n == nil {
		return moejs.Null()
	}
	if obj, ok := e.nodeToObj[n]; ok {
		return engine.ObjectValue(obj)
	}
	return engine.ObjectValue(e.buildNode(n))
}

func (e *MoeEngine) nodeFromValue(v moejs.Value) *dom.Node {
	if !v.IsObject() {
		return nil
	}
	return e.objToNode[v.AsObject()]
}

func (e *MoeEngine) buildNode(n *dom.Node) *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()
	e.nodeToObj[n] = obj
	e.objToNode[obj] = n

	e.defineAccessor(obj, "textContent",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.String(n.TextContent()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				if n.Type == dom.ElementNode {
					e.doc.SetTextContent(n, args[0].String())
				} else {
					n.Text = args[0].String()
					e.doc.MarkDirtyAt(n)
				}
			}
			return moejs.Undefined(), nil
		})

	e.defineAccessor(obj, "parentNode",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return e.valueForNode(n.Parent), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		})

	e.defineValue(obj, "nodeType", moejs.String(func() string {
		if n.Type == dom.TextNode {
			return "3"
		}
		return "1"
	}()))

	if n.Type == dom.TextNode {
		e.defineAccessor(obj, "nodeValue",
			func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
				return moejs.String(n.Text), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					n.Text = args[0].String()
					e.doc.MarkDirtyAt(n)
				}
				return moejs.Undefined(), nil
			})
		return obj
	}

	// 元素专有 API
	e.defineAccessor(obj, "tagName",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.String(n.TagName()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		})

	e.defineAccessor(obj, "id",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.String(n.ID()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				e.doc.SetAttribute(n, "id", args[0].String())
			}
			return moejs.Undefined(), nil
		})

	e.defineAccessor(obj, "className",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.String(n.AttrValue("class")), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				e.doc.SetAttribute(n, "class", args[0].String())
			}
			return moejs.Undefined(), nil
		})

	e.defineAccessor(obj, "innerHTML",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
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

	e.defineMethod(obj, "setAttribute", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 && !IsInternalAttr(args[0].String()) {
			key := args[0].String()
			e.doc.SetAttribute(n, key, args[1].String())
			e.SyncDataset(n, strings.ToLower(key))
			e.syncValidity()
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "addEventListener", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 {
			var opts moejs.Value
			if len(args) > 2 {
				opts = args[2]
			}
			e.addEventListener(n, args[0].String(), args[1], opts)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "removeEventListener", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 {
			var opts moejs.Value
			if len(args) > 2 {
				opts = args[2]
			}
			e.removeEventListener(n, args[0].String(), args[1], opts)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "getAttribute", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		key := strings.ToLower(args[0].String())
		if IsInternalAttr(key) {
			return moejs.Null(), nil
		}
		if _, ok := n.Attr[key]; !ok {
			return moejs.Null(), nil
		}
		return moejs.String(n.AttrValue(key)), nil
	})
	e.defineMethod(obj, "hasAttribute", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return engine.Bool(false), nil
		}
		key := strings.ToLower(args[0].String())
		_, ok := n.Attr[key]
		return engine.Bool(ok && !IsInternalAttr(key)), nil
	})
	e.defineMethod(obj, "removeAttribute", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) > 0 {
			e.doc.RemoveAttribute(n, args[0].String())
			e.syncValidity()
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "appendChild", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		child := e.nodeFromValue(args[0])
		if child == nil {
			return moejs.Null(), nil
		}
		if err := e.doc.AppendChild(n, child); err != nil {
			return moejs.Undefined(), err
		}
		return args[0], nil
	})
	e.defineMethod(obj, "removeChild", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		child := e.nodeFromValue(args[0])
		if child == nil {
			return moejs.Null(), nil
		}
		e.doc.RemoveChild(n, child)
		return args[0], nil
	})

	e.defineAccessor(obj, "children",
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			var vals []moejs.Value
			for _, c := range n.Children {
				if c.Type == dom.ElementNode {
					vals = append(vals, e.valueForNode(c))
				}
			}
			return engine.ObjectValue(r.NewArrayFromSlice(vals)), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		})

	e.defineValue(obj, "classList", engine.ObjectValue(e.buildClassList(n)))
	e.defineValue(obj, "style", engine.ObjectValue(e.buildStyle(n)))
	e.defineAccessor(obj, "scrollTop",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(n.ScrollY), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 && args[0].IsNumber() {
				if e.dispatcher != nil {
					e.dispatcher.SetScroll(n, n.ScrollX, args[0].AsNumber())
				} else {
					v := args[0].AsNumber()
					if v < 0 {
						v = 0
					}
					n.ScrollY = v
					e.doc.MarkDirtyAt(n)
				}
			}
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "scrollLeft",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(n.ScrollX), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 && args[0].IsNumber() {
				if e.dispatcher != nil {
					e.dispatcher.SetScroll(n, args[0].AsNumber(), n.ScrollY)
				} else {
					v := args[0].AsNumber()
					if v < 0 {
						v = 0
					}
					n.ScrollX = v
					e.doc.MarkDirtyAt(n)
				}
			}
			return moejs.Undefined(), nil
		})
	e.buildFormAPI(n, obj)
	e.buildModernAPI(n, obj)
	e.installScrollAPI(n, obj)
	e.installDOMAPI(n, obj)
	return obj
}

func (e *MoeEngine) buildClassList(el *dom.Node) *engine.Object {
	obj := e.rt.Realm().NewObject()
	e.defineMethod(obj, "contains", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return engine.Bool(false), nil
		}
		for _, c := range el.ClassList() {
			if c == args[0].String() {
				return engine.Bool(true), nil
			}
		}
		return engine.Bool(false), nil
	})
	e.defineMethod(obj, "add", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Undefined(), nil
		}
		cls := strings.Fields(el.AttrValue("class"))
		add := args[0].String()
		for _, c := range cls {
			if c == add {
				return moejs.Undefined(), nil
			}
		}
		cls = append(cls, add)
		e.doc.SetAttribute(el, "class", strings.Join(cls, " "))
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "remove", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Undefined(), nil
		}
		var kept []string
		for _, c := range el.ClassList() {
			if c != args[0].String() {
				kept = append(kept, c)
			}
		}
		e.doc.SetAttribute(el, "class", strings.Join(kept, " "))
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "toggle", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return engine.Bool(false), nil
		}
		name := args[0].String()
		found := false
		var kept []string
		for _, c := range el.ClassList() {
			if c == name {
				found = true
			} else {
				kept = append(kept, c)
			}
		}
		if found {
			e.doc.SetAttribute(el, "class", strings.Join(kept, " "))
			return engine.Bool(false), nil
		}
		kept = append(kept, name)
		e.doc.SetAttribute(el, "class", strings.Join(kept, " "))
		return engine.Bool(true), nil
	})
	return obj
}

// buildStyle 构造 element.style 代理，把样式写入合并进元素的 style 属性。
func (e *MoeEngine) buildStyle(el *dom.Node) *engine.Object {
	obj := e.rt.Realm().NewObject()
	for _, prop := range []string{
		"color", "backgroundColor", "fontSize", "fontWeight", "fontStyle",
		"marginLeft", "marginTop", "marginRight", "marginBottom",
		"paddingLeft", "paddingTop", "width", "height", "textAlign",
		"border", "borderRadius", "display", "opacity",
		"animationDelay", "animationDuration", "animationName", "animationIterationCount",
	} {
		p := prop
		e.defineAccessor(obj, p,
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				return moejs.String(getStyleProp(el, p)), nil
			},
			func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
				if len(args) > 0 {
					setStyleProp(e.doc, el, p, args[0].String())
				}
				return moejs.Undefined(), nil
			})
	}
	e.installStyleMethods(obj, el)
	return obj
}

// cssPropName 把 JS camelCase 样式名转回 CSS kebab-case。
func cssPropName(s string) string {
	var b strings.Builder
	for i, ch := range s {
		if ch >= 'A' && ch <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteByte(byte(ch + ('a' - 'A')))
		} else {
			b.WriteByte(byte(ch))
		}
	}
	return b.String()
}

func getStyleProp(el *dom.Node, prop string) string {
	for _, d := range css.ParseDeclarations(el.AttrValue("style")) {
		if d.Property == cssPropName(prop) {
			return d.Value
		}
	}
	return ""
}

func setStyleProp(doc *dom.Document, el *dom.Node, prop, value string) {
	decls := css.ParseDeclarations(el.AttrValue("style"))
	key := cssPropName(prop)
	replaced := false
	for i := range decls {
		if decls[i].Property == key {
			decls[i].Value = value
			replaced = true
		}
	}
	if !replaced {
		decls = append(decls, css.Declaration{Property: key, Value: value})
	}
	var parts []string
	for _, d := range decls {
		parts = append(parts, d.Property+": "+d.Value)
	}
	doc.SetAttribute(el, "style", strings.Join(parts, "; "))
}

// Script 描述按文档顺序收集的 <script> 元素。
type Script struct {
	Src  string // 外链地址；非空时由宿主加载
	Code string // 内联脚本文本
	Name string // 脚本名称，用于异常报告
}

// CollectScripts 按文档顺序收集所有经典 <script>（内联与外链）。
// type="module" 等非经典脚本暂不执行。
func CollectScripts(doc *dom.Document) []Script {
	var scripts []Script
	index := 0
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode || n.Tag != "script" {
			return
		}
		if typ := strings.ToLower(strings.TrimSpace(n.AttrValue("type"))); typ != "" &&
			typ != "text/javascript" && typ != "application/javascript" &&
			typ != "text/ecmascript" && typ != "application/ecmascript" {
			return
		}
		index++
		name := n.AttrValue("src")
		if name == "" {
			name = "inline-" + strconv.Itoa(index) + ".js"
		}
		if src := n.AttrValue("src"); src != "" {
			scripts = append(scripts, Script{Src: src, Name: name})
			return
		}
		var b strings.Builder
		for _, c := range n.Children {
			if c.Type == dom.TextNode {
				b.WriteString(c.Text)
				b.WriteByte('\n')
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			scripts = append(scripts, Script{Code: b.String(), Name: name})
		}
	})
	return scripts
}

// ExtractScripts 返回所有内联 <script> 内容（兼容旧调用方）。
func ExtractScripts(doc *dom.Document) []string {
	var scripts []string
	for _, s := range CollectScripts(doc) {
		if s.Src == "" {
			scripts = append(scripts, s.Code)
		}
	}
	return scripts
}
