package browser

import (
	"strings"

	"gobrowser/internal/css"
	"gobrowser/internal/event"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

// DefaultBarHeight 是窗口模式地址栏高度（逻辑像素）。
const DefaultBarHeight = 44

// Bar 表示窗口顶部的地址栏与导航控件。
type Bar struct {
	Height int

	Text       string
	Focused    bool
	Selected   bool // 地址栏文本全部选中：下一个输入字符/粘贴将替换整段
	Caret      int  // rune 索引
	HScroll    float64
	Status     string // 非空时以红色提示（如加载失败）
	StatusErr  bool
	CanBack    bool
	CanForward bool

	OnSubmit  func(ref string)
	OnBack    func()
	OnForward func()
	OnReload  func()
	OnFocus   func()

	current string
}

// NewBar 创建默认地址栏。
func NewBar() *Bar {
	return &Bar{Height: DefaultBarHeight}
}

// SetAddress 同步地址栏显示到当前页面引用，并重置编辑状态。
func (b *Bar) SetAddress(ref string) {
	if ref == "" {
		ref = "about:blank"
	}
	b.current = ref
	b.Text = ref
	b.Selected = false
	b.Caret = len([]rune(ref))
	b.HScroll = 0
	b.Status = ""
	b.StatusErr = false
}

// SetStatus 显示一条临时状态或错误信息。
func (b *Bar) SetStatus(msg string, isError bool) {
	b.Status = msg
	b.StatusErr = isError
}

// Focus 聚焦地址栏并全选文本，便于直接输入新地址。
func (b *Bar) Focus() {
	b.Focused = true
	b.Status = ""
	b.HScroll = 0
	b.SelectAll()
	if b.OnFocus != nil {
		b.OnFocus()
	}
}

// SelectAll 选中整个地址。
func (b *Bar) SelectAll() {
	b.Selected = true
	b.Caret = len([]rune(b.Text))
	b.HScroll = 0
}

// Blur 取消聚焦并恢复当前地址。
func (b *Bar) Blur() {
	b.Focused = false
	b.Selected = false
	b.SetAddress(b.current)
}

type barLayout struct {
	back, forward, reload, goBtn, input paint.Rect
}

func (b *Bar) layout(w, h int) barLayout {
	bh := float64(b.Height)
	if bh <= 0 {
		bh = DefaultBarHeight
	}
	btnH := 28.0
	if btnH > bh-8 {
		btnH = bh - 8
	}
	y := (bh - btnH) / 2
	btnW := 30.0
	gap := 4.0
	x := 8.0
	back := paint.Rect{X: x, Y: y, W: btnW, H: btnH}
	x += btnW + gap
	forward := paint.Rect{X: x, Y: y, W: btnW, H: btnH}
	x += btnW + gap
	reload := paint.Rect{X: x, Y: y, W: btnW, H: btnH}
	x += btnW + 8

	goW := 46.0
	goBtn := paint.Rect{X: float64(w) - 8 - goW, Y: y, W: goW, H: btnH}
	input := paint.Rect{X: x, Y: y, W: goBtn.X - x - 8, H: btnH}
	if input.W < 60 {
		input.W = 60
	}
	return barLayout{back: back, forward: forward, reload: reload, goBtn: goBtn, input: input}
}

func rgb(hex string) css.Color {
	c, _ := css.ParseColor(hex)
	return c
}

func rectCmd(r paint.Rect, hex string) paint.Command {
	return paint.Command{Kind: paint.CmdRect, Rect: r, Color: rgb(hex)}
}

func roundedRectCmd(r paint.Rect, radius float64, hex string) paint.Command {
	c := rectCmd(r, hex)
	c.Radius = radius
	return c
}

func textCmd(r paint.Rect, s, hex string, size float64, bold bool) paint.Command {
	return paint.Command{
		Kind: paint.CmdText, Rect: r, Text: s, Color: rgb(hex),
		FontSize: size, Bold: bold,
	}
}

func centerText(r paint.Rect, s, hex string, size float64, bold bool) paint.Command {
	// 用近似字符宽度居中（ASCII 按钮文本），避免依赖字体度量实例。
	w := float64(len([]rune(s))) * size * 0.58
	return textCmd(paint.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-size)/2 - 1, W: r.W, H: r.H}, s, hex, size, bold)
}

func buttonCmds(r paint.Rect, label, bgHex, fgHex string, bold bool) []paint.Command {
	return []paint.Command{
		roundedRectCmd(r, 5, bgHex),
		{Kind: paint.CmdBorder, Rect: r, Color: rgb("#cbd3df"), LineWidth: 1, Radius: 5},
		centerText(r, label, fgHex, 13, bold),
	}
}

