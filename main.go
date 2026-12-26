// gobrowser 是一个纯 Go、零 CGO 的轻量级浏览器最小闭环示例（T0~T7 + P0~P6）。
// 数据链路：HTML -> DOM <-> JS -> CSSOM -> Layout -> Render Tree -> Draw Commands -> ggcanvas -> GPU。
package main

import (
	"flag"
	"fmt"
	"html"
	"image"
	"image/png"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"gobrowser/internal/base"
	"gobrowser/internal/browser"
	"gobrowser/internal/canvas"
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

// errorPageHTML 生成初始页面加载失败时的内置错误提示页。
func errorPageHTML(ref string, err error) string {
	return fmt.Sprintf(`<!doctype html>
<html><head><meta charset="utf-8"><title>加载失败</title>
<style>
body { font-family: sans-serif; background: #fafafa; color: #222; margin: 48px; line-height: 1.7; }
h1 { color: #c0392b; font-size: 22px; }
code { background: #eee; padding: 2px 6px; border-radius: 4px; word-break: break-all; }
</style></head><body>
<h1>页面加载失败</h1>
<p>地址：<code>%s</code></p>
<p>原因：<code>%s</code></p>
</body></html>`, html.EscapeString(ref), html.EscapeString(err.Error()))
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

// loaderFor 根据页面引用选择 HTTP 或本地文件加载器。
// jar 为跨页面共享的 CookieJar，使 document.cookie 与 HTTP 请求互通。
func loaderFor(ref string, jar http.CookieJar) (base.Loader, base.ImageLoader) {
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		h := base.NewHTTPLoader()
		h.Base = ref
		h.Jar = jar
		return h, h
	}
	dir := ""
	if strings.HasPrefix(ref, "file://") {
		if u, err := url.Parse(ref); err == nil {
			ref = u.Path
		}
	}
	if ref != "" {
		dir = filepath.Dir(ref)
	}
	f := base.NewFileLoader(dir)
	return f, f
}

// pageState 保存单页的 DOM、事件、JS、资源与导航上下文。
type pageState struct {
	doc         *dom.Document
	disp        *event.Dispatcher
	engine      *js.MoeEngine
	assets      *render.AssetBook
	loader      base.Loader
	imageLoader base.ImageLoader
	pageRef     string
	baseRef     string
	animator    *css.Animator
	pageStart   time.Time
	pipe        *incrementalPipeline // 增量样式/布局管线（复用缓存）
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
	darkMode := flag.Bool("dark-mode", false, "模拟 prefers-color-scheme: dark 媒体查询")
	logFile := flag.String("log", "", "将运行日志写入指定文件（无控制台窗口时便于排错）")
	dumpLayout := flag.Bool("dump", false, "离屏模式下输出布局盒几何（用于与 Chrome 对比）")
	profile := flag.Bool("profile", false, "输出逐帧分段渲染耗时到日志（性能诊断）")
	profileFrames := flag.Int("profile-frames", 0, "窗口模式下采集指定帧分段耗时后自动退出（0 为不限）")
	noBackdrop := flag.Bool("no-backdrop", false, "关闭静态背景段合成缓存（A/B 对比用）")
	flag.Parse()
	winW, winH := *winWFlag, *winHFlag
	if *logFile != "" {
		f, err := os.OpenFile(*logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			log.Fatalf("打开日志文件失败: %v", err)
		}
		defer f.Close()
		log.SetOutput(f)
	}

	// 字体、渲染表面、基础服务
	fonts, err := render.NewFontBookWithCJK(*fontPath)
	if err != nil {
		log.Fatalf("初始化字体失败: %v", err)
	}
	defer fonts.Close()
	// line-height: normal 按元素自身字体的 hhea 指标解析（与 Chrome 一致）。
	css.SetLineHeightProvider(func(family string, size float64, weight int, italic bool) float64 {
		return fonts.NormalLineHeight(family, size, weight, italic)
	})
	if fonts.HasCJK() {
		log.Printf("CJK 字体已启用: %s", *fontPath)
	} else {
		log.Println("未找到系统 CJK 字体，仅使用内嵌拉丁字库")
	}
	surface := render.NewSurface(fonts)
	surface.DisableBackdrop = *noBackdrop
	var player base.MediaPlayer = base.NoopMediaPlayer{}
	_ = player

	// 初始页面引用与源码
	var initialRef, initialSrc string
	if *htmlURL != "" {
		initialRef = *htmlURL
	} else if *htmlPath != "" {
		abs, err := filepath.Abs(*htmlPath)
		if err != nil {
			log.Fatalf("获取 HTML 绝对路径失败: %v", err)
		}
		initialRef = abs
	} else {
		initialSrc = defaultHTML
	}

	var diskStore js.StorageBackend
	if *pngOut == "" {
		diskStore = browser.NewDiskStorage()
	}
	// 进程级共享 CookieJar：document.cookie 写入与 HTTP 请求同源互通，
	// 使 Cookie 校验挑战页（set-cookie + location.reload）能正常通过。
	cookieJar, _ := cookiejar.New(nil)

	var dirty = true
	var cur *pageState
	var pendingNav string
	var pendingFromHistory bool
	var pendingRAF []func()
	var hist []string
	var histIdx int

	// history 栈：初始条目为当前页引用（本地默认页为空串）。
	hist = []string{initialRef}
	histIdx = 0

	pushHistory := func(ref string) {
		if histIdx >= 0 && histIdx < len(hist) && hist[histIdx] == ref {
			return
		}
		hist = append(hist[:histIdx+1], ref)
		histIdx = len(hist) - 1
	}
	goHistory := func(delta int) int {
		idx := histIdx + delta
		if idx < 0 || idx >= len(hist) {
			return len(hist)
		}
		histIdx = idx
		pendingNav = hist[idx]
		pendingFromHistory = true
		return len(hist)
	}
	historyControl := func(op, ref string, arg int) int {
		switch op {
		case "length":
			return len(hist)
		case "back":
			return goHistory(-1)
		case "forward":
			return goHistory(1)
		case "go":
			return goHistory(arg)
		case "push":
			pushHistory(ref)
		case "replace":
			if histIdx >= 0 && histIdx < len(hist) {
				hist[histIdx] = ref
			}
		}
		return len(hist)
	}

	// loadPage 构建单页完整上下文；ref 为空表示使用初始源码。
	loadPage := func(ref string, src string) error {
		if ref == "" {
			// 无来源参数时使用内置默认页。
			src = defaultHTML
		} else if src == "" {
			ld, _ := loaderFor(ref, cookieJar)
			data, err := ld.Fetch(ref)
			if err != nil {
				log.Printf("加载页面失败 (%s): %v", ref, err)
				return err
			}
			src = string(data)
		}
		ld, imgLd := loaderFor(ref, cookieJar)
		doc, err := dom.Parse(src)
		if err != nil {
			log.Printf("解析 HTML 失败: %v", err)
			return err
		}
		baseRef := resolveBaseRef(doc, ref)
		assets := render.NewAssetBook(imgLd, baseRef)
		s := &pageState{
			doc:         doc,
			assets:      assets,
			loader:      ld,
			imageLoader: imgLd,
			pageRef:     ref,
			baseRef:     baseRef,
		}
		s.doc.OnDirty = func() { dirty = true }
		s.disp = event.NewDispatcher(doc)
		event.InstallFormDefaults(s.disp)
		s.engine = js.NewMoeEngine(doc)
		s.engine.ImageResolver = func(src string) image.Image {
			img, _, _, ok := assets.LoadImage(src)
			if !ok {
				return nil
			}
			return img
		}
		s.engine.CanvasRasterizer = func(sf *canvas.Surface) image.Image {
			return render.RenderCanvas(sf, fonts)
		}
		s.engine.Fetcher = func(target string) (int, map[string]string, []byte, error) {
			rl, ok := ld.(base.ResponseLoader)
			if !ok {
				return 0, nil, nil, fmt.Errorf("当前加载器不支持 fetch/XHR")
			}
			status, hdr, body, err := rl.FetchResponse(target)
			headers := make(map[string]string, len(hdr))
			for k, v := range hdr {
				if len(v) > 0 {
					headers[strings.ToLower(k)] = v[0]
				}
			}
			return status, headers, body, err
		}
		s.engine.SetModuleLoader(func(target string) (string, error) {
			data, err := ld.Fetch(target)
			return string(data), err
		})
		s.engine.SetDispatcher(s.disp)
		s.engine.SetOnScriptError(func(err error) { log.Printf("JS 异常: %v", err) })
		s.engine.SetLocation(ref)
		s.engine.Store = diskStore
		s.engine.SetCookieJar(cookieJar)
		s.engine.LoadCookies()
		s.engine.SetViewport(func() (float64, float64) { return float64(winW), float64(winH) })
		s.engine.SetMediaEnv(func() css.MediaEnv {
			return css.MediaEnv{ViewportW: float64(winW), ViewportH: float64(winH), DarkMode: *darkMode}
		})
		s.engine.SetNavigator(
			func(href string) { pendingNav = base.ResolveURL(s.pageRef, href) },
			historyControl,
		)
		s.engine.SetFrameScheduler(func(fn func()) { pendingRAF = append(pendingRAF, fn) })

		// 首次布局：使脚本（含 load/DOMContentLoaded 回调）能读取正确的滚动与几何信息。
		vp := layout.Rect{X: 0, Y: 0, W: float64(winW), H: float64(winH)}
		initEnv := css.MediaEnv{ViewportW: float64(winW), ViewportH: float64(winH), DarkMode: *darkMode}
		cssEngine := css.NewEngineWithEnv(doc, ld, baseRef, initEnv)
		s.animator = css.NewAnimator(cssEngine.Keyframes())
		s.pageStart = time.Now()
		fonts.ClearCustomFonts()
		render.ClearGradientCache()
		render.ClearBackdropCache()
		render.ClearTextCache()
		render.ClearTextFillCache()
		render.ClearRoundRectCache()
		render.ClearBorderCache()
		loadFontFaces(fonts, cssEngine.FontFaces(), ld, baseRef)
		initStyles, initPseudos := cssEngine.ComputeWithPseudo(doc, float64(winW), float64(winH))
		s.animator.Apply(doc, initStyles, 0)
		s.engine.SetStyleProvider(func(n *dom.Node) (css.ComputedStyle, bool) {
			st, ok := initStyles[n]
			return st, ok
		})
		s.engine.SetTextMeasurer(func(s string, fontSize float64, fontWeight int) float64 {
			w, _ := fonts.MeasureText(s, fontSize, fontWeight)
			return w
		})
		// document.write 动态注入的 <script>/<link>/<style> 同步加载执行。
		s.engine.SetDocumentWrite(func(items []js.DocWriteItem) {
			for _, it := range items {
				code := it.Code
				if it.Src != "" {
					target := base.ResolveURL(baseRef, it.Src)
					data, err := ld.Fetch(target)
					if err != nil {
						log.Printf("document.write 加载失败 (%s): %v", target, err)
						continue
					}
					code = string(data)
					if it.Kind == "style" {
						cssEngine.AppendStyleText(code)
					} else if _, err := s.engine.ExecNamed(target, code); err != nil {
						log.Printf("执行脚本失败 (%s): %v", target, err)
					}
					continue
				}
				if it.Kind == "style" {
					cssEngine.AppendStyleText(code)
				} else if _, err := s.engine.ExecNamed("document-write.js", code); err != nil {
					log.Printf("执行脚本失败 (document-write.js): %v", err)
				}
			}
		})
		initBox := (&layout.Engine{Measurer: fonts, Images: assets, PseudoStyles: initPseudos, Baseline: fonts.FontAscentDescent}).Layout(doc, initStyles, float64(winW), float64(winH))
		s.disp.Viewport = &vp
		s.disp.SetBoxTree(initBox)
		// 播种增量管线：复用已编译样式表与首帧样式/布局缓存。
		s.pipe = &incrementalPipeline{
			doc:        doc,
			loader:     ld,
			baseRef:    baseRef,
			Measurer:   fonts,
			Images:     assets,
			Baseline:   fonts.FontAscentDescent,
			cssEngine:  cssEngine,
			styleSig:   styleSignature(doc),
			prevStyles: initStyles,
			prevPseudo: initPseudos,
			prevBox:    initBox,
			prevW:      winW,
			prevH:      winH,
		}

		s.disp.OnScroll = func(*dom.Node) {
			dirty = true
			s.engine.DispatchWindowEvent("scroll", nil)
		}
		s.disp.OnLinkClick = func(href string) {
			target := base.ResolveURL(s.pageRef, href)
			if frag, same := samePageFragment(s.pageRef, target); same {
				s.engine.SetHash("#" + frag)
				return
			}
			pendingNav = target
		}

		for _, sc := range js.CollectScripts(doc) {
			code := sc.Code
			if sc.Src != "" {
				urlStr := base.ResolveURL(baseRef, sc.Src)
				data, err := ld.Fetch(urlStr)
				if err != nil {
					log.Printf("加载外链脚本失败 (%s): %v", urlStr, err)
					continue
				}
				code = string(data)
			}
			if _, err := s.engine.ExecNamed(sc.Name, code); err != nil {
				log.Printf("执行脚本失败 (%s): %v", sc.Name, err)
			}
		}
		for _, raw := range js.CollectImportMaps(doc) {
			if err := s.engine.SetImportMap(raw); err != nil {
				log.Printf("解析 importmap 失败: %v", err)
			}
		}
		for _, sc := range js.CollectModuleScripts(doc) {
			code := sc.Code
			scriptBase := baseRef
			if sc.Src != "" {
				scriptBase = base.ResolveURL(baseRef, sc.Src)
				data, err := ld.Fetch(scriptBase)
				if err != nil {
					log.Printf("加载 ES 模块失败 (%s): %v", scriptBase, err)
					continue
				}
				code = string(data)
			}
			if _, err := s.engine.ExecModule(sc.Name, code, scriptBase); err != nil {
				log.Printf("执行 ES 模块失败 (%s): %v", sc.Name, err)
			}
		}
		s.engine.DispatchWindowEvent("DOMContentLoaded", nil)
		s.engine.DispatchWindowEvent("load", nil)

		log.Println("=== DOM Tree ===")
		log.Println("\n" + doc.Dump())
		log.Printf("document.title = %q", doc.Title())
		cur = s
		dirty = true
		return nil
	}

	// 窗口模式地址栏；离屏 PNG 模式不显示。
	bar := browser.NewBar()
	// FPS 性能面板：F12 切换，右上角 HUD 覆盖层（不参与页面布局）。
	fps := &browser.FPSMeter{}
	bar.OnBack = func() { historyControl("back", "", 0) }
	bar.OnForward = func() { historyControl("forward", "", 0) }
	bar.OnReload = func() {
		if cur != nil {
			pendingNav = cur.pageRef
		}
	}
	bar.OnSubmit = func(raw string) {
		if cur == nil {
			return
		}
		ref, err := browser.NormalizeAddress(raw, cur.pageRef)
		if err != nil {
			bar.SetStatus(err.Error(), true)
			return
		}
		if frag, same := samePageFragment(cur.pageRef, ref); same {
			cur.engine.SetHash("#" + frag)
			bar.SetAddress(cur.pageRef)
			return
		}
		pendingNav = ref
	}

	dumped := false
	pipeline := func(w, h int) []paint.Command {
		vp := layout.Rect{X: 0, Y: 0, W: float64(w), H: float64(h)}
		env := css.MediaEnv{ViewportW: float64(w), ViewportH: float64(h), DarkMode: *darkMode}
		cur.disp.SyncValidity()
		fr := cur.pipe.Frame(w, h, env, func(styles map[*dom.Node]css.ComputedStyle) bool {
			if cur.animator == nil {
				return false
			}
			now := 0.0
			if !cur.pageStart.IsZero() {
				now = time.Since(cur.pageStart).Seconds()
			}
			return cur.animator.Apply(cur.doc, styles, now)
		})
		cur.engine.SetStyleProvider(func(n *dom.Node) (css.ComputedStyle, bool) {
			st, ok := fr.Styles[n]
			return st, ok
		})
		cur.disp.Viewport = &vp
		cur.disp.SetBoxTree(fr.Box)
		if *dumpLayout && !dumped {
			dumped = true
			dumpBoxes(fr.Box)
		}
		cmds := paint.Build(fr.Box, paint.Rect{X: vp.X, Y: vp.Y, W: vp.W, H: vp.H})
		if pop, ok := cur.disp.SelectPopup(); ok {
			cmds = append(cmds, paint.Command{
				Kind:          paint.CmdSelectPopup,
				Rect:          paint.Rect{X: pop.Rect.X, Y: pop.Rect.Y, W: pop.Rect.W, H: pop.Rect.H},
				SelectOptions: pop.Options, SelectSelected: pop.Selected, SelectItemH: pop.ItemH,
				SelectScrollOffset: pop.ScrollOffset, SelectTotal: pop.Total,
			})
		}
		return cmds
	}
	var pageCmds []paint.Command
	rebuild := func(w, h int) []paint.Command {
		pageCmds = pipeline(w, h)
		dirty = false
		// 布局已就绪，投递 ResizeObserver / IntersectionObserver / MutationObserver 回调。
		if cur != nil {
			cur.engine.FlushObservers()
		}
		return pageCmds
	}
	var cmdsBuf []paint.Command // 复用缓冲，避免每帧分配整页指令数组
	refreshCommands := func(winWidth, totalH int) {
		if cap(cmdsBuf) < len(pageCmds) {
			cmdsBuf = make([]paint.Command, len(pageCmds))
		}
		cmds := cmdsBuf[:len(pageCmds)]
		copy(cmds, pageCmds)
		for i := range cmds {
			cmds[i].Shift(0, float64(bar.Height))
		}
		cmds = append(cmds, bar.Commands(winWidth, totalH, fonts)...)
		cmds = append(cmds, fps.Commands(winWidth, bar.Height)...)
		surface.SetCommands(cmds)
	}

	initErr := loadPage(initialRef, initialSrc)
	if initErr != nil {
		log.Printf("初始页面加载失败，使用错误提示: %v", initErr)
		// 兜底加载内置错误页，保证 cur 非空，窗口与离屏模式都能正常显示或退出。
		// 传入 initialRef 作为 pageRef 且 src 非空，不会再次发起网络请求。
		if fallbackErr := loadPage(initialRef, errorPageHTML(initialRef, initErr)); fallbackErr != nil {
			log.Fatalf("加载错误提示页失败: %v", fallbackErr)
		}
		bar.SetStatus(initErr.Error(), true)
	}
	bar.SetAddress(cur.pageRef)

	flushRAF := func() {
		if len(pendingRAF) > 0 {
			frames := pendingRAF
			pendingRAF = nil
			for _, fn := range frames {
				fn()
			}
		}
	}

	// 离屏导出模式
	if *pngOut != "" {
		// 处理加载脚本同步触发的导航（如 Cookie 校验挑战页的 location.reload()）。
		// 限制次数防止无限重载；jar 中的 Cookie 会随每次重载请求自动发送。
		for n := 0; n < 8 && pendingNav != ""; n++ {
			target := pendingNav
			pendingNav = ""
			if err := loadPage(target, ""); err != nil {
				log.Printf("离屏自动导航失败 (%s): %v", target, err)
				break
			}
		}
		if *virtualTime > 0 {
			// 按 50ms 步进推进虚拟时间与动画时钟，使 transition/keyframes 在正确的时刻触发
			total := *virtualTime
			elapsed := 0
			for total > 0 {
				step := 50
				if total < step {
					step = total
				}
				elapsed += step
				cur.engine.AdvanceVirtualTime(time.Duration(elapsed) * time.Millisecond)
				cur.pageStart = cur.pageStart.Add(-time.Duration(step) * time.Millisecond)
				flushRAF()
				rebuild(winW, winH)
				total -= step
			}
		} else {
			flushRAF()
			rebuild(winW, winH)
		}
		// 复用上面 rebuild 已算好的指令，避免重复跑一次完整 CSS+Layout+Paint 管线。
		img := surface.RenderToImage(pageCmds, winW, winH)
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

	// 分段打点状态：仅在 -profile 时启用，把一帧拆成 帧间隔 / 管线(pipe) /
	// 光栅化(raster) / 呈现(present) / 其余(等待+帧门控) 五段，定位 459ms 的真实去向。
	var profLastFrame time.Time
	var profFrames int
	var profSum struct{ frame, pipe, raster, present float64 }
	profByKind := make(map[string]float64)
	profKindCnt := make(map[string]int)
	if *profile {
		surface.ProfileCmds = true
	}
	profReport := func() {
		if profFrames == 0 {
			return
		}
		n := float64(profFrames)
		f, p, r, pr := profSum.frame/n, profSum.pipe/n, profSum.raster/n, profSum.present/n
		rest := f - p - r - pr
		if rest < 0 {
			rest = 0
		}
		log.Printf("[profile] frames=%d avg frame=%.1fms pipe=%.1fms raster=%.1fms present=%.1fms rest=%.1fms (fps=%.1f)",
			profFrames, f, p, r, pr, rest, 1000/f)
		type kv struct {
			k string
			v float64
		}
		ranked := make([]kv, 0, len(profByKind))
		for k, v := range profByKind {
			ranked = append(ranked, kv{k, v / n})
		}
		sort.Slice(ranked, func(i, j int) bool { return ranked[i].v > ranked[j].v })
		for _, item := range ranked {
			log.Printf("[profile]   %-20s %7.1fms/frame  x%d", item.k, item.v, profKindCnt[item.k]/profFrames)
		}
	}

	var h *host.Host
	lastTitle := cur.doc.Title()
	h = host.New(lastTitle, winW, winH, *gpuAPI, host.Callbacks{
		OnDraw: func(dc *gogpu.Context) {
			frameStart := time.Now()
			if cur != nil {
				if title := cur.doc.Title(); title != lastTitle {
					h.SetTitle(title)
					lastTitle = title
				}
			}
			contentH := dc.Height() - bar.Height
			if contentH < 1 {
				contentH = 1
			}
			if dirty && cur != nil {
				rebuild(dc.Width(), contentH)
			}
			refreshCommands(dc.Width(), dc.Height())
			pipe := time.Since(frameStart)
			if fps.Enabled() {
				fps.Record(pipe, len(pageCmds))
			}
			var timings render.DrawTimings
			var err error
			if *profile {
				timings, err = surface.DrawProfiled(h.App().GPUContextProvider(), dc)
			} else {
				err = surface.Draw(h.App().GPUContextProvider(), dc)
			}
			if err != nil {
				log.Printf("绘制失败: %v", err)
			}
			if *profile {
				now := time.Now()
				if !profLastFrame.IsZero() {
					dt := now.Sub(profLastFrame)
					if dt > 0 && dt < time.Second {
						ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
						profSum.frame += ms(dt)
						profSum.pipe += ms(pipe)
						profSum.raster += ms(timings.Raster)
						profSum.present += ms(timings.Present)
						if profFrames == 1 {
							for _, line := range timings.CmdList {
								log.Printf("[cmd] %s", line)
							}
						}
						for k, v := range timings.ByKind {
							profByKind[k] += float64(v) / float64(time.Millisecond)
						}
						for k, c := range timings.KindCnt {
							profKindCnt[k] += c
						}
						profFrames++
						if profFrames%10 == 0 {
							profReport()
						}
						if *profileFrames > 0 && profFrames >= *profileFrames {
							profReport()
							h.App().Quit()
						}
					}
				}
				profLastFrame = now
			}
		},
		OnResize: func(w, height int) {
			winW, winH = w, height-bar.Height
			if winH < 1 {
				winH = 1
			}
			dirty = true
			if cur != nil {
				cur.engine.DispatchWindowEvent("resize", nil)
				cur.engine.NotifyMediaQueryChange()
			}
		},
		OnInput: func(ev gpucontext.InputEvent) {
			// F12 切换右上角 FPS 面板（浏览器快捷键，不派发给页面脚本）。
			if ke, ok := ev.(gpucontext.KeyEvent); ok && ke.Pressed {
				if key, _ := host.KeyToWeb(ke.Key); key == "F12" {
					fps.Toggle()
					h.RequestRedraw()
					return
				}
			}
			paste := func() string {
				s, err := h.ClipboardRead()
				if err != nil {
					log.Printf("读取剪贴板失败: %v", err)
					return ""
				}
				return s
			}
			if handleInputEvent(cur.disp, bar, winW, ev, paste, h.SetCursor) {
				dirty = true
			}
		},
		OnUpdate: func(float64) {
			flushRAF()
			if cur != nil && cur.engine.RunDueTimers() > 0 {
				dirty = true
			}
			if cur != nil && cur.animator != nil && cur.animator.Active() {
				dirty = true
			}
			if cur != nil {
				cur.engine.FlushObservers()
			}
			if pendingNav != "" {
				target := pendingNav
				pendingNav = ""
				fromHist := pendingFromHistory
				pendingFromHistory = false
				if !fromHist {
					pushHistory(target)
				}
				if err := loadPage(target, ""); err != nil {
					bar.SetStatus(err.Error(), true)
				} else {
					bar.SetAddress(cur.pageRef)
					lastTitle = cur.doc.Title()
					h.SetTitle(lastTitle)
				}
			}
			bar.CanBack = histIdx > 0
			bar.CanForward = histIdx >= 0 && histIdx < len(hist)-1
			if dirty || fps.Enabled() {
				h.RequestRedraw()
			}
		},
	})

	// 关闭原生输入法接管：中文输入法会拦截 WM_KEYDOWN/WM_CHAR，
	// 使地址栏收不到网址与本地路径的按键；关闭后字符事件直达应用。
	h.SetIMEEnabled(false)

	if err := h.Run(); err != nil {
		log.Fatalf("运行窗口失败: %v", err)
	}
}

// dumpBoxes 输出布局盒几何（border-box 近似），供与 Chrome getBoundingClientRect 对比。
func dumpBoxes(b *layout.Box) {
	if b == nil {
		return
	}
	if b.Node != nil && b.Node.Type == dom.ElementNode {
		class := b.Node.AttrValue("class")
		if class != "" {
			st := b.Style
			bl, br, bt, bb := st.BorderSideWidth[3], st.BorderSideWidth[1], st.BorderSideWidth[0], st.BorderSideWidth[2]
			x := b.Rect.X - b.Padding.Left - bl
			y := b.Rect.Y - b.Padding.Top - bt
			w := b.Rect.W + b.Padding.Left + b.Padding.Right + bl + br
			h := b.Rect.H + b.Padding.Top + b.Padding.Bottom + bt + bb
			ls := st.LetterSpacing.Resolve(css.ResolveCtx{FontSize: st.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600})
			log.Printf("DUMP .%s x=%.1f y=%.1f w=%.1f h=%.1f ff=%.1f ls=%.2f",
				class, x, y, w, h, st.FontSize, ls)
		}
	}
	for _, c := range b.Children {
		dumpBoxes(c)
	}
}

func samePageFragment(ref, target string) (string, bool) {
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		u1, e1 := url.Parse(ref)
		u2, e2 := url.Parse(target)
		if e1 != nil || e2 != nil {
			return "", false
		}
		if u1.Scheme == u2.Scheme && u1.Host == u2.Host && u1.Path == u2.Path && u1.RawQuery == u2.RawQuery {
			return u2.Fragment, true
		}
		return "", false
	}
	p1 := strings.SplitN(ref, "#", 2)[0]
	p2 := strings.SplitN(target, "#", 2)[0]
	if p1 == p2 {
		u, err := url.Parse(target)
		if err != nil {
			return "", false
		}
		return u.Fragment, true
	}
	return "", false
}

// handleInputEvent 把 gogpu 平台输入事件转换为地址栏操作或 DOM 事件，返回是否需要重绘。
// 窗口模式下顶部 bar.Height 像素属于地址栏，其余事件的 y 坐标平移到页面内容坐标系。
func handleInputEvent(disp *event.Dispatcher, bar *browser.Bar, winWidth int, ev gpucontext.InputEvent, paste func() string, setCursor func(gpucontext.CursorShape)) bool {
	barH := float64(bar.Height)
	updateCursor := func(x, y float64) {
		if setCursor == nil {
			return
		}
		if disp != nil {
			if vertical, ok := disp.ScrollbarCursor(x, y); ok {
				if vertical {
					setCursor(gpucontext.CursorResizeNS)
				} else {
					setCursor(gpucontext.CursorResizeEW)
				}
				return
			}
		}
		setCursor(gpucontext.CursorDefault)
	}
	switch e := ev.(type) {
	case gpucontext.PointerEvent:
		// 拖动滚动条期间指针可能移出页面或进入地址栏，继续跟踪以避免拖动中断。
		if disp != nil && disp.IsScrollDragging() {
			switch e.Type {
			case gpucontext.PointerMove:
				return disp.HandleScrollbarPointerMove(e.X, e.Y-barH)
			case gpucontext.PointerUp:
				if e.Button == gpucontext.ButtonLeft {
					return disp.HandleScrollbarPointerUp()
				}
			}
			return false
		}
		if e.Y < barH {
			if e.Type == gpucontext.PointerDown && e.Button == gpucontext.ButtonLeft {
				if setCursor != nil {
					setCursor(gpucontext.CursorDefault)
				}
				return bar.HandlePointerDown(e.X, e.Y, winWidth)
			}
			if e.Type == gpucontext.PointerMove && setCursor != nil {
				setCursor(gpucontext.CursorDefault)
			}
			return true
		}
		e.Y -= barH
		switch e.Type {
		case gpucontext.PointerMove:
			updateCursor(e.X, e.Y)
			if disp.HandlePointerMove(e.X, e.Y) {
				return true
			}
		case gpucontext.PointerDown:
			if bar.Focused {
				bar.Blur()
			}
			if e.Button == gpucontext.ButtonLeft {
				if disp.HandleSelectPopupDown(e.X, e.Y) {
					return true
				}
				if disp.HandleScrollbarPointerDown(e.X, e.Y) {
					return true
				}
				if disp.HandlePointerDown(e.X, e.Y, int(e.Button), host.ModsToWeb(e.Modifiers)) {
					return true
				}
			}
		case gpucontext.PointerUp:
			if e.Button == gpucontext.ButtonLeft {
				if disp.HandleScrollbarPointerUp() {
					return true
				}
				if disp.HandlePointerUp(e.X, e.Y, int(e.Button), host.ModsToWeb(e.Modifiers)) {
					return true
				}
			}
		case gpucontext.PointerLeave:
			if setCursor != nil {
				setCursor(gpucontext.CursorDefault)
			}
			if disp.SetHover(nil, e.X, e.Y) {
				return true
			}
		}
	case gpucontext.KeyEvent:
		key, code := host.KeyToWeb(e.Key)
		mods := host.ModsToWeb(e.Mods)
		if e.Pressed {
			if mods.Ctrl && key == "l" {
				bar.Focus()
				return true
			}
			if mods.Ctrl && key == "v" && bar.Focused && paste != nil {
				if s := paste(); s != "" {
					bar.Paste(s)
				}
				return true
			}
			if key == "F5" {
				if bar.OnReload != nil {
					bar.OnReload()
				}
				return true
			}
			if key == "Escape" && disp != nil && disp.OpenSelect != nil {
				disp.CloseSelect()
				return true
			}
			if bar.HandleKey(key, code, mods) {
				return true
			}
			if disp != nil {
				prevented := disp.HandleKeyDown(key, code, mods)
				if !prevented && disp.HandleScrollKey(key) {
					return true
				}
			}
		} else if disp != nil {
			disp.HandleKeyUp(key, code, mods)
		}
	case gpucontext.CharEvent:
		if bar.HandleChar(e.Char) {
			return true
		}
		if disp != nil && disp.HandleChar(e.Char) {
			return true
		}
	case gpucontext.ScrollEvent:
		if e.Y < barH {
			return true
		}
		e.Y -= barH
		mode := 0
		switch e.DeltaMode {
		case gpucontext.ScrollDeltaLine:
			mode = 1
		case gpucontext.ScrollDeltaPage:
			mode = 2
		}
		if disp != nil && disp.HandleWheel(e.X, e.Y, e.DeltaX, e.DeltaY, mode, host.ModsToWeb(e.Modifiers)) {
			return true
		}
	}
	return false
}

// loadFontFaces 按 @font-face 规则加载并注册页面字体。
func loadFontFaces(fonts *render.FontBook, faces []css.FontFace, ld base.Loader, baseRef string) {
	if fonts == nil || ld == nil || len(faces) == 0 {
		return
	}
	for _, f := range faces {
		target := base.ResolveURL(baseRef, f.Src)
		data, err := ld.Fetch(target)
		if err != nil {
			log.Printf("加载 @font-face 失败 (%s): %v", target, err)
			continue
		}
		if err := fonts.RegisterFontFace(data, f.Family, f.Weight, f.Style == "italic"); err != nil {
			log.Printf("注册 @font-face 失败 (%s): %v", f.Family, err)
		}
	}
}
