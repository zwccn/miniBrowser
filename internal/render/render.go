// Package render 实现渲染层：ggcanvas 封装、字体管理与文本度量。
// 实现 layout.Measurer / layout.StyledMeasurer，供布局引擎计算文本包围盒。
package render

import (
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/gogpu/gg"
	"github.com/gogpu/gg/integration/ggcanvas"
	"github.com/gogpu/gg/text"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/gomonobolditalic"
	"golang.org/x/image/font/gofont/gomonoitalic"
	"golang.org/x/image/font/gofont/goregular"
)

// FontBook 持有内嵌字库与可选的系统 CJK 字体，按 (字号, 字重, 字形) 缓存 Face。
type FontBook struct {
	sources map[fontKey]*text.FontSource
	cjk     map[bool]*text.FontSource
	custom  map[string]*text.FontSource // @font-face 自定义字体：family|weightClass|italic
	system  map[string]*text.FontSource // 探测到的系统字体：family|bold|italic（nil 表示无匹配，避免重复 stat）
	mu      sync.Mutex
	faces   map[faceKey]text.Face

	// 文本度量缓存：布局阶段对相同片段重复调用 MeasureText，
	// 尤其在动画帧间文本不变时命中率极高。
	measureMu sync.Mutex
	measure   map[measureKey][2]float64
}

type fontKey struct{ bold, italic, mono bool }

type faceKey struct {
	size               float64
	bold, italic, mono bool
	family             string
}

type measureKey struct {
	s            string
	size         float64
	weight       int
	italic, mono bool
	family       string
}

const measureCacheCap = 8192

// NewFontBook 使用 gofont 内嵌 TTF 初始化，并自动探测系统 CJK 字体（若存在）。
func NewFontBook() (*FontBook, error) {
	return NewFontBookWithCJK("")
}

// NewFontBookWithCJK 初始化字库。
// cjkPath 非空时只加载该单一 CJK 字体文件（不自动探测）；为空时自动探测系统字体；
// 若系统无可用 CJK 字体，退化为仅拉丁内嵌字库。
func NewFontBookWithCJK(cjkPath string) (*FontBook, error) {
	fb := &FontBook{
		sources: make(map[fontKey]*text.FontSource),
		cjk:     loadCJKSources(cjkPath),
		custom:  make(map[string]*text.FontSource),
		system:  make(map[string]*text.FontSource),
		faces:   make(map[faceKey]text.Face),
		measure: make(map[measureKey][2]float64),
	}
	ttfs := map[fontKey][]byte{
		{false, false, false}: goregular.TTF,
		{true, false, false}:  gobold.TTF,
		{false, true, false}:  goitalic.TTF,
		{true, true, false}:   gobolditalic.TTF,
		{false, false, true}:  gomono.TTF,
		{true, false, true}:   gomonobold.TTF,
		{false, true, true}:   gomonoitalic.TTF,
		{true, true, true}:    gomonobolditalic.TTF,
	}
	for k, ttf := range ttfs {
		src, err := text.NewFontSource(ttf)
		if err != nil {
			fb.Close()
			return nil, err
		}
		fb.sources[k] = src
	}
	return fb, nil
}

// HasCJK 报告是否已加载系统 CJK 字体。
func (fb *FontBook) HasCJK() bool {
	return len(fb.cjk) > 0
}

// Face 返回指定字号与字重的字体 Face（带缓存）。
func (fb *FontBook) Face(size float64, bold bool) text.Face {
	return fb.FaceStyled(size, bold, false, false)
}

// FaceStyled 返回指定字号、字重、斜体、等宽的字体 Face（带缓存）。
func (fb *FontBook) FaceStyled(size float64, bold, italic, mono bool) text.Face {
	return fb.FaceStyledFamily(size, bold, italic, mono, "")
}

