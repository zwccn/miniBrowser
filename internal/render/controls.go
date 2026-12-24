package render

import (
	"strings"

	"github.com/gogpu/gg"
	"github.com/gogpu/gg/text"
	"gobrowser/internal/css"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

// drawControl 绘制表单控件内部视觉（背景与边框由通用 CmdRect/CmdBorder 完成）。
func drawControl(cc *gg.Context, fonts *FontBook, cmd paint.Command) {
	r := cmd.Rect
	face := fonts.FaceStyledFamily(cmd.FontSize, cmd.Bold, cmd.Italic, cmd.Mono, cmd.FontFamily)
	accent := cmd.Color
	if cmd.HasAccent {
		accent = cmd.AccentColor
	}
	switch cmd.Control {
	case layout.ControlCheckbox:
		if cmd.Checked {
			if cmd.HasAccent {
				cc.SetRGBA(accent.R, accent.G, accent.B, accent.A)
				cc.DrawRectangle(r.X, r.Y, r.W, r.H)
				_ = cc.Fill()
				cc.SetRGBA(1, 1, 1, 1)
			} else {
				cc.SetRGBA(accent.R, accent.G, accent.B, accent.A)
			}
			cc.SetLineWidth(2)
			cc.DrawLine(r.X+2, r.Y+r.H*0.5, r.X+r.W*0.42, r.Y+r.H*0.82)
			_ = cc.Stroke()
			cc.DrawLine(r.X+r.W*0.42, r.Y+r.H*0.82, r.X+r.W-2, r.Y+r.H*0.18)
			_ = cc.Stroke()
		}
	case layout.ControlRadio:
		if cmd.Checked {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			rad := r.H*0.32
			if rad < 2 {
				rad = 2
			}
			cc.SetRGBA(accent.R, accent.G, accent.B, accent.A)
			cc.DrawCircle(cx, cy, rad)
			_ = cc.Fill()
		}
	case layout.ControlButton:
		w, h := text.Measure(cmd.Text, face)
		tx := r.X + (r.W-w)/2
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
			// 右侧下拉箭头
			ax, ay := r.X+r.W-10, r.Y+r.H/2-2
			cc.SetLineWidth(1.5)
			cc.DrawLine(ax, ay, ax+8, ay)
			cc.DrawLine(ax+8, ay, ax+4, ay+5)
			cc.DrawLine(ax+4, ay+5, ax, ay)
			_ = cc.Stroke()
		case layout.ControlText, layout.ControlPassword, layout.ControlTextarea:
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
