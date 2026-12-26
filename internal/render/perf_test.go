package render

import (
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// TestGradientCacheHit 锁定渐变位图缓存：相同参数命中同一对象，
// 不同参数（角度/色标/尺寸）必须重新光栅化，避免误命中。
func TestGradientCacheHit(t *testing.T) {
	ClearGradientCache()
	g, ok := css.ParseLinearGradient("linear-gradient(90deg, #112 0%, #223 100%)")
	if !ok {
		t.Fatal("gradient 解析失败")
	}
	a := renderGradient(g, 64, 64)
	b := renderGradient(g, 64, 64)
	if a == nil || a != b {
		t.Error("相同参数未命中渐变缓存")
	}
	if c := renderGradient(g, 128, 64); c == a {
		t.Error("不同尺寸不应命中同一缓存")
	}
	g2, _ := css.ParseLinearGradient("linear-gradient(45deg, #112 0%, #223 100%)")
	if d := renderGradient(g2, 64, 64); d == a {
		t.Error("不同角度不应命中同一缓存")
	}
	// 径向渐变与 conic 渐变同样走缓存。
	rg, ok := css.ParseRadialGradient("radial-gradient(circle at 50% 50%, #fff 0%, transparent 70%)")
	if !ok {
		t.Fatal("radial 解析失败")
	}
	if r1, r2 := renderRadialGradient(rg, 64, 64), renderRadialGradient(rg, 64, 64); r1 != r2 {
		t.Error("径向渐变未命中缓存")
	}
}

// TestMeasureTextCache 锁定字体度量缓存的命中与字体变更失效。
func TestMeasureTextCache(t *testing.T) {
	fonts, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	w1, h1 := fonts.MeasureTextStyled("Hello miniBrowser", 16, 400, false, false)
	w2, h2 := fonts.MeasureTextStyled("Hello miniBrowser", 16, 400, false, false)
	if w1 != w2 || h1 != h2 {
		t.Errorf("相同参数度量不一致: (%.2f,%.2f) vs (%.2f,%.2f)", w1, h1, w2, h2)
	}
	if w1 <= 0 || h1 <= 0 {
		t.Fatalf("度量结果非法: %.2f x %.2f", w1, h1)
	}
	// 清空后重新度量应得到相同结果（缓存失效不影响正确性）。
	fonts.ClearCustomFonts()
	w3, h3 := fonts.MeasureTextStyled("Hello miniBrowser", 16, 400, false, false)
	if w3 != w1 || h3 != h1 {
		t.Errorf("缓存失效后度量漂移: (%.2f,%.2f) vs (%.2f,%.2f)", w3, h3, w1, h1)
	}
}

// BenchmarkGradientRasterize 对比全屏径向渐变光栅化：缓存命中后应近乎零开销。
func BenchmarkGradientRasterize(b *testing.B) {
	rg, ok := css.ParseRadialGradient("radial-gradient(38% 42% at 50% 46%, rgba(40,80,140,.35) 0%, transparent 72%)")
	if !ok {
		b.Fatal("radial 解析失败")
	}
	ClearGradientCache()
	renderRadialGradient(rg, 800, 600) // 预热，填充缓存
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = renderRadialGradient(rg, 800, 600)
	}
}

// BenchmarkGradientRasterizeCold 每轮清缓存，测量无缓存时的逐像素光栅化开销。
func BenchmarkGradientRasterizeCold(b *testing.B) {
	rg, ok := css.ParseRadialGradient("radial-gradient(38% 42% at 50% 46%, rgba(40,80,140,.35) 0%, transparent 72%)")
	if !ok {
		b.Fatal("radial 解析失败")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ClearGradientCache()
		_ = renderRadialGradient(rg, 800, 600)
	}
}

// BenchmarkSolidRectPolygon 测量旧路径：超视口大矩形经 gg 多边形光栅化。
func BenchmarkSolidRectPolygon(b *testing.B) {
	cc := gg.NewContext(800, 600)
	cc.SetRGBA(0.95, 0.95, 0.95, 1)
	r := paint.Rect{X: 0, Y: 0, W: 800, H: 918}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cc.DrawRectangle(r.X, r.Y, r.W, r.H)
		_ = cc.Fill()
	}
}

// BenchmarkSolidRectFast 测量新路径：超视口大矩形经 Pix 直访快路径。
func BenchmarkSolidRectFast(b *testing.B) {
	cc := gg.NewContext(800, 600)
	dst := cc.ResizeTarget().ImageView()
	col := gg.RGBA{R: 0.95, G: 0.95, B: 0.95, A: 1}
	r := paint.Rect{X: 0, Y: 0, W: 800, H: 918}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fillSolidRectClipped(dst, r, nil, col, 1)
	}
}