// FaceStyledFamily 额外按 CSS font-family 列表优先匹配 @font-face 注册的字体。
func (fb *FontBook) FaceStyledFamily(size float64, bold, italic, mono bool, family string) text.Face {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	family = normalizeFamily(family)
	k := faceKey{size: size, bold: bold, italic: italic, mono: mono, family: family}
	if f, ok := fb.faces[k]; ok {
		return f
	}
	if size < 1 {
		size = 1
	}
	src := fb.selectSource(family, bold, italic, mono)
	f := src.Face(size)
	if cjkSrc := fb.cjk[bold]; cjkSrc != nil {
		// 字形回退链：主字体（系统/自定义/内嵌 gofont）优先，缺失字形（如汉字）由系统 CJK 字体补全。
		if mf, err := text.NewMultiFace(f, cjkSrc.Face(size)); err == nil {
			f = mf
		}
	}
	fb.faces[k] = f
	return f
}

// selectSource 按 CSS 字体族优先级选择字体源：
// @font-face 自定义 > 系统字体族探测 > 内嵌 gofont 对应字形 > 内嵌 gofont 常规。
// 调用方须持有 fb.mu。
func (fb *FontBook) selectSource(family string, bold, italic, mono bool) *text.FontSource {
	if src := fb.customFace(family, bold, italic); src != nil {
		return src
	}
	if src := fb.systemFace(family, bold, italic); src != nil {
		return src
	}
	if src := fb.sources[fontKey{bold, italic, mono}]; src != nil {
		return src
	}
	return fb.sources[fontKey{false, false, false}]
}

// systemFace 返回按 font-family 探测并缓存的系统字体源（nil 表示无匹配）。
// 调用方须持有 fb.mu。
func (fb *FontBook) systemFace(family string, bold, italic bool) *text.FontSource {
	if family == "" {
		return nil
	}
	key := family + "|" + map[bool]string{true: "b", false: "n"}[bold] + map[bool]string{true: "i", false: "n"}[italic]
	if src, ok := fb.system[key]; ok {
		return src
	}
	src := resolveSystemFont(family, bold, italic)
	fb.system[key] = src
	return src
}

// FacePlain 返回不带 CJK 回退链（MultiFace）的单一字体 Face。
// gg 的矢量描边 StrokeString 需要 face.Source() 非空，而 MultiFace 无 Source，
// 故 -webkit-text-stroke 描边必须使用本方法返回的 Face。
func (fb *FontBook) FacePlain(size float64, bold, italic, mono bool, family string) text.Face {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	family = normalizeFamily(family)
	if size < 1 {
		size = 1
	}
	return fb.selectSource(family, bold, italic, mono).Face(size)
}

// RegisterFontFace 注册一条 @font-face 字体字节数据（TTF/OTF/TTC）。
func (fb *FontBook) RegisterFontFace(data []byte, family string, weight int, italic bool) error {
	src, err := text.NewFontSource(data)
	if err != nil {
		return err
	}
	fb.mu.Lock()
	defer fb.mu.Unlock()
	if fb.custom == nil {
		fb.custom = make(map[string]*text.FontSource)
	}
	key := strings.ToLower(strings.Trim(strings.TrimSpace(family), `"'`)) + "|" +
		map[bool]string{true: "bold", false: "normal"}[weight >= 600] + "|" +
		map[bool]string{true: "italic", false: "normal"}[italic]
	if old, ok := fb.custom[key]; ok && old != src {
		_ = old.Close()
	}
	fb.custom[key] = src
	fb.faces = make(map[faceKey]text.Face)
	fb.measureMu.Lock()
	fb.measure = make(map[measureKey][2]float64)
	fb.measureMu.Unlock()
	ClearTextCache()
	return nil
}

// ClearCustomFonts 释放并清空页面级 @font-face 字体。
func (fb *FontBook) ClearCustomFonts() {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	for _, src := range fb.custom {
		_ = src.Close()
	}
	fb.custom = make(map[string]*text.FontSource)
	fb.faces = make(map[faceKey]text.Face)
	fb.measureMu.Lock()
	fb.measure = make(map[measureKey][2]float64)
	fb.measureMu.Unlock()
	ClearTextCache()
}

