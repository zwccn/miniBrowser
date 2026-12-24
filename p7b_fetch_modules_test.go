package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gobrowser/internal/dom"
	"gobrowser/internal/js"
)

type stubFetcher struct {
	bodies map[string]string
}

func (s *stubFetcher) fetch(ref string) (int, map[string]string, []byte, error) {
	if body, ok := s.bodies[ref]; ok {
		return 200, map[string]string{"content-type": "application/json"}, []byte(body), nil
	}
	return 404, map[string]string{}, nil, fmt.Errorf("not found: %s", ref)
}

func TestP7BURLAndFetch(t *testing.T) {
	const src = `<html><head><title>init</title></head><body><script>
		var u = new URL('https://example.com:8443/a/b?x=1&y=2#top');
		var sp = u.searchParams;
		sp.append('z', '3');
		sp.set('x', '9');
		var info = [u.host, u.pathname, u.hash, sp.get('x'), sp.getAll('y').length, u.search].join('|');
		fetch('/api/data').then(function (r) {
			return r.json().then(function (j) {
				document.title = info + '|' + r.status + '|' + r.ok + '|' + j.n;
			});
		});
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	eng.SetLocation("https://example.com/index.html")
	f := &stubFetcher{bodies: map[string]string{"https://example.com/api/data": `{"n":42}`}}
	eng.Fetcher = f.fetch
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	want := "example.com:8443|/a/b|#top|9|1|?x=9&y=2&z=3|200|true|42"
	if got := doc.Title(); got != want {
		t.Fatalf("URL/fetch 结果异常:\n got=%s\nwant=%s", got, want)
	}
}

func TestP7BXMLHttpRequest(t *testing.T) {
	const src = `<html><head><title>init</title></head><body><script>
		var sync = new XMLHttpRequest();
		sync.open('GET', '/api/data', false);
		sync.responseType = 'json';
		sync.send();
		var a = sync.status + ':' + sync.response.n;
		var async = new XMLHttpRequest();
		async.open('GET', '/api/data', true);
		async.responseType = 'json';
		async.addEventListener('load', function () {
			document.title = a + '|' + async.status + ':' + async.response.n;
		});
		async.send();
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	eng.SetLocation("https://example.com/index.html")
	f := &stubFetcher{bodies: map[string]string{"https://example.com/api/data": `{"n":7}`}}
	eng.Fetcher = f.fetch
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	eng.AdvanceVirtualTime(10 * time.Millisecond)
	if got := doc.Title(); got != "200:7|200:7" {
		t.Fatalf("XHR 结果异常: %q", got)
	}
}

func TestP7BESModulesAndImportMap(t *testing.T) {
	const src = `<html><head><title>init</title>
	<script type="importmap">{"imports":{"util":"/lib/util.js"}}</script>
	</head><body>
	<script type="module">
		import { double } from 'util';
		import { add } from './sub.js';
		document.title = 'mod:' + double(21) + ':' + add(1, 2);
	</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	eng.SetLocation("https://example.com/index.html")
	eng.SetModuleLoader(func(ref string) (string, error) {
		switch ref {
		case "https://example.com/lib/util.js":
			return "export const double = n => n * 2;", nil
		case "https://example.com/sub.js":
			return "export const add = (a, b) => a + b;", nil
		}
		return "", fmt.Errorf("unexpected module: %s", ref)
	})
	for _, raw := range js.CollectImportMaps(doc) {
		if err := eng.SetImportMap(raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, sc := range js.CollectModuleScripts(doc) {
		if _, err := eng.ExecModule(sc.Name, sc.Code, "https://example.com/index.html"); err != nil {
			t.Fatal(err)
		}
	}
	if got := doc.Title(); got != "mod:42:3" {
		t.Fatalf("ES Module 结果异常: %q", got)
	}
}

func TestP7BImportMapBareSpecifierError(t *testing.T) {
	const src = `<html><head><title>init</title></head><body>
	<script type="module">
		import { x } from 'not-mapped';
		document.title = String(x);
	</script></body></html>`
	doc, _ := dom.Parse(src)
	eng := js.NewMoeEngine(doc)
	eng.SetLocation("https://example.com/index.html")
	eng.SetModuleLoader(func(ref string) (string, error) {
		return "", fmt.Errorf("unexpected module: %s", ref)
	})
	sc := js.CollectModuleScripts(doc)[0]
	_, err := eng.ExecModule(sc.Name, sc.Code, "https://example.com/index.html")
	if err == nil && !strings.Contains(doc.Title(), "mod:") {
		t.Fatal("未映射的裸模块名应解析失败")
	}
}
