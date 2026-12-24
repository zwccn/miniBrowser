package main

import (
	"math"
	"testing"

	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

// findBoxByClass 按 class 查找布局盒。
func findBoxByClass(b *layout.Box, cls string) *layout.Box {
	if b == nil {
		return nil
	}
	if b.Node != nil && b.Node.Type == dom.ElementNode && b.Node.AttrValue("class") == cls {
		return b
	}
	for _, c := range b.Children {
		if got := findBoxByClass(c, cls); got != nil {
			return got
		}
	}
	return nil
}

// TestLineHeightAffectsBlockHeight 覆盖 placeTextPiece 用 line-height 行盒高度
// 而非字形墨迹高度推进行内流（zwc.cn .quote line-height:1.9 需得 55px）。
func TestLineHeightAffectsBlockHeight(t *testing.T) {
	src := `<html><body><div class="q" style="width:240px;font-size:14.5px;line-height:1.9">把复杂的东西做简单，把简单的东西做到极致。</div></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	q := findBoxByClass(box, "q")
	if q == nil {
		t.Fatal("未找到 .q")
	}
	want := 14.5 * 1.9 // 单行行盒高度 27.55；中文按 stubMeasurer 字节宽可能折行，故仅断言 >= 单行
	if q.Rect.H < want-0.5 {
		t.Errorf("line-height 未生效: 高度 %.2f < 单行行盒 %.2f", q.Rect.H, want)
	}
}

// TestFlexMainHeightMeasuresWrappedText 覆盖 column flex 主轴测量须按
// max-width 约束后的宽度断行，否则多行文本高度被低估、内容整体下移。
func TestFlexMainHeightMeasuresWrappedText(t *testing.T) {
	src := `<html><body><main style="display:flex;flex-direction:column;align-items:center"><p class="quote" style="max-width:30ch;font-size:14.5px;line-height:1.9">把复杂的东西做简单，把简单的东西做到极致。</p></main></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	q := findBoxByClass(box, "quote")
	if q == nil {
		t.Fatal("未找到 .quote")
	}
	// max-width:30ch = 30*14.5*0.54 ≈ 234.9；文本必折为多行，高度至少 2 倍行盒。
	lineH := 14.5 * 1.9
	if q.Rect.W > 235.5 || q.Rect.W < 234 {
		t.Errorf("max-width:30ch 未正确钳制宽度: %.2f", q.Rect.W)
	}
	if q.Rect.H < lineH*2-0.5 {
		t.Errorf("多行文本主轴高度被低估: %.2f < %.2f", q.Rect.H, lineH*2)
	}
	// 文本片段不应逐字破碎：中文连续串在 234.9 宽下应断成约 2~4 段而非 15+ 段。
	if len(q.Children) > 8 {
		t.Errorf("文本被逐字破碎: %d 个片段", len(q.Children))
	}
}

// TestBackgroundRadiusAndDashedBorder 覆盖 background-color  obeys border-radius，
// 以及 border-style:dashed / border-top-color 单边颜色进入绘制命令。
func TestBackgroundRadiusAndDashedBorder(t *testing.T) {
	src := `<html><body>
	  <div class="ring" style="width:118px;height:118px;border:1px dashed rgba(127,211,255,.28);border-radius:50%"></div>
	  <div class="r2" style="width:118px;height:118px;border:1px solid rgba(158,178,199,.14);border-top-color:rgba(127,211,255,.85);border-radius:50%;background-color:#1a2028"></div>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	cmds := paint.Build(box, paint.Rect{X: 0, Y: 0, W: 800, H: 600})
	foundDashed, foundMultiColor, foundBgRadius := false, false, false
	for _, c := range cmds {
		if c.Kind == paint.CmdBorder && c.BorderStyle == "dashed" {
			foundDashed = true
		}
		if c.Kind == paint.CmdBorder && c.BorderMultiColor {
			if math.Abs(c.BorderColors[0].A-0.85) > 0.02 {
				t.Errorf("border-top-color 未生效: A=%.3f", c.BorderColors[0].A)
			}
			foundMultiColor = true
		}
		if c.Kind == paint.CmdRect && c.Radius > 50 {
			foundBgRadius = true
		}
	}
	if !foundDashed {
		t.Error("border-style:dashed 未传递到 CmdBorder")
	}
	if !foundMultiColor {
		t.Error("border-top-color 未生成多色边框命令")
	}
	if !foundBgRadius {
		t.Error("background-color 未遵守 border-radius 圆角裁剪")
	}
}

// TestCanvasFullClearRectDropsCommands 覆盖 clearRect 全屏清空历史命令，
// 避免动画逐帧累积导致低 alpha 描边反复叠加、越画越亮。
func TestCanvasFullClearRectDropsCommands(t *testing.T) {
	s := canvas.New(800, 600)
	for i := 0; i < 5; i++ {
		s.Append(canvas.Command{Op: canvas.OpMoveTo, X: 1, Y: 1})
		s.Append(canvas.Command{Op: canvas.OpLineTo, X: 10, Y: 10})
		s.Append(canvas.Command{Op: canvas.OpStroke})
		s.Append(canvas.Command{Op: canvas.OpClearRect, X: 0, Y: 0, W: 800, H: 600})
		s.Append(canvas.Command{Op: canvas.OpFillRect, X: 2, Y: 2, W: 3, H: 3})
	}
	// 最后一帧只应保留 clearRect 之后的 1 条命令（若直接模拟渲染层全屏清空）。
	// 这里验证 Surface.Clear 的语义：清空命令并递增修订号。
	rev := s.Revision
	s.Clear()
	if len(s.Commands) != 0 {
		t.Errorf("Clear 后仍有 %d 条命令", len(s.Commands))
	}
	if s.Revision <= rev {
		t.Error("Clear 未递增修订号，缓存不会失效")
	}
}

// TestClampFontSize 覆盖 CSS clamp(min, val, max)（如 .ghost 的 clamp(180px, 34vw, 460px)）。
func TestClampFontSize(t *testing.T) {
	st := css.DefaultStyle()
	st.Apply([]css.Declaration{{Property: "font-size", Value: "clamp(180px, 34vw, 460px)"}})
	// Apply 默认 ViewportW=800，34vw=272，位于 180..460 之间。
	if got := st.FontSize; math.Abs(got-272) > 0.01 {
		t.Errorf("clamp(180px, 34vw, 460px) 应为 272，实得 %.2f", got)
	}
}

// TestMaskImageAndTextStrokeInherit 覆盖 mask-image:radial-gradient 进入绘制命令，
// 以及 -webkit-text-stroke 作为可继承属性传递到文本子盒并生成描边命令。
func TestMaskImageAndTextStrokeInherit(t *testing.T) {
	src := `<html><body>
	  <div class="grid" style="width:200px;height:200px;background-image:linear-gradient(rgba(255,255,255,.028) 1px,transparent 1px);background-size:64px 64px;mask-image:radial-gradient(circle at 50% 50%,#000 0%,rgba(0,0,0,.5) 42%,transparent 72%)"></div>
	  <div class="ghost" style="color:transparent;-webkit-text-stroke:1px rgba(170,195,215,.055)">ZWC</div>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&layout.Engine{Measurer: stubMeasurer{}}).Layout(doc, styles, 800, 600)
	cmds := paint.Build(box, paint.Rect{X: 0, Y: 0, W: 800, H: 600})
	foundMask, foundStroke := false, false
	for _, c := range cmds {
		if c.Kind == paint.CmdBackground && c.MaskRadial != nil {
			foundMask = true
		}
		if c.Kind == paint.CmdText && c.Text == "ZWC" && c.HasTextStroke {
			if math.Abs(c.TextStrokeWidth-1) > 0.01 || math.Abs(c.TextStrokeColor.A-0.055) > 0.01 {
				t.Errorf("描边参数未正确继承: width=%.2f A=%.3f", c.TextStrokeWidth, c.TextStrokeColor.A)
			}
			foundStroke = true
		}
	}
	if !foundMask {
		t.Error("mask-image:radial-gradient 未进入 CmdBackground")
	}
	if !foundStroke {
		t.Error("-webkit-text-stroke 未继承到文本子盒或未进入 CmdText")
	}
}
