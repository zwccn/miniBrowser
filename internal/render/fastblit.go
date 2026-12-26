package render

import (
	"image"
	"math"

	"github.com/gogpu/gg"
	"gobrowser/internal/paint"
)

// 快速 Pix 直访合成路径。
//
// 软件后端下 cc.DrawImageEx 走 SetFillPattern→Fill 的逐像素 bilinear 采样，
// cc.DrawRectangle+Fill 走多边形光栅化；对 1:1 位图与轴对齐纯色矩形，
// 这些通用路径比必要的 source-over 合成慢 10~20 倍。
// 这里提供等价的整数 Pix 直访实现，仅用于无变换/裁剪/滤镜/混合的安全情形。

// solidRectPixel 把命令矩形转成取整后的像素矩形，与 CmdRect 快路径原取整规则一致。
func solidRectPixel(r paint.Rect) image.Rectangle {
	return image.Rect(int(r.X), int(r.Y),
		int(r.X+r.W+0.5), int(r.Y+r.H+0.5))
}

// fillSolidRectClipped 在应用祖先矩形裁剪 clip 后走 Pix 直访合成。
// clip 为 nil 或完全覆盖时等价于直接 fillSolidRect；部分相交时先取交集，
// 使超视口背景与被容器 overflow 裁剪的宽大色条也能绕过多边形光栅化。
func fillSolidRectClipped(dst *image.RGBA, r paint.Rect, clip *paint.Rect, col gg.RGBA, opacity float64) {
	ir := solidRectPixel(r)
	if clip != nil {
		ir = ir.Intersect(solidRectPixel(*clip))
	}
	fillSolidRect(dst, ir, col, opacity)
}

// solidBorderRects 把轴对齐 1px 实线边框拆成 4 个整数像素矩形：
// 顶/底边含左右角点，左/右边仅中段，避免角点重复叠加（半透明时尤重要）。
// 坐标取整到整数像素边界，与 Chrome 实心 1px 线一致；gg 的 DrawRectangle+Stroke
// 在中心线为整数时会跨两行各 50% 抗锯齿淡化，此拆分同时修正该偏差。
func solidBorderRects(r paint.Rect) [4]paint.Rect {
	// 边框中心线 = 边框盒外边缘 + 0.5，故覆盖中心线的像素列取 floor，
	// 使外边缘落在整数像素时边框正好占据该列（round 在半整数会偏移 1px）。
	x0 := int(math.Floor(r.X))
	y0 := int(math.Floor(r.Y))
	x1 := int(math.Floor(r.X + r.W))
	y1 := int(math.Floor(r.Y + r.H))
	if x1 < x0 || y1 < y0 {
		return [4]paint.Rect{}
	}
	return [4]paint.Rect{
		{X: float64(x0), Y: float64(y0), W: float64(x1 - x0 + 1), H: 1},
		{X: float64(x0), Y: float64(y1), W: float64(x1 - x0 + 1), H: 1},
		{X: float64(x0), Y: float64(y0 + 1), W: 1, H: float64(y1 - y0 - 1)},
		{X: float64(x1), Y: float64(y0 + 1), W: 1, H: float64(y1 - y0 - 1)},
	}
}

// solidBorderShape 判断 CmdBorder 是否为轴对齐、单色、实线 1px 矩形边框，
// 可统一用 4 个整数像素矩形绘制（绕开 gg 的 Stroke 多边形光栅化）。
func solidBorderShape(cmd paint.Command) bool {
	return cmd.Radius == 0 && !cmd.HasTopGap && !cmd.BorderMultiColor &&
		cmd.BorderStyle != "dashed" && cmd.BorderStyle != "dotted" &&
		cmd.LineWidth == 1 && cmd.Rect.W >= 1 && cmd.Rect.H >= 1
}

// fillSolidBorderClipped 以 4 个整数像素矩形绘制 1px 实线边框，并应用祖先裁剪 clip。
func fillSolidBorderClipped(dst *image.RGBA, r paint.Rect, clip *paint.Rect, col gg.RGBA, opacity float64) {
	for _, er := range solidBorderRects(r) {
		fillSolidRectClipped(dst, er, clip, col, opacity)
	}
}

