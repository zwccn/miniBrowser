// gobrowser 是一个纯 Go、零 CGO 的轻量级浏览器最小闭环示例（T0~T7）。
// 数据链路：HTML -> DOM <-> JS -> CSSOM -> Layout -> Render Tree -> Draw Commands -> ggcanvas -> GPU。
package main

import (
	"flag"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"gobrowser/internal/base"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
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

// resolveBaseRef 返回考虑 <base href> 后的资源基准路径。
func resolveBaseRef(doc *dom.Document, pageRef string) string {
	ref := pageRef
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.ElementNode && n.Tag == "base" {
			if href := n.AttrValue("href"); href != "" {
				ref = base.ResolveURL(pageRef, href)
			}
		}
	})
	return ref
}

func main() {
	htmlPath := flag.String("html", "", "本地 HTML 文件路径")
	htmlURL := flag.String("url", "", "从 HTTP(S) URL 加载 HTML")
	gpuAPI := flag.String("gpu", "software", "图形后端: auto | vulkan | dx12 | software")
	pngOut := flag.String("png", "", "离屏渲染导出 PNG 路径（指定后不启动窗口）")
	winWFlag := flag.Int("width", 800, "视口宽度")
	winHFlag := flag.Int("height", 600, "视口高度")
	fontPath := flag.String("font", "", "CJK 字体文件（TTF/TTC）；留空则自动探测系统字体")
	virtualTime := flag.Int("virtual-time", 0, "离屏模式下推进的虚拟时间（毫秒），用于执行 setTimeout/setInterval")
	flag.Parse()
	winW, winH := *winWFlag, *winHFlag

	var loader base.Loader
	var imageLoader base.ImageLoader
	var pageRef string
	if *htmlURL != "" {
		httpLoader := base.NewHTTPLoader()
		httpLoader.Base = *htmlURL
		loader, imageLoader, pageRef = httpLoader, httpLoader, *htmlURL
	} else if *htmlPath != "" {
		abs, err := filepath.Abs(*htmlPath)
		if err != nil {
			log.Fatalf("获取 HTML 绝对路径失败: %v", err)
		}
		fl := base.NewFileLoader(filepath.Dir(abs))
		loader, imageLoader, pageRef = fl, fl, abs
	} else {
		fl := base.NewFileLoader("")
		loader, imageLoader, pageRef = fl, fl, ""
	}
	src := loadSource(*htmlPath, *htmlURL, loader)

	// 字体、渲染表面、基础服务
	fonts, err := render.NewFontBookWithCJK(*fontPath)
	if err != nil {
		log.Fatalf("初始化字体失败: %v", err)
	}
	defer fonts.Close()
	if fonts.HasCJK() {
		log.Printf("CJK 字体已启用: %s", *fontPath)
	} else {
		log.Println("未找到系统 CJK 字体，仅使用内嵌拉丁字库")
	}
	surface := render.NewSurface(fonts)
	var player base.MediaPlayer = base.NoopMediaPlayer{}
	_ = player

	// 解析 DOM 一次，后续由 JS 原地变更；OnDirty 标记需要在下一帧重排
	doc, err := dom.Parse(src)
	if err != nil {
		log.Fatalf("解析 HTML 失败: %v", err)
	}
	baseRef := resolveBaseRef(doc, pageRef)
	assets := render.NewAssetBook(imageLoader, baseRef)
	dirty := true
	doc.OnDirty = func() { dirty = true }
	disp := event.NewDispatcher(doc)
	event.InstallFormDefaults(disp)

	// 按文档顺序执行内联与外链脚本（moejs 桥接 DOM），脚本变更会触发 doc.MarkDirty
	engine := js.NewMoeEngine(doc)
	engine.ImageResolver = func(src string) image.Image {
		img, _, _, ok := assets.LoadImage(src)
		if !ok {
			return nil
		}
		return img
	}
	engine.SetDispatcher(disp)
	engine.SetOnScriptError(func(err error) { log.Printf("JS 异常: %v", err) })
	for _, s := range js.CollectScripts(doc) {
		code := s.Code
		if s.Src != "" {
			url := base.ResolveURL(baseRef, s.Src)
			data, err := loader.Fetch(url)
			if err != nil {
				log.Printf("加载外链脚本失败 (%s): %v", url, err)
				continue
			}
			code = string(data)
		}
		if _, err := engine.ExecNamed(s.Name, code); err != nil {
			log.Printf("执行脚本失败 (%s): %v", s.Name, err)
		}
	}

	log.Println("=== DOM Tree ===")
	log.Println("\n" + doc.Dump())
	log.Printf("document.title = %q", doc.Title())

	// 当前 DOM -> 绘制指令
	pipeline := func(w, h int) []paint.Command {
		styles := css.NewEngineWithLoader(doc, loader, baseRef).ComputeWithViewport(doc, float64(w), float64(h))
		lay := &layout.Engine{Measurer: fonts, Images: assets}
		boxTree := lay.Layout(doc, styles, float64(w), float64(h))
		disp.SetBoxTree(boxTree)
		return paint.Build(boxTree)
	}
	rebuild := func(w, h int) {
		surface.SetCommands(pipeline(w, h))
		dirty = false
	}

	// 离屏导出模式
	if *pngOut != "" {
		if *virtualTime > 0 {
			engine.AdvanceVirtualTime(time.Duration(*virtualTime) * time.Millisecond)
		}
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
	lastTitle := doc.Title()
	h = host.New(lastTitle, winW, winH, *gpuAPI, host.Callbacks{
		OnDraw: func(dc *gogpu.Context) {
			if title := doc.Title(); title != lastTitle {
				h.SetTitle(title)
				lastTitle = title
			}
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
		OnInput: func(ev gpucontext.InputEvent) {
			handleInputEvent(disp, ev)
		},
		OnUpdate: func(float64) {
			if engine.RunDueTimers() > 0 {
				dirty = true
			}
		},
	})

	if err := h.Run(); err != nil {
		log.Fatalf("运行窗口失败: %v", err)
	}
}

// handleInputEvent 把 gogpu 平台输入事件转换为 DOM 事件并分发。
func handleInputEvent(disp *event.Dispatcher, ev gpucontext.InputEvent) {
	switch e := ev.(type) {
	case gpucontext.PointerEvent:
		switch e.Type {
		case gpucontext.PointerMove:
			disp.HandlePointerMove(e.X, e.Y)
		case gpucontext.PointerDown:
			if e.Button == gpucontext.ButtonLeft {
				disp.HandlePointerDown(e.X, e.Y, int(e.Button), host.ModsToWeb(e.Modifiers))
			}
		case gpucontext.PointerUp:
			if e.Button == gpucontext.ButtonLeft {
				disp.HandlePointerUp(e.X, e.Y, int(e.Button), host.ModsToWeb(e.Modifiers))
			}
		case gpucontext.PointerLeave:
			disp.SetHover(nil, e.X, e.Y)
		}
	case gpucontext.KeyEvent:
		key, code := host.KeyToWeb(e.Key)
		mods := host.ModsToWeb(e.Mods)
		if e.Pressed {
			disp.HandleKeyDown(key, code, mods)
		} else {
			disp.HandleKeyUp(key, code, mods)
		}
	case gpucontext.CharEvent:
		disp.HandleChar(e.Char)
	}
}
