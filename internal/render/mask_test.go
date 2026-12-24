package render

import (
	"image"
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// TestGridGradientTile 锁定 1px 绝对长度色标：linear-gradient(rgba(...) 1px, transparent 1px)
// 在 64px 平铺块内应只产生 1 行细线，而非 64px 平滑衰减带。
func TestGridGradientTile(t *testing.T) {
	g, ok := css.ParseLinearGradient("linear-gradient(rgba(255,255,255,.028) 1px, transparent 1px)")
	if !ok {
		t.Fatal("gradient 解析失败")
	}
	stops := css.ResolveGradientStops(g.Stops, 64)
	if len(stops) != 2 || stops[0].Offset > 0.02 || stops[1].Offset > 0.02 {
		t.Fatalf("1px 色标未按 64px 渐变线换算: %+v", stops)
	}
	img := renderGradient(g, 64, 64)
	if img == nil {
		t.Fatal("tile 为 nil")
	}
	rgba := img.(*image.RGBA)
	lines := 0
	for y := 0; y < 64; y++ {
		if a := rgba.RGBAAt(0, y).A; a > 0 {
			lines++
			if a < 5 || a > 9 {
				t.Errorf("1px 网格线 alpha 异常: %d", a)
			}
		}
	}
	if lines != 1 {
		t.Errorf("64px tile 应只有 1 行网格线，实得 %d 行", lines)
	}
}

// TestMaskedGridDraw 锁定 mask-image:radial-gradient 的径向衰减与背景定位为绝对长度的行为。
func TestMaskedGridDraw(t *testing.T) {
	img := css.ParseBackgroundImage("linear-gradient(rgba(255,255,255,.028) 1px, transparent 1px)")
	mask := css.ParseBackgroundImage("radial-gradient(circle at 50% 50%, #000 0%, rgba(0,0,0,.5) 42%, transparent 72%)")
	if mask.Radial == nil {
		t.Fatal("mask 径向渐变解析失败")
	}
	cc := gg.NewContext(200, 200)
	cc.Clear()
	cmd := paint.Command{
		Kind:             paint.CmdBackground,
		Rect:             paint.Rect{X: 0, Y: 0, W: 200, H: 200},
		Image:            nil,
		BackgroundKind:   img.Kind,
		BackgroundGrad:   img.Gradient,
		MaskRadial:       mask.Radial,
		BackgroundSize:   css.ParseBackgroundSize("64px 64px"),
		BackgroundPos:    css.BackgroundPosition{X: css.Px(0), Y: css.Px(0)},
		BackgroundRepeat: css.BackgroundRepeat{X: true, Y: true},
	}
	drawBackground(cc, cmd)
	out := cc.Image().(*image.RGBA)
	lines := 0
	for y := 0; y < 200; y++ {
		if a := out.RGBAAt(100, y).A; a > 0 {
			lines++
		}
	}
	if lines < 2 || lines > 4 {
		t.Errorf("带遮罩的 200px 网格应保留约 3 行细线，实得 %d 行", lines)
	}
}

// TestTextStrokePixels 锁定 -webkit-text-stroke 描边：即便启用 CJK 回退链（MultiFace），
// StrokeString 也必须通过 FacePlain 产出真实描边像素。
func TestTextStrokePixels(t *testing.T) {
	fonts, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	cc := gg.NewContext(600, 320)
	cc.Clear()
	cmd := paint.Command{
		Text:            "ZWC",
		FontSize:        272,
		Color:           css.Color{},
		HasTextStroke:   true,
		TextStrokeWidth: 1,
		TextStrokeColor: css.Color{R: 170 / 255, G: 195 / 255, B: 215 / 255, A: 0.055},
		Opacity:         1,
	}
	drawTextRun(cc, fonts, cmd, cmd.Color, 10, 260)
	out := cc.Image().(*image.RGBA)
	count, maxA := 0, 0
	for y := 0; y < 320; y++ {
		for x := 0; x < 600; x++ {
			a := int(out.RGBAAt(x, y).A)
			if a > 0 {
				count++
			}
			if a > maxA {
				maxA = a
			}
		}
	}
	if count < 1000 {
		t.Errorf("描边像素过少: %d", count)
	}
	if maxA < 10 || maxA > 20 {
		t.Errorf("描边最大 alpha 异常（期望 ~14）: %d", maxA)
	}
}