func normalizeFamily(family string) string {
	family = strings.TrimSpace(family)
	if idx := strings.IndexByte(family, ','); idx >= 0 {
		family = family[:idx]
	}
	return strings.ToLower(strings.Trim(strings.TrimSpace(family), `"'`))
}

func (fb *FontBook) customFace(family string, bold, italic bool) *text.FontSource {
	if family == "" || len(fb.custom) == 0 {
		return nil
	}
	w := "normal"
	if bold {
		w = "bold"
	}
	it := "normal"
	if italic {
		it = "italic"
	}
	for _, cand := range []string{
		family + "|" + w + "|" + it,
		family + "|normal|" + it,
		family + "|" + w + "|normal",
		family + "|normal|normal",
	} {
		if src := fb.custom[cand]; src != nil {
			return src
		}
	}
	return nil
}

// Close 释放字体资源。
func (fb *FontBook) Close() {
	closed := make(map[*text.FontSource]bool)
	for _, src := range fb.sources {
		if !closed[src] {
			_ = src.Close()
			closed[src] = true
		}
	}
	for _, src := range fb.cjk {
		if !closed[src] {
			_ = src.Close()
			closed[src] = true
		}
	}
	for _, src := range fb.custom {
		if !closed[src] {
			_ = src.Close()
			closed[src] = true
		}
	}
	for _, src := range fb.system {
		if src != nil && !closed[src] {
			_ = src.Close()
			closed[src] = true
		}
	}
	fb.custom = nil
	fb.system = nil
	fb.sources = nil
	fb.cjk = nil
	fb.faces = nil
}

// MeasureText 实现 layout.Measurer。
func (fb *FontBook) MeasureText(s string, fontSize float64, fontWeight int) (float64, float64) {
	return fb.MeasureTextStyled(s, fontSize, fontWeight, false, false)
}

// MeasureTextStyled 实现 layout.StyledMeasurer，带结果缓存。
func (fb *FontBook) MeasureTextStyled(s string, fontSize float64, fontWeight int, italic, mono bool) (float64, float64) {
	return fb.MeasureTextFamily(s, fontSize, fontWeight, italic, mono, "")
}

// MeasureTextFamily 实现 layout.FamilyStyledMeasurer，按 font-family 列表度量，
// 选用与绘制一致的字体（family 取逗号分隔的首个族名，与 normalizeFamily 一致）。
func (fb *FontBook) MeasureTextFamily(s string, fontSize float64, fontWeight int, italic, mono bool, family string) (float64, float64) {
	fam := normalizeFamily(family)
	k := measureKey{s: s, size: fontSize, weight: fontWeight, italic: italic, mono: mono, family: fam}
	fb.measureMu.Lock()
	if v, ok := fb.measure[k]; ok {
		fb.measureMu.Unlock()
		return v[0], v[1]
	}
	fb.measureMu.Unlock()
	face := fb.FaceStyledFamily(fontSize, fontWeight >= 600, italic, mono, family)
	w, h := text.Measure(s, face)
	if h <= 0 {
		h = fontSize * 1.2
	}
	fb.measureMu.Lock()
	if len(fb.measure) >= measureCacheCap {
		fb.measure = make(map[measureKey][2]float64)
	}
	fb.measure[k] = [2]float64{w, h}
	fb.measureMu.Unlock()
	return w, h
}

// Surface 管理 ggcanvas，负责把绘制指令真正光栅化并提交 GPU。
type Surface struct {
	Fonts           *FontBook
	canvas          *ggcanvas.Canvas
	cmds            []paint.Command
	mu              sync.Mutex
	ProfileCmds     bool // 诊断开关：统计每条绘制命令耗时
	DisableBackdrop bool // 诊断开关：关闭静态背景段合成缓存（A/B 对比）
}

// NewSurface 创建渲染表面。
func NewSurface(fonts *FontBook) *Surface {
	return &Surface{Fonts: fonts}
}

// SetCommands 更新下一帧要绘制的指令（脏标记机制）。
func (s *Surface) SetCommands(cmds []paint.Command) {
	s.mu.Lock()
	s.cmds = cmds
	s.mu.Unlock()
}

