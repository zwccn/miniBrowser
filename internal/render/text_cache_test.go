package render

import (
	"image"
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// TestTextSpritePixelEquivalent 验证文本行位图缓存与逐条 drawTextRun 像素等价，
// 覆盖：中英混排、letter-spacing、-webkit-text-stroke、半透明颜色、clip、
// 非整数基线子像素相位、以及命中缓存的第二次绘制。
func TestTextSpritePixelEquivalent(t *testing.T) {
	ClearTextCache()
	fonts, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()

	const w, h = 320, 200
	clip := &paint.Rect{X: 5, Y: 5, W: 310, H: 190}
	cases := []paint.Command{
		{Kind: paint.CmdText, Text: "Hello miniBrowser", FontSize: 16,
			Color: css.Color{R: 0.1, G: 0.2, B: 0.3, A: 1},
			Rect:  paint.Rect{X: 12.25, Y: 20.5, W: 140, H: 18}, Clip: clip},
		{Kind: paint.CmdText, Text: "中文混排 Test 123", FontSize: 14,
			Color: css.Color{R: 0.9, G: 0.4, B: 0.2, A: 0.57},
			Rect:  paint.Rect{X: 20.7, Y: 60.3, W: 130, H: 16}, Clip: clip},
		{Kind: paint.CmdText, Text: "SPACED", FontSize: 18, LetterSpacing: 3.5,
			Color: css.Color{R: 0.2, G: 0.8, B: 0.6, A: 0.9},
			Rect:  paint.Rect{X: 33.4, Y: 100.9, W: 130, H: 20}, Clip: clip},
		{Kind: paint.CmdText, Text: "Stroke", FontSize: 22,
			HasTextStroke: true, TextStrokeWidth: 1.5,
			TextStrokeColor: css.Color{R: 0.1, G: 0.1, B: 0.9, A: 1},
			Color:           css.Color{R: 1, G: 1, B: 1, A: 1},
			Rect:            paint.Rect{X: 40.15, Y: 140.6, W: 100, H: 26}, Clip: clip},
	}

	drawRef := func() *image.RGBA {
		c := gg.NewContext(w, h)
		c.SetRGB(1, 1, 1)
		c.DrawRectangle(0, 0, w, h)
		_ = c.Fill()
		for _, cmd := range cases {
			c.Push()
			c.ClipRect(clip.X, clip.Y, clip.W, clip.H)
			drawTextRun(c, fonts, cmd, cmd.Color, cmd.Rect.X, textBaselineY(cmd, fonts))
			c.Pop()
		}
		return c.Image().(*image.RGBA)
	}
	drawFast := func() *image.RGBA {
		c := gg.NewContext(w, h)
		drawCommands(c, fonts, cases, w, h, nil, true)
		return c.Image().(*image.RGBA)
	}

	ref := drawRef()
	fast1 := drawFast() // 冷启动：渲染并填充缓存
	fast2 := drawFast() // 热命中：直接使用缓存位图
	assertNear(t, ref, fast1, 2)
	assertNear(t, ref, fast2, 2)
}

// TestTextSpriteColorAnimationHit 验证颜色/透明度逐帧变化（呼吸动画）时
// coverage 位图仍命中同一缓存，且与逐条绘制像素等价。
func TestTextSpriteColorAnimationHit(t *testing.T) {
	ClearTextCache()
	fonts, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	const w, h = 200, 60
	cmd := paint.Command{Kind: paint.CmdText, Text: "BREATHING", FontSize: 20,
		Rect: paint.Rect{X: 12.4, Y: 15.3, W: 150, H: 24}}
	bx, by := cmd.Rect.X, textBaselineY(cmd, fonts)
	key, _, _ := textSpriteKeyOf(cmd, bx, by)
	for _, alpha := range []float64{1, 0.72, 0.47, 0.22} {
		c := cmd
		c.Color = css.Color{R: 0.2, G: 0.5, B: 0.9, A: alpha}
		ref := gg.NewContext(w, h)
		ref.SetRGB(1, 1, 1)
		ref.DrawRectangle(0, 0, w, h)
		_ = ref.Fill()
		drawTextRun(ref, fonts, c, c.Color, bx, by)

		fast := gg.NewContext(w, h)
		drawCommands(fast, fonts, []paint.Command{c}, w, h, nil, true)
		if textSpriteGet(key) == nil {
			t.Fatal("coverage 位图未命中缓存")
		}
		assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 2)
	}
}

