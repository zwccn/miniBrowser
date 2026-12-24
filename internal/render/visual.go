package render

import (
	"image"
	"image/color"
	"math"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// drawTextRun 绘制文本，支持 letter-spacing 与 @font-face 自定义字体。
func drawTextRun(cc *gg.Context, fonts *FontBook, cmd paint.Command, color css.Color, x, y float64) {
	cc.SetFont(fonts.FaceStyledFamily(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono, cmd.FontFamily))
	cc.SetRGBA(color.R, color.G, color.B, color.A)
	if math.Abs(cmd.LetterSpacing) < 0.01 {
		cc.DrawString(cmd.Text, x, y)
		return
	}
	cx := x
	for _, r := range cmd.Text {
		s := string(r)
		cc.DrawString(s, cx, y)
		w, _ := cc.MeasureString(s)
		cx += w + cmd.LetterSpacing
	}
}

func drawBoxShadow(cc *gg.Context, cmd paint.Command) {
	for _, sh := range cmd.Shadows {
		col := withShadowOpacity(sh.Color, cmd.Opacity)
		blur := sh.Blur
		layers := 1
		if blur > 1 {
			layers = 4
		}
		for i := 0; i < layers; i++ {
			expand := sh.Spread
			if blur > 1 {
				// 由内向外叠加多层递减透明度的矩形，近似高斯模糊
				frac := float64(i+1) / float64(layers)
				expand += blur * 0.5 * frac
			}
			a := col.A / float64(layers)
			cc.SetRGBA(col.R, col.G, col.B, a)
			r := paint.Rect{
				X: cmd.Rect.X + sh.OffsetX - expand,
				Y: cmd.Rect.Y + sh.OffsetY - expand,
				W: cmd.Rect.W + expand*2,
				H: cmd.Rect.H + expand*2,
			}
			if r.W <= 0 || r.H <= 0 {
				continue
			}
			rad := cmd.Radius + expand
			if rad > 0 {
				cc.DrawRoundedRectangle(r.X, r.Y, r.W, r.H, rad)
			} else {
				cc.DrawRectangle(r.X, r.Y, r.W, r.H)
			}
			_ = cc.Fill()
		}
	}
}

func drawTextShadow(cc *gg.Context, fonts *FontBook, cmd paint.Command) {
	for _, sh := range cmd.Shadows {
		col := withShadowOpacity(sh.Color, cmd.Opacity)
		drawTextRun(cc, fonts, cmd, col, cmd.Rect.X+sh.OffsetX, cmd.Rect.Y+cmd.FontSize*0.85+sh.OffsetY)
	}
}

func withShadowOpacity(c css.Color, opacity float64) css.Color {
	return css.Color{R: c.R, G: c.G, B: c.B, A: clampAlpha(c.A * opacity)}
}

func clampAlpha(a float64) float64 {
	if a < 0 {
		return 0
	}
	if a > 1 {
		return 1
	}
	return a
}

func drawOutline(cc *gg.Context, cmd paint.Command) {
	cc.SetLineWidth(cmd.LineWidth)
	switch cmd.OutlineStyle {
	case "dashed":
		cc.SetDash(cmd.LineWidth*3, cmd.LineWidth*2)
	case "dotted":
		cc.SetDash(cmd.LineWidth, cmd.LineWidth)
	default:
		cc.SetDash()
	}
	if cmd.Radius > 0 {
		cc.DrawRoundedRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, cmd.Radius)
	} else {
		cc.DrawRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
	}
	_ = cc.Stroke()
	cc.SetDash()
}

func drawBackground(cc *gg.Context, cmd paint.Command) {
	if cmd.Rect.W <= 0 || cmd.Rect.H <= 0 {
		return
	}
	// 背景图/渐变始终裁剪到背景定位区，避免平铺时溢出到相邻元素。
	cc.Push()
	cc.ClipRect(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
	if cmd.BgClipRect != nil {
		cc.ClipRect(cmd.BgClipRect.X, cmd.BgClipRect.Y, cmd.BgClipRect.W, cmd.BgClipRect.H)
	}
	defer cc.Pop()
	switch cmd.BackgroundKind {
	case "conic-gradient":
		if cmd.BgConic == nil {
			return
		}
		w, h := gradientTileSize(cmd)
		tile := cmd
		tile.Image = renderConicGradient(cmd.BgConic, w, h)
		drawBackgroundImage(cc, tile)
	case "linear-gradient":
		if cmd.BackgroundGrad == nil {
			return
		}
		w, h := gradientTileSize(cmd)
		img := renderGradient(cmd.BackgroundGrad, w, h)
		if img == nil {
			return
		}
		tile := cmd
		tile.Image = img
		drawBackgroundImage(cc, tile)
	case "url":
		if cmd.Image == nil {
			return
		}
		drawBackgroundImage(cc, cmd)
	}
}

// gradientTileSize 按 background-size 决定渐变位图的尺寸（默认铺满背景区）。
func gradientTileSize(cmd paint.Command) (float64, float64) {
	w, h := cmd.Rect.W, cmd.Rect.H
	if cmd.BackgroundSize.Kind == "explicit" {
		ctx := css.ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: 800, ViewportH: 600,
			ContainingW: cmd.Rect.W, ContainingH: cmd.Rect.H}
		if !cmd.BackgroundSize.W.IsAuto() {
			w = cmd.BackgroundSize.W.Resolve(ctx)
		}
		if !cmd.BackgroundSize.H.IsAuto() {
			h = cmd.BackgroundSize.H.Resolve(ctx)
		} else {
			h = cmd.Rect.H
		}
	}
	if w < 1 || w > 2048 {
		w = cmd.Rect.W
	}
	if h < 1 || h > 2048 {
		h = cmd.Rect.H
	}
	return w, h
}

