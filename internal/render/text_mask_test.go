package render

import (
	"image"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// TestTextMaskComplementary 锁定扫染遮罩：底字与彩字互补渐变在相同
// mask-size/mask-position 下，任意位置两者 alpha 之和约为 255。
func TestTextMaskComplementary(t *testing.T) {
	baseGrad := css.ParseBackgroundImage("linear-gradient(90deg, transparent 0, transparent calc(50% - 12px), #000 calc(50% - 12px), #000 100%)").Gradient
	ktvGrad := css.ParseBackgroundImage("linear-gradient(90deg, #000 0, #000 calc(50% - 12px), transparent calc(50% + 12px), transparent 100%)").Gradient
	if baseGrad == nil || ktvGrad == nil {
		t.Fatal("gradient parse failed")
	}
	size := css.ParseBackgroundSize("calc(200% + 24px) 100%")
	if size.Kind != "explicit" {
		t.Fatalf("mask-size not explicit: %+v", size)
	}
	rect := paint.Rect{X: 24, Y: 154, W: 528.6, H: 59.2}
	makeCmd := func(g *css.LinearGradient, posPct float64) paint.Command {
		return paint.Command{
			MaskLinear: g, MaskRect: rect, MaskSize: size,
			MaskPos: css.BackgroundPosition{X: css.Length{Val: posPct, Unit: "%"}, Y: css.Px(0)},
			FontSize: 32,
		}
	}
	for _, pct := range []float64{100, 75, 50, 25, 0} {
		bm := prepareTextMask(makeCmd(baseGrad, pct), 0, 0)
		km := prepareTextMask(makeCmd(ktvGrad, pct), 0, 0)
		if bm == nil || km == nil {
			t.Fatalf("pct=%g mask nil", pct)
		}
		if bm.w != km.w || bm.x != km.x {
			t.Fatalf("pct=%g geometry mismatch: %d/%d", pct, bm.w, km.w)
		}
		maxSumErr := 0
		for x := 0; x < bm.w; x++ {
			sum := int(bm.img.Pix[x*4+3]) + int(km.img.Pix[x*4+3])
			d := sum - 255
			if d < 0 {
				d = -d
			}
			if d > maxSumErr {
				maxSumErr = d
			}
		}
		if maxSumErr > 2 {
			t.Fatalf("pct=%g complementary alpha max err=%d", pct, maxSumErr)
		}
	}
}

// TestTextMaskSizeParsing 锁定含 calc 的 mask-size 解析（括号安全分割）。
func TestTextMaskSizeParsing(t *testing.T) {
	s := css.ParseBackgroundSize("calc(200% + 24px) 100%")
	got := s.W.Resolve(css.ResolveCtx{ContainingW: 528.6})
	if got < 1080 || got > 1082 {
		t.Fatalf("mask width = %g, want ~1081.2", got)
	}
}

// TestApplyTextMask 验证遮罩强度乘进 coverage 位图。
func TestApplyTextMask(t *testing.T) {
	cov := image.NewRGBA(image.Rect(0, 0, 4, 1))
	for x := 0; x < 4; x++ {
		cov.Pix[x*4+3] = 200
	}
	m := image.NewRGBA(image.Rect(0, 0, 4, 1))
	for x := 0; x < 4; x++ {
		m.Pix[x*4+3] = uint8(x * 80)
	}
	out := applyTextMask(cov, 100, 50, &textMask{img: m, x: 100, y: 50, w: 4, h: 1})
	for x := 0; x < 4; x++ {
		want := uint8(200 * uint32(x*80) / 255)
		if out.Pix[x*4+3] != want {
			t.Fatalf("x=%d got %d want %d", x, out.Pix[x*4+3], want)
		}
	}
}
