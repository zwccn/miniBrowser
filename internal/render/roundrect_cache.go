package render

import (
	"image"
	"math"
	"sync"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// 圆角矩形 coverage 位图缓存。
//
// 软件后端下 gg.DrawRoundedRectangle+Fill 走圆角路径的多边形光栅化，
// 即使 57x21 的小按钮单条也要 ~0.2ms，且相同尺寸/圆角在帧间高度重复。
// 以白色把圆角形状渲染成 coverage 位图并按 (w,h,radius,fx,fy) 缓存，
// 命中后复用 blitTextSprite 的着色合成，绕过全部圆角路径光栅化。
// 亚像素相位 fx/fy 纳入 key（Float64 精确比较），保证抗锯齿边缘逐像素等价。
const (
	roundRectCacheCap  = 128
	roundRectMaxPixels = 500_000 // 单张超过此像素数不缓存，避免大圆形占内存
	roundRectPad       = 2       // 容纳圆角抗锯齿与亚像素偏移
)

type roundRectKey struct {
	w, h, radius float64
	fx, fy       float64
}

type roundRectSprite struct {
	img    *image.RGBA // 白色 coverage 位图
	ox, oy int         // 逻辑左上角(floor x, floor y)相对 img 左上角的偏移
}

var roundRectCache = struct {
	mu    sync.Mutex
	items map[roundRectKey]*roundRectSprite
	order []roundRectKey
}{items: make(map[roundRectKey]*roundRectSprite)}

// ClearRoundRectCache 清空圆角矩形 coverage 缓存（页面导航时调用）。
func ClearRoundRectCache() {
	roundRectCache.mu.Lock()
	roundRectCache.items = make(map[roundRectKey]*roundRectSprite)
	roundRectCache.order = nil
	roundRectCache.mu.Unlock()
}

func roundRectGet(key roundRectKey) *roundRectSprite {
	roundRectCache.mu.Lock()
	s, ok := roundRectCache.items[key]
	roundRectCache.mu.Unlock()
	if ok {
		return s
	}
	return nil
}

func roundRectPut(key roundRectKey, s *roundRectSprite) {
	roundRectCache.mu.Lock()
	if _, exists := roundRectCache.items[key]; !exists {
		roundRectCache.order = append(roundRectCache.order, key)
		if len(roundRectCache.order) > roundRectCacheCap {
			drop := len(roundRectCache.order) - roundRectCacheCap/2
			for _, k := range roundRectCache.order[:drop] {
				delete(roundRectCache.items, k)
			}
			roundRectCache.order = append([]roundRectKey(nil), roundRectCache.order[drop:]...)
		}
	}
	roundRectCache.items[key] = s
	roundRectCache.mu.Unlock()
}

// roundRectKeyOf 构造圆角矩形缓存 key 与逻辑左上角整数坐标。
func roundRectKeyOf(w, h, radius, x, y float64) (roundRectKey, int, int) {
	fx, fy := x-math.Floor(x), y-math.Floor(y)
	return roundRectKey{w: w, h: h, radius: radius, fx: fx, fy: fy},
		int(math.Floor(x)), int(math.Floor(y))
}

// canCacheRoundRect 判断圆角矩形是否适合走 coverage 缓存快速路径。
func canCacheRoundRect(dst *image.RGBA, w, h, radius float64, cmd paint.Command) bool {
	return dst != nil && w > 0 && h > 0 && radius > 0 &&
		!cmd.HasTransform && cmd.BlendMode == "" && cmd.Filter == ""
}

// renderRoundRectSprite 在透明离屏画布上以白色复现圆角矩形，得到 coverage 位图。
func renderRoundRectSprite(key roundRectKey) *roundRectSprite {
	tw := int(math.Ceil(key.w)) + 2*roundRectPad + 1
	th := int(math.Ceil(key.h)) + 2*roundRectPad + 1
	if tw < 1 || th < 1 || tw*th > roundRectMaxPixels {
		return nil
	}
	tmp := gg.NewContext(tw, th)
	tmp.Clear()
	tmp.SetRGBA(1, 1, 1, 1)
	tmp.DrawRoundedRectangle(roundRectPad+key.fx, roundRectPad+key.fy, key.w, key.h, key.radius)
	_ = tmp.Fill()
	return &roundRectSprite{img: tmp.Image().(*image.RGBA), ox: roundRectPad, oy: roundRectPad}
}

// clipPixelRect 把 paint.Rect 裁剪区转成与 solidRectPixel 一致的整数像素矩形，
// 供 coverage blit 复用，保证与 Pix 直访快路径的裁剪口径一致。
func clipPixelRect(clip *paint.Rect) *image.Rectangle {
	if clip == nil {
		return nil
	}
	r := solidRectPixel(*clip)
	return &r
}

// drawRoundRectCached 尝试走圆角矩形 coverage 缓存快路径，返回是否命中。
// 命中时直接写 dst.Pix（调用方需 NotifyPixelsChanged），未命中由调用方回退 gg 绘制。
func drawRoundRectCached(dst *image.RGBA, x, y, w, h, radius float64,
	col css.Color, clip *paint.Rect, cmd paint.Command) bool {
	if !canCacheRoundRect(dst, w, h, radius, cmd) {
		return false
	}
	key, ix, iy := roundRectKeyOf(w, h, radius, x, y)
	sprite := roundRectGet(key)
	if sprite == nil {
		sprite = renderRoundRectSprite(key)
		if sprite == nil {
			return false
		}
		roundRectPut(key, sprite)
	}
	blitRoundRect(dst, sprite.img, ix-sprite.ox, iy-sprite.oy, col, clipPixelRect(clip))
	return true
}

// blitRoundRect 把圆角矩形白色 coverage 位图按 col 着色后 1:1 合成到 dst，
// 左上角对齐 (dx, dy)，并应用整数像素裁剪 clip。与 blitTextSprite 同一着色口径。
func blitRoundRect(dst, src *image.RGBA, dx, dy int, col css.Color, clip *image.Rectangle) {
	sr := src.Bounds()
	dr := image.Rect(dx, dy, dx+sr.Dx(), dy+sr.Dy()).Intersect(dst.Bounds())
	if clip != nil {
		dr = dr.Intersect(*clip)
	}
	if dr.Empty() {
		return
	}
	g := gg.RGBA{R: col.R, G: col.G, B: col.B, A: col.A}
	r16, g16, b16, a16 := g.RGBA()
	baseR, baseG, baseB, baseA := uint8(r16>>8), uint8(g16>>8), uint8(b16>>8), uint8(a16>>8)
	if baseA == 0 {
		return
	}
	sx0 := dr.Min.X - dx
	parallelRows(dr.Min.Y, dr.Max.Y, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			soff := src.PixOffset(sx0, y-dy)
			doff := dst.PixOffset(dr.Min.X, y)
			for x := dr.Min.X; x < dr.Max.X; x++ {
				cov := uint32(src.Pix[soff+3])
				if cov != 0 {
					sa := uint32(baseA) * cov / 255
					if sa != 0 {
						if sa == 255 {
							dst.Pix[doff] = uint8(uint32(baseR) * cov / 255)
							dst.Pix[doff+1] = uint8(uint32(baseG) * cov / 255)
							dst.Pix[doff+2] = uint8(uint32(baseB) * cov / 255)
							dst.Pix[doff+3] = 255
						} else {
							inv := 255 - sa
							sr8 := uint32(baseR) * cov / 255
							sg8 := uint32(baseG) * cov / 255
							sb8 := uint32(baseB) * cov / 255
							dst.Pix[doff] = uint8(sr8 + (uint32(dst.Pix[doff])*inv+127)/255)
							dst.Pix[doff+1] = uint8(sg8 + (uint32(dst.Pix[doff+1])*inv+127)/255)
							dst.Pix[doff+2] = uint8(sb8 + (uint32(dst.Pix[doff+2])*inv+127)/255)
							dst.Pix[doff+3] = uint8(sa + (uint32(dst.Pix[doff+3])*inv+127)/255)
						}
					}
				}
				soff += 4
				doff += 4
			}
		}
	})
}
