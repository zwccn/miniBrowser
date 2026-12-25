package render

import (
	"image"
	"runtime"
	"testing"

	"github.com/gogpu/gg"
)

// TestSystemFontSpecsCrossPlatform 校验跨平台字体映射表结构完整：
// 每个字体族至少为一个平台提供字体文件，且各变体回退不会越界。
func TestSystemFontSpecsCrossPlatform(t *testing.T) {
	if len(systemFontSpecs) < 10 {
		t.Fatalf("系统字体映射表过小: %d", len(systemFontSpecs))
	}
	for family, spec := range systemFontSpecs {
		w, d, l := spec.windows, spec.darwin, spec.linux
		if w[0] == "" && d[0] == "" && l[0] == "" {
			t.Errorf("字体族 %q 三个平台均无常规字体文件", family)
		}
		// 若有斜体/粗斜体变体，必须有常规字体作为回退。
		for _, arr := range [][4]string{w, d, l} {
			if arr[0] == "" && (arr[1] != "" || arr[2] != "" || arr[3] != "") {
				t.Errorf("字体族 %q 存在变体但无常规回退", family)
			}
		}
	}
	// 通用族与西文衬线/无衬线/等宽必须区分。
	for _, required := range []string{"sans-serif", "serif", "monospace", "arial", "times new roman", "simsun"} {
		if _, ok := systemFontSpecs[required]; !ok {
			t.Errorf("缺少关键字体族 %q", required)
		}
	}
}

// TestSystemFontResolution 在本机探测常见系统字体；若平台无对应字体则跳过。
func TestSystemFontResolution(t *testing.T) {
	src := resolveSystemFont("arial", false, false)
	if src == nil {
		t.Skipf("%s 未探测到 arial，跳过本机系统字体检查", runtime.GOOS)
	}
	defer src.Close()
	for _, fam := range []string{"sans-serif", "serif", "monospace", "times new roman"} {
		s := resolveSystemFont(fam, false, false)
		if s == nil {
			t.Logf("%s 未探测到 %q（正常，回退内嵌 gofont）", runtime.GOOS, fam)
			continue
		}
		_ = s.Close()
	}
}

// TestMeasureFamilyUsesSystemFont 覆盖布局度量与绘制选用同一字体族：
// 等宽字体下 "iiii" 与 "WWWW" 宽度应相等，而非等宽字体下不等。
// 若本机无系统等宽字体则跳过。
func TestMeasureFamilyUsesSystemFont(t *testing.T) {
	mono := resolveSystemFont("monospace", false, false)
	if mono == nil {
		t.Skipf("%s 未探测到等宽系统字体", runtime.GOOS)
	}
	_ = mono.Close()
	fb, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fb.Close()
	mi1, _ := fb.MeasureTextFamily("iiii", 20, 400, false, true, "monospace")
	mi2, _ := fb.MeasureTextFamily("WWWW", 20, 400, false, true, "monospace")
	if mi1 <= 0 || mi2 <= 0 {
		t.Fatalf("等宽度量异常: iiii=%.2f WWWW=%.2f", mi1, mi2)
	}
	if diff := mi1 - mi2; diff < -0.5 || diff > 0.5 {
		t.Errorf("等宽字体下 iiii 与 WWWW 宽度应相等: %.2f vs %.2f", mi1, mi2)
	}
}

// TestFaceStyledFamilyDistinguishesSerif 覆盖衬线/无衬线族确实选用不同字体源。
// 两族对同一串的 advance 宽度可能恰好相等，因此直接比较字形位图。
func TestFaceStyledFamilyDistinguishesSerif(t *testing.T) {
	if resolveSystemFont("times new roman", false, false) == nil || resolveSystemFont("arial", false, false) == nil {
		t.Skipf("%s 未探测到 Times New Roman/Arial", runtime.GOOS)
	}
	fb, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fb.Close()
	render := func(family string) []byte {
		cc := gg.NewContext(240, 48)
		cc.SetRGB(1, 1, 1)
		cc.SetFont(fb.FaceStyledFamily(22, false, false, false, family))
		cc.DrawString("Hello World", 4, 34)
		return cc.Image().(*image.RGBA).Pix
	}
	sans := render("Arial,sans-serif")
	serif := render("'Times New Roman',serif")
	diff := 0
	for i := range sans {
		if sans[i] != serif[i] {
			diff++
		}
	}
	if diff < 100 {
		t.Errorf("Arial 与 Times New Roman 字形几乎相同（差异字节 %d），疑似未区分字体族", diff)
	}
}
