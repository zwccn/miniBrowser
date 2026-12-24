// P4/P5 Canvas 2D 光栅化：把与图形库无关的绘图命令渲染为 image.Image。
package render

import (
	"image"
	"sync"

	"github.com/gogpu/gg"
	"gobrowser/internal/canvas"
)

type canvasCacheEntry struct {
	revision uint64
	img      image.Image
}

var canvasCache = struct {
	mu      sync.Mutex
	entries map[*canvas.Surface]canvasCacheEntry
}{entries: make(map[*canvas.Surface]canvasCacheEntry)}

// RenderCanvas 执行 Canvas 2D 命令序列并返回光栅化位图（供像素读写与导出使用）。
func RenderCanvas(s *canvas.Surface, fonts *FontBook) image.Image {
	return renderCanvas(s, fonts)
}

// renderCanvas 执行 Canvas 2D 命令序列并按修订号缓存结果。
func renderCanvas(s *canvas.Surface, fonts *FontBook) image.Image {
	canvasCache.mu.Lock()
	if e, ok := canvasCache.entries[s]; ok && e.revision == s.Revision {
		canvasCache.mu.Unlock()
		return e.img
	}
	canvasCache.mu.Unlock()

	cc := gg.NewContext(s.Width, s.Height)
	cc.Clear()
	drawSurface(cc, s, fonts)
	img := cc.Image()
	canvasCache.mu.Lock()
	canvasCache.entries[s] = canvasCacheEntry{revision: s.Revision, img: img}
	canvasCache.mu.Unlock()
	return img
}

