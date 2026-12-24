package js

import (
	"net/url"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/dom"
)

// installLocation 构造 window.location / 全局 location 对象。
func (e *MoeEngine) installLocation(win *engine.Object) {
	r := e.rt.Realm()
	obj := r.NewObject()

	e.defineAccessor(obj, "href",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(e.locationURL), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				e.doNavigate(args[0].String())
			}
			return moejs.Undefined(), nil
		})

	e.defineAccessor(obj, "hash",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			u, err := url.Parse(e.locationURL)
			if err != nil || u.Fragment == "" {
				return moejs.String(""), nil
			}
			return moejs.String("#" + u.Fragment), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				e.SetHash(args[0].String())
			}
			return moejs.Undefined(), nil
		})

	for _, field := range []struct {
		name string
		get  func(*url.URL) string
	}{
		{"protocol", func(u *url.URL) string { return u.Scheme + ":" }},
		{"host", func(u *url.URL) string { return u.Host }},
		{"hostname", func(u *url.URL) string { return u.Hostname() }},
		{"port", func(u *url.URL) string { return u.Port() }},
		{"pathname", func(u *url.URL) string {
			if u.Path == "" {
				return "/"
			}
			return u.Path
		}},
		{"search", func(u *url.URL) string {
			if u.RawQuery == "" {
				return ""
			}
			return "?" + u.RawQuery
		}},
	} {
		f := field
		e.defineAccessor(obj, f.name,
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				u, err := url.Parse(e.locationURL)
				if err != nil {
					return moejs.String(""), nil
				}
				return moejs.String(f.get(u)), nil
			},
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	}

	e.defineMethod(obj, "assign", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) > 0 {
			e.doNavigate(args[0].String())
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "replace", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) > 0 {
			e.doNavigate(args[0].String())
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "reload", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		e.doNavigate(e.locationURL)
		return moejs.Undefined(), nil
	})

	e.defineValue(win, "location", engine.ObjectValue(obj))
	_ = e.rt.SetGlobal("location", engine.ObjectValue(obj))
}

// installHistory 构造 window.history / 全局 history 对象。
func (e *MoeEngine) installHistory(win *engine.Object) {
	r := e.rt.Realm()
	obj := r.NewObject()
	e.defineAccessor(obj, "length",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			if e.historyControl != nil {
				return engine.NumberValue(float64(e.historyControl("length", "", 0))), nil
			}
			return engine.NumberValue(1), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })

	e.defineMethod(obj, "back", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		if e.historyControl != nil {
			e.historyControl("back", "", 0)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "forward", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		if e.historyControl != nil {
			e.historyControl("forward", "", 0)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "go", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if e.historyControl != nil {
			delta := 0
			if len(args) > 0 && args[0].IsNumber() {
				delta = int(args[0].AsNumber())
			}
			e.historyControl("go", "", delta)
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "pushState", 3, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		urlStr := ""
		if len(args) > 2 {
			urlStr = args[2].String()
		}
		e.updateHistoryURL("push", urlStr)
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "replaceState", 3, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		urlStr := ""
		if len(args) > 2 {
			urlStr = args[2].String()
		}
		e.updateHistoryURL("replace", urlStr)
		return moejs.Undefined(), nil
	})

	e.defineValue(win, "history", engine.ObjectValue(obj))
	_ = e.rt.SetGlobal("history", engine.ObjectValue(obj))
}

func (e *MoeEngine) doNavigate(href string) {
	if e.navigate != nil {
		e.navigate(href)
		return
	}
	e.locationURL = href
}

func (e *MoeEngine) updateHistoryURL(op, href string) {
	if href != "" {
		base, err := url.Parse(e.locationURL)
		if err == nil {
			if ref, err := url.Parse(href); err == nil {
				e.locationURL = base.ResolveReference(ref).String()
			}
		}
	}
	if e.historyControl != nil {
		e.historyControl(op, e.locationURL, 0)
	}
}

// SetHash 更新 location.hash，滚动到锚点并派发 hashchange 事件。
func (e *MoeEngine) SetHash(hash string) {
	u, err := url.Parse(e.locationURL)
	if err != nil {
		u = &url.URL{}
	}
	if !strings.HasPrefix(hash, "#") {
		hash = "#" + hash
	}
	frag := strings.TrimPrefix(hash, "#")
	if decoded, err := url.PathUnescape(frag); err == nil {
		frag = decoded
	}
	u.Fragment = frag
	e.locationURL = u.String()

	if frag != "" && e.dispatcher != nil && e.doc != nil {
		target := e.doc.FindByID(frag)
		if target == nil {
			for _, a := range e.doc.QuerySelectorAll("a[name]") {
				if a.AttrValue("name") == frag {
					target = a
					break
				}
			}
		}
		if target != nil {
			e.dispatcher.ScrollIntoView(target)
		}
	}
	e.DispatchWindowEvent("hashchange", nil)
}

// FindAnchor 按 id 或 a[name] 查找锚点目标（供宿主处理 <a href="#..."> 点击）。
func FindAnchor(doc *dom.Document, frag string) *dom.Node {
	if doc == nil || frag == "" {
		return nil
	}
	if decoded, err := url.PathUnescape(frag); err == nil {
		frag = decoded
	}
	if n := doc.FindByID(frag); n != nil {
		return n
	}
	for _, a := range doc.QuerySelectorAll("a[name]") {
		if a.AttrValue("name") == frag {
			return a
		}
	}
	return nil
}
