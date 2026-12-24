package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// goldenCase 定义一个离屏黄金图用例。
type goldenCase struct {
	name        string
	html        string
	width       int
	height      int
	virtualTime int
	darkMode    bool
}

var goldenCases = []goldenCase{
	{"div_inline", "demo_div_inline.html", 800, 600, 0, false},
	{"canvas2d", "demo_p4_canvas.html", 520, 400, 0, false},
	{"table", "demo_p4_table.html", 700, 420, 0, false},
	{"overflow", "demo_p5_overflow.html", 620, 320, 0, false},
	{"p7_css", "demo_p7_css.html", 720, 460, 0, false},
	{"p7_dark", "demo_p7_css.html", 720, 460, 0, true},
	{"p7b_pseudo", "demo_p7b_pseudo.html", 720, 430, 0, false},
}

const goldenDir = "testdata/golden"

// TestGoldenImages 对代表性 demo 做离屏渲染，并与基线 PNG 逐像素比对。
// 默认跳过；设置 GOLDEN_CHECK=1 执行比对，GOLDEN_UPDATE=1 重生成基线。
// 用法：
//
//	GOLDEN_UPDATE=1 go test -run TestGoldenImages -count=1 .   # 生成/更新基线
//	GOLDEN_CHECK=1  go test -run TestGoldenImages -count=1 .   # 回归比对
func TestGoldenImages(t *testing.T) {
	update := os.Getenv("GOLDEN_UPDATE") == "1"
	check := os.Getenv("GOLDEN_CHECK") == "1"
	if !update && !check {
		t.Skip("set GOLDEN_CHECK=1 to compare, or GOLDEN_UPDATE=1 to refresh baselines")
	}

	// 编译最新二进制，避免依赖过期的 gobrowser.exe
	bin := filepath.Join(t.TempDir(), "gobrowser.exe")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}

	if update {
		if err := os.MkdirAll(goldenDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range goldenCases {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), tc.name+".png")
			args := []string{"-html", tc.html, "-width", strconv.Itoa(tc.width), "-height", strconv.Itoa(tc.height), "-png", out}
			if tc.virtualTime > 0 {
				args = append(args, "-virtual-time", strconv.Itoa(tc.virtualTime))
			}
			if tc.darkMode {
				args = append(args, "-dark-mode")
			}
			cmd := exec.Command(bin, args...)
			if res, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("render %s failed: %v\n%s", tc.html, err, res)
			}

			baseline := filepath.Join(goldenDir, tc.name+".png")
			if update {
				data, err := os.ReadFile(out)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(baseline, data, 0o644); err != nil {
					t.Fatal(err)
				}
				t.Logf("baseline updated: %s", baseline)
				return
			}
			diff, err := comparePNG(baseline, out)
			if err != nil {
				t.Fatalf("compare failed: %v", err)
			}
			if diff != "" {
				t.Errorf("golden mismatch for %s:\n%s", tc.name, diff)
			}
		})
	}
}

// comparePNG 逐像素比较两张 PNG，允许抗锯齿造成的微小通道差异。
// 返回空串表示一致；否则返回差异摘要。
func comparePNG(a, b string) (string, error) {
	ia, err := loadNRGBA(a)
	if err != nil {
		return "", err
	}
	ib, err := loadNRGBA(b)
	if err != nil {
		return "", err
	}
	if ia.Bounds() != ib.Bounds() {
		return fmt.Sprintf("size differs: %s vs %s", ia.Bounds(), ib.Bounds()), nil
	}
	const channelTol = 2 // 单通道容差（抗锯齿抖动）
	const maxDiffRatio = 0.0005
	total := ia.Bounds().Dx() * ia.Bounds().Dy()
	diffPixels, maxDelta := 0, 0
	var firstX, firstY int
	for y := ia.Bounds().Min.Y; y < ia.Bounds().Max.Y; y++ {
		for x := ia.Bounds().Min.X; x < ia.Bounds().Max.X; x++ {
			pa, pb := ia.NRGBAAt(x, y), ib.NRGBAAt(x, y)
			d := max4(abs(int(pa.R)-int(pb.R)), abs(int(pa.G)-int(pb.G)),
				abs(int(pa.B)-int(pb.B)), abs(int(pa.A)-int(pb.A)))
			if d > channelTol {
				diffPixels++
				if d > maxDelta {
					maxDelta = d
				}
				if diffPixels == 1 {
					firstX, firstY = x, y
				}
			}
		}
	}
	if diffPixels == 0 || float64(diffPixels)/float64(total) <= maxDiffRatio {
		return "", nil
	}
	return fmt.Sprintf("diff pixels=%d/%d (%.2f%%) maxChannelDelta=%d first=(%d,%d)",
		diffPixels, total, 100*float64(diffPixels)/float64(total), maxDelta, firstX, firstY), nil
}

func loadNRGBA(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	if n, ok := img.(*image.NRGBA); ok {
		return n, nil
	}
	b := img.Bounds()
	out := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.SetNRGBA(x, y, color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA))
		}
	}
	return out, nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func max4(a, b, c, d int) int {
	m := a
	for _, v := range []int{b, c, d} {
		if v > m {
			m = v
		}
	}
	return m
}
