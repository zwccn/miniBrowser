package js

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/base"
)

// FetchFunc 执行一次资源请求并返回状态码、响应头与响应体。
type FetchFunc func(ref string) (int, map[string]string, []byte, error)

// installFetchAPI 注册 URL / URLSearchParams / fetch / XMLHttpRequest。
func (e *MoeEngine) installFetchAPI(win *engine.Object) {
	e.installURLConstructors(win)
	e.installFetchFunction(win)
	e.installXHRConstructor(win)
}

func (e *MoeEngine) installURLConstructors(win *engine.Object) {
	r := e.rt.Realm()
	uspCtor := r.NewNativeConstructor(r.InternGoString("URLSearchParams"), 1, nil,
		func(_ *engine.Realm, args []moejs.Value, _ *engine.Object) (moejs.Value, error) {
			init := ""
			if len(args) > 0 && !args[0].IsUndefined() && !args[0].IsNull() {
				init = args[0].String()
			}
			return engine.ObjectValue(e.buildURLSearchParams(init, nil)), nil
		})
	e.defineValue(win, "URLSearchParams", engine.ObjectValue(uspCtor))
	_ = e.rt.SetGlobal("URLSearchParams", engine.ObjectValue(uspCtor))

	urlCtor := r.NewNativeConstructor(r.InternGoString("URL"), 2, nil,
		func(_ *engine.Realm, args []moejs.Value, _ *engine.Object) (moejs.Value, error) {
			if len(args) == 0 {
				return moejs.Undefined(), nil
			}
			raw := args[0].String()
			baseRef := e.locationURL
			if len(args) > 1 && !args[1].IsUndefined() && !args[1].IsNull() {
				baseRef = args[1].String()
			}
			u, err := url.Parse(base.ResolveURL(baseRef, raw))
			if err != nil {
				return moejs.Undefined(), nil
			}
			return engine.ObjectValue(e.buildURL(u)), nil
		})
	e.defineValue(win, "URL", engine.ObjectValue(urlCtor))
	_ = e.rt.SetGlobal("URL", engine.ObjectValue(urlCtor))
}

func (e *MoeEngine) buildURLSearchParams(init string, onChange func(url.Values)) *engine.Object {
	r := e.rt.Realm()
	vals, _ := url.ParseQuery(strings.TrimPrefix(init, "?"))
	obj := r.NewObject()
	update := func(fn func()) {
		fn()
		if onChange != nil {
			onChange(vals)
		}
	}
	e.defineMethod(obj, "get", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 {
			return moejs.Null(), nil
		}
		if got := vals.Get(a[0].String()); got != "" {
			return moejs.String(got), nil
		}
		if _, ok := vals[a[0].String()]; ok {
			return moejs.String(""), nil
		}
		return moejs.Null(), nil
	})
	e.defineMethod(obj, "getAll", 1, func(rr *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 {
			return engine.ObjectValue(rr.NewArray()), nil
		}
		list := vals[a[0].String()]
		out := make([]moejs.Value, 0, len(list))
		for _, v := range list {
			out = append(out, moejs.String(v))
		}
		return engine.ObjectValue(rr.NewArrayFromSlice(out)), nil
	})
	e.defineMethod(obj, "has", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 {
			return engine.Bool(false), nil
		}
		_, ok := vals[a[0].String()]
		return engine.Bool(ok), nil
	})
	e.defineMethod(obj, "append", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) >= 2 {
			update(func() { vals.Add(a[0].String(), a[1].String()) })
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "set", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) >= 2 {
			update(func() { vals.Set(a[0].String(), a[1].String()) })
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "delete", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) >= 1 {
			update(func() { vals.Del(a[0].String()) })
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "toString", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return moejs.String(vals.Encode()), nil
	})
	e.defineAccessor(obj, "size",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			n := 0
			for _, list := range vals {
				n += len(list)
			}
			return engine.NumberValue(float64(n)), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	e.defineMethod(obj, "forEach", 1, func(rr *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 || !engine.IsCallable(a[0]) {
			return moejs.Undefined(), nil
		}
		for k, list := range vals {
			for _, v := range list {
				if _, err := rr.Call(a[0], moejs.Undefined(), []moejs.Value{moejs.String(v), moejs.String(k)}); err != nil {
					return moejs.Undefined(), err
				}
			}
		}
		return moejs.Undefined(), nil
	})
	return obj
}

