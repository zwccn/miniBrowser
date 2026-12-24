package render

import (
	"bytes"
	"image"
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/paint"
)

// TestParallelBlitBitExact 验证三个 Pix 直访合成函数在「串行(1 路)」与「并行(8 路)」
// 下逐字节完全一致：并行化只切分行带、不改变任何像素的计算公式与顺序。
func TestParallelBlitBitExact(t *testing.T) {
	const w, h = 320, 240
	// 构造渐变源位图（含半透明像素，覆盖 sa==0 / 0<sa<255 / sa==255 三种分支）
	src := gg.NewContext(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := float64(x) / float64(w)
			src.SetRGBA(float64(x%256)/255, float64(y%256)/255, 0.5, a)
			src.DrawRectangle(float64(x), float64(y), 1, 1)
			_ = src.Fill()
		}
	}
	simg := src.Image().(*image.RGBA)

	newDst := func() *image.RGBA {
		cc := gg.NewContext(w, h)
		cc.SetRGB(1, 1, 1)
		cc.DrawRectangle(0, 0, w, h)
		_ = cc.Fill()
		d := cc.ResizeTarget().ImageView()
		// 复制为独立缓冲，避免两次运行共享
		return &image.RGBA{Pix: append([]byte(nil), d.Pix...), Stride: d.Stride, Rect: d.Rect}
	}

	run := func(workers int) *image.RGBA {
		parallelWorkerCap = workers
		defer func() { parallelWorkerCap = 0 }()
		dst := newDst()
		fillSolidRect(dst, image.Rect(10, 12, 300, 220),
			gg.RGBA{R: 0.2, G: 0.4, B: 0.6, A: 0.4}, 1)
		blendPremulOver(dst, simg, image.Rect(0, 0, w, h))
		blendImageScaled(dst, simg, 5, 8, 300, 220, &paint.Rect{X: 0, Y: 20, W: w, H: h - 20})
		return dst
	}

	serial := run(1)
	parallel := run(8)
	if !bytes.Equal(serial.Pix, parallel.Pix) {
		diff := 0
		for i := range serial.Pix {
			if serial.Pix[i] != parallel.Pix[i] {
				diff++
			}
		}
		t.Errorf("串行与并行合成结果不一致：%d 字节不同", diff)
	}
}
