package render

import (
	"image"
	"math"
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// TestFillSolidRectPixelEquivalent 验证纯色矩形快速路径与 gg.DrawRectangle+Fill 等价。
func TestFillSolidRectPixelEquivalent(t *testing.T) {
	const w, h = 160, 120
	col := gg.RGBA{R: 0.2, G: 0.5, B: 0.8, A: 0.37}
	for _, op := range []float64{1, 0.6} {
		ref := gg.NewContext(w, h)
		ref.SetRGB(1, 1, 1)
		ref.DrawRectangle(0, 0, w, h)
		_ = ref.Fill()
		ref.SetRGBA(col.R, col.G, col.B, col.A*op)
		ref.DrawRectangle(10, 8, 120, 90)
		_ = ref.Fill()

		fast := gg.NewContext(w, h)
		fast.SetRGB(1, 1, 1)
		fast.DrawRectangle(0, 0, w, h)
		_ = fast.Fill()
		fillSolidRect(fast.ResizeTarget().ImageView(),
			image.Rect(10, 8, 130, 98), col, op)

		assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 2)
	}
}

// TestFillSolidRectClippedPixelEquivalent 验证带祖先裁剪的纯色矩形快路径与
// gg.ClipRect + DrawRectangle + Fill 等价，覆盖超视口、宽矮色条与半透明情形。
func TestFillSolidRectClippedPixelEquivalent(t *testing.T) {
	const w, h = 800, 600
	col := gg.RGBA{R: 0.2, G: 0.5, B: 0.8, A: 0.37}
	cases := []struct {
		name string
		r    paint.Rect
		clip *paint.Rect
		op   float64
	}{
		{"超视口 body 背景", paint.Rect{X: 0, Y: 0, W: 800, H: 918}, nil, 1},
		{"宽矮色条带裁剪", paint.Rect{X: 0, Y: 44, W: 800, H: 56},
			&paint.Rect{X: 0, Y: 44, W: 800, H: 556}, 1},
		{"超视口且受容器裁剪", paint.Rect{X: -20, Y: 10, W: 840, H: 700},
			&paint.Rect{X: 40, Y: 60, W: 600, H: 420}, 1},
		{"半透明带裁剪", paint.Rect{X: 50, Y: 30, W: 700, H: 120},
			&paint.Rect{X: 100, Y: 0, W: 500, H: 300}, 0.6},
		{"裁剪与矩形不相交", paint.Rect{X: 0, Y: 0, W: 800, H: 600},
			&paint.Rect{X: 0, Y: 0, W: 0, H: 0}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref := gg.NewContext(w, h)
			ref.SetRGB(1, 1, 1)
			ref.DrawRectangle(0, 0, w, h)
			_ = ref.Fill()
			if tc.clip != nil {
				ref.Push()
				ref.ClipRect(tc.clip.X, tc.clip.Y, tc.clip.W, tc.clip.H)
			}
			ref.SetRGBA(col.R, col.G, col.B, col.A*tc.op)
			ref.DrawRectangle(tc.r.X, tc.r.Y, tc.r.W, tc.r.H)
			_ = ref.Fill()
			if tc.clip != nil {
				ref.Pop()
			}

			fast := gg.NewContext(w, h)
			fast.SetRGB(1, 1, 1)
			fast.DrawRectangle(0, 0, w, h)
			_ = fast.Fill()
			fillSolidRectClipped(fast.ResizeTarget().ImageView(), tc.r, tc.clip, col, tc.op)

			assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 2)
		})
	}
}

