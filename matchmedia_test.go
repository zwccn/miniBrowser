package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/js"
)

// TestMatchMedia 覆盖 CSSOM View window.matchMedia / MediaQueryList：
// matches 实时求值、media 属性、change 事件（含旧版 addListener）以及视口变化响应。
func TestMatchMedia(t *testing.T) {
	const src = `<html><head><title>init</title></head><body><script>
		var mq = window.matchMedia('(min-width: 600px)');
		var changes = [];
		function record(s) { changes.push(s); document.title = changes.join(','); }
		mq.addEventListener('change', function(e) {
			record('evt:' + e.matches + ':' + e.media);
		});
		mq.addListener(function(e) { record('legacy:' + e.matches); });
		var res = [
			mq.media,
			mq.matches,
			window.matchMedia('(prefers-reduced-motion: reduce)').matches,
			window.matchMedia('(prefers-color-scheme: dark)').matches,
			changes.join(',')
		].join('|');
		document.title = res;
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	eng.SetOnScriptError(func(err error) { t.Logf("JS 异常: %v", err) })
	vw, vh, dark := 800.0, 600.0, false
	eng.SetViewport(func() (float64, float64) { return vw, vh })
	eng.SetMediaEnv(func() css.MediaEnv {
		return css.MediaEnv{ViewportW: vw, ViewportH: vh, DarkMode: dark}
	})
	for _, sc := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(sc); err != nil {
			t.Fatal(err)
		}
	}
	want := "(min-width: 600px)|true|false|false|"
	if got := doc.Title(); got != want {
		t.Fatalf("初始 matchMedia 结果异常:\n got=%s\nwant=%s", got, want)
	}

	// 缩小视口跨过 600px 边界，应触发 change（addEventListener + addListener 各一次）。
	vw = 400
	eng.NotifyMediaQueryChange()
	got, err := eng.Exec(`window.matchMedia('(min-width: 600px)').matches`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "false" {
		t.Fatalf("视口变化后 matches 应为 false，实际 %s", got)
	}
	if got := doc.Title(); got != "evt:false:(min-width: 600px),legacy:false" {
		t.Fatalf("change 事件未正确派发，实际 %q", got)
	}

	// 切回宽视口 + 深色模式，验证再次翻转与 DarkMode 生效。
	vw, dark = 900, true
	eng.NotifyMediaQueryChange()
	got, err = eng.Exec(`window.matchMedia('(prefers-color-scheme: dark)').matches`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "true" {
		t.Fatalf("DarkMode 下 prefers-color-scheme: dark 应为 true，实际 %s", got)
	}
}
