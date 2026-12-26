package render

import (
	"image"
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// TestRoundRectCachedPixelEquivalent 验证圆角矩形 coverage 缓存快路径与
// gg.DrawRoundedRectangle+Fill 逐像素等价，覆盖亚像素坐标、半透明、裁剪与圆形。
func TestRoundRectCachedPixelEquivalent(t *testing.T) {
	const w, h = 200, 140
	cases := []struct {
		name   string
		x, y   float64
		rw, rh float64
		radius float64
		col    css.Color
		clip   *paint.Rect
	}{
		{"小圆角按钮", 20, 30, 57, 21, 4, css.Color{R: 0.2, G: 0.5, B: 0.8, A: 1}, nil},
		{"亚像素坐标", 20.5, 30.25, 57, 21, 4, css.Color{R: 0.2, G: 0.5, B: 0.8, A: 1}, nil},
		{"半透明填充", 40.75, 50.5, 80, 40, 8, css.Color{R: 0.75, G: 0.75, B: 0.75, A: 0.28}, nil},
		{"带祖先裁剪", 10, 20, 120, 60, 6, css.Color{R: 0.35, G: 0.35, B: 0.35, A: 0.55},
			&paint.Rect{X: 30, Y: 0, W: 100, H: 140}},
		{"圆形", 60, 20, 40, 40, 20, css.Color{R: 0.9, G: 0.4, B: 0.2, A: 1}, nil},
		{"椭圆进度条", 15, 90, 170, 14, 7, css.Color{R: 0.1, G: 0.6, B: 0.4, A: 0.8}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref := gg.NewContext(w, h)
			ref.SetRGB(1, 1, 1)
			ref.DrawRectangle(0, 0, w, h)
			_ = ref.Fill()
			if tc.clip != nil {
				ref.Push()
				ref.ClipRect(tc.clip.X, tc.clip.Y, tc.clip.W, tc.clip.H)
			}
			ref.SetRGBA(tc.col.R, tc.col.G, tc.col.B, tc.col.A)
			ref.DrawRoundedRectangle(tc.x, tc.y, tc.rw, tc.rh, tc.radius)
			_ = ref.Fill()
			if tc.clip != nil {
				ref.Pop()
			}

			fast := gg.NewContext(w, h)
			fast.SetRGB(1, 1, 1)
			fast.DrawRectangle(0, 0, w, h)
			_ = fast.Fill()
			ClearRoundRectCache()
			cmd := paint.Command{Kind: paint.CmdRect, Opacity: 1}
			hit := drawRoundRectCached(fast.ResizeTarget().ImageView(),
				tc.x, tc.y, tc.rw, tc.rh, tc.radius, tc.col, tc.clip, cmd)
			if !hit {
				t.Fatal("应命中圆角缓存快路径")
			}
			assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 2)
		})
	}
}

// TestRoundRectCrossFrameHit 验证同尺寸圆角矩形跨帧命中缓存（仅首帧生成 coverage）。
func TestRoundRectCrossFrameHit(t *testing.T) {
	ClearRoundRectCache()
	key, _, _ := roundRectKeyOf(57, 21, 4, 20.5, 30.25)
	if roundRectGet(key) != nil {
		t.Fatal("缓存应为空")
	}
	_ = renderRoundRectSprite(key)
	roundRectPut(key, renderRoundRectSprite(key))
	if roundRectGet(key) == nil {
		t.Fatal("缓存未命中")
	}
}
