package js

import (
	"testing"
	"time"

	"gobrowser/internal/dom"
)

func TestTimersSetTimeoutAndArgs(t *testing.T) {
	doc, err := dom.Parse(`<html><body><p id="out">init</p></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewMoeEngine(doc)
	now := time.Unix(0, 0)
	eng.SetClock(func() time.Time { return now })

	if _, err := eng.Exec(`
		var id = setTimeout(function(a, b) {
			document.getElementById('out').textContent = a + ':' + b;
		}, 100, 'ok', 42);
		if (typeof id !== 'number' || id <= 0) throw new Error('bad timer id');
	`); err != nil {
		t.Fatal(err)
	}
	if !eng.HasTimers() {
		t.Fatal("定时器未注册")
	}
	now = now.Add(99 * time.Millisecond)
	if got := eng.RunDueTimers(); got != 0 {
		t.Fatalf("提前触发了定时器: %d", got)
	}
	now = now.Add(1 * time.Millisecond)
	if got := eng.RunDueTimers(); got != 1 {
		t.Fatalf("到期后未触发: %d", got)
	}
	if got := doc.FindByID("out").TextContent(); got != "ok:42" {
		t.Fatalf("回调参数传递错误: %q", got)
	}
	if eng.HasTimers() {
		t.Fatal("一次性定时器应自动移除")
	}
}

func TestTimersClearAndInterval(t *testing.T) {
	doc, err := dom.Parse(`<html><body><p id="n">0</p></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewMoeEngine(doc)
	now := time.Unix(0, 0)
	eng.SetClock(func() time.Time { return now })

	if _, err := eng.Exec(`
		var cancelled = setTimeout(function() {
			document.getElementById('n').textContent = 'bad';
		}, 50);
		clearTimeout(cancelled);
		var count = 0;
		var interval = setInterval(function() {
			count++;
			document.getElementById('n').textContent = String(count);
			if (count === 3) clearInterval(interval);
		}, 20);
	`); err != nil {
		t.Fatal(err)
	}
	eng.AdvanceVirtualTime(200 * time.Millisecond)
	if got := doc.FindByID("n").TextContent(); got != "3" {
		t.Fatalf("setInterval 执行次数错误: %q", got)
	}
	if eng.HasTimers() {
		t.Fatal("clearInterval 后仍有定时器残留")
	}
}

func TestCollectScriptsOrder(t *testing.T) {
	doc, err := dom.Parse(`<html><head>
		<script src="a.js"></script>
		<script type="application/json">{"x":1}</script>
	</head><body>
		<script>window.a = 1;</script>
		<script src="b.js"></script>
	</body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	scripts := CollectScripts(doc)
	if len(scripts) != 3 {
		t.Fatalf("期望 3 个经典脚本，实际 %d", len(scripts))
	}
	if scripts[0].Src != "a.js" || scripts[1].Code == "" || scripts[2].Src != "b.js" {
		t.Fatalf("脚本顺序或内容错误: %+v", scripts)
	}
}
