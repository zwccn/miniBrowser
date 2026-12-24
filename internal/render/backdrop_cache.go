package render

import (
	"image"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/gogpu/gg"
	"gobrowser/internal/paint"
)

// 静态全屏背景段合成缓存。
//
// 软件后端下 cc.DrawImageEx 走 SetFillPattern→Fill 的逐像素 bilinear 采样，
// 一张 800x556 的全屏渐变位图一次就要 ~84ms；带 mask-image 的 .grid 还要每帧
// 新建离屏画布、平铺 64px tile、做 ~48 万次 mask 相乘，单条 ~207ms。
// 但这些全屏背景层的参数在帧间基本不变（变化的多是 background-position，
// 如 .grid 的 30s drift 每帧不足 0.04px）。
//
// 将连续的、可缓存的全屏背景命令段按视觉签名预合成为一张与画布 1:1 对齐的
// 预乘 RGBA 位图，命中后直接用整数 Pix 直访 source-over 合成，跳过全部慢路径。
// 叠放顺序保持不变：段被动画层（如 .ghost 呼吸文字、.scan 扫描线）自然切分。
const backdropCacheCap = 32

var backdropCache = struct {
	mu    sync.Mutex
	items map[string]*image.RGBA
	order []string
}{items: make(map[string]*image.RGBA)}

// ClearBackdropCache 清空背景段合成缓存（页面导航时调用）。
func ClearBackdropCache() {
	backdropCache.mu.Lock()
	backdropCache.items = make(map[string]*image.RGBA)
	backdropCache.order = nil
	backdropCache.mu.Unlock()
}

type backdropSegment struct {
	img  *image.RGBA      // 与画布同尺寸的 1:1 预乘 RGBA（透明底）
	rect image.Rectangle  // 段内命令的包围盒（已 clamp 到画布内）
	end  int              // 段结束后下一条命令的下标
}

