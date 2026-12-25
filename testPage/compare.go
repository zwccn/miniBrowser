//go:build ignore

// compare.go 对比 gobrowser 与 Chrome 对同一测试页的离屏渲染结果。
// 用法: go run testPage/compare.go <go.png> <chrome.png>
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func load(path string) *image.RGBA {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		panic(err)
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r16, g16, b16, a16 := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out.SetRGBA(x, y, color.RGBA{
				R: uint8(r16 >> 8), G: uint8(g16 >> 8), B: uint8(b16 >> 8), A: uint8(a16 >> 8),
			})
		}
	}
	return out
}

// inkRows 统计每行的"墨迹"像素数（非近白像素），用于估算垂直偏移。
func inkRows(img *image.RGBA) []int {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	rows := make([]int, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := img.PixOffset(x, y)
			r, g, b := img.Pix[i], img.Pix[i+1], img.Pix[i+2]
			// 忽略浅灰滚动条与极浅背景
			if r < 220 || g < 220 || b < 220 {
				rows[y]++
			}
		}
	}
	return rows
}

func bestShift(a, b []int) (int, float64) {
	bestS, bestScore := 0, -1.0
	for s := -120; s <= 120; s++ {
		var dot, na, nb float64
		for i := 0; i < len(a); i++ {
			j := i + s
			if j < 0 || j >= len(b) {
				continue
			}
			dot += float64(a[i]) * float64(b[j])
			na += float64(a[i]) * float64(a[i])
			nb += float64(b[j]) * float64(b[j])
		}
		if na == 0 || nb == 0 {
			continue
		}
		score := dot / math.Sqrt(na*nb)
		if score > bestScore {
			bestScore, bestS = score, s
		}
	}
	return bestS, bestScore
}

func main() {
	if len(os.Args) != 3 {
		fmt.Println("usage: compare.go <go.png> <chrome.png>")
		os.Exit(1)
	}
	goImg := load(os.Args[1])
	chImg := load(os.Args[2])
	w, h := goImg.Bounds().Dx(), goImg.Bounds().Dy()
	cw, ch := chImg.Bounds().Dx(), chImg.Bounds().Dy()
	if w != cw || h != ch {
		fmt.Printf("SIZE MISMATCH: go=%dx%d chrome=%dx%d\n", w, h, cw, ch)
	}

	minW, minH := w, h
	if cw < minW {
		minW = cw
	}
	if ch < minH {
		minH = ch
	}
	var sumDiff float64
	diffPixels := 0
	for y := 0; y < minH; y++ {
		for x := 0; x < minW; x++ {
			ig := goImg.PixOffset(x, y)
			ic := chImg.PixOffset(x, y)
			d := 0
			for k := 0; k < 3; k++ {
				diff := int(goImg.Pix[ig+k]) - int(chImg.Pix[ic+k])
				if diff < 0 {
					diff = -diff
				}
				if diff > d {
					d = diff
				}
				sumDiff += math.Abs(float64(diff))
			}
			if d > 24 {
				diffPixels++
			}
		}
	}
	total := float64(minW * minH * 3)
	ga, ca := inkRows(goImg), inkRows(chImg)
	shift, corr := bestShift(ga, ca)
	fmt.Printf("File        : %s\n", os.Args[1])
	fmt.Printf("Viewport    : %dx%d\n", minW, minH)
	fmt.Printf("MAE         : %.2f / 255 (%.2f%%)\n", sumDiff/total, sumDiff/total/255*100)
	fmt.Printf("Diff pixels : %d / %d (%.2f%%)\n", diffPixels, minW*minH, float64(diffPixels)/float64(minW*minH)*100)
	fmt.Printf("Vertical    : gobrowser ink best-shift %+d px vs Chrome (corr=%.3f)\n", shift, corr)
}
