// Package paint 把布局树转换为与具体图形库无关的绘制指令列表。
package paint

import (
	"gobrowser/internal/css"
	"gobrowser/internal/layout"
)

// Rect 与绘制相关的矩形。
type Rect struct{ X, Y, W, H float64 }

// CommandKind 区分绘制指令类型。
type CommandKind uint8

const (
	CmdRect CommandKind = iota
	CmdText
)

// Command 是一条绘制指令。
type Command struct {
	Kind     CommandKind
	Rect     Rect
	Text     string
	Color    css.Color
	FontSize float64
	Bold     bool
}

// Build 遍历布局树，生成绘制指令。
// 背景先于文本，父先于子，保证绘制顺序正确。
func Build(root *layout.Box) []Command {
	var cmds []Command
	if root == nil {
		return cmds
	}
	visit(root, &cmds)
	return cmds
}

func visit(b *layout.Box, cmds *[]Command) {
	// 背景色（含 padding 区）
	if b.Style.BackgroundColor.A > 0 {
		*cmds = append(*cmds, Command{
			Kind: CmdRect,
			Rect: Rect{
				X: b.Rect.X - b.Style.Padding.Left,
				Y: b.Rect.Y - b.Style.Padding.Top,
				W: b.Rect.W + b.Style.Padding.Left + b.Style.Padding.Right,
				H: b.Rect.H + b.Style.Padding.Top + b.Style.Padding.Bottom,
			},
			Color: b.Style.BackgroundColor,
		})
	}
	// 文本节点：y 为基线上方偏移，采用 top-left 近似
	if b.Text != "" && b.Style.Color.A > 0 {
		*cmds = append(*cmds, Command{
			Kind:     CmdText,
			Rect:     Rect{X: b.Rect.X, Y: b.Rect.Y, W: b.Rect.W, H: b.Rect.H},
			Text:     b.Text,
			Color:    b.Style.Color,
			FontSize: b.Style.FontSize,
			Bold:     b.Style.FontWeight >= 600,
		})
	}
	for _, c := range b.Children {
		visit(c, cmds)
	}
}
