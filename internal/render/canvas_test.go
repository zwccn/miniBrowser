package render

import (
	"testing"

	"gobrowser/internal/canvas"
)

func TestRenderCanvasSurface(t *testing.T) {
	fb, err := NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fb.Close()
	s := canvas.New(100, 80)
	s.Append(canvas.Command{Op: canvas.OpFillRect, X: 10, Y: 10, W: 50, H: 40, Fill: canvas.Color{R: 1, G: 0, B: 0, A: 1}, Alpha: 1})
	img := renderCanvas(s, fb)
	r, g, b, a := img.At(30, 30).RGBA()
	if a == 0 || r < 0x8000 || g > 0x4000 || b > 0x4000 {
		t.Fatalf("canvas 内部像素未绘制: %x %x %x %x", r, g, b, a)
	}
}
