package main

import (
	"testing"

	"gobrowser/internal/dom"
	"gobrowser/internal/js"
)

type memBackend struct {
	data map[string]map[string]string
	saved int
}

func (m *memBackend) Load(kind, origin string) map[string]string {
	if m.data == nil {
		return nil
	}
	return m.data[kind+"|"+origin]
}

func (m *memBackend) Save(kind, origin string, d map[string]string) {
	if m.data == nil {
		m.data = make(map[string]map[string]string)
	}
	cp := make(map[string]string, len(d))
	for k, v := range d {
		cp[k] = v
	}
	m.data[kind+"|"+origin] = cp
	m.saved++
}

func TestP7BWebStorageAndCookies(t *testing.T) {
	const src = `<html><head><title>init</title></head><body><script>
		localStorage.setItem('theme', 'dark');
		localStorage.setItem('count', '3');
		sessionStorage.setItem('tmp', 'yes');
		document.cookie = 'sid=abc; Path=/';
		document.cookie = 'old=1; Max-Age=0';
		var res = [
			localStorage.getItem('theme'), localStorage.length, localStorage.key(0),
			sessionStorage.getItem('tmp'), sessionStorage.getItem('theme') === null,
			document.cookie, localStorage.getItem('missing') === null
		].join('|');
		localStorage.removeItem('count');
		res += '|' + localStorage.length;
		localStorage.clear();
		res += '|' + localStorage.length;
		document.title = res;
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	backend := &memBackend{}
	eng := js.NewMoeEngine(doc)
	eng.Store = backend
	eng.SetLocation("https://example.com/index.html")
	eng.LoadCookies()
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	want := "dark|2|count|yes|true|sid=abc|true|1|0"
	if got := doc.Title(); got != want {
		t.Fatalf("Storage/Cookie 结果异常:\n got=%s\nwant=%s", got, want)
	}
	if backend.saved == 0 {
		t.Fatal("localStorage 未持久化到后端")
	}
	if _, ok := backend.Load("localStorage", "https://example.com")["theme"]; ok {
		t.Fatal("clear 后持久化数据未清空")
	}
}
