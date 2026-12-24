package render

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFontBookCJKFallback(t *testing.T) {
	fb, err := NewFontBook()
	if err != nil {
		t.Fatalf("NewFontBook: %v", err)
	}
	defer fb.Close()

	// 拉丁度量保持稳定
	wLat, hLat := fb.MeasureTextStyled("Hello", 20, 400, false, false)
	if wLat <= 0 || hLat <= 0 {
		t.Fatalf("拉丁文本度量异常: w=%v h=%v", wLat, hLat)
	}
	if !fb.HasCJK() {
		t.Skip("当前系统无可用 CJK 字体，跳过中文回退断言")
	}

	// 四个汉字在 20px 下应接近 80px 宽，且明显大于内嵌字库的缺字宽度
	wCN, hCN := fb.MeasureTextStyled("中文测试", 20, 400, false, false)
	if wCN < 60 || wCN > 100 || hCN <= 0 {
		t.Fatalf("中文文本度量异常: w=%v h=%v", wCN, hCN)
	}

	// 粗体也应有 CJK 回退
	wBold, _ := fb.MeasureTextStyled("中文测试", 20, 700, false, false)
	if wBold < 60 || wBold > 100 {
		t.Fatalf("粗体中文度量异常: w=%v", wBold)
	}
	// <summary> 的展开指示符必须在已加载字库中存在
	face := fb.FaceStyled(16, false, false, false)
	if !face.HasGlyph('►') || !face.HasGlyph('▼') {
		t.Fatal("summary 展开指示符字形缺失")
	}
}

func TestFontBookExplicitCJKPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not-exist.ttf")
	fb, err := NewFontBookWithCJK(missing)
	if err != nil {
		t.Fatalf("不存在的 CJK 字体不应导致初始化失败: %v", err)
	}
	defer fb.Close()
	if fb.HasCJK() {
		t.Fatal("显式指定不存在字体时不应回退到自动探测")
	}
	if w, _ := fb.MeasureText("Hello", 16, 400); w <= 0 {
		t.Fatalf("内嵌拉丁字库不可用: w=%v", w)
	}

	// 显式指定存在的字体文件时应仅使用该来源
	if _, err := os.Stat(`C:\Windows\Fonts\simhei.ttf`); err == nil {
		fb2, err := NewFontBookWithCJK(`C:\Windows\Fonts\simhei.ttf`)
		if err != nil {
			t.Fatalf("显式加载黑体失败: %v", err)
		}
		defer fb2.Close()
		if !fb2.HasCJK() {
			t.Fatal("显式指定 CJK 字体未生效")
		}
		if w, _ := fb2.MeasureText("中文", 20, 400); w < 30 {
			t.Fatalf("黑体中文度量异常: w=%v", w)
		}
	}
}