// TestSolidBorderPixelEquivalent 验证 1px 实线边框快路径与 drawBorder 慢路径像素等价，
// 覆盖超视口、祖先裁剪、半透明与角点叠加情形。
func TestSolidBorderPixelEquivalent(t *testing.T) {
	const w, h = 800, 600
	cases := []struct {
		name string
		r    paint.Rect
		clip *paint.Rect
		col  css.Color
		op   float64
	}{
		{"普通 1px 边框", paint.Rect{X: 10, Y: 20, W: 120, H: 60}, nil,
			css.Color{R: 0.75, G: 0.75, B: 0.75, A: 1}, 1},
		{"超视口大边框", paint.Rect{X: 0, Y: 150, W: 799, H: 303}, nil,
			css.Color{R: 0.8, G: 0.8, B: 0.8, A: 1}, 1},
		{"带祖先裁剪", paint.Rect{X: 16, Y: 558, W: 769, H: 286},
			&paint.Rect{X: 0, Y: 44, W: 800, H: 556},
			css.Color{R: 0.6, G: 0.6, B: 0.6, A: 1}, 1},
		{"半透明边框", paint.Rect{X: 30, Y: 40, W: 200, H: 100}, nil,
			css.Color{R: 0.2, G: 0.5, B: 0.8, A: 0.37}, 1},
		{"负坐标超视口", paint.Rect{X: -20, Y: -10, W: 840, H: 700},
			&paint.Rect{X: 0, Y: 0, W: 800, H: 600},
			css.Color{R: 0.3, G: 0.3, B: 0.3, A: 0.8}, 1},
		{"小尺寸 1x1", paint.Rect{X: 5, Y: 5, W: 1, H: 1}, nil,
			css.Color{R: 0.9, G: 0.1, B: 0.1, A: 1}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := paint.Command{Kind: paint.CmdBorder, Rect: tc.r, LineWidth: 1,
				Color: tc.col, Opacity: tc.op}
			if !solidBorderShape(cmd) {
				t.Fatal("应命中 1px 实线边框快路径条件")
			}
			ref := gg.NewContext(w, h)
			ref.SetRGB(1, 1, 1)
			ref.DrawRectangle(0, 0, w, h)
			_ = ref.Fill()
			if tc.clip != nil {
				ref.Push()
				ref.ClipRect(tc.clip.X, tc.clip.Y, tc.clip.W, tc.clip.H)
			}
			drawBorder(ref, cmd)
			if tc.clip != nil {
				ref.Pop()
			}

			fast := gg.NewContext(w, h)
			fast.SetRGB(1, 1, 1)
			fast.DrawRectangle(0, 0, w, h)
			_ = fast.Fill()
			fillSolidBorderClipped(fast.ResizeTarget().ImageView(), tc.r, tc.clip,
				gg.RGBA{R: tc.col.R, G: tc.col.G, B: tc.col.B, A: tc.col.A}, tc.op)

			assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 2)
		})
	}
}

// TestSolidBorderShapeGuards 锁定非 1px 实线边框不会误入快路径。
func TestSolidBorderShapeGuards(t *testing.T) {
	base := paint.Command{Kind: paint.CmdBorder,
		Rect: paint.Rect{X: 10, Y: 10, W: 100, H: 50}, LineWidth: 1}
	if !solidBorderShape(base) {
		t.Fatal("基础 1px 实线边框应命中")
	}
	for _, mut := range []struct {
		name string
		fn   func(*paint.Command)
	}{
		{"圆角", func(c *paint.Command) { c.Radius = 4 }},
		{"宽边框", func(c *paint.Command) { c.LineWidth = 2 }},
		{"虚线", func(c *paint.Command) { c.BorderStyle = "dashed" }},
		{"点线", func(c *paint.Command) { c.BorderStyle = "dotted" }},
		{"legend 顶边断开", func(c *paint.Command) { c.HasTopGap = true }},
		{"四边分色", func(c *paint.Command) { c.BorderMultiColor = true }},
	} {
		c := base
		mut.fn(&c)
		if solidBorderShape(c) {
			t.Errorf("%s 不应命中 1px 实线边框快路径", mut.name)
		}
	}
}