// fillSolidRect 把非预乘浮点色 col 以 source-over 合成到预乘目标 dst 的矩形 r。
// 颜色量化遵循 gg.RGBA（预乘 16bit → 8bit 取高字节），与 DrawRectangle+Fill 等价。
func fillSolidRect(dst *image.RGBA, r image.Rectangle, col gg.RGBA, opacity float64) {
	a := col.A * opacity
	if a <= 0 {
		return
	}
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	c := gg.RGBA{R: col.R, G: col.G, B: col.B, A: a}
	r16, g16, b16, a16 := c.RGBA()
	sr, sg, sb, sa := uint8(r16>>8), uint8(g16>>8), uint8(b16>>8), uint8(a16>>8)
	if sa == 0 {
		return
	}
	if sa == 255 {
		parallelRows(r.Min.Y, r.Max.Y, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				off := dst.PixOffset(r.Min.X, y)
				for x := r.Min.X; x < r.Max.X; x++ {
					dst.Pix[off] = sr
					dst.Pix[off+1] = sg
					dst.Pix[off+2] = sb
					dst.Pix[off+3] = 255
					off += 4
				}
			}
		})
		return
	}
	inv := 255 - uint32(sa)
	parallelRows(r.Min.Y, r.Max.Y, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			off := dst.PixOffset(r.Min.X, y)
			for x := r.Min.X; x < r.Max.X; x++ {
				dst.Pix[off] = uint8(uint32(sr) + (uint32(dst.Pix[off])*inv+127)/255)
				dst.Pix[off+1] = uint8(uint32(sg) + (uint32(dst.Pix[off+1])*inv+127)/255)
				dst.Pix[off+2] = uint8(uint32(sb) + (uint32(dst.Pix[off+2])*inv+127)/255)
				dst.Pix[off+3] = uint8(uint32(sa) + (uint32(dst.Pix[off+3])*inv+127)/255)
				off += 4
			}
		}
	})
}

// blendImageScaled 以最近邻采样把预乘 RGBA 源缩放到目标矩形 (dx,dy,dw,dh)，
// 再以预乘 source-over 合成，可选应用祖先 overflow 裁剪 clip。
// 与 gg 软件后端 DrawImageEx 等价：ImagePattern.ColorAt 把预乘字节当作 straight
// 颜色返回（int((x+0.5-dx)*sw/dw) 最近邻 + clamp），Fill 管线再预乘一次，
// 即有效源色为 (sr*sa/255, sg*sa/255, sb*sa/255, sa)。
func blendImageScaled(dst, src *image.RGBA, dx, dy, dw, dh float64, clip *paint.Rect) {
	sb := src.Bounds()
	sw, sh := float64(sb.Dx()), float64(sb.Dy())
	if sw < 1 || sh < 1 || dw < 1 || dh < 1 {
		return
	}
	r := image.Rect(int(math.Floor(dx)), int(math.Floor(dy)),
		int(math.Ceil(dx+dw)), int(math.Ceil(dy+dh))).Intersect(dst.Bounds())
	if clip != nil {
		r = r.Intersect(image.Rect(int(clip.X), int(clip.Y),
			int(math.Ceil(clip.X+clip.W)), int(math.Ceil(clip.Y+clip.H))))
	}
	if r.Empty() {
		return
	}
	scaleX, scaleY := sw/dw, sh/dh
	parallelRows(r.Min.Y, r.Max.Y, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ly := (float64(y) + 0.5 - dy) * scaleY
			iy := int(ly)
			doff := dst.PixOffset(r.Min.X, y)
			if iy < 0 || iy >= sb.Dy() {
				continue
			}
			for x := r.Min.X; x < r.Max.X; x++ {
				ix := int((float64(x) + 0.5 - dx) * scaleX)
				if ix >= 0 && ix < sb.Dx() {
					soff := src.PixOffset(sb.Min.X+ix, sb.Min.Y+iy)
					sa := uint32(src.Pix[soff+3])
					if sa != 0 {
						if sa == 255 {
							dst.Pix[doff] = src.Pix[soff]
							dst.Pix[doff+1] = src.Pix[soff+1]
							dst.Pix[doff+2] = src.Pix[soff+2]
							dst.Pix[doff+3] = 255
						} else {
							inv := 255 - sa
							// gg 的 ColorAt 把预乘字节当 straight 用，Fill 再预乘一次。
							sr := uint32(src.Pix[soff]) * sa / 255
							sg := uint32(src.Pix[soff+1]) * sa / 255
							sb := uint32(src.Pix[soff+2]) * sa / 255
							dst.Pix[doff] = uint8(sr + (uint32(dst.Pix[doff])*inv+127)/255)
							dst.Pix[doff+1] = uint8(sg + (uint32(dst.Pix[doff+1])*inv+127)/255)
							dst.Pix[doff+2] = uint8(sb + (uint32(dst.Pix[doff+2])*inv+127)/255)
							dst.Pix[doff+3] = uint8(sa + (uint32(dst.Pix[doff+3])*inv+127)/255)
						}
					}
				}
				doff += 4
			}
		}
	})
}