// DrawTimings 记录单帧绘制的分段耗时（用于定位瓶颈，仅诊断开关开启时统计）。
type DrawTimings struct {
	Raster  time.Duration            // drawCommands 光栅化（CPU 逐命令绘制）
	Present time.Duration            // ggcanvas.Render：FlushGPU + 纹理上传 + 呈现
	ByKind  map[string]time.Duration // 按命令种类累计的光栅化耗时
	KindCnt map[string]int           // 按命令种类累计的条数
	CmdList []string                 // 首帧命令清单（诊断用）
}

// cmdProfile 在 drawCommands 内按需累计每条命令的耗时（prof==nil 时零开销）。
type cmdProfile struct {
	byKind map[string]time.Duration
	cnt    map[string]int
	list   []string // 首帧命令清单（诊断用）
}

func (p *cmdProfile) add(label string, d time.Duration) {
	if p == nil {
		return
	}
	if p.byKind == nil {
		p.byKind = make(map[string]time.Duration)
		p.cnt = make(map[string]int)
	}
	p.byKind[label] += d
	p.cnt[label]++
}

// Draw 在 gogpu 的 OnDraw 回调中被调用，把缓存的绘制指令提交到 GPU。
func (s *Surface) Draw(provider gpucontext.DeviceProvider, dc *gogpu.Context) error {
	_, err := s.DrawProfiled(provider, dc)
	return err
}

// DrawProfiled 与 Draw 等价，并额外返回光栅化与呈现两段耗时。
func (s *Surface) DrawProfiled(provider gpucontext.DeviceProvider, dc *gogpu.Context) (DrawTimings, error) {
	var timings DrawTimings
	w, h := dc.Width(), dc.Height()
	if w <= 0 || h <= 0 {
		return timings, nil
	}
	if s.canvas == nil {
		cv, err := ggcanvas.New(provider, w, h)
		if err != nil {
			return timings, err
		}
		s.canvas = cv
	}

	s.mu.Lock()
	cmds := s.cmds
	s.mu.Unlock()

	var prof *cmdProfile
	if s.ProfileCmds {
		prof = &cmdProfile{}
	}
	t0 := time.Now()
	err := s.canvas.Draw(func(cc *gg.Context) {
		drawCommands(cc, s.Fonts, cmds, float64(w), float64(h), prof, !s.DisableBackdrop)
	})
	timings.Raster = time.Since(t0)
	if err != nil {
		return timings, err
	}
	t1 := time.Now()
	err = s.canvas.Render(dc.RenderTarget())
	timings.Present = time.Since(t1)
	if prof != nil {
		timings.ByKind, timings.KindCnt, timings.CmdList = prof.byKind, prof.cnt, prof.list
	}
	return timings, err
}

// RenderToImage 把绘制指令离屏光栅化为 image.Image（便于无窗口验证与导出）。
func (s *Surface) RenderToImage(cmds []paint.Command, w, h int) image.Image {
	cc := gg.NewContext(w, h)
	drawCommands(cc, s.Fonts, cmds, float64(w), float64(h), nil, !s.DisableBackdrop)
	return cc.Image()
}

// textVisibleInClip 近似判断文本行在裁剪区内是否可见（至少相交半行与 2px 宽度）。
func textVisibleInClip(r paint.Rect, clip *paint.Rect, fontSize float64) bool {
	top := math.Max(r.Y, clip.Y)
	bottom := math.Min(r.Y+r.H, clip.Y+clip.H)
	if bottom-top < fontSize*0.5 {
		return false
	}
	left := math.Max(r.X, clip.X)
	right := math.Min(r.X+r.W, clip.X+clip.W)
	return right-left >= 2
}

