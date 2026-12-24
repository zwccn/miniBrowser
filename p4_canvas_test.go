package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

func TestP4Canvas2D(t *testing.T) {
	const src = `<html><body>
		<canvas id="c" width="120" height="80">fallback</canvas>
		<script>
			var c = document.getElementById('c');
			var ctx = c.getContext('2d');
			ctx.fillStyle = '#ff0000';
			ctx.fillRect(10, 10, 50, 40);
			ctx.beginPath();
			ctx.moveTo(0, 0);
			ctx.lineTo(100, 80);
			ctx.stroke();
			ctx.font = 'bold 16px sans-serif';
			ctx.fillText('ABC', 5, 70);
		</script>
	</body></html>`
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
	c := doc.FindByID("c")
	if c.Canvas == nil {
		t.Fatal("<canvas> 未创建绘图表面")
	}
	if len(c.Canvas.Commands) != 6 {
		t.Fatalf("绘图命令数量错误: %d", len(c.Canvas.Commands))
	}
	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	cmds := paint.Build(root)
	found := false
	for _, cmd := range cmds {
		if cmd.Kind == paint.CmdCanvas && cmd.Canvas == c.Canvas {
			found = true
		}
	}
	if !found {
		t.Fatal("绘制指令中缺少 CmdCanvas")
	}

	// 光栅化后像素应包含红色矩形
	fonts, err := render.NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	img := render.NewSurface(fonts).RenderToImage(cmds, 800, 600)
	r, g, b, a := img.At(40, 40).RGBA()
	if a == 0 || r < 0x8000 || g > 0x4000 || b > 0x4000 {
		t.Fatalf("Canvas 红色矩形未正确绘制: %x %x %x %x", r, g, b, a)
	}
}
