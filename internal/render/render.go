// Package render 实现渲染层：ggcanvas 封装、字体管理与文本度量。
// 实现 layout.Measurer / layout.StyledMeasurer，供布局引擎计算文本包围盒。
package render

import (
	"image"
	"math"
	"sync"

	"github.com/gogpu/gg"
	"github.com/gogpu/gg/integration/ggcanvas"
	"github.com/gogpu/gg/text"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"gobrowser/internal/paint"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/gomonobolditalic"
	"golang.org/x/image/font/gofont/gomonoitalic"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/gofont/gomono"
)

// FontBook 持有内嵌字库与可选的系统 CJK 字体，按 (字号, 字重, 字形) 缓存 Face。
type FontBook struct {
	sources map[fontKey]*text.FontSource
	cjk     map[bool]*text.FontSource
	mu      sync.Mutex
	faces   map[faceKey]text.Face
}

type fontKey struct{ bold, italic, mono bool }

type faceKey struct {
	size                 float64
	bold, italic, mono   bool
}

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
		faces:   make(map[faceKey]text.Face),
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
	fb.mu.Lock()
	defer fb.mu.Unlock()
	k := faceKey{size: size, bold: bold, italic: italic, mono: mono}
	if f, ok := fb.faces[k]; ok {
		return f
	}
	if size < 1 {
		size = 1
	}
	src := fb.sources[fontKey{bold, italic, mono}]
	if src == nil {
		src = fb.sources[fontKey{false, false, false}]
	}
	f := src.Face(size)
	if cjkSrc := fb.cjk[bold]; cjkSrc != nil {
		// 字形回退链：拉丁字符优先用内嵌 gofont，缺失字形（如汉字）由系统 CJK 字体补全。
		if mf, err := text.NewMultiFace(f, cjkSrc.Face(size)); err == nil {
			f = mf
		}
	}
	fb.faces[k] = f
	return f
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
	fb.sources = nil
	fb.cjk = nil
	fb.faces = nil
}

// MeasureText 实现 layout.Measurer。
func (fb *FontBook) MeasureText(s string, fontSize float64, fontWeight int) (float64, float64) {
	return fb.MeasureTextStyled(s, fontSize, fontWeight, false, false)
}

// MeasureTextStyled 实现 layout.StyledMeasurer。
func (fb *FontBook) MeasureTextStyled(s string, fontSize float64, fontWeight int, italic, mono bool) (float64, float64) {
	face := fb.FaceStyled(fontSize, fontWeight >= 600, italic, mono)
	w, h := text.Measure(s, face)
	if h <= 0 {
		h = fontSize * 1.2
	}
	return w, h
}

// Surface 管理 ggcanvas，负责把绘制指令真正光栅化并提交 GPU。
type Surface struct {
	Fonts  *FontBook
	canvas *ggcanvas.Canvas
	cmds   []paint.Command
	mu     sync.Mutex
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

// Draw 在 gogpu 的 OnDraw 回调中被调用，把缓存的绘制指令提交到 GPU。
func (s *Surface) Draw(provider gpucontext.DeviceProvider, dc *gogpu.Context) error {
	w, h := dc.Width(), dc.Height()
	if w <= 0 || h <= 0 {
		return nil
	}
	if s.canvas == nil {
		cv, err := ggcanvas.New(provider, w, h)
		if err != nil {
			return err
		}
		s.canvas = cv
	}

	s.mu.Lock()
	cmds := s.cmds
	s.mu.Unlock()

	err := s.canvas.Draw(func(cc *gg.Context) {
		drawCommands(cc, s.Fonts, cmds, float64(w), float64(h))
	})
	if err != nil {
		return err
	}
	return s.canvas.Render(dc.RenderTarget())
}

// RenderToImage 把绘制指令离屏光栅化为 image.Image（便于无窗口验证与导出）。
func (s *Surface) RenderToImage(cmds []paint.Command, w, h int) image.Image {
	cc := gg.NewContext(w, h)
	drawCommands(cc, s.Fonts, cmds, float64(w), float64(h))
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

// drawCommands 是 GPU 与离屏两条路径共用的绘制逻辑。
func drawCommands(cc *gg.Context, fonts *FontBook, cmds []paint.Command, w, h float64) {
	cc.SetRGB(1, 1, 1) // 白色页面背景
	cc.DrawRectangle(0, 0, w, h)
	_ = cc.Fill()

	for _, cmd := range cmds {
		// gg 软件后端的位图文本快速路径不遵守 ClipRect，
		// 对与裁剪区相交不足半行的文本直接丢弃，避免溢出边界。
		if cmd.Kind == paint.CmdText && cmd.Clip != nil && !textVisibleInClip(cmd.Rect, cmd.Clip, cmd.FontSize) {
			continue
		}
		if cmd.Clip != nil {
			cc.Push()
			cc.ClipRect(cmd.Clip.X, cmd.Clip.Y, cmd.Clip.W, cmd.Clip.H)
		}
		cc.SetRGBA(cmd.Color.R, cmd.Color.G, cmd.Color.B, cmd.Color.A)
		switch cmd.Kind {
		case paint.CmdRect:
			cc.DrawRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
			_ = cc.Fill()
		case paint.CmdText:
			cc.SetFont(fonts.FaceStyled(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono))
			// gg 的 DrawString y 是基线，这里加上近似 ascent 偏移
			cc.DrawString(cmd.Text, cmd.Rect.X, cmd.Rect.Y+cmd.FontSize*0.85)
		case paint.CmdLine:
			cc.SetLineWidth(cmd.LineWidth)
			cc.DrawLine(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.X+cmd.Rect.W, cmd.Rect.Y)
			_ = cc.Stroke()
		case paint.CmdBorder:
			cc.SetLineWidth(cmd.LineWidth)
			if cmd.Radius > 0 {
				cc.DrawRoundedRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, cmd.Radius)
			} else {
				cc.DrawRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
			}
			_ = cc.Stroke()
		case paint.CmdImage:
			if cmd.Image != nil && cmd.Rect.W > 0 && cmd.Rect.H > 0 {
				buf := gg.ImageBufFromImage(cmd.Image)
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
				img := renderCanvas(cmd.Canvas, fonts)
				cc.DrawImageEx(gg.ImageBufFromImage(img), gg.DrawImageOptions{
					X: cmd.Rect.X, Y: cmd.Rect.Y,
					DstWidth: cmd.Rect.W, DstHeight: cmd.Rect.H,
					Opacity: cmd.Opacity,
				})
			}
		case paint.CmdScrollbar:
			cc.SetRGBA(0.75, 0.75, 0.75, 0.28*cmd.Opacity)
			cc.DrawRoundedRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, 3)
			_ = cc.Fill()
			cc.SetRGBA(0.35, 0.35, 0.35, 0.55*cmd.Opacity)
			if cmd.Vertical {
				cc.DrawRoundedRectangle(cmd.Rect.X+1.5, cmd.Rect.Y+cmd.ThumbPos, cmd.Rect.W-3, cmd.ThumbLen, 3)
			} else {
				cc.DrawRoundedRectangle(cmd.Rect.X+cmd.ThumbPos, cmd.Rect.Y+1.5, cmd.ThumbLen, cmd.Rect.H-3, 3)
			}
			_ = cc.Fill()
		}
		if cmd.Clip != nil {
			cc.Pop()
		}
	}
}
