package main

import (
	"image"
	"image/color"
	"testing"

	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/js"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

func TestP5CanvasGradientClipAndHit(t *testing.T) {
	const src = `<html><body>
		<canvas id="c" width="120" height="80"></canvas>
		<div id="out"></div>
		<script>
			var ctx = document.getElementById('c').getContext('2d');
			var g = ctx.createLinearGradient(0, 0, 100, 0);
			g.addColorStop(0, '#ff0000');
			g.addColorStop(1, '#0000ff');
			ctx.fillStyle = g;
			ctx.fillRect(10, 10, 80, 40);
			ctx.save();
			ctx.beginPath();
			ctx.rect(0, 0, 40, 40);
			ctx.clip();
			ctx.fillStyle = '#00ff00';
			ctx.fillRect(0, 0, 100, 100);
			ctx.restore();
			ctx.beginPath();
			ctx.rect(10, 10, 80, 40);
			var hit = ctx.isPointInPath(20, 20) && !ctx.isPointInPath(200, 200);
			document.getElementById('out').textContent = hit ? 'yes' : 'no';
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
	if got := doc.FindByID("out").TextContent(); got != "yes" {
		t.Fatalf("isPointInPath 结果错误: %q", got)
	}
	c := doc.FindByID("c")
	cmds := c.Canvas.Commands
	if len(cmds) != 9 {
		t.Fatalf("命令数不符: %d", len(cmds))
	}
	if cmds[0].FillGrad == 0 || c.Canvas.GradientByID(cmds[0].FillGrad) == nil {
		t.Fatal("线性渐变未登记")
	}
	foundClip, foundSave, foundRestore := false, false, false
	for _, cmd := range cmds {
		switch cmd.Op {
		case canvas.OpClipRect:
			foundClip = true
		case canvas.OpSave:
			foundSave = true
		case canvas.OpRestore:
			foundRestore = true
		}
	}
	if !foundClip || !foundSave || !foundRestore {
		t.Fatalf("save/clip/restore 缺失: clip=%v save=%v restore=%v", foundClip, foundSave, foundRestore)
	}

	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	pcmds := paint.Build(root)
	var ox, oy int
	for _, cmd := range pcmds {
		if cmd.Kind == paint.CmdCanvas && cmd.Canvas == c.Canvas {
			ox, oy = int(cmd.Rect.X), int(cmd.Rect.Y)
			break
		}
	}
	fonts, err := render.NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	img := render.NewSurface(fonts).RenderToImage(pcmds, 800, 600)
	// (45,20) 位于渐变区域且在 clip 外，应显示偏红渐变
	r, g, b, a := img.At(ox+45, oy+20).RGBA()
	if a == 0 || r <= g || r <= b {
		t.Fatalf("渐变像素异常: %x %x %x %x", r, g, b, a)
	}
	// (5,5) 位于 clip 内且被绿色覆盖，绿色应占优
	r, g, b, a = img.At(ox+5, oy+5).RGBA()
	if a == 0 || g <= r || g <= b {
		t.Fatalf("clip 像素异常: %x %x %x %x", r, g, b, a)
	}
	// (45,5) 位于 clip 外且无渐变，绿色不应覆盖（保持白色背景）
	r, g, b, a = img.At(ox+45, oy+5).RGBA()
	if a == 0 || g > r {
		t.Fatalf("clip 外被错误涂绿: %x %x %x %x", r, g, b, a)
	}
}

func TestP5CanvasDrawImage(t *testing.T) {
	const src = `<html><body>
		<img id="src" src="sample.png" width="20" height="20">
		<canvas id="off" width="20" height="20"></canvas>
		<canvas id="c" width="100" height="60"></canvas>
		<script>
			var off = document.getElementById('off').getContext('2d');
			off.fillStyle = '#0000ff';
			off.fillRect(0, 0, 20, 20);
			var ctx = document.getElementById('c').getContext('2d');
			ctx.drawImage(document.getElementById('src'), 0, 0, 40, 40);
			ctx.drawImage(document.getElementById('off'), 50, 10, 20, 20);
		</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := js.NewMoeEngine(doc)
	eng.ImageResolver = func(string) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, 10, 10))
		for y := 0; y < 10; y++ {
			for x := 0; x < 10; x++ {
				img.Set(x, y, color.RGBA{255, 0, 0, 255})
			}
		}
		return img
	}
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	c := doc.FindByID("c").Canvas
	if len(c.Commands) != 2 {
		t.Fatalf("drawImage 命令数错误: %d", len(c.Commands))
	}
	if c.Commands[0].Image == nil || c.Commands[1].Draw == nil {
		t.Fatal("drawImage 未正确解析 <img> / <canvas> 数据源")
	}

	styles := css.NewEngine(doc).Compute(doc)
	root := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	fonts, err := render.NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	defer fonts.Close()
	img := render.NewSurface(fonts).RenderToImage(paint.Build(root), 800, 600)
	// 主 canvas 在 body 中位于图片之后，使用 <img> 红色贴图区域应可见红色
	foundRed, foundBlue := false, false
	b := img.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			if r > 0x8000 && g < 0x4000 && bl < 0x4000 {
				foundRed = true
			}
			if bl > 0x8000 && r < 0x4000 && g < 0x4000 {
				foundBlue = true
			}
		}
	}
	if !foundRed || !foundBlue {
		t.Fatalf("drawImage 光栅化结果缺失: red=%v blue=%v", foundRed, foundBlue)
	}
}

func TestCanvasPathPointIn(t *testing.T) {
	segs := []canvas.PathSeg{
		{Op: canvas.OpMoveTo, X: 10, Y: 10},
		{Op: canvas.OpLineTo, X: 50, Y: 10},
		{Op: canvas.OpLineTo, X: 50, Y: 50},
		{Op: canvas.OpLineTo, X: 10, Y: 50},
		{Op: canvas.OpClosePath},
		{Op: canvas.OpArc, X: 100, Y: 30, R: 15, Start: 0, End: 2 * 3.141592653589793},
	}
	if !canvas.PathPointIn(segs, 30, 30) || canvas.PathPointIn(segs, 70, 30) {
		t.Fatal("多边形命中测试错误")
	}
	if !canvas.PathPointIn(segs, 100, 30) || canvas.PathPointIn(segs, 130, 30) {
		t.Fatal("圆弧命中测试错误")
	}
}