func cmdKindName(k paint.CommandKind) string {
	switch k {
	case paint.CmdRect:
		return "Rect"
	case paint.CmdText:
		return "Text"
	case paint.CmdLine:
		return "Line"
	case paint.CmdBorder:
		return "Border"
	case paint.CmdImage:
		return "Image"
	case paint.CmdControl:
		return "Control"
	case paint.CmdCanvas:
		return "Canvas"
	case paint.CmdScrollbar:
		return "Scrollbar"
	case paint.CmdShadow:
		return "Shadow"
	case paint.CmdBackground:
		return "Background"
	case paint.CmdOutline:
		return "Outline"
	case paint.CmdTextShadow:
		return "TextShadow"
	case paint.CmdSelectPopup:
		return "SelectPopup"
	default:
		return "Unknown"
	}
}

// drawCommands 是 GPU 与离屏两条路径共用的绘制逻辑。
// prof 非 nil 时按命令种类累计耗时；backdrop 开启静态全屏背景段合成缓存。
func drawCommands(cc *gg.Context, fonts *FontBook, cmds []paint.Command, w, h float64, prof *cmdProfile, backdrop bool) {
	// 开启背景段缓存时，先解析连续静态全屏背景段；命中后用整数 Pix 直访
	// 一次性 source-over 到目标 pixmap，绕过 cc.DrawImageEx 的慢路径。
	var segs map[int]backdropSegment
	var dst *image.RGBA
	if backdrop {
		segs = collectBackdropSegments(cmds, w, h, true)
		dst = cc.ResizeTarget().ImageView()
	}

	tWhite := time.Now()
	if dst != nil {
		// 白色不透明背景即全 0xFF（RGBA 全 255），直接整块填充目标 pixmap，
		// 绕过 cc.DrawRectangle+Fill 的多边形光栅化（800x556 约 18.8ms）。
		for i := range dst.Pix {
			dst.Pix[i] = 0xFF
		}
		cc.ResizeTarget().NotifyPixelsChanged()
	} else {
		cc.SetRGB(1, 1, 1) // 白色页面背景
		cc.DrawRectangle(0, 0, w, h)
		_ = cc.Fill()
	}
	prof.add("BgWhite", time.Since(tWhite))

	for i := 0; i < len(cmds); {
		cmd := cmds[i]
		if seg, ok := segs[i]; ok {
			cmdStart := time.Now()
			blendPremulOver(dst, seg.img, seg.rect)
			cc.ResizeTarget().NotifyPixelsChanged()
			prof.add("Backdrop/cached", time.Since(cmdStart))
			i = seg.end
			continue
		}
		// gg 软件后端的位图文本快速路径不遵守 ClipRect，
		// 对与裁剪区相交不足半行的文本直接丢弃，避免溢出边界。
		if cmd.Kind == paint.CmdText && cmd.Clip != nil && !textVisibleInClip(cmd.Rect, cmd.Clip, cmd.FontSize) {
			i++
			continue
		}
		cmdStart := time.Now()
		label := cmdKindName(cmd.Kind)
		skipTotal := false
		if cmd.Kind == paint.CmdBackground {
			switch {
			case cmd.MaskRadial != nil:
				label = "Background/masked"
			case cmd.BgRadial != nil:
				label = "Background/radial"
			case cmd.BgConic != nil:
				label = "Background/conic"
			case cmd.BackgroundGrad != nil:
				label = "Background/linear"
			case cmd.Image != nil:
				label = "Background/url"
			}
		}
		transformed := cmd.HasTransform
		if transformed {
			cc.Push()
			cc.Transform(toGGMatrix(cmd.Transform))
		}
		blend, hasBlend := ggBlendMode(cmd.BlendMode)
		if hasBlend && !transformed {
			cc.PushLayer(blend, 1)
		}
		if cmd.Filter != "" {
			cmd.Color = applyFilterColor(cmd.Color, cmd.Filter)
		}
		if cmd.Clip != nil {
			cc.Push()
			cc.ClipRect(cmd.Clip.X, cmd.Clip.Y, cmd.Clip.W, cmd.Clip.H)
		}
		cc.SetRGBA(cmd.Color.R, cmd.Color.G, cmd.Color.B, cmd.Color.A)
		switch cmd.Kind {
		case paint.CmdRect:
			// 轴对齐、无圆角、无变换/滤镜/混合的纯色矩形走 Pix 直访，
			// 绕过 gg 的 DrawRectangle+Fill 多边形光栅化（全屏 800x556 单条约 20ms）。
			// 祖先矩形裁剪通过 fillSolidRectClipped 相交生效，不再要求 clip 完全覆盖
			// 或矩形达到 200x200，使超视口背景与宽而矮的色条同样走快路径。
			if dst != nil && cmd.Radius == 0 && !cmd.HasTransform &&
				cmd.BlendMode == "" && cmd.Filter == "" && cmd.Color.A > 0 &&
				cmd.Rect.W > 0 && cmd.Rect.H > 0 {
				// Color.A 已含 opacity（withOpacity），与慢路径 cc.SetRGBA(...cmd.Color.A)
				// 等价；不再乘 cmd.Opacity，避免半透明矩形双重乘及 Opacity=0 工具栏命令被挡。
				fillSolidRectClipped(dst, cmd.Rect, cmd.Clip,
					gg.RGBA{R: cmd.Color.R, G: cmd.Color.G, B: cmd.Color.B, A: cmd.Color.A}, 1)
				cc.ResizeTarget().NotifyPixelsChanged()
				if prof != nil {
					label = "Rect/fast"
				}
			} else if cmd.Radius > 0 && drawRoundRectCached(dst, cmd.Rect.X, cmd.Rect.Y,
				cmd.Rect.W, cmd.Rect.H, cmd.Radius, cmd.Color, cmd.Clip, cmd) {
				cc.ResizeTarget().NotifyPixelsChanged()
				if prof != nil {
					label = "Rect/roundFast"
				}
			} else {
				if cmd.Radius > 0 {
					cc.DrawRoundedRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, cmd.Radius)
				} else {
					cc.DrawRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
				}
				_ = cc.Fill()
				if prof != nil {
					switch {
					case cmd.Rect.W >= 400 && cmd.Rect.H >= 400:
						label = "Rect/full"
					case cmd.Radius > 0:
						label = "Rect/round"
					default:
						label = "Rect/plain"
					}
				}
			}
		case paint.CmdText:
			// gg 的 DrawString y 是基线，按字体 hhea 指标对齐 Chrome 行内盒基线
			bx, by := cmd.Rect.X, textBaselineY(cmd, fonts)
			var tmask *textMask
			if cmd.MaskLinear != nil {
				if tx, ty, ok := pureTranslation(cmd); ok {
					tmask = prepareTextMask(cmd, tx, ty)
				}
			}
			// background-clip: text：渐变按字形 coverage 裁切，替代画成整块矩形。
			if len(cmd.TextFillLayers) > 0 && dst != nil {
				if tx, ty, ok := pureTranslation(cmd); ok && cmd.BlendMode == "" && cmd.Filter == "" {
					ebx, eby := bx+tx, by+ty
					key, ix, iy := textSpriteKeyOf(cmd, ebx, eby)
					sprite := textSpriteGet(key)
					if sprite == nil {
						sprite = renderTextSprite(fonts, cmd, key)
						if sprite != nil {
							textSpritePut(key, sprite)
						}
					}
					fill := textFillImage(cmd.TextFillLayers, cmd.TextFillRect.W, cmd.TextFillRect.H)
					if sprite != nil && fill != nil {
						var clip *paint.Rect
						if cmd.Clip != nil {
							c := paint.Rect{X: cmd.Clip.X + tx, Y: cmd.Clip.Y + ty, W: cmd.Clip.W, H: cmd.Clip.H}
							clip = &c
						}
						cov := applyTextMask(sprite.img, ix-sprite.ox, iy-sprite.oy, tmask)
						blitTextGradient(dst, cov, fill,
							ix-sprite.ox, iy-sprite.oy,
							int(math.Floor(cmd.TextFillRect.X+tx)), int(math.Floor(cmd.TextFillRect.Y+ty)), clip)
						cc.ResizeTarget().NotifyPixelsChanged()
						if prof != nil {
							label = "Text/gradient"
						}
						break
					}
				}
			}
			if tx, ty, ok := pureTranslation(cmd); ok && canCacheTextSprite(dst, cmd) {
				// cc.Transform 在 cc.ClipRect 之前，故基线与 clip 均处于平移后坐标系。
				ebx, eby := bx+tx, by+ty
				key, ix, iy := textSpriteKeyOf(cmd, ebx, eby)
				sprite := textSpriteGet(key)
				if sprite == nil {
					sprite = renderTextSprite(fonts, cmd, key)
					if sprite != nil {
						textSpritePut(key, sprite)
					}
				}
				if sprite != nil {
					var clip *paint.Rect
					if cmd.Clip != nil {
						c := paint.Rect{X: cmd.Clip.X + tx, Y: cmd.Clip.Y + ty, W: cmd.Clip.W, H: cmd.Clip.H}
						clip = &c
					}
					cov := applyTextMask(sprite.img, ix-sprite.ox, iy-sprite.oy, tmask)
					blitTextSprite(dst, cov, ix-sprite.ox, iy-sprite.oy, cmd.Color, clip)
					cc.ResizeTarget().NotifyPixelsChanged()
					if prof != nil {
						label = "Text/fast"
					}
					break
				}
			}
			drawTextRun(cc, fonts, cmd, cmd.Color, bx, by)
		case paint.CmdTextShadow:
			drawTextShadow(cc, fonts, cmd)
		case paint.CmdShadow:
			drawBoxShadow(cc, cmd)
		case paint.CmdBackground:
			drawBackground(cc, cmd)
		case paint.CmdOutline:
			drawOutline(cc, cmd)
		case paint.CmdLine:
			cc.SetLineWidth(cmd.LineWidth)
			cc.DrawLine(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.X+cmd.Rect.W, cmd.Rect.Y)
			_ = cc.Stroke()
		case paint.CmdBorder:
			// 轴对齐单色 1px 实线边框走 Pix 直访，绕过 gg 的 Stroke 多边形光栅化；
			// 祖先矩形裁剪通过 fillSolidBorderClipped 相交生效。
			if dst != nil && solidBorderShape(cmd) && !cmd.HasTransform &&
				cmd.BlendMode == "" && cmd.Filter == "" {
				fillSolidBorderClipped(dst, cmd.Rect, cmd.Clip,
					gg.RGBA{R: cmd.Color.R, G: cmd.Color.G, B: cmd.Color.B, A: clampAlpha(cmd.Color.A)}, 1)
				cc.ResizeTarget().NotifyPixelsChanged()
				if prof != nil {
					label = "Border/fast"
				}
			} else if drawBorderCached(dst, cmd) {
				cc.ResizeTarget().NotifyPixelsChanged()
				if prof != nil {
					label = "Border/cache"
				}
			} else {
				drawBorder(cc, cmd)
			}
		case paint.CmdImage:
			if cmd.Image != nil && cmd.Rect.W > 0 && cmd.Rect.H > 0 {
				buf := gg.ImageBufFromImage(applyFilterImage(cmd.Image, cmd.Filter))
				cc.DrawImageEx(buf, gg.DrawImageOptions{
					X: cmd.Rect.X, Y: cmd.Rect.Y,
					DstWidth: cmd.Rect.W, DstHeight: cmd.Rect.H,
					Opacity: cmd.Opacity,
				})
			}
		case paint.CmdControl:
			drawControl(cc, fonts, cmd)
		case paint.CmdCanvas:
			if cmd.Canvas != nil && cmd.Rect.W > 0 && cmd.Rect.H > 0 {
				tGen := time.Now()
				img := applyFilterImage(renderCanvas(cmd.Canvas, fonts), cmd.Filter)
				tBlit := time.Now()
				fast := false
				if rgba, ok := img.(*image.RGBA); ok && dst != nil && cmd.Opacity == 1 &&
					!cmd.HasTransform && cmd.BlendMode == "" && cmd.Filter == "" {
					blendImageScaled(dst, rgba, cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, cmd.Clip)
					cc.ResizeTarget().NotifyPixelsChanged()
					fast = true
				}
				if !fast {
					cc.DrawImageEx(gg.ImageBufFromImage(img), gg.DrawImageOptions{
						X: cmd.Rect.X, Y: cmd.Rect.Y,
						DstWidth: cmd.Rect.W, DstHeight: cmd.Rect.H,
						Opacity: cmd.Opacity,
					})
				}
				if prof != nil {
					prof.add("Canvas/gen", tBlit.Sub(tGen))
					if fast {
						prof.add("Canvas/fast", time.Since(tBlit))
					} else {
						prof.add("Canvas/blit", time.Since(tBlit))
					}
					skipTotal = true
				}
			}
		case paint.CmdSelectPopup:
			drawSelectPopup(cc, fonts, cmd)
		case paint.CmdScrollbar:
			trackR, trackG, trackB, trackA := 0.75, 0.75, 0.75, 0.28
			if cmd.HasScrollbarTrackColor {
				c := cmd.ScrollbarTrackColor
				trackR, trackG, trackB, trackA = c.R, c.G, c.B, c.A
			}
			trackRadius := cmd.ScrollbarTrackRadius
			if !cmd.HasScrollbarTrackColor && trackRadius == 0 {
				trackRadius = 3
			}
			trackCol := css.Color{R: trackR, G: trackG, B: trackB, A: trackA * cmd.Opacity}
			if !drawRoundRectCached(dst, cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H,
				trackRadius, trackCol, cmd.Clip, cmd) {
				cc.SetRGBA(trackR, trackG, trackB, trackA*cmd.Opacity)
				cc.DrawRoundedRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, trackRadius)
				_ = cc.Fill()
			} else {
				cc.ResizeTarget().NotifyPixelsChanged()
			}
			if cmd.ThumbLen > 0 {
				thumbR, thumbG, thumbB, thumbA := 0.35, 0.35, 0.35, 0.55
				if cmd.HasScrollbarThumbColor {
					c := cmd.ScrollbarThumbColor
					thumbR, thumbG, thumbB, thumbA = c.R, c.G, c.B, c.A
				}
				thumbRadius := cmd.ScrollbarThumbRadius
				if !cmd.HasScrollbarThumbColor && thumbRadius == 0 {
					thumbRadius = 3
				}
				thumbCol := css.Color{R: thumbR, G: thumbG, B: thumbB, A: thumbA * cmd.Opacity}
				var tx, ty, tw, th float64
				if cmd.Vertical {
					tx, ty, tw, th = cmd.Rect.X+1.5, cmd.Rect.Y+cmd.ThumbPos, cmd.Rect.W-3, cmd.ThumbLen
				} else {
					tx, ty, tw, th = cmd.Rect.X+cmd.ThumbPos, cmd.Rect.Y+1.5, cmd.ThumbLen, cmd.Rect.H-3
				}
				if !drawRoundRectCached(dst, tx, ty, tw, th, thumbRadius, thumbCol, cmd.Clip, cmd) {
					cc.SetRGBA(thumbR, thumbG, thumbB, thumbA*cmd.Opacity)
					cc.DrawRoundedRectangle(tx, ty, tw, th, thumbRadius)
					_ = cc.Fill()
				} else {
					cc.ResizeTarget().NotifyPixelsChanged()
				}
			}
		}
		if cmd.Clip != nil {
			cc.Pop()
		}
		if hasBlend && !transformed {
			cc.PopLayer()
		}
		if transformed {
			cc.Pop()
		}
		d := time.Since(cmdStart)
		if !skipTotal {
			prof.add(label, d)
		}
		if prof != nil && len(prof.list) < 80 {
			prof.list = append(prof.list, fmt.Sprintf("%2d %-20s z=%-4d rect=(%.0f,%.0f,%.0f,%.0f) op=%.2f mask=%v rad=%v grad=%v dur=%.2fms",
				len(prof.list), label, cmd.ZIndex, cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H,
				cmd.Opacity, cmd.MaskRadial != nil, cmd.BgRadial != nil, cmd.BackgroundGrad != nil,
				float64(d)/float64(time.Millisecond)))
		}
		i++
	}
}