// Commands 返回地址栏的绘制指令，直接追加在页面指令之后以保证始终位于最上层。
func (b *Bar) Commands(w, h int, fonts *render.FontBook) []paint.Command {
	if w <= 0 || h <= 0 {
		return nil
	}
	bh := float64(b.Height)
	if bh <= 0 {
		bh = DefaultBarHeight
	}
	L := b.layout(w, h)
	var cmds []paint.Command
	cmds = append(cmds, rectCmd(paint.Rect{X: 0, Y: 0, W: float64(w), H: bh}, "#eef1f5"))
	cmds = append(cmds, rectCmd(paint.Rect{X: 0, Y: bh - 1, W: float64(w), H: 1}, "#cbd3df"))

	cmds = append(cmds, buttonCmds(L.back, "<", "#ffffff", boolColor(b.CanBack, "#2c3848", "#aeb7c4"), false)...)
	cmds = append(cmds, buttonCmds(L.forward, ">", "#ffffff", boolColor(b.CanForward, "#2c3848", "#aeb7c4"), false)...)
	cmds = append(cmds, buttonCmds(L.reload, "R", "#ffffff", "#2c3848", false)...)

	borderColor := "#cbd3df"
	if b.Focused {
		borderColor = "#2b7de9"
	}
	cmds = append(cmds, roundedRectCmd(L.input, 6, "#ffffff"))
	cmds = append(cmds, paint.Command{Kind: paint.CmdBorder, Rect: L.input, Color: rgb(borderColor), LineWidth: 1.2, Radius: 6})
	cmds = append(cmds, buttonCmds(L.goBtn, "Go", "#2b7de9", "#ffffff", true)...)

	clip := paint.Rect{X: L.input.X + 3, Y: L.input.Y + 2, W: L.input.W - 6, H: L.input.H - 4}
	textX := L.input.X + 10
	textY := L.input.Y + (L.input.H-14)/2 - 1
	if b.Status != "" {
		col := "#5b6675"
		if b.StatusErr {
			col = "#d93025"
		}
		cmds = append(cmds, paint.Command{
			Kind: paint.CmdText, Rect: paint.Rect{X: textX, Y: textY, W: L.input.W - 20, H: 16},
			Text: b.Status, Color: rgb(col), FontSize: 12, Clip: &clip,
		})
	} else if b.Text == "" {
		cmds = append(cmds, paint.Command{
			Kind: paint.CmdText, Rect: paint.Rect{X: textX, Y: textY, W: L.input.W - 20, H: 16},
			Text: "Enter http(s):// URL or local HTML file path", Color: rgb("#98a3b3"), FontSize: 12, Clip: &clip,
		})
	} else {
		runes := []rune(b.Text)
		avail := L.input.W - 20
		if b.Focused && !b.Selected {
			b.ensureCaretVisible(avail, fonts)
		}
		start := b.visibleStart(runes, avail, fonts)
		visible := visibleSlice(runes, start, avail, fonts)
		if b.Focused && b.Selected && visible != "" {
			selW := textWidth(visible, fonts)
			cmds = append(cmds, rectCmd(paint.Rect{X: textX - 2, Y: L.input.Y + 4, W: selW + 4, H: L.input.H - 8}, "#cfe4ff"))
		}
		cmds = append(cmds, paint.Command{
			Kind: paint.CmdText, Rect: paint.Rect{X: textX, Y: textY, W: avail, H: 16},
			Text: visible, Color: rgb("#1b2430"), FontSize: 13, Clip: &clip,
		})
		if b.Focused && !b.Selected {
			caretX := textWidth(string(runes[:min(b.Caret, len(runes))]), fonts) - b.HScroll
			prefixW := textWidth(string(runes[:start]), fonts)
			caretX -= prefixW
			if caretX < 0 {
				caretX = 0
			}
			if caretX > avail {
				caretX = avail
			}
			cmds = append(cmds, rectCmd(paint.Rect{X: textX + caretX, Y: L.input.Y + 7, W: 1.5, H: L.input.H - 14}, "#2b7de9"))
		}
	}
	return cmds
}

