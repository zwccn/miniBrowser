// P7-B B11：Web Storage（localStorage / sessionStorage）与 document.cookie。
package js

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
)

// StorageBackend 是可选的持久化后端；未设置时仅内存存储。
type StorageBackend interface {
	Load(kind, origin string) map[string]string
	Save(kind, origin string, data map[string]string)
}

type storageArea struct {
	kind    string
	engine  *MoeEngine
	origin  string
	data    map[string]string
	backend StorageBackend
}

// current 按当前页面 origin 返回存储表；跨 origin 导航时自动切换。
func (s *storageArea) current() map[string]string {
	origin := s.engine.storageOrigin()
	if s.data != nil && s.origin == origin {
		return s.data
	}
	s.origin = origin
	s.data = make(map[string]string)
	if s.backend != nil && s.kind == "localStorage" {
		if m := s.backend.Load(s.kind, s.origin); m != nil {
			for k, v := range m {
				s.data[k] = v
			}
		}
	}
	return s.data
}

func (s *storageArea) save() {
	if s.backend != nil && s.kind == "localStorage" {
		s.backend.Save(s.kind, s.origin, s.data)
	}
}

func (e *MoeEngine) storageOrigin() string {
	u, err := url.Parse(e.locationURL)
	if err == nil && u.Scheme != "" && u.Host != "" {
		return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	}
	return "file://"
}

func (e *MoeEngine) buildStorageObject(kind string) *engine.Object {
	area := &storageArea{kind: kind, engine: e, backend: e.Store}
	r := e.rt.Realm()
	obj := r.NewObject()
	e.defineAccessor(obj, "length", func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return engine.NumberValue(float64(len(area.current()))), nil
	}, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) { return moejs.Undefined(), nil })
	e.defineMethod(obj, "getItem", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 {
			return moejs.Null(), nil
		}
		v, ok := area.current()[a[0].String()]
		if !ok {
			return moejs.Null(), nil
		}
		return moejs.String(v), nil
	})
	e.defineMethod(obj, "setItem", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) >= 2 {
			data := area.current()
			data[a[0].String()] = a[1].String()
			area.save()
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "removeItem", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) > 0 {
			delete(area.current(), a[0].String())
			area.save()
		}
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "clear", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		data := area.current()
		for k := range data {
			delete(data, k)
		}
		area.save()
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "key", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) == 0 {
			return moejs.Null(), nil
		}
		idx := int(a[0].AsNumber())
		data := area.current()
		keys := make([]string, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if idx < 0 || idx >= len(keys) {
			return moejs.Null(), nil
		}
		return moejs.String(keys[idx]), nil
	})
	return obj
}

// installStorageAPI 在 window 与 document 上挂载 Web Storage 与 cookie。
func (e *MoeEngine) installStorageAPI(win *engine.Object, docObj *engine.Object) {
	local := e.buildStorageObject("localStorage")
	session := e.buildStorageObject("sessionStorage")
	e.defineValue(win, "localStorage", engine.ObjectValue(local))
	e.defineValue(win, "sessionStorage", engine.ObjectValue(session))
	_ = e.rt.SetGlobal("localStorage", engine.ObjectValue(local))
	_ = e.rt.SetGlobal("sessionStorage", engine.ObjectValue(session))
	e.defineAccessor(docObj, "cookie",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(e.cookieString()), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			if len(a) > 0 {
				e.setCookie(a[0].String())
			}
			return moejs.Undefined(), nil
		})
}

type cookieEntry struct {
	value   string
	expires time.Time // 零值表示会话 Cookie
}

// SetCookieJar 绑定与 HTTP 加载器共享的 CookieJar，使 document.cookie 与网络请求互通。
func (e *MoeEngine) SetCookieJar(jar http.CookieJar) { e.CookieJar = jar }

