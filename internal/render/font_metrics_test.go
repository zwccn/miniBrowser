package render

import (
	"math"
	"runtime"
	"testing"

	"gobrowser/internal/paint"
)

// TestHheaLineHeightRatio 校验 hhea 指标解析：Chrome 的 line-height: normal
// 由 (ascent - descent + lineGap)/unitsPerEm 决定，不同字体族倍数不同。
func TestHheaLineHeightRatio(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("仅在 Windows 校验本机字体的 hhea 指标")
	}
	cases := []struct {
		family string
		min    float64
		max    float64
	}{
		{"arial", 1.05, 1.25},           // arial.ttf hhea ≈ 1.150
		{"times new roman", 1.05, 1.25}, // times.ttf hhea ≈ 1.150
		{"microsoft yahei", 1.25, 1.40}, // msyh.ttc hhea ≈ 1.320
		{"simsun", 1.05, 1.25},          // simsun.ttc hhea ≈ 1.141
	}
	for _, c := range cases {
		p := resolveSystemFontPath(c.family, false, false)
		if p == "" {
			t.Skipf("系统未安装 %s", c.family)
		}
		r := hheaLineHeightRatio(p)
		if r < c.min || r > c.max {
			t.Errorf("%s hhea 比率 %.3f 不在 [%.2f, %.2f]", c.family, r, c.min, c.max)
		}
	}
	// 不存在的路径应返回 0，由调用方回退默认倍数。
	if r := hheaLineHeightRatio(""); r != 0 {
		t.Errorf("空路径应返回 0, 得 %.3f", r)
	}
	if r := hheaLineHeightRatio(`C:\__no_such_font__.ttf`); r != 0 {
		t.Errorf("无效路径应返回 0, 得 %.3f", r)
	}
}

// TestNormalLineHeightScalesWithSize 校验 normal 行高与字号成正比，
// 且衬线/无衬线族按各自 hhea 指标给出不同倍数（而非固定 1.2）。
func TestNormalLineHeightScalesWithSize(t *testing.T) {
	fb, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fb.Close()
	path := resolveSystemFontPath("arial", false, false)
	if path == "" {
		t.Skip("系统未安装 Arial")
	}
	lh16 := fb.NormalLineHeight("arial", 16, 400, false)
	lh32 := fb.NormalLineHeight("arial", 32, 400, false)
	if lh16 <= 0 || math.Abs(lh32-2*lh16) > 0.01 {
		t.Fatalf("normal 行高应随字号线性缩放: 16px=%.2f 32px=%.2f", lh16, lh32)
	}
	// 与硬编码 1.2 区分：Arial hhea 1.150*16 = 18.4，而非 19.2。
	if math.Abs(lh16-16*hheaLineHeightRatio(path)) > 0.01 {
		t.Errorf("Arial normal 行高 %.2f 与 hhea 指标 %.2f 不符", lh16, 16*hheaLineHeightRatio(path))
	}
}

// TestBaselineOffsetAlignsChromeInkTop 校验文本基线按 hhea 指标对齐 Chrome：
// Chrome 行盒基线 = ascent + (lineH - (ascent+descent))/2，消去 lineH 后
// 相对文本片段盒顶端的偏移 = ascent + (ggH - (ascent+descent))/2。
// 旧实现用固定 0.85*size，在大字号 Noto Sans SC（ascent 1.16em）下 ink 顶偏高约 4~8px。
func TestBaselineOffsetAlignsChromeInkTop(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("仅在 Windows 校验本机字体基线")
	}
	fb, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fb.Close()
	if resolveSystemFontPath("arial", false, false) == "" {
		t.Skip("系统未安装 Arial")
	}
	// Arial 16px：hhea ascent=0.9053em, descent=0.212em；ggH≈17.41
	// 期望偏移 ≈ 14.48 + (17.41 - 14.48 - 3.39)/2 = 14.75，而非 0.85*16=13.6。
	off := fb.BaselineOffset("arial", 16, 17.41, 400, false)
	if off < 14.0 || off > 15.5 {
		t.Errorf("Arial 16px 基线偏移 %.2f 未贴近 Chrome 约 14.75", off)
	}
	// 默认正文族（Noto Sans SC CJK 回退）24px：hhea ascent=1.16em, descent=0.288em，
	// ggH≈27.74 → 期望 ≈ 27.84 + (27.74-27.84-6.91)/2 = 24.33，而非 0.85*24=20.4。
	off24 := fb.BaselineOffset("", 24, 27.74, 400, false)
	if off24 < 22.5 || off24 > 26.0 {
		t.Errorf("默认族 24px 基线偏移 %.2f 未贴近 Chrome 约 24.33", off24)
	}
}

// TestTextBaselineY 校验启用 HheaBaseline 的绘制指令走 hhea 基线，其余保持 0.85 近似。
func TestTextBaselineY(t *testing.T) {
	fb, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fb.Close()
	base := paint.Command{Rect: paint.Rect{X: 10, Y: 100, H: 20}, FontSize: 16}
	if got := textBaselineY(base, fb); got != 113.6 {
		t.Errorf("未启用 HheaBaseline 应回退 0.85*size, 得 %.2f", got)
	}
	base.HheaBaseline = true
	base.FontFamily = "arial"
	got := textBaselineY(base, fb)
	if math.Abs(got-(100+fb.BaselineOffset("arial", 16, 20, 400, false))) > 0.01 {
		t.Errorf("启用 HheaBaseline 未按 hhea 计算, 得 %.2f", got)
	}
}

// TestSystemFontPathCache 锁定路径探测缓存的幂等性：
// 相同 key 多次解析返回一致结果（含未安装字体/空族），且走缓存后
// 与直接探测 probeSystemFontPath 一致。
func TestSystemFontPathCache(t *testing.T) {
	for _, c := range []struct {
		family string
		bold   bool
		italic bool
	}{
		{"arial", false, false},
		{"arial", true, false},
		{"microsoft yahei", false, false},
		{"sans-serif", false, false},
		{"__no_such_family__", false, false},
		{"", false, false},
	} {
		want := probeSystemFontPath(c.family, c.bold, c.italic)
		for i := 0; i < 3; i++ {
			if got := resolveSystemFontPath(c.family, c.bold, c.italic); got != want {
				t.Errorf("resolveSystemFontPath(%q,%v,%v) 第 %d 次 = %q, want %q",
					c.family, c.bold, c.italic, i, got, want)
			}
		}
	}
}
