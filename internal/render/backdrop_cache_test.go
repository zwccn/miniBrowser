package render

import (
	"image"
	"math"
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// bgCmd 构造一条全屏背景命令，便于验证背景段合成缓存的像素等价性。
func bgCmd(kind string, rect paint.Rect, clip *paint.Rect) paint.Command {
	c := paint.Command{
		Kind:           paint.CmdBackground,
		Rect:           rect,
		BackgroundKind: kind,
		Opacity:        1,
		Clip:           clip,
	}
	switch kind {
	case "radial-gradient":
		g, _ := css.ParseRadialGradient("radial-gradient(38% 42% at 50% 46%, rgba(96,150,190,.35) 0%, transparent 72%)")
		c.BgRadial = g
	case "linear-gradient":
		g, _ := css.ParseLinearGradient("linear-gradient(rgba(255,255,255,.028) 1px, transparent 1px)")
		c.BackgroundGrad = g
		c.BackgroundSize = css.BackgroundSize{Kind: "explicit", W: css.Px(64), H: css.Px(64)}
		c.BackgroundRepeat = css.BackgroundRepeat{X: true, Y: true}
		m, _ := css.ParseRadialGradient("radial-gradient(circle at 50% 50%, #000 0%, rgba(0,0,0,.5) 42%, transparent 72%)")
		c.MaskRadial = m
	}
	return c
}

// TestBackdropCachePixelEquivalent 锁定背景段合成缓存与逐条绘制像素等价（误差 ≤2/255）。
func TestBackdropCachePixelEquivalent(t *testing.T) {
	ClearBackdropCache()
	ClearGradientCache()
	const w, h = 320, 240
	clip := &paint.Rect{X: 0, Y: 0, W: w, H: h}
	cmds := []paint.Command{
		bgCmd("radial-gradient", paint.Rect{X: 0, Y: 0, W: w, H: h}, clip),
		bgCmd("linear-gradient", paint.Rect{X: -60, Y: -60, W: w + 120, H: h + 120}, clip),
	}
	renderOnce := func(backdrop bool) *image.RGBA {
		cc := gg.NewContext(w, h)
		drawCommands(cc, nil, cmds, w, h, nil, backdrop)
		return cc.Image().(*image.RGBA)
	}
	// 先走逐条路径，再走缓存路径（第二次命中缓存）。
	plain := renderOnce(false)
	cached := renderOnce(true)
	cached2 := renderOnce(true)
	for _, img := range []*image.RGBA{cached, cached2} {
		maxDiff, maxIdx := 0, 0
		for i := range plain.Pix {
			d := int(math.Abs(float64(plain.Pix[i]) - float64(img.Pix[i])))
			if d > maxDiff {
				maxDiff, maxIdx = d, i
			}
		}
		if maxDiff > 2 {
			px := (maxIdx / 4) % w
			py := (maxIdx / 4) / w
			ch := maxIdx % 4
			t.Errorf("背景段缓存与逐条绘制像素偏差 %d/255 (>2) at (%d,%d) ch=%d plain=%v cached=%v",
				maxDiff, px, py, ch, plain.Pix[maxIdx-maxIdx%4:maxIdx-maxIdx%4+4], img.Pix[maxIdx-maxIdx%4:maxIdx-maxIdx%4+4])
		}
	}
}

// TestBackdropCacheKey 验证背景段缓存命中与失效：相同参数命中，位置/裁剪变化失效。
func TestBackdropCacheKey(t *testing.T) {
	ClearBackdropCache()
	ClearGradientCache()
	const w, h = 320, 240
	clip := &paint.Rect{X: 0, Y: 0, W: w, H: h}
	cmds := []paint.Command{
		bgCmd("radial-gradient", paint.Rect{X: 0, Y: 0, W: w, H: h}, clip),
	}
	segs1 := collectBackdropSegments(cmds, w, h, true)
	if len(segs1) != 1 {
		t.Fatalf("期望命中 1 个背景段，实际 %d", len(segs1))
	}
	segs2 := collectBackdropSegments(cmds, w, h, true)
	if segs1[0].img != segs2[0].img {
		t.Error("相同背景段未命中缓存")
	}
	// 改变 background-position（量化到像素后跨过 1px）应重新生成位图。
	c2 := cmds[0]
	c2.BackgroundPos = css.BackgroundPosition{X: css.Px(8), Y: css.Px(0)}
	segs3 := collectBackdropSegments([]paint.Command{c2}, w, h, true)
	if segs3[0].img == segs1[0].img {
		t.Error("background-position 变化后不应命中同一缓存")
	}
}