// cookieURL 返回当前页面 URL（供 CookieJar 匹配 domain/path）。
func (e *MoeEngine) cookieURL() *url.URL {
	if e.locationURL == "" {
		return nil
	}
	u, err := url.Parse(e.locationURL)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

// LoadCookies 从持久化后端恢复当前 origin 的 Cookie。
func (e *MoeEngine) LoadCookies() {
	if e.Store == nil {
		return
	}
	if m := e.Store.Load("cookie", e.storageOrigin()); m != nil {
		if e.CookieJar != nil {
			if u := e.cookieURL(); u != nil {
				cs := make([]*http.Cookie, 0, len(m))
				for k, v := range m {
					cs = append(cs, &http.Cookie{Name: k, Value: v, Path: "/"})
				}
				e.CookieJar.SetCookies(u, cs)
				return
			}
		}
		for k, v := range m {
			e.cookieMap()[k] = cookieEntry{value: v}
		}
	}
}

func (e *MoeEngine) cookieMap() map[string]cookieEntry {
	if e.cookies == nil {
		e.cookies = make(map[string]cookieEntry)
	}
	return e.cookies
}

func (e *MoeEngine) cookieString() string {
	if e.CookieJar != nil {
		if u := e.cookieURL(); u != nil {
			parts := make([]string, 0)
			for _, c := range e.CookieJar.Cookies(u) {
				parts = append(parts, c.Name+"="+c.Value)
			}
			sort.Strings(parts)
			return strings.Join(parts, "; ")
		}
	}
	now := time.Now()
	var parts []string
	for k, c := range e.cookieMap() {
		if !c.expires.IsZero() && !c.expires.After(now) {
			delete(e.cookies, k)
			continue
		}
		parts = append(parts, k+"="+c.value)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

func (e *MoeEngine) setCookie(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	// 共享 CookieJar 时，直接以标准库解析 Set-Cookie 并写入 jar，
	// 使 document.cookie 与 HTTP 请求的 Cookie 头保持同源同步。
	if e.CookieJar != nil {
		if u := e.cookieURL(); u != nil {
			resp := &http.Response{Header: http.Header{"Set-Cookie": {raw}}}
			cs := resp.Cookies()
			if len(cs) > 0 {
				e.CookieJar.SetCookies(u, cs)
			}
			e.persistCookies()
			return
		}
	}
	segs := strings.Split(raw, ";")
	first := strings.TrimSpace(segs[0])
	eq := strings.IndexByte(first, '=')
	if eq <= 0 {
		return
	}
	name := strings.TrimSpace(first[:eq])
	val := strings.TrimSpace(first[eq+1:])
	var entry cookieEntry
	entry.value = val
	for _, s := range segs[1:] {
		s = strings.TrimSpace(s)
		low := strings.ToLower(s)
		switch {
		case strings.HasPrefix(low, "max-age="):
			sec, err := strconv.Atoi(strings.TrimSpace(s[8:]))
			if err == nil {
				if sec <= 0 {
					entry.expires = time.Unix(0, 0)
				} else {
					entry.expires = time.Now().Add(time.Duration(sec) * time.Second)
				}
			}
		case strings.HasPrefix(low, "expires="):
			if t, err := time.Parse(time.RFC1123, strings.TrimSpace(s[8:])); err == nil {
				entry.expires = t
			}
		}
	}
	e.cookieMap()[name] = entry
	e.persistCookies()
}

// persistCookies 将当前 cookie 持久化到 Store（jar 模式从 jar 收集）。
func (e *MoeEngine) persistCookies() {
	if e.Store == nil {
		return
	}
	m := make(map[string]string)
	if e.CookieJar != nil {
		if u := e.cookieURL(); u != nil {
			for _, c := range e.CookieJar.Cookies(u) {
				m[c.Name] = c.Value
			}
		}
	} else {
		for k, c := range e.cookies {
			m[k] = c.value
		}
	}
	e.Store.Save("cookie", e.storageOrigin(), m)
}