func drawBackgroundImage(cc *gg.Context, cmd paint.Command) {
	b := cmd.Image.Bounds()
	iw, ih := float64(b.Dx()), float64(b.Dy())
	if iw <= 0 || ih <= 0 {
		return
	}
	dw, dh := iw, ih
	box := cmd.BackgroundSize
	ctx := css.ResolveCtx{FontSize: 16, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: cmd.Rect.W, ContainingH: cmd.Rect.H}
	switch box.Kind {
	case "cover":
		scale := math.Max(cmd.Rect.W/iw, cmd.Rect.H/ih)
		dw, dh = iw*scale, ih*scale
	case "contain":
		scale := math.Min(cmd.Rect.W/iw, cmd.Rect.H/ih)
		dw, dh = iw*scale, ih*scale
	case "explicit":
		if !box.W.IsAuto() {
			dw = box.W.Resolve(ctx)
		}
		if !box.H.IsAuto() {
			dh = box.H.Resolve(ctx)
		} else {
			dh = ih * dw / iw
		}
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	px := cmd.Rect.X + cmd.BackgroundPos.X.Resolve(ctx)/100*(cmd.Rect.W-dw)
	py := cmd.Rect.Y + cmd.BackgroundPos.Y.Resolve(ctx)/100*(cmd.Rect.H-dh)
	buf := gg.ImageBufFromImage(applyFilterImage(cmd.Image, cmd.Filter))
	draw := func(x, y float64) {
		cc.DrawImageEx(buf, gg.DrawImageOptions{
			X: x, Y: y, DstWidth: dw, DstHeight: dh, Opacity: cmd.Opacity,
		})
	}
	if !cmd.BackgroundRepeat.X && !cmd.BackgroundRepeat.Y {
		draw(px, py)
		return
	}
	x0, x1 := px, px+cmd.Rect.W
	if cmd.BackgroundRepeat.X {
		x0 = px - dw
	}
	y0, y1 := py, py+cmd.Rect.H
	if cmd.BackgroundRepeat.Y {
		y0 = py - dh
	}
	for y := y0; y < y1; y += dh {
		for x := x0; x < x1; x += dw {
			draw(x, y)
		}
	}
}

// renderGradient 将 CSS linear-gradient 光栅化为背景位图。
func renderGradient(g *css.LinearGradient, w, h float64) image.Image {
	iw := int(math.Ceil(w))
	ih := int(math.Ceil(h))
	if iw <= 0 || ih <= 0 || len(g.Stops) == 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	rad := g.Angle * math.Pi / 180
	dx, dy := math.Sin(rad), -math.Cos(rad)
	lineLen := math.Abs(float64(iw)*dx) + math.Abs(float64(ih)*dy)
	if lineLen < 1e-6 {
		lineLen = 1
	}
	cx, cy := float64(iw)/2, float64(ih)/2
	for y := 0; y < ih; y++ {
		for x := 0; x < iw; x++ {
			t := ((float64(x)+0.5-cx)*dx + (float64(y)+0.5-cy)*dy) / lineLen + 0.5
			col := sampleGradientStops(g.Stops, clampAlpha(t))
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(clampAlpha(col.R) * 255),
				G: uint8(clampAlpha(col.G) * 255),
				B: uint8(clampAlpha(col.B) * 255),
				A: uint8(clampAlpha(col.A) * 255),
			})
		}
	}
	return img
}

// renderConicGradient 按 CSS Images Level 4 的角向色标逐像素光栅化 conic-gradient。
func renderConicGradient(g *css.ConicGradient, w, h float64) image.Image {
	iw, ih := int(math.Ceil(w)), int(math.Ceil(h))
	if iw < 1 || ih < 1 {
		iw, ih = 1, 1
	}
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	cx, cy := w/2, h/2
	from := g.FromAngle / 360
	for y := 0; y < ih; y++ {
		for x := 0; x < iw; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			// CSS 角度：0deg 指向上，顺时针增加
			deg := math.Atan2(dx, -dy) * 180 / math.Pi
			if deg < 0 {
				deg += 360
			}
			t := deg/360 - from
			t -= math.Floor(t)
			c := sampleGradientStops(g.Stops, t)
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(clamp01(c.R) * 255 + 0.5),
				G: uint8(clamp01(c.G) * 255 + 0.5),
				B: uint8(clamp01(c.B) * 255 + 0.5),
				A: uint8(clamp01(c.A) * 255 + 0.5),
			})
		}
	}
	return img
}

func sampleGradientStops(stops []css.GradientStop, t float64) css.Color {
	if len(stops) == 0 {
		return css.Color{}
	}
	if t <= stops[0].Offset {
		return stops[0].Color
	}
	last := stops[len(stops)-1]
	if t >= last.Offset {
		return last.Color
	}
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].Offset {
			a, b := stops[i-1], stops[i]
			span := b.Offset - a.Offset
			f := 0.0
			if span > 0 {
				f = (t - a.Offset) / span
			}
			return css.Color{
				R: a.Color.R + (b.Color.R-a.Color.R)*f,
				G: a.Color.G + (b.Color.G-a.Color.G)*f,
				B: a.Color.B + (b.Color.B-a.Color.B)*f,
				A: a.Color.A + (b.Color.A-a.Color.A)*f,
			}
		}
	}
	return last.Color
}
