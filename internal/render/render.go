// Package render 实现渲染层：ggcanvas 封装、字体管理与文本度量。
// 实现 layout.Measurer，供布局引擎计算文本包围盒。
package render

import (
	"image"
	"sync"

	"github.com/gogpu/gg"
	"github.com/gogpu/gg/integration/ggcanvas"
	"github.com/gogpu/gg/text"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"gobrowser/internal/paint"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// FontBook 持有内嵌字库，按 (字号, 字重) 缓存 Face。
type FontBook struct {
	regular *text.FontSource
	bold    *text.FontSource
	mu      sync.Mutex
	faces   map[faceKey]text.Face
}

type faceKey struct {
	size float64
	bold bool
}

// NewFontBook 使用 gofont 内嵌 TTF 初始化，零外部字体文件依赖。
func NewFontBook() (*FontBook, error) {
	reg, err := text.NewFontSource(goregular.TTF)
	if err != nil {
		return nil, err
	}
	bd, err := text.NewFontSource(gobold.TTF)
	if err != nil {
		_ = reg.Close()
		return nil, err
	}
	return &FontBook{
		regular: reg,
		bold:    bd,
		faces:   make(map[faceKey]text.Face),
	}, nil
}

// Face 返回指定字号与字重的字体 Face（带缓存）。
func (fb *FontBook) Face(size float64, bold bool) text.Face {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	k := faceKey{size: size, bold: bold}
	if f, ok := fb.faces[k]; ok {
		return f
	}
	if size < 1 {
		size = 1
	}
	src := fb.regular
	if bold {
		src = fb.bold
	}
	f := src.Face(size)
	fb.faces[k] = f
	return f
}

// Close 释放字体资源。
func (fb *FontBook) Close() {
	_ = fb.regular.Close()
	_ = fb.bold.Close()
}

// MeasureText 实现 layout.Measurer。
func (fb *FontBook) MeasureText(s string, fontSize float64, fontWeight int) (float64, float64) {
	face := fb.Face(fontSize, fontWeight >= 600)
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

// drawCommands 是 GPU 与离屏两条路径共用的绘制逻辑。
func drawCommands(cc *gg.Context, fonts *FontBook, cmds []paint.Command, w, h float64) {
	cc.SetRGB(1, 1, 1) // 白色页面背景
	cc.DrawRectangle(0, 0, w, h)
	_ = cc.Fill()

	for _, cmd := range cmds {
		cc.SetRGBA(cmd.Color.R, cmd.Color.G, cmd.Color.B, cmd.Color.A)
		switch cmd.Kind {
		case paint.CmdRect:
			cc.DrawRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
			_ = cc.Fill()
		case paint.CmdText:
			cc.SetFont(fonts.Face(cmd.FontSize, cmd.Bold))
			// gg 的 DrawString y 是基线，这里加上近似 ascent 偏移
			cc.DrawString(cmd.Text, cmd.Rect.X, cmd.Rect.Y+cmd.FontSize*0.85)
		}
	}
}
