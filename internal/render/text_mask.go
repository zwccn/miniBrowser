package render

import (
	"image"
	"math"

	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// textMask 是作用于文字 coverage 的水平线性渐变遮罩（mask-image: linear-gradient）。
type textMask struct {
	img    *image.RGBA // 遮罩 alpha（逐像素 0..255）
	x, y   int         // 遮罩左上角在目标画布坐标
	w, h   int
}

// prepareTextMask 根据 mask-image / mask-size / mask-position 构造遮罩位图。
// mask-position 百分比按 (容器尺寸 - 遮罩尺寸) 解析，与 background-position 一致。
func prepareTextMask(cmd paint.Command, tx, ty float64) *textMask {
	g := cmd.MaskLinear
	r := cmd.MaskRect
	if g == nil || r.W <= 0 || r.H <= 0 {
		return nil
	}
	ctx := css.ResolveCtx{
		FontSize: cmd.FontSize, RootFontSize: 16,
		ViewportW: 800, ViewportH: 600, ContainingW: r.W, ContainingH: r.H,
	}
	mw, mh := r.W, r.H
	if cmd.MaskSize.Kind == "explicit" {
		if !cmd.MaskSize.W.IsAuto() {
			mw = cmd.MaskSize.W.Resolve(ctx)
		}
		if !cmd.MaskSize.H.IsAuto() {
			mh = cmd.MaskSize.H.ResolveY(ctx)
		}
	}
	iw, ih := int(math.Ceil(mw)), int(math.Ceil(mh))
	if iw < 1 || ih < 1 || iw*ih > 4*1024*1024 {
		return nil
	}
	posX, posY := 0.0, 0.0
	if cmd.MaskPos.X.Unit == "%" {
		posX = cmd.MaskPos.X.Val / 100 * (r.W - mw)
	} else {
		posX = cmd.MaskPos.X.Resolve(ctx)
	}
	if cmd.MaskPos.Y.Unit == "%" {
		posY = cmd.MaskPos.Y.Val / 100 * (r.H - mh)
	} else {
		posY = cmd.MaskPos.Y.ResolveY(ctx)
	}
	grad := renderGradient(g, mw, mh)
	if grad == nil {
		return nil
	}
	// 提取渐变的 alpha 通道作为遮罩强度（transparent -> #000 即 0 -> 255）。
	mask := image.NewRGBA(image.Rect(0, 0, iw, ih))
	gb := grad.Bounds()
	for y := 0; y < ih; y++ {
		for x := 0; x < iw; x++ {
			_, _, _, a := grad.At(gb.Min.X+x, gb.Min.Y+y).RGBA()
			mask.Pix[y*mask.Stride+x*4+3] = uint8(a >> 8)
		}
	}
	return &textMask{
		img: mask,
		x:   int(math.Floor(r.X + tx + posX)),
		y:   int(math.Floor(r.Y + ty + posY)),
		w:   iw, h: ih,
	}
}

// applyTextMask 把 mask 强度乘进 coverage 位图（返回新位图，不修改原缓存）。
func applyTextMask(cov *image.RGBA, dx, dy int, m *textMask) *image.RGBA {
	if m == nil {
		return cov
	}
	cb := cov.Bounds()
	cw, ch := cb.Dx(), cb.Dy()
	out := image.NewRGBA(image.Rect(0, 0, cw, ch))
	copy(out.Pix, cov.Pix)
	parallelRows(0, ch, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			my := dy + y - m.y
			if my < 0 || my >= m.h {
				for x := 0; x < cw; x++ {
					out.Pix[y*out.Stride+x*4+3] = 0
				}
				continue
			}
			for x := 0; x < cw; x++ {
				mx := dx + x - m.x
				var a uint8
				if mx >= 0 && mx < m.w {
					a = m.img.Pix[my*m.img.Stride+mx*4+3]
				}
				off := y*out.Stride + x*4 + 3
				out.Pix[off] = uint8(uint32(out.Pix[off]) * uint32(a) / 255)
			}
		}
	})
	return out
}