// TestTextSpriteTranslationEquivalent 验证纯平移 transform（CSS translateY 入场动画）
// 下文本缓存与 cc.Transform + drawTextRun 逐像素等价，且平移量变化不影响命中。
func TestTextSpriteTranslationEquivalent(t *testing.T) {
	ClearTextCache()
	fonts, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	const w, h = 240, 90
	clip := &paint.Rect{X: 5, Y: 5, W: 230, H: 80}
	for _, ty := range []float64{0, 1.509, 4.709, 10.309} {
		cmd := paint.Command{Kind: paint.CmdText, Text: "Translate 中文", FontSize: 15,
			Color:        css.Color{R: 0.2, G: 0.4, B: 0.8, A: 0.73},
			Rect:         paint.Rect{X: 12.35, Y: 20.7, W: 160, H: 18},
			HasTransform: true, Transform: [6]float64{1, 0, 0, 1, 0, ty}, Clip: clip}
		bx, by := cmd.Rect.X, textBaselineY(cmd, fonts)

		ref := gg.NewContext(w, h)
		ref.SetRGB(1, 1, 1)
		ref.DrawRectangle(0, 0, w, h)
		_ = ref.Fill()
		ref.Push()
		ref.Transform(toGGMatrix(cmd.Transform))
		ref.Push()
		ref.ClipRect(clip.X, clip.Y, clip.W, clip.H)
		drawTextRun(ref, fonts, cmd, cmd.Color, bx, by)
		ref.Pop()
		ref.Pop()

		fast := gg.NewContext(w, h)
		drawCommands(fast, fonts, []paint.Command{cmd}, w, h, nil, true)
		assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 2)
	}
}

// TestTextSpriteBlitBitExact 锁定串行与并行 blit 逐字节一致。
func TestTextSpriteBlitBitExact(t *testing.T) {
	ClearTextCache()
	fonts, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	cmd := paint.Command{Kind: paint.CmdText, Text: "Parallel text blit", FontSize: 20,
		Color: css.Color{R: 0.3, G: 0.5, B: 0.7, A: 0.8}, Rect: paint.Rect{X: 10.3, Y: 12.7}}
	key, ix, iy := textSpriteKeyOf(cmd, cmd.Rect.X, textBaselineY(cmd, fonts))
	sprite := renderTextSprite(fonts, cmd, key)
	if sprite == nil {
		t.Fatal("sprite 渲染失败")
	}
	render := func(capVal int) *image.RGBA {
		old := parallelWorkerCap
		parallelWorkerCap = capVal
		defer func() { parallelWorkerCap = old }()
		dst := gg.NewContext(200, 120)
		dst.SetRGB(1, 1, 1)
		dst.DrawRectangle(0, 0, 200, 120)
		_ = dst.Fill()
		img := dst.ResizeTarget().ImageView()
		blitTextSprite(img, sprite.img, ix-sprite.ox, iy-sprite.oy, cmd.Color, nil)
		return img
	}
	a, b := render(1), render(8)
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			t.Fatalf("串行/并行 blit 不一致 at byte %d: %d vs %d", i, a.Pix[i], b.Pix[i])
		}
	}
}

// TestTextSpriteCrossFrameHit 验证同一命令集跨帧渲染时文本缓存命中（仅首帧光栅化）。
func TestTextSpriteCrossFrameHit(t *testing.T) {
	fonts, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	ClearTextCache()
	cmds := []paint.Command{
		{Kind: paint.CmdText, Text: "用户管理 示例页面", FontSize: 12,
			Color: css.Color{R: 0.2, G: 0.2, B: 0.2, A: 1},
			Rect:  paint.Rect{X: 20, Y: 40.5, W: 120, H: 17}, HheaBaseline: true},
		{Kind: paint.CmdText, Text: "zhaoliu@example.com", FontSize: 12,
			Color: css.Color{R: 0.2, G: 0.2, B: 0.2, A: 1},
			Rect:  paint.Rect{X: 200, Y: 56.5, W: 140, H: 17}, HheaBaseline: true},
	}
	cc := gg.NewContext(800, 600)
	for frame := 1; frame <= 3; frame++ {
		p := &cmdProfile{}
		drawCommands(cc, fonts, cmds, 800, 600, p, true)
		t.Logf("frame %d: Text/render=%d Text/fast=%d", frame, p.cnt["Text/render"], p.cnt["Text/fast"])
		if frame > 1 && p.cnt["Text/render"] != 0 {
			t.Errorf("第 %d 帧缓存未命中，出现 %d 次冷光栅化", frame, p.cnt["Text/render"])
		}
	}
}
