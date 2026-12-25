package render

import (
	"fmt"
	"image"
	"math"
	"strings"
	"sync"

	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// textFillCache 缓存 background-clip:text 的多层渐变合成位图。
var (
	textFillMu    sync.Mutex
	textFillCache = make(map[string]*image.RGBA)
)

// ClearTextFillCache 在导航时清空渐变文字位图缓存。
func ClearTextFillCache() {
	textFillMu.Lock()
	textFillCache = make(map[string]*image.RGBA)
	textFillMu.Unlock()
}

// textFillImage 把 background-clip:text 的渐变层（底层在前）合成为一张非预乘 RGBA 位图。
func textFillImage(layers []css.BackgroundLayer, w, h float64) *image.RGBA {
	iw, ih := int(math.Ceil(w)), int(math.Ceil(h))
	if iw < 1 || ih < 1 || len(layers) == 0 {
		return nil
	}
	key := textFillKey(layers, iw, ih)
	textFillMu.Lock()
	if img, ok := textFillCache[key]; ok {
		textFillMu.Unlock()
		return img
	}
	textFillMu.Unlock()

	fill := image.NewRGBA(image.Rect(0, 0, iw, ih))
	for _, layer := range layers {
		var src image.Image
		switch layer.Image.Kind {
		case "linear-gradient":
			if layer.Image.Gradient != nil {
				src = renderGradient(layer.Image.Gradient, w, h)
			}
		case "radial-gradient":
			if layer.Image.Radial != nil {
				src = renderRadialGradient(layer.Image.Radial, w, h)
			}
		case "conic-gradient":
			if layer.Image.Conic != nil {
				src = renderConicGradient(layer.Image.Conic, w, h)
			}
		default:
			continue
		}
		if src == nil {
			continue
		}
		overNonPremul(fill, src)
	}
	textFillMu.Lock()
	if len(textFillCache) > 256 {
		textFillCache = make(map[string]*image.RGBA)
	}
	textFillCache[key] = fill
	textFillMu.Unlock()
	return fill
}

// overNonPremul 将非预乘 src 以 source-over 合成到非预乘 dst（尺寸一致）。
func overNonPremul(dst *image.RGBA, src image.Image) {
	sb := src.Bounds()
	if sb.Dx() != dst.Bounds().Dx() || sb.Dy() != dst.Bounds().Dy() {
		return
	}
	w, h := sb.Dx(), sb.Dy()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sr, sg, sbv, sa := src.At(sb.Min.X+x, sb.Min.Y+y).RGBA()
			sr8, sg8, sb8, sa8 := uint8(sr>>8), uint8(sg>>8), uint8(sbv>>8), uint8(sa>>8)
			if sa8 == 0 {
				continue
			}
			off := y*dst.Stride + x*4
			if sa8 == 255 {
				dst.Pix[off], dst.Pix[off+1], dst.Pix[off+2], dst.Pix[off+3] = sr8, sg8, sb8, 255
				continue
			}
			inv := uint32(255 - sa8)
			dr, dg, db, da := dst.Pix[off], dst.Pix[off+1], dst.Pix[off+2], dst.Pix[off+3]
			outA := uint32(sa8) + uint32(da)*inv/255
			if outA == 0 {
				continue
			}
			dst.Pix[off] = uint8((uint32(sr8)*uint32(sa8) + uint32(dr)*inv + 127) / outA)
			dst.Pix[off+1] = uint8((uint32(sg8)*uint32(sa8) + uint32(dg)*inv + 127) / outA)
			dst.Pix[off+2] = uint8((uint32(sb8)*uint32(sa8) + uint32(db)*inv + 127) / outA)
			dst.Pix[off+3] = uint8(outA)
		}
	}
}

