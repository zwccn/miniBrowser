// gobrowser 是一个纯 Go、零 CGO 的轻量级浏览器最小闭环示例（T0~T7）。
// 数据链路：HTML -> DOM <-> JS -> CSSOM -> Layout -> Render Tree -> Draw Commands -> ggcanvas -> GPU。
package main

import (
	"flag"
	"image/png"
	"log"
	"os"

	"github.com/gogpu/gogpu"
	"gobrowser/internal/base"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/host"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

const defaultHTML = `<!doctype html>
<html>
<head>
<title>GoBrowser - Hello</title>
<style>
  body { background: #ffffff; }
  h1 { color: red; }
  .note { color: #1a6dbb; font-size: 20px; }
  #status { color: #0a7d3a; font-size: 18px; }
</style>
</head>
<body>
  <h1>Hello, World!</h1>
  <p class="note" style="margin-left: 24px">Pure Go, zero CGO browser.</p>
  <p id="status">waiting for script...</p>
  <script>
    document.title = "GoBrowser - JS Ready";
    document.getElementById("status").textContent =
      "JS executed by moejs (ES2015+)";
  </script>
</body>
</html>`

func loadSource(path, url string, loader base.Loader) string {
	if url != "" {
		data, err := loader.Fetch(url)
		if err != nil {
			log.Fatalf("加载 URL 失败: %v", err)
		}
		return string(data)
	}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			log.Fatalf("读取 HTML 失败: %v", err)
		}
		return string(data)
	}
	return defaultHTML
}

func main() {
	htmlPath := flag.String("html", "", "本地 HTML 文件路径")
	htmlURL := flag.String("url", "", "从 HTTP(S) URL 加载 HTML")
	gpuAPI := flag.String("gpu", "software", "图形后端: auto | vulkan | dx12 | software")
	pngOut := flag.String("png", "", "离屏渲染导出 PNG 路径（指定后不启动窗口）")
	flag.Parse()

	src := loadSource(*htmlPath, *htmlURL, base.NewHTTPLoader())

	// 字体、渲染表面、基础服务
	fonts, err := render.NewFontBook()
	if err != nil {
		log.Fatalf("初始化字体失败: %v", err)
	}
	defer fonts.Close()
	surface := render.NewSurface(fonts)
	var player base.MediaPlayer = base.NoopMediaPlayer{}
	_ = player

	// 解析 DOM 一次，后续由 JS 原地变更；OnDirty 标记需要在下一帧重排
	doc, err := dom.Parse(src)
	if err != nil {
		log.Fatalf("解析 HTML 失败: %v", err)
	}
	dirty := true
	doc.OnDirty = func() { dirty = true }

	// 执行内联脚本（moejs 桥接 DOM），脚本变更会触发 doc.MarkDirty
	engine := js.NewMoeEngine(doc)
	engine.SetOnScriptError(func(err error) { log.Printf("JS 异常: %v", err) })
	for _, code := range js.ExtractScripts(doc) {
		if _, err := engine.Exec(code); err != nil {
			log.Printf("执行脚本失败: %v", err)
		}
	}

	log.Println("=== DOM Tree ===")
	log.Println("\n" + doc.Dump())
	log.Printf("document.title = %q", doc.Title())

	const winW, winH = 800, 600

	// 当前 DOM -> 绘制指令
	pipeline := func(w, h int) []paint.Command {
		styles := css.NewEngine(doc).Compute(doc)
		lay := &layout.Engine{Measurer: fonts}
		boxTree := lay.Layout(doc, styles, float64(w), float64(h))
		return paint.Build(boxTree)
	}
	rebuild := func(w, h int) {
		surface.SetCommands(pipeline(w, h))
		dirty = false
	}

	// 离屏导出模式
	if *pngOut != "" {
		rebuild(winW, winH)
		img := surface.RenderToImage(pipeline(winW, winH), winW, winH)
		f, err := os.Create(*pngOut)
		if err != nil {
			log.Fatalf("创建 PNG 失败: %v", err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			log.Fatalf("编码 PNG 失败: %v", err)
		}
		log.Printf("已导出: %s", *pngOut)
		return
	}

	var h *host.Host
	h = host.New(doc.Title(), winW, winH, *gpuAPI, host.Callbacks{
		OnDraw: func(dc *gogpu.Context) {
			if dirty {
				rebuild(dc.Width(), dc.Height())
			}
			if err := surface.Draw(h.App().GPUContextProvider(), dc); err != nil {
				log.Printf("绘制失败: %v", err)
			}
		},
		OnResize: func(w, h int) {
			dirty = true
		},
	})

	if err := h.Run(); err != nil {
		log.Fatalf("运行窗口失败: %v", err)
	}
}
