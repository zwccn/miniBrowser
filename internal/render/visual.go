package render

import (
	"image"
	"math"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// drawTextRun 绘制文本，支持 letter-spacing、@font-face 自定义字体与 -webkit-text-stroke 描边。
func drawTextRun(cc *gg.Context, fonts *FontBook, cmd paint.Command, color css.Color, x, y float64) {
	cc.SetFont(fonts.FaceStyledFamily(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono, cmd.FontFamily))
	stroke := cmd.HasTextStroke && cmd.TextStrokeWidth > 0
	if stroke {
		defer cc.SetLineWidth(1)
		cc.SetLineWidth(cmd.TextStrokeWidth)
	}
	drawOne := func(s string, px float64) {
		if color.A > 0 {
			cc.SetFont(fonts.FaceStyledFamily(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono, cmd.FontFamily))
			cc.SetRGBA(color.R, color.G, color.B, color.A)
			cc.DrawString(s, px, y)
		}
		if stroke {
			cc.SetFont(fonts.FacePlain(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono, cmd.FontFamily))
			sc := cmd.TextStrokeColor
			cc.SetRGBA(sc.R, sc.G, sc.B, clampAlpha(sc.A))
			cc.StrokeString(s, px, y)
		}
	}
	if math.Abs(cmd.LetterSpacing) < 0.01 {
		drawOne(cmd.Text, x)
		return
	}
	cx := x
	for _, r := range cmd.Text {
		s := string(r)
		drawOne(s, cx)
		w, _ := cc.MeasureString(s)
		cx += w + cmd.LetterSpacing
	}
}

// roundedRectSDF 返回点 (px,py) 到圆角矩形的有符号距离（外部为正，内部为负）。
func roundedRectSDF(px, py, x, y, w, h, r float64) float64 {
	cx, cy := x+w/2, y+h/2
	qx := math.Abs(px-cx) - (w/2 - r)
	qy := math.Abs(py-cy) - (h/2 - r)
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

// drawBoxShadow 绘制 box-shadow。带圆角或模糊的外阴影使用圆角矩形距离场逐像素
// 径向衰减，天然各向同性（避免 gg 多层实心圆叠加在圆形元素上产生月牙亮弧）；
// 无圆角的小阴影保留轻量多层实现。
func drawBoxShadow(cc *gg.Context, cmd paint.Command) {
	for _, sh := range cmd.Shadows {
		col := withShadowOpacity(sh.Color, cmd.Opacity)
		if col.A <= 0 || sh.Inset {
			continue
		}
		blur := sh.Blur
		radius := cmd.Radius
		if radius > 0 || blur >= 8 {
			// 外发光从元素边缘（sd=0）向外扩散；spread 收缩/扩张扩散范围。
			reach := blur*0.5 + sh.Spread
			if reach < 2 {
				reach = 2
			}
			pad := reach + 2
			bx := int(math.Floor(cmd.Rect.X + sh.OffsetX - pad))
			by := int(math.Floor(cmd.Rect.Y + sh.OffsetY - pad))
			bw := int(math.Ceil(cmd.Rect.W + pad*2))
			bh := int(math.Ceil(cmd.Rect.H + pad*2))
			if bw < 1 || bh < 1 {
				continue
			}
			img := image.NewRGBA(image.Rect(0, 0, bw, bh))
			cr, cg, cb, ca := col.R, col.G, col.B, col.A
			ir, ig, ib := uint8(clampAlpha(cr)*255), uint8(clampAlpha(cg)*255), uint8(clampAlpha(cb)*255)
			invReach := 1 / reach
			px8, py8, pw8, ph8 := cmd.Rect.X+sh.OffsetX, cmd.Rect.Y+sh.OffsetY, cmd.Rect.W, cmd.Rect.H
			pix, stride := img.Pix, img.Stride
			for iy := 0; iy < bh; iy++ {
				py := float64(by+iy) + 0.5
				row := iy * stride
				for ix := 0; ix < bw; ix++ {
					px := float64(bx+ix) + 0.5
					sd := roundedRectSDF(px, py, px8, py8, pw8, ph8, radius)
					if sd <= 0 || sd >= reach {
						continue
					}
					t := sd * invReach
					// 边缘 1px 内线性淡入消除整数像素锯齿，整体二次衰减。
					edgeFade := math.Min(1, sd)
					a := ca * 0.42 * edgeFade * (1 - t) * (1 - t)
					off := row + ix*4
					pix[off], pix[off+1], pix[off+2], pix[off+3] = ir, ig, ib, uint8(clampAlpha(a)*255)
				}
			}
			cc.DrawImageEx(gg.ImageBufFromImage(img), gg.DrawImageOptions{X: float64(bx), Y: float64(by), Opacity: 1})
			continue
		}
		// 直角小阴影：轻量多层叠加足够，无需逐像素 SDF。
		layers := 1
		if blur > 1 {
			layers = int(math.Min(6, math.Max(2, blur/4)))
		}
		for i := 0; i < layers; i++ {
			frac := float64(layers-i) / float64(layers)
			expand := sh.Spread + blur*0.5*frac
			a := col.A / float64(layers) * (0.4 + 1.2*(1-frac))
			cc.SetRGBA(col.R, col.G, col.B, clampAlpha(a))
			r := paint.Rect{
				X: cmd.Rect.X + sh.OffsetX - expand,
				Y: cmd.Rect.Y + sh.OffsetY - expand,
				W: cmd.Rect.W + expand*2,
				H: cmd.Rect.H + expand*2,
			}
			if r.W <= 0 || r.H <= 0 {
				continue
			}
			cc.DrawRectangle(r.X, r.Y, r.W, r.H)
			_ = cc.Fill()
		}
	}
}

func drawTextShadow(cc *gg.Context, fonts *FontBook, cmd paint.Command) {
	for _, sh := range cmd.Shadows {
		col := withShadowOpacity(sh.Color, cmd.Opacity)
		drawTextRun(cc, fonts, cmd, col, cmd.Rect.X+sh.OffsetX, textBaselineY(cmd, fonts)+sh.OffsetY)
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

// drawBorder 绘制元素边框，支持 dashed/dotted 线型与圆形四边分色（如 .ring.r2 的亮蓝弧段）。
func drawBorder(cc *gg.Context, cmd paint.Command) {
	if solidBorderShape(cmd) {
		// 轴对齐单色 1px 实线边框：4 个整数像素矩形 Fill，与 Pix 直访快路径像素等价，
		// 且避免 gg.DrawRectangle+Stroke 在整数中心线上的两行 50% 抗锯齿淡化。
		cc.SetRGBA(cmd.Color.R, cmd.Color.G, cmd.Color.B, clampAlpha(cmd.Color.A))
		for _, er := range solidBorderRects(cmd.Rect) {
			cc.DrawRectangle(er.X, er.Y, er.W, er.H)
			_ = cc.Fill()
		}
		return
	}
	cc.SetLineWidth(cmd.LineWidth)
	switch cmd.BorderStyle {
	case "dashed":
		cc.SetDash(cmd.LineWidth*3, cmd.LineWidth*2)
	case "dotted":
		cc.SetDash(cmd.LineWidth, cmd.LineWidth)
	default:
		cc.SetDash()
	}
	defer cc.SetDash()
	if cmd.BorderMultiColor {
		// 圆形边框：按 CSS 圆角角度把圆周分为上/右/下/左四段，各用对应边颜色。
		// 对正圆（radius≈W/2≈H/2），top 段为 225°~315°，其余每段顺延 90°。
		cx, cy := cmd.Rect.X+cmd.Rect.W/2, cmd.Rect.Y+cmd.Rect.H/2
		isCircle := cmd.Radius >= cmd.Rect.W/2-1 && cmd.Radius >= cmd.Rect.H/2-1 &&
			math.Abs(cmd.Rect.W-cmd.Rect.H) < 2
		if isCircle {
			rad := math.Min(cmd.Rect.W, cmd.Rect.H) / 2
			// gg 角度以弧度计，0 指向 +x，顺时针增加（与屏幕 y 向下一致）。
			segments := [4][2]float64{
				{225 * math.Pi / 180, 315 * math.Pi / 180}, // top
				{315 * math.Pi / 180, 405 * math.Pi / 180}, // right
				{45 * math.Pi / 180, 135 * math.Pi / 180},  // bottom
				{135 * math.Pi / 180, 225 * math.Pi / 180}, // left
			}
			for i, seg := range segments {
				c := cmd.BorderColors[i]
				cc.ClearPath()
				cc.SetRGBA(c.R, c.G, c.B, clampAlpha(c.A))
				cc.DrawArc(cx, cy, rad, seg[0], seg[1])
				_ = cc.Stroke()
			}
			return
		}
	}
	cc.SetRGBA(cmd.Color.R, cmd.Color.G, cmd.Color.B, clampAlpha(cmd.Color.A))
	if cmd.HasTopGap {
		// 顶边在 legend 水平区间断开：画左段顶边、右段顶边与其余三边。
		// 1px 线对齐到半像素中心，避免抗锯齿淡化（Chrome 为实心 1px 灰线）。
		r := cmd.Rect
		top := math.Round(r.Y) + 0.5
		bottom := r.Y + r.H
		left := r.X
		right := r.X + r.W
		x1, x2 := cmd.TopGapX1, cmd.TopGapX2
		if x1 > left {
			cc.DrawLine(left, top, math.Min(x1, right), top)
			_ = cc.Stroke()
		}
		if x2 < right {
			cc.DrawLine(math.Max(x2, left), top, right, top)
			_ = cc.Stroke()
		}
		cc.DrawLine(left, top, left, bottom)
		_ = cc.Stroke()
		cc.DrawLine(right, top, right, bottom)
		_ = cc.Stroke()
		cc.DrawLine(left, bottom, right, bottom)
		_ = cc.Stroke()
	} else if cmd.Radius > 0 {
		cc.DrawRoundedRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, cmd.Radius)
	} else {
		cc.DrawRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
	}
	_ = cc.Stroke()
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
	if cmd.MaskRadial != nil {
		drawBackgroundWithRadialMask(cc, cmd)
		return
	}
	// 背景图/渐变始终裁剪到背景定位区，避免平铺时溢出到相邻元素。
	cc.Push()
	cc.ClipRect(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H)
	if cmd.Radius > 0 {
		// border-radius 圆角裁剪（如圆形头像 core-face 的渐变背景）。
		cc.DrawRoundedRectangle(cmd.Rect.X, cmd.Rect.Y, cmd.Rect.W, cmd.Rect.H, cmd.Radius)
		cc.Clip()
	}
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
	case "radial-gradient":
		if cmd.BgRadial == nil {
			return
		}
		w, h := gradientTileSize(cmd)
		img := renderRadialGradient(cmd.BgRadial, w, h)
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

// drawBackgroundWithRadialMask 先在离屏画布绘制背景，再按 mask-image 的径向渐变
// alpha 逐像素相乘（CSS Masking Level 1，Chrome 109 支持，如 .grid 的中心亮边缘淡出网格）。
func drawBackgroundWithRadialMask(cc *gg.Context, cmd paint.Command) {
	iw, ih := int(math.Ceil(cmd.Rect.W)), int(math.Ceil(cmd.Rect.H))
	if iw < 1 || ih < 1 {
		return
	}
	tmp := gg.NewContext(iw, ih)
	tmp.Clear() // 确保离屏画布全透明，避免不透明底色覆盖下层光晕
	tcmd := cmd
	tcmd.Rect.X, tcmd.Rect.Y = 0, 0
	tcmd.BgClipRect = nil
	tcmd.MaskRadial = nil
	tcmd.Opacity = 1
	drawBackground(tmp, tcmd)
	img, ok := tmp.Image().(*image.RGBA)
	if !ok {
		return
	}
	g := cmd.MaskRadial
	cx, cy := g.CX*cmd.Rect.W, g.CY*cmd.Rect.H
	var rx, ry float64
	if g.HasSize {
		rx, ry = g.RX*cmd.Rect.W, g.RY*cmd.Rect.H
		if g.IsCircle {
			rx = math.Max(rx, ry)
			ry = rx
		}
	} else {
		rx = math.Max(cx, cmd.Rect.W-cx)
		ry = math.Max(cy, cmd.Rect.H-cy)
		if g.IsCircle {
			r := math.Max(rx, ry)
			rx, ry = r, r
		}
	}
	if rx < 1e-6 {
		rx = 1
	}
	if ry < 1e-6 {
		ry = 1
	}
	stops := css.ResolveGradientStops(g.Stops, rx)
	// 以 t²=dx²+dy² 为索引预计算 1024 级 mask alpha LUT：
	// 内循环无需 math.Sqrt 与色标搜索，仅对实际有像素的网格线做一次乘法。
	const lutN = 1024
	var lut [lutN + 1]float64
	for i := 0; i <= lutN; i++ {
		lut[i] = clampAlpha(sampleGradientStops(stops, math.Sqrt(float64(i)/lutN)).A)
	}
	dx2 := make([]float64, iw)
	for x := 0; x < iw; x++ {
		d := (float64(x) + 0.5 - cx) / rx
		dx2[x] = d * d
	}
	pix, stride := img.Pix, img.Stride
	for y := 0; y < ih; y++ {
		dy := (float64(y) + 0.5 - cy) / ry
		dy2 := dy * dy
		row := y * stride
		for x := 0; x < iw; x++ {
			off := row + x*4
			a := pix[off+3]
			if a == 0 {
				continue
			}
			mi := int(clampAlpha(dx2[x]+dy2) * lutN)
			pix[off+3] = uint8(float64(a) * lut[mi])
		}
	}
	cc.DrawImageEx(gg.ImageBufFromImage(img), gg.DrawImageOptions{
		X: cmd.Rect.X, Y: cmd.Rect.Y, Opacity: cmd.Opacity,
	})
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
	// 百分比定位相对 (容器尺寸 - 图像尺寸)，绝对长度（px/em/vw 等）直接偏移。
	posX := cmd.BackgroundPos.X.Resolve(ctx)
	if cmd.BackgroundPos.X.Unit == "%" {
		posX = cmd.BackgroundPos.X.Val / 100 * (cmd.Rect.W - dw)
	}
	posY := cmd.BackgroundPos.Y.Resolve(ctx)
	if cmd.BackgroundPos.Y.Unit == "%" {
		posY = cmd.BackgroundPos.Y.Val / 100 * (cmd.Rect.H - dh)
	}
	px := cmd.Rect.X + posX
	py := cmd.Rect.Y + posY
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
	key := linearKey(g, iw, ih)
	if cached := gradientCacheGet(key); cached != nil {
		return cached
	}
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	rad := g.Angle * math.Pi / 180
	dx, dy := math.Sin(rad), -math.Cos(rad)
	lineLen := math.Abs(float64(iw)*dx) + math.Abs(float64(ih)*dy)
	if lineLen < 1e-6 {
		lineLen = 1
	}
	stops := css.ResolveGradientStops(g.Stops, lineLen)
	cx, cy := float64(iw)/2, float64(ih)/2
	invLen := 1 / lineLen
	pix, stride := img.Pix, img.Stride
	for y := 0; y < ih; y++ {
		rowTerm := (float64(y)+0.5-cy)*dy*invLen + 0.5
		for x := 0; x < iw; x++ {
			t := (float64(x)+0.5-cx)*dx*invLen + rowTerm
			col := sampleGradientStops(stops, clampAlpha(t))
			off := y*stride + x*4
			pix[off] = uint8(clampAlpha(col.R) * 255)
			pix[off+1] = uint8(clampAlpha(col.G) * 255)
			pix[off+2] = uint8(clampAlpha(col.B) * 255)
			pix[off+3] = uint8(clampAlpha(col.A) * 255)
		}
	}
	gradientCachePut(key, img)
	return img
}

// renderRadialGradient 将 CSS radial-gradient 逐像素光栅化为背景位图。
// 支持 "closest-side" 语义的椭圆半径（默认 farthest-corner 近似：半径取中心到最远角的距离）。
func renderRadialGradient(g *css.RadialGradient, w, h float64) image.Image {
	iw, ih := int(math.Ceil(w)), int(math.Ceil(h))
	if iw < 1 || ih < 1 || len(g.Stops) == 0 {
		return nil
	}
	key := radialKey(g, w, h, iw, ih)
	if cached := gradientCacheGet(key); cached != nil {
		return cached
	}
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	cx, cy := g.CX*w, g.CY*h
	var rx, ry float64
	if g.HasSize {
		rx, ry = g.RX*w, g.RY*h
		if g.IsCircle {
			rx = math.Max(rx, ry)
			ry = rx
		}
	} else {
		// 默认 farthest-corner：半径取到最远角的距离；isCircle 时取两者较大值。
		rx = math.Max(cx, w-cx)
		ry = math.Max(cy, h-cy)
		if g.IsCircle {
			r := math.Max(rx, ry)
			rx, ry = r, r
		}
	}
	if rx < 1e-6 {
		rx = 1
	}
	if ry < 1e-6 {
		ry = 1
	}
	stops := css.ResolveGradientStops(g.Stops, rx)
	invRx, invRy := 1/rx, 1/ry
	pix, stride := img.Pix, img.Stride
	for y := 0; y < ih; y++ {
		dy := (float64(y) + 0.5 - cy) * invRy
		dy2 := dy * dy
		for x := 0; x < iw; x++ {
			dx := (float64(x) + 0.5 - cx) * invRx
			t := math.Sqrt(dx*dx + dy2)
			col := sampleGradientStops(stops, clampAlpha(t))
			off := y*stride + x*4
			pix[off] = uint8(clampAlpha(col.R) * 255)
			pix[off+1] = uint8(clampAlpha(col.G) * 255)
			pix[off+2] = uint8(clampAlpha(col.B) * 255)
			pix[off+3] = uint8(clampAlpha(col.A) * 255)
		}
	}
	gradientCachePut(key, img)
	return img
}

// renderConicGradient 按 CSS Images Level 4 的角向色标逐像素光栅化 conic-gradient。
func renderConicGradient(g *css.ConicGradient, w, h float64) image.Image {
	iw, ih := int(math.Ceil(w)), int(math.Ceil(h))
	if iw < 1 || ih < 1 {
		iw, ih = 1, 1
	}
	key := conicKey(g, iw, ih)
	if cached := gradientCacheGet(key); cached != nil {
		return cached
	}
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	cx, cy := w/2, h/2
	from := g.FromAngle / 360
	pix, stride := img.Pix, img.Stride
	for y := 0; y < ih; y++ {
		dy := float64(y) + 0.5 - cy
		for x := 0; x < iw; x++ {
			dx := float64(x) + 0.5 - cx
			// CSS 角度：0deg 指向上，顺时针增加
			deg := math.Atan2(dx, -dy) * 180 / math.Pi
			if deg < 0 {
				deg += 360
			}
			t := deg/360 - from
			t -= math.Floor(t)
			c := sampleGradientStops(g.Stops, t)
			off := y*stride + x*4
			pix[off] = uint8(clamp01(c.R)*255 + 0.5)
			pix[off+1] = uint8(clamp01(c.G)*255 + 0.5)
			pix[off+2] = uint8(clamp01(c.B)*255 + 0.5)
			pix[off+3] = uint8(clamp01(c.A)*255 + 0.5)
		}
	}
	gradientCachePut(key, img)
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
