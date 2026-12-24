package render

import (
	"image"
	"image/color"
	"testing"

	"gobrowser/internal/css"
)

func TestFilterPreservesAlpha(t *testing.T) {
	st := css.DefaultStyle()
	st.Filter = "invert(0.7)"
	base := css.Color{R: 1, G: 0.4, B: 0.2, A: 1}
	got := applyFilterColor(base, st.Filter)
	if got.A < 0.99 {
		t.Fatalf("滤镜不应改变不透明颜色的 alpha: %+v", got)
	}
	if got.R > 0.35 || got.B < 0.55 {
		t.Fatalf("invert 颜色错误: %+v", got)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetRGBA(x, y, color.RGBA{255, 100, 50, 255})
		}
	}
	out := applyFilterImage(img, "grayscale(0.8) contrast(1.3)")
	if out == nil || out.Bounds().Dx() != 4 {
		t.Fatal("滤镜位图尺寸错误")
	}
	n := color.NRGBAModel.Convert(out.At(1, 1)).(color.NRGBA)
	if n.A != 255 {
		t.Fatalf("滤镜位图 alpha 丢失: %+v", n)
	}
	if n.R > 200 {
		t.Fatalf("grayscale 未生效: %+v", n)
	}
}

func TestBlendModeAndGGMatrix(t *testing.T) {
	if _, ok := ggBlendMode("multiply"); !ok {
		t.Fatal("缺少 multiply 混合模式")
	}
	if _, ok := ggBlendMode("screen"); !ok {
		t.Fatal("缺少 screen 混合模式")
	}
	if _, ok := ggBlendMode("nonsense"); ok {
		t.Fatal("未知混合模式应返回 false")
	}
	m := toGGMatrix([6]float64{1, 0, 0, 1, 15, 20})
	if m.A != 1 || m.C != 15 || m.E != 1 || m.F != 20 {
		t.Fatalf("矩阵映射错误: %+v", m)
	}
}
