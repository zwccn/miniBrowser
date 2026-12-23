// Package js 提供 JS 引擎抽象与 moejs 实现，桥接最小 DOM API。
// 通过 Engine 接口与内核解耦，后续可替换为其他纯 Go JS 引擎。
package js

import (
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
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
	doc     *dom.Document
	rt      *moejs.Runtime
	onError func(error)
}

// NewMoeEngine 创建引擎并注入 document 全局对象。
func NewMoeEngine(doc *dom.Document) *MoeEngine {
	e := &MoeEngine{doc: doc}
	e.rt = moejs.NewRuntime(moejs.Options{})
	_ = e.rt.SetGlobal("document", e.buildDocument())
	return e
}

// SetOnScriptError 设置异常回调。
func (e *MoeEngine) SetOnScriptError(fn func(error)) { e.onError = fn }

// Exec 编译并执行经典脚本。
func (e *MoeEngine) Exec(source string) (string, error) {
	script, err := moejs.CompileScript("inline.js", source)
	if err != nil {
		e.report(err)
		return "", err
	}
	res, err := e.rt.RunScript(script)
	if err != nil {
		e.report(err)
		return "", err
	}
	return res.String(), nil
}

func (e *MoeEngine) report(err error) {
	if e.onError != nil {
		e.onError(err)
	}
}

// buildDocument 构造 document 全局对象，暴露 title / getElementById。
func (e *MoeEngine) buildDocument() *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()

	// document.title getter/setter
	getTitle := e.rt.Function("get title", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
		return moejs.String(e.doc.Title()), nil
	}).AsObject()
	setTitle := e.rt.Function("set title", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		e.doc.SetTitle(args[0].String())
		return moejs.Undefined(), nil
	}).AsObject()
	_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString("title"),
		engine.AccessorDescriptor(getTitle, setTitle, 0))

	// document.getElementById(id)
	getByID := e.rt.Function("getElementById", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 {
			return moejs.Null(), nil
		}
		el := e.doc.FindByID(args[0].String())
		if el == nil {
			return moejs.Null(), nil
		}
		return engine.ObjectValue(e.buildElement(el)), nil
	}).AsObject()
	_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString("getElementById"),
		engine.DataDescriptor(engine.ObjectValue(getByID), 0))

	return obj
}

// buildElement 为指定 DOM 元素构造 JS 代理，暴露 id / tagName / innerHTML /
// textContent / setAttribute / style。所有操作都实时读写 *dom.Node 并触发脏标记。
func (e *MoeEngine) buildElement(el *dom.Node) *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()

	defineStrAccessor := func(name string, getter, setter moejs.NativeFunc) {
		g := e.rt.Function("get "+name, 0, getter).AsObject()
		s := e.rt.Function("set "+name, 1, setter).AsObject()
		_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString(name),
			engine.AccessorDescriptor(g, s, 0))
	}

	defineStrAccessor("id",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(el.ID()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				e.doc.SetAttribute(el, "id", args[0].String())
			}
			return moejs.Undefined(), nil
		})

	defineStrAccessor("innerHTML",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(el.InnerHTML()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				if err := e.doc.SetInnerHTML(el, args[0].String()); err != nil {
					return moejs.Undefined(), err
				}
			}
			return moejs.Undefined(), nil
		})

	defineStrAccessor("textContent",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if el.Type == dom.TextNode {
				return moejs.String(el.Text), nil
			}
			return moejs.String(el.InnerHTML()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				e.doc.SetTextContent(el, args[0].String())
			}
			return moejs.Undefined(), nil
		})

	// setAttribute(key, value)
	setAttr := e.rt.Function("setAttribute", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) >= 2 {
			e.doc.SetAttribute(el, args[0].String(), args[1].String())
		}
		return moejs.Undefined(), nil
	}).AsObject()
	_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString("setAttribute"),
		engine.DataDescriptor(engine.ObjectValue(setAttr), 0))

	// style 代理：支持 style.color / fontSize / backgroundColor / marginLeft
	_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString("style"),
		engine.DataDescriptor(engine.ObjectValue(e.buildStyle(el)), 0))

	return obj
}

// buildStyle 构造 element.style 代理，把样式写入合并进元素的 style 属性。
func (e *MoeEngine) buildStyle(el *dom.Node) *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()
	for _, prop := range []string{"color", "backgroundColor", "fontSize", "fontWeight", "marginLeft", "marginTop"} {
		p := prop
		get := e.rt.Function("get "+p, 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(getStyleProp(el, p)), nil
		}).AsObject()
		set := e.rt.Function("set "+p, 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				setStyleProp(e.doc, el, p, args[0].String())
			}
			return moejs.Undefined(), nil
		}).AsObject()
		_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString(p),
			engine.AccessorDescriptor(get, set, 0))
	}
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

// ExtractScripts 收集页面内所有内联 <script> 内容。
func ExtractScripts(doc *dom.Document) []string {
	var scripts []string
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode || n.Tag != "script" {
			return
		}
		if src := n.AttrValue("src"); src != "" {
			return // 外链脚本暂不执行
		}
		var b strings.Builder
		for _, c := range n.Children {
			if c.Type == dom.TextNode {
				b.WriteString(c.Text)
				b.WriteByte('\n')
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			scripts = append(scripts, b.String())
		}
	})
	return scripts
}