func textFillKey(layers []css.BackgroundLayer, iw, ih int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%dx%d", iw, ih)
	for _, l := range layers {
		switch l.Image.Kind {
		case "linear-gradient":
			g := l.Image.Gradient
			fmt.Fprintf(&b, "|L:%.3f", g.Angle)
			for _, s := range g.Stops {
				fmt.Fprintf(&b, ",%.4f:%08x", s.Offset, colorKey(s.Color))
			}
		case "radial-gradient":
			g := l.Image.Radial
			b.WriteString("|R:")
			for _, s := range g.Stops {
				fmt.Fprintf(&b, "%.4f:%08x", s.Offset, colorKey(s.Color))
			}
		case "conic-gradient":
			g := l.Image.Conic
			b.WriteString("|C:")
			for _, s := range g.Stops {
				fmt.Fprintf(&b, "%.4f:%08x", s.Offset, colorKey(s.Color))
			}
		}
	}
	return b.String()
}

func colorKey(c css.Color) uint32 {
	q := func(v float64) uint32 {
		n := int(v + 0.5)
		if n < 0 {
			return 0
		}
		if n > 255 {
			return 255
		}
		return uint32(n)
	}
	return q(c.R*255)<<24 | q(c.G*255)<<16 | q(c.B*255)<<8 | q(c.A*255)
}

// blitTextGradient 把白色 coverage 位图按渐变位图着色后 1:1 合成到 dst。
// coverage 左上角在 dst 的 (dx,dy)，渐变左上角在 dst 的 (gx,gy)。
func blitTextGradient(dst, cov, fill *image.RGBA, dx, dy, gx, gy int, clip *paint.Rect) {
	cr := cov.Bounds()
	dr := image.Rect(dx, dy, dx+cr.Dx(), dy+cr.Dy()).Intersect(dst.Bounds())
	if clip != nil {
		dr = dr.Intersect(image.Rect(int(clip.X), int(clip.Y),
			int(math.Ceil(clip.X+clip.W)), int(math.Ceil(clip.Y+clip.H))))
	}
	fr := fill.Bounds()
	if dr.Empty() {
		return
	}
	sx0 := dr.Min.X - dx
	parallelRows(dr.Min.Y, dr.Max.Y, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			soff := cov.PixOffset(sx0, y-dy)
			doff := dst.PixOffset(dr.Min.X, y)
			fy := y - gy
			for x := dr.Min.X; x < dr.Max.X; x++ {
				coverage := uint32(cov.Pix[soff+3])
				if coverage == 0 {
					soff += 4
					doff += 4
					continue
				}
				fx := x - gx
				var fr8, fg8, fb8, fa8 uint8
				if fx >= 0 && fx < fr.Dx() && fy >= 0 && fy < fr.Dy() {
					foff := fill.PixOffset(fx, fy)
					fr8, fg8, fb8, fa8 = fill.Pix[foff], fill.Pix[foff+1], fill.Pix[foff+2], fill.Pix[foff+3]
				}
				sa := coverage * uint32(fa8) / 255
				if sa != 0 {
					sr8 := uint32(fr8) * sa / 255
					sg8 := uint32(fg8) * sa / 255
					sb8 := uint32(fb8) * sa / 255
					if sa == 255 {
						dst.Pix[doff] = uint8(sr8)
						dst.Pix[doff+1] = uint8(sg8)
						dst.Pix[doff+2] = uint8(sb8)
						dst.Pix[doff+3] = 255
					} else {
						inv := 255 - sa
						dst.Pix[doff] = uint8(sr8 + (uint32(dst.Pix[doff])*inv+127)/255)
						dst.Pix[doff+1] = uint8(sg8 + (uint32(dst.Pix[doff+1])*inv+127)/255)
						dst.Pix[doff+2] = uint8(sb8 + (uint32(dst.Pix[doff+2])*inv+127)/255)
						dst.Pix[doff+3] = uint8(sa + (uint32(dst.Pix[doff+3])*inv+127)/255)
					}
				}
				soff += 4
				doff += 4
			}
		}
	})
}
