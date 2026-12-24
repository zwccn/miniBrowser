package js

import (
	"strings"
	"unicode"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/dom"
)

// installDatasetProxy 准备 DOMStringMap 的 Proxy 工厂。
// 使用 Proxy 后，el.dataset.newKey = "v" 可直接写回 data-new-key 属性，
// 而不需要预先为已知 data-* 属性定义访问器。
func (e *MoeEngine) installDatasetProxy() {
	script, err := moejs.CompileScript("dataset_proxy.js", `(function(h) { return new Proxy({}, h); })`)
	if err != nil {
		return
	}
	v, err := e.rt.RunScript(script)
	if err != nil || !v.IsObject() {
		return
	}
	e.datasetProxyFactory = v
}

// datasetValue 返回节点的 dataset（DOMStringMap 近似对象）。
func (e *MoeEngine) datasetValue(n *dom.Node) moejs.Value {
	if e.datasetObjs == nil {
		e.datasetObjs = make(map[*dom.Node]*engine.Object)
	}
	if obj, ok := e.datasetObjs[n]; ok {
		return engine.ObjectValue(obj)
	}
	var obj *engine.Object
	if e.datasetProxyFactory.IsObject() {
		obj = e.newDatasetProxy(n)
	}
	if obj == nil {
		// 降级路径：为当前已存在的 data-* 属性定义静态访问器。
		obj = e.rt.Realm().NewObject()
		for k := range n.Attr {
			if strings.HasPrefix(k, "data-") && len(k) > 5 {
				e.defineDatasetAccessor(obj, n, kebabToCamel(k[5:]), k)
			}
		}
	}
	e.datasetObjs[n] = obj
	return engine.ObjectValue(obj)
}

// newDatasetProxy 为单个节点构造读写 data-* 属性的 Proxy。
func (e *MoeEngine) newDatasetProxy(n *dom.Node) *engine.Object {
	r := e.rt.Realm()
	h := r.NewObject()
	attrOf := func(key string) (string, bool) {
		if key == "" || key == "__proto__" {
			return "", false
		}
		return "data-" + camelToKebab(key), true
	}
	e.defineMethod(h, "get", 3, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) < 2 || !args[1].IsString() {
			return engine.Undefined(), nil
		}
		attr, ok := attrOf(args[1].String())
		if !ok {
			return engine.Undefined(), nil
		}
		if v, exists := n.Attr[attr]; exists {
			return moejs.String(v), nil
		}
		// 非 data-* 自有键回退到 Proxy target（保留 Object.prototype 方法）。
		if len(args) > 0 && args[0].IsObject() {
			return e.rt.Get(args[0], args[1].String())
		}
		return engine.Undefined(), nil
	})
	e.defineMethod(h, "set", 4, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) < 3 || !args[1].IsString() || e.doc == nil {
			return engine.Undefined(), nil
		}
		attr, ok := attrOf(args[1].String())
		if !ok {
			return engine.Undefined(), nil
		}
		e.doc.SetAttribute(n, attr, args[2].String())
		return engine.Undefined(), nil
	})
	e.defineMethod(h, "has", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) < 2 || !args[1].IsString() {
			return engine.Bool(false), nil
		}
		attr, ok := attrOf(args[1].String())
		return engine.Bool(ok && hasAttr(n, attr)), nil
	})
	e.defineMethod(h, "deleteProperty", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) < 2 || !args[1].IsString() || e.doc == nil {
			return engine.Bool(false), nil
		}
		attr, ok := attrOf(args[1].String())
		if !ok {
			return engine.Bool(false), nil
		}
		e.doc.RemoveAttribute(n, attr)
		return engine.Bool(true), nil
	})
	e.defineMethod(h, "ownKeys", 1, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
		var keys []string
		for k := range n.Attr {
			if strings.HasPrefix(k, "data-") && len(k) > 5 {
				keys = append(keys, kebabToCamel(k[5:]))
			}
		}
		return e.rt.FromGo(keys)
	})
	e.defineMethod(h, "getOwnPropertyDescriptor", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) < 2 || !args[1].IsString() {
			return engine.Undefined(), nil
		}
		attr, ok := attrOf(args[1].String())
		if !ok {
			return engine.Undefined(), nil
		}
		v, exists := n.Attr[attr]
		if !exists {
			return engine.Undefined(), nil
		}
		desc := r.NewObject()
		e.defineValue(desc, "value", moejs.String(v))
		e.defineValue(desc, "writable", engine.Bool(true))
		e.defineValue(desc, "enumerable", engine.Bool(true))
		e.defineValue(desc, "configurable", engine.Bool(true))
		return engine.ObjectValue(desc), nil
	})
	res, err := e.rt.CallFunction(e.datasetProxyFactory, engine.Undefined(), engine.ObjectValue(h))
	if err != nil || !res.IsObject() {
		return nil
	}
	return res.AsObject()
}

func hasAttr(n *dom.Node, key string) bool {
	_, ok := n.Attr[key]
	return ok
}

// defineDatasetAccessor 为降级路径定义 data-* 属性的读写访问器。
func (e *MoeEngine) defineDatasetAccessor(obj *engine.Object, n *dom.Node, jsKey, attrKey string) {
	e.defineAccessor(obj, jsKey,
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(n.AttrValue(attrKey)), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 && e.doc != nil {
				e.doc.SetAttribute(n, attrKey, args[0].String())
			}
			return moejs.Undefined(), nil
		})
}

func kebabToCamel(s string) string {
	var b strings.Builder
	upper := false
	for _, r := range s {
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

// camelToKebab 按 DOMStringMap 规范将 dataset 键转换为 data-* 属性名后缀。
func camelToKebab(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('-')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SyncDataset 保留兼容入口：Proxy 模式下无需补充访问器。
func (e *MoeEngine) SyncDataset(n *dom.Node, key string) {
	if e.datasetProxyFactory.IsObject() {
		return
	}
	obj := e.datasetObjs[n]
	if obj == nil || !strings.HasPrefix(key, "data-") || len(key) <= 5 {
		return
	}
	e.defineDatasetAccessor(obj, n, kebabToCamel(key[5:]), key)
}
