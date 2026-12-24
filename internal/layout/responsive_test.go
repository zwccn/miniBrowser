package layout

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

func TestChooseSrcsetWidthDescriptors(t *testing.T) {
	const srcset = "small.png 480w, medium.png 800w, large.png 1200w"
	cases := []struct {
		sizes string
		vw    float64
		want  string
	}{
		{"800px", 1200, "medium.png"},
		{"(max-width: 600px) 480px, 1000px", 500, "small.png"},
		{"(max-width: 600px) 480px, 1000px", 1200, "large.png"},
		{"50vw", 800, "small.png"},
	}
	for _, tc := range cases {
		got := chooseSrcset(srcset, tc.sizes, tc.vw)
		if got != tc.want {
			t.Errorf("sizes=%q vw=%v: got %q want %q", tc.sizes, tc.vw, got, tc.want)
		}
	}
}

func TestChooseSrcsetDensityDescriptors(t *testing.T) {
	const srcset = "a.png 1x, b.png 2x, c.png 3x"
	if got := chooseSrcset(srcset, "", 800); got != "a.png" {
		t.Fatalf("1x 期望 a.png, got %q", got)
	}
}

func TestSelectImageSrcPicture(t *testing.T) {
	const src = `<html><body>
		<picture>
			<source media="(max-width: 600px)" srcset="mobile.png 480w, mobile2.png 800w" sizes="480px">
			<source media="(min-width: 601px)" srcset="desktop.png" type="image/png">
			<img src="fallback.png" srcset="fall1.png 1x, fall2.png 2x">
		</picture>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	var img *dom.Node
	doc.Walk(func(n *dom.Node) {
		if n.Tag == "img" {
			img = n
		}
	})
	if img == nil {
		t.Fatal("未找到 img")
	}
	if got := selectImageSrc(img, css.ResolveCtx{ViewportW: 400}); got != "mobile.png" {
		t.Fatalf("窄屏 picture 选择错误: %q", got)
	}
	if got := selectImageSrc(img, css.ResolveCtx{ViewportW: 1000}); got != "desktop.png" {
		t.Fatalf("宽屏 picture 选择错误: %q", got)
	}
}