// backdropRect 返回命令经祖先 overflow 裁剪后的有效可见矩形。
func backdropRect(cmd paint.Command) paint.Rect {
	r := cmd.Rect
	if cmd.Clip != nil {
		c := *cmd.Clip
		x0 := math.Max(r.X, c.X)
		y0 := math.Max(r.Y, c.Y)
		x1 := math.Min(r.X+r.W, c.X+c.W)
		y1 := math.Min(r.Y+r.H, c.Y+c.H)
		r = paint.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	return r
}

// canCacheBackdrop 判断一条命令是否适合纳入静态背景段缓存。
// 只接纳无变换、无滤镜、无混合模式、无圆角的全屏/大面积 CmdBackground。
// 祖先 overflow 裁剪（如 body overflow:hidden）是固定矩形，离屏合成时一并应用。
// 渐变背景的 cmd.Image 为 nil（渲染期按 BgRadial/BackgroundGrad 现场生成），
// 仅 url 背景需要 cmd.Image != nil。
func canCacheBackdrop(cmd paint.Command) bool {
	if cmd.Kind != paint.CmdBackground {
		return false
	}
	if cmd.HasTransform || cmd.BgClipRect != nil {
		return false
	}
	if cmd.Filter != "" || cmd.BlendMode != "" || cmd.Radius > 0 {
		return false
	}
	r := backdropRect(cmd)
	if r.W < 200 || r.H < 200 {
		return false
	}
	switch cmd.BackgroundKind {
	case "linear-gradient":
		return cmd.BackgroundGrad != nil
	case "radial-gradient":
		return cmd.BgRadial != nil
	case "conic-gradient":
		return cmd.BgConic != nil
	case "url":
		return cmd.Image != nil
	}
	return false
}

// backdropCmdSig 把影响 drawBackground 结果的全部字段序列化进签名。
func backdropCmdSig(sb *strings.Builder, cmd paint.Command, w, h float64) {
	f := func(v float64) { sb.WriteString(strconv.FormatFloat(v, 'g', -1, 64)); sb.WriteByte(',') }
	f(cmd.Rect.X)
	f(cmd.Rect.Y)
	f(cmd.Rect.W)
	f(cmd.Rect.H)
	if cmd.Clip != nil {
		sb.WriteByte('C')
		f(cmd.Clip.X)
		f(cmd.Clip.Y)
		f(cmd.Clip.W)
		f(cmd.Clip.H)
	}
	f(cmd.Opacity)
	sb.WriteString(cmd.BackgroundKind)
	sb.WriteByte('|')
	if cmd.BackgroundGrad != nil {
		iw, ih := gradientTileSize(cmd)
		sb.WriteString(linearKey(cmd.BackgroundGrad, int(iw), int(ih)))
	}
	if cmd.BgRadial != nil {
		iw, ih := gradientTileSize(cmd)
		sb.WriteString(radialKey(cmd.BgRadial, cmd.Rect.W, cmd.Rect.H, int(iw), int(ih)))
	}
	if cmd.BgConic != nil {
		iw, ih := gradientTileSize(cmd)
		sb.WriteString(conicKey(cmd.BgConic, int(iw), int(ih)))
	}
	if cmd.MaskRadial != nil {
		sb.WriteString("mask:")
		sb.WriteString(radialKey(cmd.MaskRadial, cmd.Rect.W, cmd.Rect.H, int(cmd.Rect.W), int(cmd.Rect.H)))
	}
	if cmd.BackgroundKind == "url" && cmd.Image != nil {
		b := cmd.Image.Bounds()
		sb.WriteString("url:")
		sb.WriteString(strconv.Itoa(b.Dx()))
		sb.WriteByte('x')
		sb.WriteString(strconv.Itoa(b.Dy()))
	}
	sb.WriteByte('|')
	sb.WriteString(cmd.BackgroundSize.Kind)
	sb.WriteByte(':')
	f(cmd.BackgroundSize.W.Val)
	sb.WriteString(cmd.BackgroundSize.W.Unit)
	f(cmd.BackgroundSize.H.Val)
	sb.WriteString(cmd.BackgroundSize.H.Unit)
	sb.WriteByte('|')
	// background-position 量化到整数像素：drift 类缓慢动画（30s 移 64px）
	// 每 ~28 帧才跨 1px，缓存命中率大幅提升，误差 ≤1px 肉眼不可见。
	sb.WriteString(strconv.FormatInt(int64(math.Round(cmd.BackgroundPos.X.Val)), 10))
	sb.WriteByte(',')
	sb.WriteString(strconv.FormatInt(int64(math.Round(cmd.BackgroundPos.Y.Val)), 10))
	sb.WriteByte(',')
	sb.WriteString(cmd.BackgroundPos.X.Unit)
	sb.WriteString(cmd.BackgroundPos.Y.Unit)
	sb.WriteByte('|')
	if cmd.BackgroundRepeat.X {
		sb.WriteByte('1')
	}
	if cmd.BackgroundRepeat.Y {
		sb.WriteByte('1')
	}
	sb.WriteByte(';')
}

// collectBackdropSegments 预先扫描命令序列，把连续可缓存背景段解析为合成缓存。
// 返回 startIdx -> segment；drawCommands 在段起点直接合成并跳过段内命令。
func collectBackdropSegments(cmds []paint.Command, w, h float64, enabled bool) map[int]backdropSegment {
	if !enabled || w < 1 || h < 1 {
		return nil
	}
	iw, ih := int(w+0.5), int(h+0.5)
	all := make(map[int]backdropSegment)
	for i := 0; i < len(cmds); {
		if !canCacheBackdrop(cmds[i]) {
			i++
			continue
		}
		start := i
		var sb strings.Builder
		sb.WriteString("B|")
		sb.WriteString(strconv.Itoa(iw))
		sb.WriteByte('x')
		sb.WriteString(strconv.Itoa(ih))
		sb.WriteByte('|')
		rect := image.Rect(iw, ih, 0, 0)
		for i < len(cmds) && canCacheBackdrop(cmds[i]) {
			backdropCmdSig(&sb, cmds[i], w, h)
			br := backdropRect(cmds[i])
			r := image.Rect(
				int(br.X), int(br.Y),
				int(br.X+br.W+0.5), int(br.Y+br.H+0.5),
			).Intersect(image.Rect(0, 0, iw, ih))
			rect = rect.Union(r)
			i++
		}
		key := sb.String()
		img := backdropCacheGet(key)
		if img == nil {
			tmp := gg.NewContext(iw, ih)
			tmp.Clear()
			for _, c := range cmds[start:i] {
				// 离屏应用祖先 overflow 裁剪，保证与常规路径逐条绘制等价。
				tmp.Push()
				if c.Clip != nil {
					tmp.ClipRect(c.Clip.X, c.Clip.Y, c.Clip.W, c.Clip.H)
				}
				drawBackground(tmp, c)
				tmp.Pop()
			}
			owner := tmp.Image().(*image.RGBA)
			img = &image.RGBA{
				Pix:    append([]byte(nil), owner.Pix...),
				Stride: owner.Stride,
				Rect:   owner.Rect,
			}
			backdropCachePut(key, img)
		}
		if !rect.Empty() {
			all[start] = backdropSegment{img: img, rect: rect, end: i}
		}
	}
	return all
}

func backdropCacheGet(key string) *image.RGBA {
	backdropCache.mu.Lock()
	img, ok := backdropCache.items[key]
	backdropCache.mu.Unlock()
	if ok {
		return img
	}
	return nil
}

func backdropCachePut(key string, img *image.RGBA) {
	backdropCache.mu.Lock()
	if _, exists := backdropCache.items[key]; !exists {
		backdropCache.order = append(backdropCache.order, key)
		if len(backdropCache.order) > backdropCacheCap {
			drop := len(backdropCache.order) - backdropCacheCap/2
			for _, k := range backdropCache.order[:drop] {
				delete(backdropCache.items, k)
			}
			backdropCache.order = append([]string(nil), backdropCache.order[drop:]...)
		}
	}
	backdropCache.items[key] = img
	backdropCache.mu.Unlock()
}

// blendPremulOver 在预乘 alpha 的目标上合成 1:1 预乘源位图（Porter-Duff source-over）。
// 与 gg 的 bilinear 1:1 采样在视觉上等价，无逐像素浮点与 pattern 开销。
func blendPremulOver(dst, src *image.RGBA, r image.Rectangle) {
	r = r.Intersect(dst.Bounds()).Intersect(src.Bounds())
	if r.Empty() {
		return
	}
	parallelRows(r.Min.Y, r.Max.Y, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			soff := src.PixOffset(r.Min.X, y)
			doff := dst.PixOffset(r.Min.X, y)
			for x := r.Min.X; x < r.Max.X; x++ {
				sa := uint32(src.Pix[soff+3])
				if sa != 0 {
					if sa == 255 {
						dst.Pix[doff] = src.Pix[soff]
						dst.Pix[doff+1] = src.Pix[soff+1]
						dst.Pix[doff+2] = src.Pix[soff+2]
						dst.Pix[doff+3] = 255
					} else {
						inv := 255 - sa
						// 预乘 source-over：out = src + dst*(1 - srcA)，src 已预乘不再缩放。
						dst.Pix[doff] = uint8(uint32(src.Pix[soff]) + (uint32(dst.Pix[doff])*inv+127)/255)
						dst.Pix[doff+1] = uint8(uint32(src.Pix[soff+1]) + (uint32(dst.Pix[doff+1])*inv+127)/255)
						dst.Pix[doff+2] = uint8(uint32(src.Pix[soff+2]) + (uint32(dst.Pix[doff+2])*inv+127)/255)
						dst.Pix[doff+3] = uint8(sa + (uint32(dst.Pix[doff+3])*inv+127)/255)
					}
				}
				soff += 4
				doff += 4
			}
		}
	})
}