func (e *MoeEngine) buildURL(u *url.URL) *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()
	accessor := func(name string, get func() string, set func(string)) {
		e.defineAccessor(obj, name,
			func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) { return moejs.String(get()), nil },
			func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
				if set != nil && len(a) > 0 {
					set(a[0].String())
				}
				return moejs.Undefined(), nil
			})
	}
	accessor("href", func() string { return u.String() }, func(s string) {
		if parsed, err := url.Parse(s); err == nil {
			*u = *parsed
		}
	})
	accessor("origin", func() string { return u.Scheme + "://" + u.Host }, nil)
	accessor("protocol", func() string { return u.Scheme + ":" }, func(s string) { u.Scheme = strings.TrimSuffix(s, ":") })
	accessor("host", func() string { return u.Host }, func(s string) { u.Host = s })
	accessor("hostname", func() string { return u.Hostname() }, func(s string) {
		port := u.Port()
		if port != "" {
			u.Host = s + ":" + port
		} else {
			u.Host = s
		}
	})
	accessor("port", func() string { return u.Port() }, func(s string) {
		if s == "" {
			u.Host = u.Hostname()
		} else {
			u.Host = u.Hostname() + ":" + s
		}
	})
	accessor("pathname", func() string { return u.EscapedPath() }, func(s string) { u.Path = s })
	accessor("search", func() string { return "?" + u.RawQuery }, func(s string) {
		if s == "" {
			u.RawQuery = ""
		} else {
			u.RawQuery = strings.TrimPrefix(s, "?")
		}
	})
	accessor("hash", func() string {
		if u.Fragment == "" {
			return ""
		}
		return "#" + u.Fragment
	}, func(s string) { u.Fragment = strings.TrimPrefix(s, "#") })
	accessor("username", func() string { return u.User.Username() }, func(s string) {
		p, _ := u.User.Password()
		u.User = url.UserPassword(s, p)
	})
	accessor("password", func() string {
		p, _ := u.User.Password()
		return p
	}, func(s string) { u.User = url.UserPassword(u.User.Username(), s) })
	e.defineMethod(obj, "toString", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return moejs.String(u.String()), nil
	})
	usp := e.buildURLSearchParams(u.RawQuery, func(v url.Values) { u.RawQuery = v.Encode() })
	e.defineAccessor(obj, "searchParams",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return engine.ObjectValue(usp), nil },
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	return obj
}

func (e *MoeEngine) installFetchFunction(win *engine.Object) {
	r := e.rt.Realm()
	fn := e.rt.Function("fetch", 2, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		prom, resolve, reject := e.rt.NewPromise()
		if len(args) == 0 {
			_ = reject(moejs.String("TypeError: fetch requires a URL"))
			return prom, nil
		}
		if e.Fetcher == nil {
			_ = reject(moejs.String("TypeError: fetch is unavailable"))
			return prom, nil
		}
		ref := base.ResolveURL(e.locationURL, args[0].String())
		status, headers, body, err := e.Fetcher(ref)
		if err != nil {
			_ = reject(errorValue(r, err))
			return prom, nil
		}
		_ = resolve(engine.ObjectValue(e.buildResponse(ref, status, headers, body)))
		return prom, nil
	})
	e.defineValue(win, "fetch", engine.ObjectValue(fn.AsObject()))
	_ = e.rt.SetGlobal("fetch", engine.ObjectValue(fn.AsObject()))
}

func errorValue(r *engine.Realm, err error) moejs.Value {
	obj := r.NewObject()
	_ = obj.SetProp(r, r.KeyFromGoString("name"), moejs.String("Error"))
	_ = obj.SetProp(r, r.KeyFromGoString("message"), moejs.String(err.Error()))
	return engine.ObjectValue(obj)
}

func (e *MoeEngine) buildResponse(urlStr string, status int, headers map[string]string, body []byte) *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()
	text := string(body)
	lower := make(map[string]string, len(headers))
	for k, v := range headers {
		lower[strings.ToLower(k)] = v
	}
	e.defineValue(obj, "status", engine.NumberValue(float64(status)))
	e.defineValue(obj, "ok", engine.Bool(status >= 200 && status < 300))
	e.defineValue(obj, "statusText", moejs.String(http.StatusText(status)))
	e.defineValue(obj, "url", moejs.String(urlStr))
	hObj := r.NewObject()
	e.defineMethod(hObj, "get", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 {
			return moejs.Null(), nil
		}
		if v, ok := lower[strings.ToLower(a[0].String())]; ok {
			return moejs.String(v), nil
		}
		return moejs.Null(), nil
	})
	e.defineMethod(hObj, "has", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 {
			return engine.Bool(false), nil
		}
		_, ok := lower[strings.ToLower(a[0].String())]
		return engine.Bool(ok), nil
	})
	e.defineValue(obj, "headers", engine.ObjectValue(hObj))
	e.defineMethod(obj, "text", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		prom, resolve, _ := e.rt.NewPromise()
		_ = resolve(moejs.String(text))
		return prom, nil
	})
	e.defineMethod(obj, "json", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		prom, resolve, reject := e.rt.NewPromise()
		v, err := e.rt.ParseJSONString(text)
		if err != nil {
			_ = reject(errorValue(r, err))
		} else {
			_ = resolve(v)
		}
		return prom, nil
	})
	e.defineMethod(obj, "clone", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return engine.ObjectValue(e.buildResponse(urlStr, status, headers, body)), nil
	})
	return obj
}

type xhrState struct {
	method, url, responseType string
	async                     bool
	headers                   map[string]string
	listeners                 map[string][]moejs.Value
	obj                       *engine.Object

	readyState                int
	status                    int
	statusText                string
	responseText, responseURL string
	response                  moejs.Value
	onreadystatechange, onload, onerror moejs.Value
}

