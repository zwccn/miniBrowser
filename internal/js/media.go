// CSSOM View：window.matchMedia 与 MediaQueryList。
package js

import (
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/css"
)

// mediaQueryList 保存一条由 matchMedia 创建的 MediaQueryList 状态。
type mediaQueryList struct {
	query     string
	matches   bool
	obj       *engine.Object
	listeners []winListener // type="change" 的监听器
}

// currentMediaEnv 返回当前媒体环境；未设置 mediaEnv 时按视口构造默认环境。
func (e *MoeEngine) currentMediaEnv() css.MediaEnv {
	if e.mediaEnv != nil {
		return e.mediaEnv()
	}
	w, h := e.currentViewport()
	return css.MediaEnv{ViewportW: w, ViewportH: h}
}

// installMatchMedia 在 window（及全局作用域）挂载 matchMedia。
func (e *MoeEngine) installMatchMedia(win *engine.Object) {
	fn := e.rt.Function("matchMedia", 1,
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			query := ""
			if len(args) > 0 {
				query = strings.TrimSpace(args[0].String())
			}
			return engine.ObjectValue(e.newMediaQueryList(query)), nil
		})
	e.defineValue(win, "matchMedia", fn)
	_ = e.rt.SetGlobal("matchMedia", fn)
}

// newMediaQueryList 构造一个 MediaQueryList 对象并登记，供视口变化时派发 change。
func (e *MoeEngine) newMediaQueryList(query string) *engine.Object {
	env := e.currentMediaEnv()
	mql := &mediaQueryList{query: query, matches: css.MediaMatches(query, env)}
	obj := e.rt.Realm().NewObject()
	mql.obj = obj
	e.mediaLists = append(e.mediaLists, mql)

	e.defineAccessor(obj, "media",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(mql.query), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	e.defineAccessor(obj, "matches",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			// 每次读取实时求值，反映最新视口与媒体偏好。
			return engine.Bool(css.MediaMatches(mql.query, e.currentMediaEnv())), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })

	e.defineMethod(obj, "addEventListener", 2,
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) >= 2 && strings.EqualFold(args[0].String(), "change") && engine.IsCallable(args[1]) {
				mql.listeners = append(mql.listeners, winListener{typ: "change", fn: args[1].AsObject()})
			}
			return moejs.Undefined(), nil
		})
	e.defineMethod(obj, "removeEventListener", 2,
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) >= 2 && strings.EqualFold(args[0].String(), "change") && args[1].IsObject() {
				target := args[1].AsObject()
				kept := mql.listeners[:0]
				for _, l := range mql.listeners {
					if l.fn != target {
						kept = append(kept, l)
					}
				}
				mql.listeners = kept
			}
			return moejs.Undefined(), nil
		})
	// 旧版 MediaQueryListListener 接口（Chrome 109 仍保留）。
	e.defineMethod(obj, "addListener", 1,
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) >= 1 && engine.IsCallable(args[0]) {
				mql.listeners = append(mql.listeners, winListener{typ: "change", fn: args[0].AsObject()})
			}
			return moejs.Undefined(), nil
		})
	e.defineMethod(obj, "removeListener", 1,
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) >= 1 && args[0].IsObject() {
				target := args[0].AsObject()
				kept := mql.listeners[:0]
				for _, l := range mql.listeners {
					if l.fn != target {
						kept = append(kept, l)
					}
				}
				mql.listeners = kept
			}
			return moejs.Undefined(), nil
		})
	e.defineMethod(obj, "dispatchEvent", 1,
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.Bool(true), nil
		})
	return obj
}

// NotifyMediaQueryChange 在视口或媒体偏好变化时检查所有 MediaQueryList，
// 对 matches 发生翻转的列表派发 change 事件。
func (e *MoeEngine) NotifyMediaQueryChange() {
	if len(e.mediaLists) == 0 {
		return
	}
	env := e.currentMediaEnv()
	for _, mql := range append([]*mediaQueryList(nil), e.mediaLists...) {
		matches := css.MediaMatches(mql.query, env)
		if matches == mql.matches {
			continue
		}
		mql.matches = matches
		ev := &eventChange{query: mql.query, matches: matches}
		for _, l := range append([]winListener(nil), mql.listeners...) {
			e.callMediaQueryListener(l.fn, mql.obj, ev)
		}
	}
}

type eventChange struct {
	query   string
	matches bool
}

func (e *MoeEngine) callMediaQueryListener(fn *engine.Object, target *engine.Object, ev *eventChange) {
	r := e.rt.Realm()
	obj := r.NewObject()
	e.defineValue(obj, "type", moejs.String("change"))
	e.defineValue(obj, "media", moejs.String(ev.query))
	e.defineValue(obj, "matches", engine.Bool(ev.matches))
	e.defineValue(obj, "target", engine.ObjectValue(target))
	e.defineValue(obj, "currentTarget", engine.ObjectValue(target))
	if _, err := r.Call(engine.ObjectValue(fn), engine.ObjectValue(target), []moejs.Value{engine.ObjectValue(obj)}); err != nil {
		e.report(err)
	}
}
