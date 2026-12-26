package render

import (
	"image"
	"testing"

	"github.com/gogpu/gg"
	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// TestBorderCachedPixelEquivalent 验证描边 coverage 缓存快路径与 drawBorder 慢路径
// 逐像素等价，覆盖圆角、虚线、dotted、legend 骑边框、亚像素、半透明与裁剪。
func TestBorderCachedPixelEquivalent(t *testing.T) {
	const w, h = 200, 140
	base := func() paint.Command {
		return paint.Command{
			Kind: paint.CmdBorder, LineWidth: 1,
			Color: css.Color{R: 0.8, G: 0.2, B: 0.1, A: 1}, Opacity: 1,
		}
	}
	cases := []struct {
		name   string
		mutate func(*paint.Command)
	}{
		{"圆角1px", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 20, Y: 30, W: 56, H: 20}
			c.Radius = 4
		}},
		{"圆角2px", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 30, Y: 40, W: 80, H: 36}
			c.Radius = 8
			c.LineWidth = 2
		}},
		{"虚线", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 10, Y: 20, W: 120, H: 50}
			c.BorderStyle = "dashed"
		}},
		{"点线", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 10, Y: 20, W: 120, H: 50}
			c.BorderStyle = "dotted"
			c.LineWidth = 2
		}},
		{"legend骑边框", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 10, Y: 20, W: 120, H: 60}
			c.HasTopGap = true
			c.TopGapX1, c.TopGapX2 = 30, 80
		}},
		{"亚像素圆角", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 20.5, Y: 30.25, W: 56, H: 20}
			c.Radius = 4
		}},
		{"半透明圆角", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 40.75, Y: 50.5, W: 80, H: 40}
			c.Radius = 10
			c.LineWidth = 2
			c.Color = css.Color{R: 0.8, G: 0.2, B: 0.1, A: 0.45}
		}},
		{"带祖先裁剪", func(c *paint.Command) {
			c.Rect = paint.Rect{X: 10, Y: 20, W: 120, H: 60}
			c.Radius = 6
			c.Clip = &paint.Rect{X: 30, Y: 0, W: 100, H: 140}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := base()
			tc.mutate(&cmd)
			ref := gg.NewContext(w, h)
			ref.SetRGB(1, 1, 1)
			ref.DrawRectangle(0, 0, w, h)
			_ = ref.Fill()
			if cmd.Clip != nil {
				ref.Push()
				ref.ClipRect(cmd.Clip.X, cmd.Clip.Y, cmd.Clip.W, cmd.Clip.H)
			}
			drawBorder(ref, cmd)
			if cmd.Clip != nil {
				ref.Pop()
			}

			fast := gg.NewContext(w, h)
			fast.SetRGB(1, 1, 1)
			fast.DrawRectangle(0, 0, w, h)
			_ = fast.Fill()
			ClearBorderCache()
			if !drawBorderCached(fast.ResizeTarget().ImageView(), cmd) {
				t.Fatal("应命中描边 coverage 缓存快路径")
			}
			assertNear(t, ref.Image().(*image.RGBA), fast.Image().(*image.RGBA), 3)
		})
	}
}

// TestBorderCacheGuards 锁定快路径的排除条件（实心 1px、四色弧、变换/滤镜/混合）。
func TestBorderCacheGuards(t *testing.T) {
	dst := gg.NewContext(100, 100).ResizeTarget().ImageView()
	solid := paint.Command{Kind: paint.CmdBorder, Rect: paint.Rect{X: 10, Y: 10, W: 40, H: 20},
		LineWidth: 1, Color: css.Color{R: 1, G: 0, B: 0, A: 1}}
	if canCacheBorder(dst, solid) {
		t.Error("实心 1px 边框应走 Pix 直访，不应进描边缓存")
	}
	multi := paint.Command{Kind: paint.CmdBorder, Rect: paint.Rect{X: 10, Y: 10, W: 40, H: 40},
		LineWidth: 2, BorderMultiColor: true, Color: css.Color{R: 1, G: 0, B: 0, A: 1}}
	if canCacheBorder(dst, multi) {
		t.Error("四色圆弧边框不可缓存")
	}
	for _, mutate := range []func(*paint.Command){
		func(c *paint.Command) { c.HasTransform = true },
		func(c *paint.Command) { c.BlendMode = "multiply" },
		func(c *paint.Command) { c.Filter = "blur(2px)" },
	} {
		c := paint.Command{Kind: paint.CmdBorder, Rect: paint.Rect{X: 10, Y: 10, W: 40, H: 20},
			LineWidth: 2, Radius: 4, Color: css.Color{R: 1, G: 0, B: 0, A: 1}}
		mutate(&c)
		if canCacheBorder(dst, c) {
			t.Error("含变换/混合/滤镜的边框不应缓存")
		}
	}
}

// TestBorderCrossFrameHit 验证同形状边框跨帧命中缓存（仅首帧生成 coverage）。
func TestBorderCrossFrameHit(t *testing.T) {
	ClearBorderCache()
	cmd := paint.Command{Kind: paint.CmdBorder, Rect: paint.Rect{X: 118, Y: 415, W: 56, H: 20},
		Radius: 4, LineWidth: 1, Color: css.Color{R: 0.8, G: 0.2, B: 0.1, A: 1}}
	key, _, _ := borderKeyOf(cmd)
	if borderGet(key) != nil {
		t.Fatal("缓存应为空")
	}
	dst := gg.NewContext(800, 600).ResizeTarget().ImageView()
	for frame := 0; frame < 3; frame++ {
		if !drawBorderCached(dst, cmd) {
			t.Fatalf("第 %d 帧未命中描边缓存", frame)
		}
	}
	if borderGet(key) == nil {
		t.Fatal("缓存未写入")
	}
}
