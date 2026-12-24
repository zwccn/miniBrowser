package main

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"gobrowser/internal/dom"
	"gobrowser/internal/js"
)

// TestCookieChallengeRoundTrip 模拟 CDN 的 JS Cookie 校验挑战：
// 首次请求返回设 Cookie + location.reload() 的挑战页，重载请求携带 Cookie 后返回真实内容。
// 覆盖 document.cookie -> 共享 CookieJar -> HTTPLoader 请求头的完整链路。
func TestCookieChallengeRoundTrip(t *testing.T) {
	const cookieName = "ge_js_validator_752"
	const cookieVal = "1798115908@752@deadbeef"
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		c, err := r.Cookie(cookieName)
		if err == nil && c.Value == cookieVal {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>challenge passed</title></head><body>OK</body></html>`))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title></title><script>
			document.cookie = "` + cookieName + `=` + cookieVal + `; path=/; max-age=60000";
			window.location.reload();
		</script></head><body></body></html>`))
	}))
	defer srv.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	ld, _ := loaderFor(srv.URL, jar)

	// 第一次请求：拿到挑战页。
	first, err := ld.Fetch(srv.URL)
	if err != nil {
		t.Fatalf("首次请求失败: %v", err)
	}
	if !strings.Contains(string(first), "location.reload") {
		t.Fatalf("期望挑战页含 location.reload，实际: %s", first)
	}

	// 执行挑战页脚本，验证 document.cookie 写入 jar 且 reload 触发导航回调。
	doc, err := dom.Parse(string(first))
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	eng.SetLocation(srv.URL)
	eng.SetCookieJar(jar)
	var navigated string
	eng.SetNavigator(func(href string) { navigated = href }, nil)
	for _, sc := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(sc); err != nil {
			t.Fatalf("执行挑战页脚本失败: %v", err)
		}
	}
	if navigated != srv.URL {
		t.Fatalf("reload 应触发导航到 %s，实际 %q", srv.URL, navigated)
	}

	// 第二次请求：HTTPLoader 应自动携带 jar 中的 Cookie。
	second, err := ld.Fetch(navigated)
	if err != nil {
		t.Fatalf("重载请求失败: %v", err)
	}
	if !strings.Contains(string(second), "challenge passed") {
		t.Fatalf("重载未通过 Cookie 校验，实际: %s", second)
	}
	if hits != 2 {
		t.Fatalf("期望 2 次请求，实际 %d", hits)
	}
}
