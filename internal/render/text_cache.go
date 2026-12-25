package render

import (
	"image"
	"math"
	"sync"

	"github.com/gogpu/gg"
	"github.com/gogpu/gg/text"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// 文本行 coverage 位图缓存。
//
// 软件后端下 drawTextRun → cc.DrawString → text.Draw 对每个字形做
// RasterizeHinted + draw.DrawMask 逐像素合成；一帧 21 条文本累计约 9.9ms，
// 且相同文本/样式在帧间几乎不变（动画多改 opacity/颜色而非字形）。
//
// 将整条文本行以白色渲染成 coverage 位图，key 不含颜色，命中后按当前颜色
// 着色并以 1:1 整数 Pix 直访 source-over 合成，绕过全部字形光栅化与
// draw.DrawMask 通用路径。子像素相位 fx/fy 纳入 key（Float64 精确比较），
// 保证字形 subpixel 光栅化与逐条绘制逐字节等价；颜色/透明度变化不影响命中。
const (
	textSpriteCacheCap  = 256
	textSpriteMaxPixels = 2_000_000 // 单张超过此像素数的文本不缓存，避免超大字号占内存
)

type textSpriteKey struct {
	text          string
	family        string
	fontSize      float64
	letterSpacing float64
	fx, fy        float64 // 基线坐标的小数部分（决定字形 subpixel 光栅化）
	bold, italic, mono bool
}

type textSprite struct {
	img       *image.RGBA // 裁剪到 ink 紧包围盒的白色 coverage 位图
	ox, oy    int         // 基线整数部分相对 img 左上角的偏移：blit 坐标 = (ix-ox, iy-oy)
}

var textSpriteCache = struct {
	mu    sync.Mutex
	items map[textSpriteKey]*textSprite
	order []textSpriteKey
}{items: make(map[textSpriteKey]*textSprite)}

// ClearTextCache 清空文本行位图缓存（页面导航或 @font-face 变更时调用）。
func ClearTextCache() {
	textSpriteCache.mu.Lock()
	textSpriteCache.items = make(map[textSpriteKey]*textSprite)
	textSpriteCache.order = nil
	textSpriteCache.mu.Unlock()
}

func textSpriteGet(key textSpriteKey) *textSprite {
	textSpriteCache.mu.Lock()
	s, ok := textSpriteCache.items[key]
	textSpriteCache.mu.Unlock()
	if ok {
		return s
	}
	return nil
}

func textSpritePut(key textSpriteKey, s *textSprite) {
	textSpriteCache.mu.Lock()
	if _, exists := textSpriteCache.items[key]; !exists {
		textSpriteCache.order = append(textSpriteCache.order, key)
		if len(textSpriteCache.order) > textSpriteCacheCap {
			drop := len(textSpriteCache.order) - textSpriteCacheCap/2
			for _, k := range textSpriteCache.order[:drop] {
				delete(textSpriteCache.items, k)
			}
			textSpriteCache.order = append([]textSpriteKey(nil), textSpriteCache.order[drop:]...)
		}
	}
	textSpriteCache.items[key] = s
	textSpriteCache.mu.Unlock()
}

// pureTranslation 返回纯平移变换的 (dx, dy)；非纯平移返回 ok=false。
// 纯平移不改变字形光栅化，只平移绘制位置，故可复用 coverage 位图缓存。
func pureTranslation(cmd paint.Command) (dx, dy float64, ok bool) {
	if !cmd.HasTransform {
		return 0, 0, true
	}
	m := cmd.Transform
	if m[0] == 1 && m[1] == 0 && m[2] == 0 && m[3] == 1 {
		return m[4], m[5], true
	}
	return 0, 0, false
}

// canCacheTextSprite 判断一条 CmdText 是否适合走 coverage 位图缓存快速路径。
// -webkit-text-stroke 需双色（填充 + 描边），无法用单一 coverage 着色，排除。
func canCacheTextSprite(dst *image.RGBA, cmd paint.Command) bool {
	if dst == nil || cmd.Text == "" || cmd.BlendMode != "" || cmd.Filter != "" {
		return false
	}
	if cmd.HasTextStroke && cmd.TextStrokeWidth > 0 {
		return false
	}
	_, _, ok := pureTranslation(cmd)
	return ok
}

// textSpriteKeyOf 构造文本行缓存 key 与基线整数坐标。
func textSpriteKeyOf(cmd paint.Command, bx, by float64) (textSpriteKey, int, int) {
	fx, fy := bx-math.Floor(bx), by-math.Floor(by)
	return textSpriteKey{
		text:          cmd.Text,
		family:        cmd.FontFamily,
		fontSize:      cmd.FontSize,
		letterSpacing: cmd.LetterSpacing,
		fx:            fx,
		fy:            fy,
		bold:          cmd.Bold,
		italic:        cmd.Italic,
		mono:          cmd.Mono,
	}, int(math.Floor(bx)), int(math.Floor(by))
}

// renderTextSprite 在透明离屏画布上以白色复现整行文本，得到 coverage 位图。
// 基线落在 (padX+fx, padY+fy)，使字形 subpixel 相位与目标位置完全一致。
func renderTextSprite(fonts *FontBook, cmd paint.Command, key textSpriteKey) *textSprite {
	face := fonts.FaceStyledFamily(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono, cmd.FontFamily)
	w, h := text.Measure(cmd.Text, face)
	runes := len([]rune(cmd.Text))
	padX := int(math.Ceil(cmd.FontSize*1.5+math.Abs(cmd.LetterSpacing)*float64(runes)+16))
	padY := int(math.Ceil(cmd.FontSize*1.6+16))
	tw := int(math.Ceil(w)) + 2*padX
	th := int(math.Ceil(math.Max(h, cmd.FontSize*1.4))) + 2*padY
	if tw < 1 || th < 1 || tw*th > textSpriteMaxPixels {
		return nil
	}
	tmp := gg.NewContext(tw, th)
	tmp.Clear()
	bx, by := float64(padX)+key.fx, float64(padY)+key.fy
	white := css.Color{R: 1, G: 1, B: 1, A: 1}
	drawTextRun(tmp, fonts, cmd, white, bx, by)
	img := tmp.Image().(*image.RGBA)
	// 裁剪到 ink 紧包围盒：文本行四周 padding 常占 60%+ 面积，
	// 裁剪后 blit 只遍历实际有字像素，避免大量 cov==0 的空转。
	minX, minY, maxX, maxY := tw, th, -1, -1
	for y := 0; y < th; y++ {
		row := img.PixOffset(0, y)
		for x := 0; x < tw; x++ {
			if img.Pix[row+x*4+3] != 0 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < 0 {
		// 全空白（如纯空格）：缓存一张 1x1 全透明位图即可。
		return &textSprite{
			img: &image.RGBA{Pix: []byte{0, 0, 0, 0}, Stride: 4, Rect: image.Rect(0, 0, 1, 1)},
			ox:  padX, oy: padY,
		}
	}
	cw, ch := maxX-minX+1, maxY-minY+1
	trimmed := image.NewRGBA(image.Rect(0, 0, cw, ch))
	for y := 0; y < ch; y++ {
		soff := img.PixOffset(minX, minY+y)
		copy(trimmed.Pix[y*trimmed.Stride:], img.Pix[soff:soff+cw*4])
	}
	// 基线整数 ix 落在裁剪图坐标 (padX - minX)，iy 落在 (padY - minY)。
	return &textSprite{img: trimmed, ox: padX - minX, oy: padY - minY}
}

// blitTextSprite 把白色 coverage 位图按 col 着色后 1:1 合成到 dst，左上角对齐 (dx, dy)，
// 并应用矩形 clip。颜色量化遵循 gg.RGBA（预乘 16bit → 8bit 取高字节），与
// cc.SetRGBA + drawTextRun 逐像素等价；可并行按行处理。
func blitTextSprite(dst, src *image.RGBA, dx, dy int, col css.Color, clip *paint.Rect) {
	sr := src.Bounds()
	dr := image.Rect(dx, dy, dx+sr.Dx(), dy+sr.Dy()).Intersect(dst.Bounds())
	if clip != nil {
		dr = dr.Intersect(image.Rect(int(clip.X), int(clip.Y),
			int(math.Ceil(clip.X+clip.W)), int(math.Ceil(clip.Y+clip.H))))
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
