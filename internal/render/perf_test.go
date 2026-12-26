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

// BenchmarkTextSpriteBlit 测量文本行命中 coverage 缓存后的着色合成开销。
func BenchmarkTextSpriteBlit(b *testing.B) {
	fonts, err := NewFontBook()
	if err != nil {
		b.Fatal(err)
	}
	defer fonts.Close()
	cmd := paint.Command{Kind: paint.CmdText, Text: "用户管理 示例页面 123", FontSize: 12,
		Color: css.Color{R: 0.2, G: 0.2, B: 0.2, A: 1}}
	key, _, _ := textSpriteKeyOf(cmd, 20, 40)
	sprite := renderTextSprite(fonts, cmd, key)
	if sprite == nil {
		b.Fatal("sprite 为空")
	}
	cc := gg.NewContext(800, 600)
	dst := cc.ResizeTarget().ImageView()
	col := css.Color{R: 0.2, G: 0.2, B: 0.2, A: 1}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		blitTextSprite(dst, sprite.img, 20-sprite.ox, 40-sprite.oy, col, nil)
	}
}

// BenchmarkTextSpriteRender 测量文本行首次 coverage 光栅化开销。
func BenchmarkTextSpriteRender(b *testing.B) {
	fonts, err := NewFontBook()
	if err != nil {
		b.Fatal(err)
	}
	defer fonts.Close()
	cmd := paint.Command{Kind: paint.CmdText, Text: "用户管理 示例页面 123", FontSize: 12,
		Color: css.Color{R: 0.2, G: 0.2, B: 0.2, A: 1}}
	key, _, _ := textSpriteKeyOf(cmd, 20, 40)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = renderTextSprite(fonts, cmd, key)
	}
}

// BenchmarkDrawCommandsTextFrames 连续渲染同一组文本命令，验证缓存命中后的稳态耗时。
func BenchmarkDrawCommandsTextFrames(b *testing.B) {
	fonts, err := NewFontBook()
	if err != nil {
		b.Fatal(err)
	}
	defer fonts.Close()
	ClearTextCache()
	var cmds []paint.Command
	for i := 0; i < 30; i++ {
		cmds = append(cmds, paint.Command{
			Kind: paint.CmdText, Text: "用户管理 zhaoliu@example.com 编辑", FontSize: 12,
			Color: css.Color{R: 0.2, G: 0.2, B: 0.2, A: 1},
			Rect:  paint.Rect{X: 20, Y: float64(40 + i*16), W: 200, H: 17},
		})
	}
	cc := gg.NewContext(800, 600)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		drawCommands(cc, fonts, cmds, 800, 600, nil, true)
	}
}

// BenchmarkBaselineY 锁定 textBaselineY 的字体路径缓存命中性能：
// 系统字体路径解析（os.Stat 探测）与 hhea 度量均进程级缓存，
// 每条文本命令的基线计算应为纳秒级，避免退回逐次文件系统查询。
func BenchmarkBaselineY(b *testing.B) {
	fonts, err := NewFontBook()
	if err != nil {
		b.Fatal(err)
	}
	defer fonts.Close()
	cmd := paint.Command{Kind: paint.CmdText, Text: "用户管理 示例页面 123", FontSize: 12,
		Color: css.Color{R: 0.2, G: 0.2, B: 0.2, A: 1},
		Rect:  paint.Rect{X: 20, Y: 40.5, W: 180, H: 17}, HheaBaseline: true}
	_ = textBaselineY(cmd, fonts) // 预热缓存
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = textBaselineY(cmd, fonts)
	}
}

// BenchmarkSolidBorderStroke 测量 gg DrawRectangle+Stroke 绘制大 1px 边框的耗时（优化前路径）。
func BenchmarkSolidBorderStroke(b *testing.B) {
	cc := gg.NewContext(800, 600)
	cmd := paint.Command{Kind: paint.CmdBorder,
		Rect: paint.Rect{X: 0, Y: 150, W: 799, H: 303}, LineWidth: 1,
		Color: css.Color{R: 0.8, G: 0.8, B: 0.8, A: 1}, Opacity: 1}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		drawBorder(cc, cmd)
	}
}

// BenchmarkSolidBorderFast 测量 4 个整数矩形 Pix 直访绘制同一 1px 边框的耗时。
func BenchmarkSolidBorderFast(b *testing.B) {
	cc := gg.NewContext(800, 600)
	dst := cc.ResizeTarget().ImageView()
	cmd := paint.Command{Kind: paint.CmdBorder,
		Rect: paint.Rect{X: 0, Y: 150, W: 799, H: 303}, LineWidth: 1,
		Color: css.Color{R: 0.8, G: 0.8, B: 0.8, A: 1}, Opacity: 1}
	col := gg.RGBA{R: cmd.Color.R, G: cmd.Color.G, B: cmd.Color.B, A: cmd.Color.A}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fillSolidBorderClipped(dst, cmd.Rect, cmd.Clip, col, 1)
	}
}

// BenchmarkRoundRectRasterize 测量 gg.DrawRoundedRectangle+Fill 冷光栅化小按钮的耗时。
func BenchmarkRoundRectRasterize(b *testing.B) {
	cc := gg.NewContext(800, 600)
	cc.SetRGBA(0.2, 0.5, 0.8, 1)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cc.DrawRoundedRectangle(117, 415, 57, 21, 4)
		_ = cc.Fill()
	}
}

// BenchmarkRoundRectCached 测量圆角 coverage 缓存命中后的着色合成耗时（含首次冷光栅化）。
func BenchmarkRoundRectCached(b *testing.B) {
	cc := gg.NewContext(800, 600)
	dst := cc.ResizeTarget().ImageView()
	col := css.Color{R: 0.2, G: 0.5, B: 0.8, A: 1}
	cmd := paint.Command{Kind: paint.CmdRect, Opacity: 1}
	ClearRoundRectCache()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		drawRoundRectCached(dst, 117, 415, 57, 21, 4, col, nil, cmd)
	}
}

// BenchmarkBorderStrokeRound 测量 gg 圆角描边光栅化耗时（优化前路径）。
func BenchmarkBorderStrokeRound(b *testing.B) {
	cc := gg.NewContext(800, 600)
	cmd := paint.Command{Kind: paint.CmdBorder,
		Rect: paint.Rect{X: 118, Y: 415, W: 56, H: 20}, Radius: 4, LineWidth: 1,
		Color: css.Color{R: 0.8, G: 0.2, B: 0.1, A: 1}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		drawBorder(cc, cmd)
	}
}

// BenchmarkBorderCached 测量描边 coverage 缓存命中后的着色合成耗时。
func BenchmarkBorderCached(b *testing.B) {
	cc := gg.NewContext(800, 600)
	dst := cc.ResizeTarget().ImageView()
	cmd := paint.Command{Kind: paint.CmdBorder,
		Rect: paint.Rect{X: 118, Y: 415, W: 56, H: 20}, Radius: 4, LineWidth: 1,
		Color: css.Color{R: 0.8, G: 0.2, B: 0.1, A: 1}}
	ClearBorderCache()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		drawBorderCached(dst, cmd)
	}
}
