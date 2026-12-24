package main

import (
	"image"
	"strings"
	"testing"

	"gobrowser/internal/canvas"
	"gobrowser/internal/dom"
	"gobrowser/internal/js"
	"gobrowser/internal/render"
)

func TestP7BCanvasTransformsAndPixels(t *testing.T) {
	const src = `<html><head><title>init</title></head><body>
		<canvas id="c" width="120" height="100"></canvas>
		<script>
			var c = document.getElementById('c');
			var ctx = c.getContext('2d');
			ctx.fillStyle = '#ff0000';
			ctx.save();
			ctx.translate(20, 10);
			ctx.scale(2, 2);
			ctx.fillRect(5, 5, 10, 10);
			var m = ctx.getTransform();
			ctx.restore();
			var afterRestore = ctx.getTransform().a;
			ctx.beginPath();
			ctx.roundRect(80, 10, 24, 16, [4, 4, 4, 4]);
			var inRect = ctx.isPointInPath(92, 18);
			ctx.fill();
			var width = ctx.measureText('Hello').width;
			var px = ctx.getImageData(35, 25, 1, 1);
			var pixelRed = px.data[0];
			ctx.putImageData(px, 60, 60);
			var url = ctx.toDataURL();
			document.title = [m.a, m.d, m.e, m.f, afterRestore, inRect,
				width > 0, pixelRed, px.width, px.height,
				url.indexOf('data:image/png;base64,') === 0, url.length > 50].join('|');
		</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	fonts, err := render.NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	eng.CanvasRasterizer = func(s *canvas.Surface) image.Image { return render.RenderCanvas(s, fonts) }
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	want := "2|2|20|10|1|true|true|255|1|1|true|true"
	if got := doc.Title(); got != want {
		t.Fatalf("Canvas 2D P7 结果异常:\n got=%s\nwant=%s", got, want)
	}
	c := doc.FindByID("c")
	if c.Canvas == nil {
		t.Fatal("canvas 表面不存在")
	}
	img := render.RenderCanvas(c.Canvas, fonts)
	for _, pt := range [][2]int{{35, 25}, {60, 60}} {
		r, _, _, a := img.At(pt[0], pt[1]).RGBA()
		if a == 0 || r < 0x8000 {
			t.Fatalf("变换/putImageData 像素未绘制 at %v: %x %x", pt, r, a)
		}
	}
	foundRound := false
	for _, cmd := range c.Canvas.Commands {
		if cmd.Op == canvas.OpRoundRect {
			foundRound = true
		}
		if cmd.Op == canvas.OpPutImageData {
			if cmd.HasMatrix {
				t.Fatal("putImageData 不应受 CTM 影响")
			}
		}
	}
	if !foundRound {
		t.Fatal("缺少 OpRoundRect 命令")
	}
}

func TestP7BCanvasRotateAndReset(t *testing.T) {
	const src = `<html><head><title>init</title></head><body><canvas id="c" width="60" height="60"></canvas><script>
		var ctx = document.getElementById('c').getContext('2d');
		ctx.rotate(Math.PI / 2);
		var a = Math.round(ctx.getTransform().a * 100) / 100;
		var b = Math.round(ctx.getTransform().b * 100) / 100;
		ctx.resetTransform();
		var id = ctx.getTransform().a + ':' + ctx.getTransform().b;
		document.title = a + '|' + b + '|' + id;
	</script></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	got := doc.Title()
	if !strings.HasPrefix(got, "0|1|1:0") {
		t.Fatalf("rotate/resetTransform 结果异常: %q", got)
	}
}
