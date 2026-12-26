package render

import (
	"image"
	"math"
	"sync"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// 非轴对齐/非 1px 实线边框（圆角描边、虚线、dotted、legend 骑边框、粗线）
// 的 coverage 位图缓存。
//
// 软件后端下这些边框走 gg.DrawRoundedRectangle/DrawRectangle + Stroke 的
// 描边多边形光栅化，尺寸与形状在帧间高度重复。以白色调用 drawBorder 渲染成
// coverage 位图并按形状参数缓存，命中后复用 blitRoundRect 着色合成，
// 绕过全部描边光栅化。亚像素相位 fx/fy 纳入 key 保证抗锯齿边缘等价。
const (
	borderCacheCap      = 128
	borderMaxPixels     = 500_000 // 单张超过此像素数不缓存，避免描边外扩的大圆形占内存
	borderCachePadExtra = 2       // 描边半宽之外的抗锯齿留白
)

type borderKey struct {
	w, h, radius, lineWidth float64
	borderStyle             string
	hasTopGap               bool
	topGapX1, topGapX2      float64 // 相对边框左边缘的偏移
	fx, fy                  float64 // 亚像素相位
}

type borderSprite struct {
	img    *image.RGBA // 白色 coverage 位图
	ox, oy int         // 逻辑左上角(floor x, floor y)相对 img 左上角的偏移
}

var borderCache = struct {
	mu    sync.Mutex
	items map[borderKey]*borderSprite
	order []borderKey
}{items: make(map[borderKey]*borderSprite)}

// ClearBorderCache 清空边框描边 coverage 缓存（页面导航时调用）。
func ClearBorderCache() {
	borderCache.mu.Lock()
	borderCache.items = make(map[borderKey]*borderSprite)
	borderCache.order = nil
	borderCache.mu.Unlock()
}

func borderGet(key borderKey) *borderSprite {
	borderCache.mu.Lock()
	s, ok := borderCache.items[key]
	borderCache.mu.Unlock()
	if ok {
		return s
	}
	return nil
}

func borderPut(key borderKey, s *borderSprite) {
	borderCache.mu.Lock()
	if _, exists := borderCache.items[key]; !exists {
		borderCache.order = append(borderCache.order, key)
		if len(borderCache.order) > borderCacheCap {
			drop := len(borderCache.order) - borderCacheCap/2
			for _, k := range borderCache.order[:drop] {
				delete(borderCache.items, k)
			}
			borderCache.order = append([]borderKey(nil), borderCache.order[drop:]...)
		}
	}
	borderCache.items[key] = s
	borderCache.mu.Unlock()
}

// canCacheBorder 判断 CmdBorder 是否适合走描边 coverage 缓存快速路径。
// 仅覆盖单色、非实心 1px 矩形边框（后者已有 fillSolidBorderClipped 快路径）；
// BorderMultiColor 四色圆弧无法用单色 coverage 表达，故排除。
func canCacheBorder(dst *image.RGBA, cmd paint.Command) bool {
	return dst != nil && cmd.Rect.W > 0 && cmd.Rect.H > 0 &&
		!solidBorderShape(cmd) && !cmd.BorderMultiColor &&
		!cmd.HasTransform && cmd.BlendMode == "" && cmd.Filter == ""
}

// borderKeyOf 构造描边缓存 key 与逻辑左上角整数坐标。
func borderKeyOf(cmd paint.Command) (borderKey, int, int) {
	x, y := cmd.Rect.X, cmd.Rect.Y
	key := borderKey{
		w: cmd.Rect.W, h: cmd.Rect.H, radius: cmd.Radius, lineWidth: cmd.LineWidth,
		borderStyle: cmd.BorderStyle, hasTopGap: cmd.HasTopGap,
		fx: x - math.Floor(x), fy: y - math.Floor(y),
	}
	if cmd.HasTopGap {
		key.topGapX1 = cmd.TopGapX1 - x
		key.topGapX2 = cmd.TopGapX2 - x
	}
	return key, int(math.Floor(x)), int(math.Floor(y))
}

// renderBorderSprite 在透明离屏画布上以白色复现 drawBorder，得到 coverage 位图。
func renderBorderSprite(key borderKey) *borderSprite {
	pad := int(math.Ceil(key.lineWidth)) + borderCachePadExtra
	if pad < roundRectPad {
		pad = roundRectPad
	}
	tw := int(math.Ceil(key.w)) + 2*pad + 1
	th := int(math.Ceil(key.h)) + 2*pad + 1
	if tw < 1 || th < 1 || tw*th > borderMaxPixels {
		return nil
	}
	tmp := gg.NewContext(tw, th)
	tmp.Clear()
	white := css.Color{R: 1, G: 1, B: 1, A: 1}
	c := paint.Command{
		Kind:        paint.CmdBorder,
		Rect:        paint.Rect{X: float64(pad) + key.fx, Y: float64(pad) + key.fy, W: key.w, H: key.h},
		Radius:      key.radius,
		LineWidth:   key.lineWidth,
		BorderStyle: key.borderStyle,
		HasTopGap:   key.hasTopGap,
		Color:       white,
	}
	if key.hasTopGap {
		c.TopGapX1 = float64(pad) + key.fx + key.topGapX1
		c.TopGapX2 = float64(pad) + key.fx + key.topGapX2
	}
	drawBorder(tmp, c)
	return &borderSprite{img: tmp.Image().(*image.RGBA), ox: pad, oy: pad}
}

// drawBorderCached 尝试走描边 coverage 缓存快路径，返回是否命中。
// 命中时直接写 dst.Pix（调用方需 NotifyPixelsChanged），未命中由调用方回退 gg 绘制。
func drawBorderCached(dst *image.RGBA, cmd paint.Command) bool {
	if !canCacheBorder(dst, cmd) {
		return false
	}
	key, ix, iy := borderKeyOf(cmd)
	sprite := borderGet(key)
	if sprite == nil {
		sprite = renderBorderSprite(key)
		if sprite == nil {
			return false
		}
		borderPut(key, sprite)
	}
	blitRoundRect(dst, sprite.img, ix-sprite.ox, iy-sprite.oy, cmd.Color, clipPixelRect(cmd.Clip))
	return true
}
