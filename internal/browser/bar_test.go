package browser

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gobrowser/internal/event"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

func TestNormalizeAddress(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "hello.html")
	if err := os.WriteFile(page, []byte("<h1>hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>index</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		raw, current, want string
		wantErr            bool
	}{
		{"https://example.com/a?b=1", "", "https://example.com/a?b=1", false},
		{"http://127.0.0.1:8080/", "", "http://127.0.0.1:8080/", false},
		{"file:///" + filepath.ToSlash(page), "", page, false},
		{page, "", page, false},
		{"hello.html", page, page, false},
		{dir, "", filepath.Join(dir, "index.html"), false},
		{"example.com", "", "https://example.com", false},
		{"about:blank", "", "about:blank", false},
		{"", "", "", true},
		{"http://", "", "", true},
		{"missing_file_xyz.html", "", "", true},
		{"missing-dir-xyz" + string(filepath.Separator) + "page.html", "", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeAddress(tc.raw, tc.current)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeAddress(%q) 期望错误，得到 %q", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeAddress(%q) 意外错误: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeAddress(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestBarEditingAndSubmit(t *testing.T) {
	b := NewBar()
	b.SetAddress("https://example.com")
	var submitted string
	b.OnSubmit = func(ref string) { submitted = ref }

	b.Focus()
	if !b.Focused || !b.Selected || b.Caret != len([]rune("https://example.com")) {
		t.Fatalf("Focus 状态异常: focused=%v selected=%v caret=%d", b.Focused, b.Selected, b.Caret)
	}
	// 聚焦即全选，直接输入新地址应替换原地址而非拼接。
	for _, r := range "/test" {
		b.HandleChar(r)
	}
	if b.Text != "/test" || b.Selected {
		t.Fatalf("全选替换异常: %q selected=%v", b.Text, b.Selected)
	}
	b.HandleKey("Backspace", "Backspace", event.Modifiers{})
	if b.Text != "/tes" {
		t.Fatalf("退格异常: %q", b.Text)
	}
	b.HandleKey("Enter", "Enter", event.Modifiers{})
	if submitted != "/tes" {
		t.Fatalf("提交地址异常: %q", submitted)
	}
	if b.Focused || b.Selected {
		t.Fatal("提交后应取消聚焦与全选")
	}
}

func TestBarSelectAllPasteAndClickCaret(t *testing.T) {
	b := NewBar()
	b.SetAddress("about:blank")
	const w = 800
	L := b.layout(w, b.Height)

	// 点击输入框首次聚焦 -> 全选
	if !b.HandlePointerDown(L.input.X+70, L.input.Y+L.input.H/2, w) {
		t.Fatal("点击输入框未被消费")
	}
	if !b.Focused || !b.Selected {
		t.Fatalf("首次点击应聚焦并全选: focused=%v selected=%v", b.Focused, b.Selected)
	}
	// 粘贴应替换 about:blank
	if !b.Paste("https://example.com/a?b=1\n") {
		t.Fatal("粘贴失败")
	}
	if b.Text != "https://example.com/a?b=1 " || b.Selected {
		t.Fatalf("粘贴替换异常: %q", b.Text)
	}
	// Ctrl+A 全选 + Backspace 清空
	b.HandleKey("a", "KeyA", event.Modifiers{Ctrl: true})
	if !b.Selected {
		t.Fatal("Ctrl+A 应全选")
	}
	b.HandleKey("Backspace", "Backspace", event.Modifiers{})
	if b.Text != "" || b.Selected {
		t.Fatalf("全选后退格应清空: %q", b.Text)
	}
	// 再次输入并点击已聚焦的输入框 -> 取消全选并定位光标
	b.InsertText("file:///C:/tmp/a.html")
	if !b.HandlePointerDown(L.input.X+10, L.input.Y+L.input.H/2, w) {
		t.Fatal("二次点击未被消费")
	}
	if b.Selected || b.Caret == len([]rune(b.Text)) {
		t.Fatalf("二次点击应定位光标: selected=%v caret=%d", b.Selected, b.Caret)
	}
	b.InsertText("X")
	if !strings.HasPrefix(b.Text, "X") {
		t.Fatalf("光标插入位置异常: %q", b.Text)
	}
}

func TestBarButtonsAndStatus(t *testing.T) {
	b := NewBar()
	b.SetAddress("demo.html")
	var hits []string
	b.OnBack = func() { hits = append(hits, "back") }
	b.OnForward = func() { hits = append(hits, "forward") }
	b.OnReload = func() { hits = append(hits, "reload") }
	b.OnSubmit = func(ref string) { hits = append(hits, "submit:"+ref) }
	b.CanBack, b.CanForward = true, true

	const w = 800
	L := b.layout(w, b.Height)
	center := func(r paint.Rect) (float64, float64) { return r.X + r.W/2, r.Y + r.H/2 }
	for _, btn := range []struct {
		r    paint.Rect
		want string
	}{
		{L.back, "back"}, {L.forward, "forward"}, {L.reload, "reload"}, {L.goBtn, "submit:demo.html"},
	} {
		x, y := center(btn.r)
		if !b.HandlePointerDown(x, y, w) {
			t.Fatalf("点击 %s 未被消费", btn.want)
		}
	}
	if strings.Join(hits, ",") != "back,forward,reload,submit:demo.html" {
		t.Fatalf("按钮命中异常: %v", hits)
	}

	b.SetStatus("找不到本地文件", true)
	b.Focus()
	if b.Status != "" || !b.Focused {
		t.Fatalf("聚焦时状态未重置: status=%q focused=%v", b.Status, b.Focused)
	}
	b.HandleChar('x')
	b.HandleKey("Escape", "Escape", event.Modifiers{})
	if b.Focused || b.Text != "demo.html" {
		t.Fatalf("Escape 未恢复地址: focused=%v text=%q", b.Focused, b.Text)
	}
}

// TestBarVisualPreview 生成地址栏与页面组合的 PNG，供目视核验布局。
func TestBarVisualPreview(t *testing.T) {
	if os.Getenv("GBAR_PREVIEW") == "" {
		t.Skip("设置 GBAR_PREVIEW=1 以导出地址栏预览 PNG")
	}
	fonts, err := render.NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	b := NewBar()
	b.SetAddress("https://example.com/docs/index.html")
	b.CanBack = true
	b.Focus()
	const w, h, bh = 800, 520, 44
	page := []paint.Command{
		{Kind: paint.CmdRect, Rect: paint.Rect{X: 0, Y: 0, W: w, H: h - bh}, Color: rgb("#fafbfd")},
		textCmd(paint.Rect{X: 24, Y: 24, W: 400, H: 30}, "Page viewport starts below the address bar", "#1b2430", 18, true),
	}
	for i := range page {
		page[i].Shift(0, bh)
	}
	cmds := append(page, b.Commands(w, h, fonts)...)
	img := render.NewSurface(fonts).RenderToImage(cmds, w, h)
	out := filepath.Join(os.TempDir(), "gobrowser_address_bar_preview.png")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	t.Logf("预览已导出: %s", out)
}