func (e *MoeEngine) installXHRConstructor(win *engine.Object) {
	r := e.rt.Realm()
	ctor := r.NewNativeConstructor(r.InternGoString("XMLHttpRequest"), 0, nil,
		func(*engine.Realm, []moejs.Value, *engine.Object) (moejs.Value, error) {
			return engine.ObjectValue(e.buildXHR()), nil
		})
	e.defineValue(win, "XMLHttpRequest", engine.ObjectValue(ctor))
	_ = e.rt.SetGlobal("XMLHttpRequest", engine.ObjectValue(ctor))
}

func (e *MoeEngine) buildXHR() *engine.Object {
	r := e.rt.Realm()
	obj := r.NewObject()
	st := &xhrState{
		async:     true,
		headers:   make(map[string]string),
		listeners: make(map[string][]moejs.Value),
		obj:       obj,
	}
	st.response = moejs.String("")
	st.onreadystatechange = moejs.Null()
	st.onload = moejs.Null()
	st.onerror = moejs.Null()
	handlerField := func(name string) *moejs.Value {
		switch name {
		case "onreadystatechange":
			return &st.onreadystatechange
		case "onload":
			return &st.onload
		case "onerror":
			return &st.onerror
		}
		return nil
	}
	e.defineAccessor(obj, "readyState",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return engine.NumberValue(float64(st.readyState)), nil },
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	e.defineAccessor(obj, "status",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return engine.NumberValue(float64(st.status)), nil },
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	for _, item := range []struct {
		name string
		get  func() string
		set  func(string)
	}{
		{"statusText", func() string { return st.statusText }, nil},
		{"responseText", func() string { return st.responseText }, nil},
		{"responseURL", func() string { return st.responseURL }, nil},
		{"responseType", func() string { return st.responseType }, func(s string) { st.responseType = s }},
	} {
		p := item
		e.defineAccessor(obj, p.name,
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.String(p.get()), nil },
			func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
				if p.set != nil && len(a) > 0 {
					p.set(a[0].String())
				}
				return moejs.Undefined(), nil
			})
	}
	e.defineAccessor(obj, "response",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return st.response, nil },
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	for _, name := range []string{"onreadystatechange", "onload", "onerror"} {
		field := handlerField(name)
		e.defineAccessor(obj, name,
			func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return *field, nil },
			func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
				if len(a) > 0 {
					*field = a[0]
				}
				return moejs.Undefined(), nil
			})
	}
	fire := func(typ string) {
		for _, fn := range append([]moejs.Value(nil), st.listeners[typ]...) {
			if engine.IsCallable(fn) {
				_, _ = r.Call(fn, moejs.Undefined(), nil)
			}
		}
		field := handlerField("on" + typ)
		if field != nil && engine.IsCallable(*field) {
			_, _ = r.Call(*field, moejs.Undefined(), nil)
		}
	}
	deliver := func(ok bool, status int, statusText, text, ref string) {
		st.readyState = 4
		st.status = status
		st.statusText = statusText
		st.responseURL = ref
		st.responseText = text
		rtVal := moejs.String(text)
		if strings.EqualFold(st.responseType, "json") && ok {
			if v, err := e.rt.ParseJSONString(text); err == nil {
				rtVal = v
			}
		}
		st.response = rtVal
		fire("readystatechange")
		if ok {
			fire("load")
		} else {
			fire("error")
		}
	}
	e.defineMethod(obj, "open", 3, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) < 2 {
			return moejs.Undefined(), nil
		}
		st.method = strings.ToUpper(a[0].String())
		st.url = a[1].String()
		st.async = true
		if len(a) > 2 && a[2].IsBool() {
			st.async = a[2].AsBool()
		}
		st.headers = make(map[string]string)
		st.readyState = 1
		fire("readystatechange")
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "setRequestHeader", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) >= 2 {
			st.headers[a[0].String()] = a[1].String()
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "addEventListener", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) >= 2 && engine.IsCallable(a[1]) {
			typ := strings.ToLower(a[0].String())
			st.listeners[typ] = append(st.listeners[typ], a[1])
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "abort", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		st.readyState = 0
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "send", 1, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
		if e.Fetcher == nil || st.url == "" {
			deliver(false, 0, "", "", st.url)
			return moejs.Undefined(), nil
		}
		ref := base.ResolveURL(e.locationURL, st.url)
		run := func() {
			status, _, body, err := e.Fetcher(ref)
			if err != nil {
				deliver(false, status, http.StatusText(status), "", ref)
				return
			}
			deliver(true, status, http.StatusText(status), string(body), ref)
		}
		if st.async {
			e.addTimer([]moejs.Value{e.rt.Function("xhr", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
				run()
				return moejs.Undefined(), nil
			}), engine.NumberValue(0)}, false)
			return moejs.Undefined(), nil
		}
		run()
		return moejs.Undefined(), nil
	})
	return obj
}
