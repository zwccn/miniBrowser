package render

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
)

// toGGMatrix 将 [a, b, c, d, e, f]（x'=a*x+c*y+e, y'=b*x+d*y+f）转换为 gg.Matrix。
func toGGMatrix(m [6]float64) gg.Matrix {
	return gg.Matrix{A: m[0], B: m[2], C: m[4], D: m[1], E: m[3], F: m[5]}
}

func ggBlendMode(name string) (gg.BlendMode, bool) {
	switch strings.ToLower(name) {
	case "multiply":
		return gg.BlendMultiply, true
	case "screen":
		return gg.BlendScreen, true
	case "overlay":
		return gg.BlendOverlay, true
	default:
		return gg.BlendNormal, false
	}
}

type filterParams struct {
	brightness, contrast, saturate, grayscale, invert, sepia, opacity float64
	blur                                                             float64
}

func parseFilter(s string) filterParams {
	p := filterParams{brightness: 1, contrast: 1, saturate: 1, opacity: 1}
	if s == "" || strings.EqualFold(strings.TrimSpace(s), "none") {
		return p
	}
	body := strings.TrimSpace(s)
	pos := 0
	for pos < len(body) {
		open := strings.IndexByte(body[pos:], '(')
		if open < 0 {
			break
		}
		open += pos
		name := strings.ToLower(strings.TrimSpace(body[pos:open]))
		end := strings.IndexByte(body[open:], ')')
		if end < 0 {
			break
		}
		arg := strings.TrimSpace(body[open+1 : open+end])
		v, _ := strconv.ParseFloat(strings.TrimSuffix(arg, "%"), 64)
		if strings.HasSuffix(arg, "%") {
			v /= 100
		}
		switch name {
		case "brightness":
			p.brightness = math.Max(0, v)
		case "contrast":
			p.contrast = math.Max(0, v)
		case "saturate":
			p.saturate = math.Max(0, v)
		case "grayscale":
			p.grayscale = clamp01(v)
		case "invert":
			p.invert = clamp01(v)
		case "sepia":
			p.sepia = clamp01(v)
		case "opacity":
			p.opacity = clamp01(v)
		case "blur":
			p.blur = math.Max(0, v)
		}
		pos = open + end + 1
	}
	return p
}

func applyFilterRGB(r, g, b float64, p filterParams) (float64, float64, float64) {
	if p.brightness != 1 {
		r *= p.brightness
		g *= p.brightness
		b *= p.brightness
	}
	if p.contrast != 1 {
		r = (r-0.5)*p.contrast + 0.5
		g = (g-0.5)*p.contrast + 0.5
		b = (b-0.5)*p.contrast + 0.5
	}
	if p.grayscale > 0 {
		gray := 0.2126*r + 0.7152*g + 0.0722*b
		r += (gray - r) * p.grayscale
		g += (gray - g) * p.grayscale
		b += (gray - b) * p.grayscale
	}
	if p.saturate != 1 {
		gray := 0.2126*r + 0.7152*g + 0.0722*b
		r = gray + (r-gray)*p.saturate
		g = gray + (g-gray)*p.saturate
		b = gray + (b-gray)*p.saturate
	}
	if p.sepia > 0 {
		sr := 0.393*r + 0.769*g + 0.189*b
		sg := 0.349*r + 0.686*g + 0.168*b
		sb := 0.272*r + 0.534*g + 0.131*b
		r += (sr - r) * p.sepia
		g += (sg - g) * p.sepia
		b += (sb - b) * p.sepia
	}
	if p.invert > 0 {
		r += (1 - r - r) * p.invert
		g += (1 - g - g) * p.invert
		b += (1 - b - b) * p.invert
	}
	return clamp01(r), clamp01(g), clamp01(b)
}

func applyFilterColor(c css.Color, filter string) css.Color {
	if filter == "" {
		return c
	}
	p := parseFilter(filter)
	r, g, b := applyFilterRGB(c.R, c.G, c.B, p)
	alpha := c.A
	if p.opacity < 1 {
		alpha *= p.opacity
	}
	return css.Color{R: r, G: g, B: b, A: alpha}
}

// applyFilterImage 对位图像素应用 CSS filter（颜色矩阵近似，blur 忽略）。
func applyFilterImage(img image.Image, filter string) image.Image {
	if img == nil || filter == "" {
		return img
	}
	p := parseFilter(filter)
	if p.brightness == 1 && p.contrast == 1 && p.saturate == 1 && p.grayscale == 0 &&
		p.invert == 0 && p.sepia == 0 && p.opacity == 1 {
		return img
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			nrgba := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			cr, cg, cb, ca := nrgba.R, nrgba.G, nrgba.B, nrgba.A
			r, g, bl := applyFilterRGB(float64(cr)/255, float64(cg)/255, float64(cb)/255, p)
			out.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r*255 + 0.5),
				G: uint8(g*255 + 0.5),
				B: uint8(bl*255 + 0.5),
				A: uint8(clamp01(float64(ca)/255*p.opacity)*255 + 0.5),
			})
		}
	}
	return out
}