func drawSurface(cc *gg.Context, s *canvas.Surface, fonts *FontBook) {
	setPaint := func(c canvas.Command, forStroke bool) {
		col, gradID := c.Fill, c.FillGrad
		if forStroke {
			col, gradID = c.Stroke, c.StrokeGrad
		}
		rgba := gg.RGBA{R: col.R, G: col.G, B: col.B, A: clamp01(col.A * c.Alpha)}
		if g := makeGradient(s, gradID, c.Alpha); g != nil {
			if forStroke {
				cc.SetStrokeBrush(g)
			} else {
				cc.SetFillBrush(g)
			}
			return
		}
		if forStroke {
			cc.SetStrokeBrush(gg.Solid(rgba))
		} else {
			cc.SetFillBrush(gg.Solid(rgba))
		}
	}

	for _, c := range s.Commands {
		// DOMMatrix(a,b,c,d,e,f) → gg.Matrix[A a, B c, C e; D b, E d, F f]
		if c.HasMatrix {
			m := c.Matrix
			cc.SetTransform(gg.Matrix{A: m[0], B: m[2], C: m[4], D: m[1], E: m[3], F: m[5]})
		}
		switch c.Op {
		case canvas.OpFillRect:
			setPaint(c, false)
			cc.DrawRectangle(c.X, c.Y, c.W, c.H)
			_ = cc.Fill()
		case canvas.OpStrokeRect:
			setPaint(c, true)
			cc.SetLineWidth(c.LineWidth)
			cc.DrawRectangle(c.X, c.Y, c.W, c.H)
			_ = cc.Stroke()
		case canvas.OpClearRect:
			cc.SetFillBrush(gg.Solid(gg.RGBA{0, 0, 0, 0}))
			cc.DrawRectangle(c.X, c.Y, c.W, c.H)
			_ = cc.Fill()
		case canvas.OpBeginPath:
			cc.ClearPath()
		case canvas.OpMoveTo:
			cc.MoveTo(c.X, c.Y)
		case canvas.OpLineTo:
			cc.LineTo(c.X, c.Y)
		case canvas.OpRect:
			cc.DrawRectangle(c.X, c.Y, c.W, c.H)
		case canvas.OpRoundRect:
			r := c.R
			if r < 0 {
				r = 0
			}
			if r > c.W/2 {
				r = c.W / 2
			}
			if r > c.H/2 {
				r = c.H / 2
			}
			cc.DrawRoundedRectangle(c.X, c.Y, c.W, c.H, r)
		case canvas.OpArc:
			cc.DrawArc(c.X, c.Y, c.R, c.Start, c.End)
		case canvas.OpClosePath:
			cc.ClosePath()
		case canvas.OpFill:
			setPaint(c, false)
			_ = cc.Fill()
		case canvas.OpStroke:
			setPaint(c, true)
			cc.SetLineWidth(c.LineWidth)
			_ = cc.Stroke()
		case canvas.OpFillText, canvas.OpStrokeText:
			if c.Op == canvas.OpFillText {
				setPaint(c, false)
			} else {
				setPaint(c, true)
				cc.SetLineWidth(c.LineWidth)
			}
			cc.SetFont(fonts.FaceStyled(c.FontSize, c.Bold, c.Italic, c.Mono))
			y := c.Y + c.FontSize*0.85
			if c.Op == canvas.OpFillText {
				cc.DrawString(c.Text, c.X, y)
			} else {
				cc.StrokeString(c.Text, c.X, y)
			}
		case canvas.OpSave:
			cc.Push()
		case canvas.OpRestore:
			cc.Pop()
		case canvas.OpClipRect:
			cc.ClipRect(c.X, c.Y, c.W, c.H)
		case canvas.OpDrawImage:
			if c.Image != nil {
				buf := gg.ImageBufFromImage(c.Image)
				opts := gg.DrawImageOptions{
					X: c.X, Y: c.Y, DstWidth: c.W, DstHeight: c.H,
					Opacity: clamp01(c.Alpha),
				}
				if c.HasSrc && c.SW > 0 && c.SH > 0 {
					b := c.Image.Bounds()
					src := image.Rect(
						b.Min.X+int(c.SX), b.Min.Y+int(c.SY),
						b.Min.X+int(c.SX+c.SW), b.Min.Y+int(c.SY+c.SH),
					)
					opts.SrcRect = &src
				}
				cc.DrawImageEx(buf, opts)
			} else if c.Draw != nil {
				sw, sh := float64(c.Draw.Width), float64(c.Draw.Height)
				if c.HasSrc {
					sw, sh = c.SW, c.SH
				}
				if sw <= 0 || sh <= 0 || c.W <= 0 || c.H <= 0 {
					continue
				}
				cc.Push()
				cc.Translate(c.X, c.Y)
				cc.Scale(c.W/sw, c.H/sh)
				if c.HasSrc {
					cc.ClipRect(0, 0, sw, sh)
					cc.Translate(-c.SX, -c.SY)
				}
				drawSurface(cc, c.Draw, fonts)
				cc.Pop()
			}
		case canvas.OpPutImageData:
			if c.Image != nil {
				buf := gg.ImageBufFromImage(c.Image)
				cc.DrawImageEx(buf, gg.DrawImageOptions{X: c.X, Y: c.Y, Opacity: 1})
			}
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func makeGradient(s *canvas.Surface, id int, alpha float64) gg.Brush {
	g := s.GradientByID(id)
	if g == nil || len(g.Stops) == 0 {
		return nil
	}
	var brush gg.Brush
	if g.Linear {
		brush = gg.NewLinearGradientBrush(g.X0, g.Y0, g.X1, g.Y1)
	} else {
		brush = gg.NewRadialGradientBrush(g.X1, g.Y1, g.R0, g.R1)
	}
	switch b := brush.(type) {
	case *gg.LinearGradientBrush:
		for _, st := range g.Stops {
			b.AddColorStop(st.Offset, gg.RGBA{R: st.Color.R, G: st.Color.G, B: st.Color.B, A: clamp01(st.Color.A * alpha)})
		}
	case *gg.RadialGradientBrush:
		for _, st := range g.Stops {
			b.AddColorStop(st.Offset, gg.RGBA{R: st.Color.R, G: st.Color.G, B: st.Color.B, A: clamp01(st.Color.A * alpha)})
		}
	}
	return brush
}