func boolColor(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

func (b *Bar) ensureCaretVisible(avail float64, fonts *render.FontBook) {
	runes := []rune(b.Text)
	if b.Caret < 0 {
		b.Caret = 0
	}
	if b.Caret > len(runes) {
		b.Caret = len(runes)
	}
	x := textWidth(string(runes[:b.Caret]), fonts)
	if x-b.HScroll > avail-6 {
		b.HScroll = x - avail + 14
	}
	if x-b.HScroll < 0 {
		b.HScroll = x
	}
}

func (b *Bar) visibleStart(runes []rune, avail float64, fonts *render.FontBook) int {
	start := 0
	acc := 0.0
	for start < len(runes) {
		w := textWidth(string(runes[start]), fonts)
		if acc+w >= b.HScroll {
			break
		}
		acc += w
		start++
	}
	return start
}

func visibleSlice(runes []rune, start int, avail float64, fonts *render.FontBook) string {
	end := start
	x := 0.0
	for end < len(runes) {
		w := textWidth(string(runes[end]), fonts)
		if x+w > avail && end > start {
			break
		}
		x += w
		end++
	}
	return string(runes[start:end])
}

func textWidth(s string, fonts *render.FontBook) float64 {
	if s == "" {
		return 0
	}
	if fonts == nil {
		return float64(len([]rune(s))) * 8
	}
	w, _ := fonts.MeasureText(s, 13, 400)
	return w
}

// HandlePointerDown 处理地址栏点击，返回 true 表示事件已被地址栏消费。
func (b *Bar) HandlePointerDown(x, y float64, winWidth int) bool {
	if y < 0 || y > float64(b.Height) {
		return false
	}
	L := b.layout(winWidth, b.Height)
	switch {
	case inRect(L.back, x, y):
		if b.CanBack && b.OnBack != nil {
			b.OnBack()
		}
		return true
	case inRect(L.forward, x, y):
		if b.CanForward && b.OnForward != nil {
			b.OnForward()
		}
		return true
	case inRect(L.reload, x, y):
		if b.OnReload != nil {
			b.OnReload()
		}
		return true
	case inRect(L.goBtn, x, y):
		b.submit()
		return true
	case inRect(L.input, x, y):
		if !b.Focused {
			b.Focus() // 首次聚焦：全选当前地址，直接输入即可替换
		} else {
			b.Selected = false
			b.Status = ""
			b.Caret = caretFromX(b.Text, x-L.input.X-10+b.HScroll, nil)
		}
		return true
	}
	return true
}

func caretFromX(text string, x float64, fonts *render.FontBook) int {
	runes := []rune(text)
	acc := 0.0
	for i, r := range runes {
		rw := textWidth(string(r), fonts)
		if acc+rw/2 > x {
			return i
		}
		acc += rw
	}
	return len(runes)
}

func inRect(r paint.Rect, x, y float64) bool {
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

// HandleKey 处理地址栏键盘操作，返回 true 表示已消费。
func (b *Bar) HandleKey(key, code string, mods event.Modifiers) bool {
	if !b.Focused {
		return false
	}
	switch key {
	case "Enter":
		b.submit()
		return true
	case "Escape":
		b.Blur()
		return true
	case "Backspace":
		if b.Selected {
			b.Text = ""
			b.Selected = false
			b.Caret = 0
			b.HScroll = 0
			b.Status = ""
			return true
		}
		if mods.Ctrl || mods.Meta {
			// 删除光标前的整个词（路径分隔前的内容）。
			runes := []rune(b.Text)
			end := b.Caret
			for b.Caret > 0 {
				b.Caret--
				if runes[b.Caret] == '/' || runes[b.Caret] == '\\' || runes[b.Caret] == ' ' {
					b.Caret++
					break
				}
			}
			b.Text = string(runes[:b.Caret]) + string(runes[end:])
			b.Status = ""
			return true
		}
		if b.Caret > 0 {
			runes := []rune(b.Text)
			b.Text = string(runes[:b.Caret-1]) + string(runes[b.Caret:])
			b.Caret--
			b.Status = ""
		}
		return true
	case "Delete":
		if b.Selected {
			b.Text = ""
			b.Selected = false
			b.Caret = 0
			b.HScroll = 0
			b.Status = ""
			return true
		}
		runes := []rune(b.Text)
		if b.Caret < len(runes) {
			b.Text = string(runes[:b.Caret]) + string(runes[b.Caret+1:])
			b.Status = ""
		}
		return true
	case "ArrowLeft":
		b.Selected = false
		if b.Caret > 0 {
			b.Caret--
		}
		return true
	case "ArrowRight":
		b.Selected = false
		if b.Caret < len([]rune(b.Text)) {
			b.Caret++
		}
		return true
	case "Home":
		b.Selected = false
		b.Caret = 0
		return true
	case "End":
		b.Selected = false
		b.Caret = len([]rune(b.Text))
		return true
	case "a":
		if mods.Ctrl || mods.Meta {
			b.SelectAll()
			return true
		}
	}
	return false
}

// HandleChar 处理提交的文本输入。
func (b *Bar) HandleChar(r rune) bool {
	if r < 32 {
		return false
	}
	return b.InsertText(string(r))
}

// InsertText 在光标处插入文本；若地址处于全选状态则替换整段。
func (b *Bar) InsertText(s string) bool {
	if !b.Focused || s == "" {
		return false
	}
	if b.Selected {
		b.Text = ""
		b.Selected = false
		b.Caret = 0
		b.HScroll = 0
	}
	runes := []rune(b.Text)
	ins := []rune(s)
	b.Text = string(runes[:b.Caret]) + string(ins) + string(runes[b.Caret:])
	b.Caret += len(ins)
	b.Status = ""
	return true
}

// Paste 插入剪贴板文本（换行与制表符折叠为空格）。
func (b *Bar) Paste(s string) bool {
	if !b.Focused {
		return false
	}
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ").Replace(s)
	return b.InsertText(s)
}

func (b *Bar) submit() {
	raw := strings.TrimSpace(b.Text)
	if raw == "" {
		b.SetStatus("请输入网址或本地文件路径", true)
		return
	}
	if b.OnSubmit != nil {
		b.OnSubmit(raw)
	}
	b.Focused = false
	b.Selected = false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
