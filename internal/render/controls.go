package render

import (
	"strings"

	"github.com/gogpu/gg"
	"github.com/gogpu/gg/text"
	"gobrowser/internal/css"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

// chromeAccentColor 是 Chrome 109 未显式设置 accent-color 时的默认强调色
// （Windows 系统蓝 #0075FF，实测 rgb(0,117,255)），用于 checkbox/radio 勾选态。
var chromeAccentColor = css.Color{R: 0, G: 117.0 / 255, B: 1, A: 1}

// drawControl 绘制表单控件内部视觉（背景与边框由通用 CmdRect/CmdBorder 完成）。
func drawControl(cc *gg.Context, fonts *FontBook, cmd paint.Command) {
	r := cmd.Rect
	box := cmd.BorderRect
	if box.W <= 0 || box.H <= 0 {
		box = r
	}
	face := fonts.FaceStyledFamily(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono, cmd.FontFamily)
	accent := chromeAccentColor
	if cmd.HasAccent {
		accent = cmd.AccentColor
	}
	switch cmd.Control {
	case layout.ControlCheckbox:
		if cmd.Checked {
			// Chrome 勾选态：整框强调色填充 + 白色对勾（圆角约 2px）。
			cc.SetRGBA(accent.R, accent.G, accent.B, accent.A)
			cc.DrawRoundedRectangle(box.X, box.Y, box.W, box.H, 2)
			_ = cc.Fill()
			cc.SetRGBA(1, 1, 1, 1)
			cc.SetLineWidth(1.8)
			cc.SetLineCap(gg.LineCapRound)
			cc.SetLineJoin(gg.LineJoinRound)
			cc.DrawLine(box.X+box.W*0.22, box.Y+box.H*0.52, box.X+box.W*0.42, box.Y+box.H*0.76)
			_ = cc.Stroke()
			cc.DrawLine(box.X+box.W*0.42, box.Y+box.H*0.76, box.X+box.W*0.80, box.Y+box.H*0.24)
			_ = cc.Stroke()
			cc.SetLineCap(gg.LineCapButt)
			cc.SetLineJoin(gg.LineJoinMiter)
		}
	case layout.ControlRadio:
		cx, cy := box.X+box.W/2, box.Y+box.H/2
		rad := box.W / 2
		if cmd.Checked {
			// Chrome 单选选中：强调色圆环 + 白色环隙 + 强调色实心圆点。
			cc.SetRGBA(accent.R, accent.G, accent.B, accent.A)
			cc.DrawCircle(cx, cy, rad)
			_ = cc.Fill()
			cc.SetRGBA(1, 1, 1, 1)
			cc.DrawCircle(cx, cy, rad-1.5)
			_ = cc.Fill()
			cc.SetRGBA(accent.R, accent.G, accent.B, accent.A)
			cc.DrawCircle(cx, cy, rad*0.56)
			_ = cc.Fill()
		}
	case layout.ControlButton:
		w, h := text.Measure(cmd.Text, face)
		tx := box.X + (box.W-w)/2
		ty := r.Y + (r.H-h)/2 + h*0.85
		cc.SetRGBA(cmd.Color.R, cmd.Color.G, cmd.Color.B, cmd.Color.A)
		cc.SetFont(face)
		cc.DrawString(cmd.Text, tx, ty)
	case layout.ControlText, layout.ControlPassword, layout.ControlTextarea, layout.ControlSelect:
		cc.SetFont(face)
		textCol := cmd.Color
		if cmd.Placeholder {
			textCol = css.Color{R: 0.62, G: 0.65, B: 0.7, A: 1}
			if cmd.HasPlaceholderColor {
				textCol = cmd.PlaceholderColor
			}
		}
		cc.SetRGBA(textCol.R, textCol.G, textCol.B, textCol.A*cmd.Opacity)
		lines := strings.Split(cmd.Text, "\n")
		lineH := cmd.FontSize * 1.2
		if lineH <= 0 {
			lineH = 16
		}
		var lastW float64
		for i, line := range lines {
			ly := r.Y + lineH*0.85 + float64(i)*lineH
			w, _ := text.Measure(line, face)
			cc.DrawString(line, r.X, ly)
			if i == len(lines)-1 {
				lastW = w
			}
		}
		switch cmd.Control {
		case layout.ControlSelect:
			// Chrome 实心倒三角箭头，贴齐 border-box 右侧，居中于高度。
			ax := box.X + box.W - 13
			ay := box.Y + box.H/2 - 2.5
			cc.SetRGBA(0.13, 0.13, 0.13, 1)
			cc.MoveTo(ax, ay)
			cc.LineTo(ax+8, ay)
			cc.LineTo(ax+4, ay+5)
			cc.ClosePath()
			_ = cc.Fill()
		case layout.ControlTextarea:
			// Chrome textarea 右下角可拖拽缩放手柄（两条斜线）。
			cc.SetRGBA(0.4, 0.4, 0.4, 1)
			cc.SetLineWidth(1)
			ex, ey := box.X+box.W-1, box.Y+box.H-1
			cc.DrawLine(ex-9, ey, ex, ey-9)
			_ = cc.Stroke()
			cc.DrawLine(ex-5, ey, ex, ey-5)
			_ = cc.Stroke()
		case layout.ControlText, layout.ControlPassword:
			if cmd.Focused {
				cy := r.Y + lineH*0.85 + float64(len(lines)-1)*lineH
				cc.SetLineWidth(1)
				cc.DrawLine(r.X+lastW+1, cy-lineH*0.72, r.X+lastW+1, cy+2)
				_ = cc.Stroke()
			}
		}
	}

	if cmd.Focused && cmd.Control != layout.ControlCheckbox && cmd.Control != layout.ControlRadio {
		cc.SetRGBA(0.2, 0.52, 0.92, 0.65*cmd.Opacity)
		cc.SetLineWidth(1)
		cc.DrawRectangle(r.X-3, r.Y-3, r.W+6, r.H+6)
		_ = cc.Stroke()
	}
}

// drawSelectPopup 绘制 <select> 展开的选项列表。
func drawSelectPopup(cc *gg.Context, fonts *FontBook, cmd paint.Command) {
	r := cmd.Rect
	if r.W <= 0 || r.H <= 0 || len(cmd.SelectOptions) == 0 {
		return
	}
	itemH := cmd.SelectItemH
	if itemH <= 0 {
		itemH = 24
	}
	cc.SetRGBA(0, 0, 0, 0.12)
	cc.DrawRectangle(r.X+2, r.Y+2, r.W, r.H)
	_ = cc.Fill()
	cc.SetRGBA(1, 1, 1, 1)
	cc.DrawRectangle(r.X, r.Y, r.W, r.H)
	_ = cc.Fill()
	cc.SetRGBA(0.62, 0.66, 0.72, 1)
	cc.SetLineWidth(1)
	cc.DrawRectangle(r.X, r.Y, r.W, r.H)
	_ = cc.Stroke()
	face := fonts.FaceStyled(13, false, false, false)
	cc.SetFont(face)
	for i, label := range cmd.SelectOptions {
		y := r.Y + float64(i)*itemH
		if i+cmd.SelectScrollOffset == cmd.SelectSelected {
			cc.SetRGBA(0.18, 0.49, 0.91, 1)
			cc.DrawRectangle(r.X+1, y+1, r.W-2, itemH-2)
			_ = cc.Fill()
			cc.SetRGBA(1, 1, 1, 1)
		} else {
			cc.SetRGBA(0.12, 0.15, 0.2, 1)
		}
		cc.DrawString(label, r.X+8, y+itemH*0.72)
	}
	// 选项多于可见行数时绘制右侧滚动指示条。
	if cmd.SelectTotal > len(cmd.SelectOptions) && len(cmd.SelectOptions) > 0 {
		visible := len(cmd.SelectOptions)
		trackH := r.H - 4
		thumbH := trackH * float64(visible) / float64(cmd.SelectTotal)
		if thumbH < 12 {
			thumbH = 12
		}
		pos := float64(cmd.SelectScrollOffset) / float64(cmd.SelectTotal-visible) * (trackH - thumbH)
		cc.SetRGBA(0.55, 0.59, 0.65, 0.75)
		cc.DrawRectangle(r.X+r.W-5, r.Y+2+pos, 3, thumbH)
		_ = cc.Fill()
	}
}
