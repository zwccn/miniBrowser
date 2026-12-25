package render

import (
	"math"
	"runtime"
	"testing"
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