// TestBlendImageScaledPixelEquivalent 验证最近邻缩放合成与 gg.DrawImageEx 等价
// （复现 zwc.cn 命令 2：800x600 canvas 拉伸到 800x800 并带 overflow 裁剪）。
func TestBlendImageScaledPixelEquivalent(t *testing.T) {
	const w, h = 800, 600
	// 构造有代表性的源位图（节点网络的稀疏连线 + 渐变点）
	src := gg.NewContext(800, 600)
	src.Clear()
	for i := 0; i < 40; i++ {
		x := float64(i * 37 % 780)
		y := float64(i * 53 % 580)
		src.SetRGBA(0.4, 0.7, 1, 0.25+float64(i%5)*0.12)
		src.DrawLine(x, y, x+40, y+30)
		_ = src.Stroke()
		src.SetRGBA(0.9, 0.6, 0.3, 0.8)
		src.DrawCircle(x, y, 3)
		_ = src.Fill()
	}
	simg := src.Image().(*image.RGBA)

	clip := &paint.Rect{X: 0, Y: 44, W: 800, H: 556}
	dx, dy, dw, dh := 0.0, 44.0, 800.0, 800.0

	ref := gg.NewContext(w, h)
	ref.SetRGB(1, 1, 1)
	ref.DrawRectangle(0, 0, w, h)
	_ = ref.Fill()
	ref.Push()
	ref.ClipRect(clip.X, clip.Y, clip.W, clip.H)
	ref.DrawImageEx(gg.ImageBufFromImage(simg), gg.DrawImageOptions{
		X: dx, Y: dy, DstWidth: dw, DstHeight: dh, Opacity: 1,
	})
	ref.Pop()

	fast := gg.NewContext(w, h)
	fast.SetRGB(1, 1, 1)
	fast.DrawRectangle(0, 0, w, h)
	_ = fast.Fill()
	blendImageScaled(fast.ResizeTarget().ImageView(), simg, dx, dy, dw, dh, clip)

	assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 3)
}

// TestFastPathsCombinedPixelEquivalent 锁定「背景段缓存 + 全屏 Rect + 缩放 Canvas」
// 组合叠放下与逐条原始路径像素等价（同一命令序列，完全确定性）。
func TestFastPathsCombinedPixelEquivalent(t *testing.T) {
	ClearBackdropCache()
	ClearGradientCache()
	const w, h = 320, 240
	clip := &paint.Rect{X: 0, Y: 10, W: w, H: h - 10}

	// 构造一张 320x180 的 canvas 表面（CSS 拉伸到 320x230）
	surf := canvas.New(320, 180)
	for i := 0; i < 20; i++ {
		x, y := float64(i*17%300), float64(i*29%170)
		surf.Append(canvas.Command{Op: canvas.OpBeginPath})
		surf.Append(canvas.Command{Op: canvas.OpMoveTo, X: x, Y: y})
		surf.Append(canvas.Command{Op: canvas.OpLineTo, X: x + 30, Y: y + 20})
		surf.Append(canvas.Command{
			Op: canvas.OpStroke, LineWidth: 1.2, Alpha: 1,
			Stroke: canvas.Color{R: 0.4, G: 0.7, B: 1, A: 0.1 + float64(i%5)*0.08},
		})
	}

	cmds := []paint.Command{
		bgCmd("radial-gradient", paint.Rect{X: 0, Y: 0, W: w, H: h}, clip),
		{Kind: paint.CmdRect, Rect: paint.Rect{X: 0, Y: 10, W: w, H: h - 10},
			Color: css.Color{R: 0.05, G: 0.07, B: 0.1, A: 0.85}, Opacity: 1, Clip: clip},
		{Kind: paint.CmdRect, Rect: paint.Rect{X: 0, Y: 10, W: w, H: h - 10},
			Color: css.Color{R: 0.2, G: 0.4, B: 0.8, A: 0.25}, Opacity: 1, Clip: clip},
		{Kind: paint.CmdCanvas, Rect: paint.Rect{X: 0, Y: 10, W: w, H: h - 10},
			Canvas: surf, Opacity: 1, Clip: clip},
	}
	renderOnce := func(backdrop bool) *image.RGBA {
		c := gg.NewContext(w, h)
		drawCommands(c, nil, cmds, w, h, nil, backdrop)
		return c.Image().(*image.RGBA)
	}
	plain := renderOnce(false)
	cached := renderOnce(true)
	cached2 := renderOnce(true)
	for _, img := range []*image.RGBA{cached, cached2} {
		assertNear(t, plain, img, 3)
	}
}

func assertNear(t *testing.T, ref, got *image.RGBA, tol int) {
	t.Helper()
	maxDiff, maxAt := 0, 0
	for y := 0; y < ref.Bounds().Dy(); y++ {
		for x := 0; x < ref.Bounds().Dx(); x++ {
			o := ref.PixOffset(x, y)
			for c := 0; c < 4; c++ {
				d := int(math.Abs(float64(ref.Pix[o+c]) - float64(got.Pix[o+c])))
				if d > maxDiff {
					maxDiff = d
					maxAt = o + c
				}
			}
		}
	}
	if maxDiff > tol {
		t.Errorf("像素偏差 %d/255 (>%d) at %v", maxDiff, tol, maxAt)
	}
}
