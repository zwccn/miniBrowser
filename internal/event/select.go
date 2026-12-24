package event

import (
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

// SelectPopup 是展开中的 <select> 下拉弹层几何与选项内容。
type SelectPopup struct {
	Rect         layout.Rect
	Options      []string // 当前可见窗口内的选项文本
	Selected     int      // 全局选项索引
	ItemH        float64
	ScrollOffset int // 可见窗口起始索引
	Total        int // 全部选项数
}

// ToggleSelect 展开或收起 <select> 下拉菜单。
func (d *Dispatcher) ToggleSelect(n *dom.Node) {
	if d == nil || n == nil || n.Tag != "select" {
		return
	}
	if d.OpenSelect == n {
		d.CloseSelect()
		return
	}
	d.OpenSelect = n
	d.SelectScroll = 0
	if d.Doc != nil {
		d.Doc.MarkDirty()
	}
}

// CloseSelect 收起下拉菜单。
func (d *Dispatcher) CloseSelect() {
	if d.OpenSelect != nil {
		d.OpenSelect = nil
		d.SelectScroll = 0
		if d.Doc != nil {
			d.Doc.MarkDirty()
		}
	}
}

// SelectPopup 返回当前展开的下拉弹层；未展开或选项为空时返回 false。
func (d *Dispatcher) SelectPopup() (SelectPopup, bool) {
	if d == nil || d.OpenSelect == nil || d.OpenSelect.Tag != "select" {
		return SelectPopup{}, false
	}
	sel := d.OpenSelect
	var texts []string
	selected := 0
	idx := 0
	for _, c := range sel.Children {
		if c.Type != dom.ElementNode || c.Tag != "option" {
			continue
		}
		texts = append(texts, c.TextContent())
		if _, ok := c.Attr["selected"]; ok {
			selected = idx
		}
		idx++
	}
	if len(texts) == 0 {
		return SelectPopup{}, false
	}
	b := d.boxByNode[sel]
	if b == nil {
		return SelectPopup{}, false
	}
	itemH := 24.0
	maxItems := 8
	total := len(texts)
	visible := total
	if visible > maxItems {
		visible = maxItems
	}
	// 视口高度不足时收缩可见行数，保证弹层完整可见。
	if d.Viewport != nil {
		room := int(d.Viewport.H / itemH)
		if room < 1 {
			room = 1
		}
		if visible > room {
			visible = room
		}
	}
	offset := d.SelectScroll
	maxOffset := total - visible
	if maxOffset < 0 {
		maxOffset = 0
	}
	if offset < 0 {
		offset = 0
	}
	if offset > maxOffset {
		offset = maxOffset
	}
	d.SelectScroll = offset
	w := b.Rect.W
	if w < 120 {
		w = 120
	}
	x, y := boxViewportPos(d, b)
	popY := y + b.Rect.H
	if d.Viewport != nil && popY+float64(visible)*itemH > d.Viewport.Y+d.Viewport.H {
		popY = y - float64(visible)*itemH
	}
	if popY < 0 {
		popY = 0
	}
	return SelectPopup{
		Rect:         layout.Rect{X: x, Y: popY, W: w, H: float64(visible) * itemH},
		Options:      texts[offset : offset+visible],
		Selected:     selected,
		ItemH:        itemH,
		ScrollOffset: offset,
		Total:        total,
	}, true
}

// HandleSelectPopupWheel 在展开的下拉弹层内滚动选项列表，返回是否消费事件。
func (d *Dispatcher) HandleSelectPopupWheel(x, y, delta float64) bool {
	pop, ok := d.SelectPopup()
	if !ok || pop.Total <= len(pop.Options) {
		return false
	}
	r := pop.Rect
	if x < r.X || x > r.X+r.W || y < r.Y || y > r.Y+r.H {
		return false
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	next := pop.ScrollOffset + step
	if next < 0 {
		next = 0
	}
	if max := pop.Total - len(pop.Options); next > max {
		next = max
	}
	if next != d.SelectScroll {
		d.SelectScroll = next
		if d.Doc != nil {
			d.Doc.MarkDirty()
		}
	}
	return true
}

// HandleSelectPopupDown 优先处理下拉弹层上的按下事件。
// 命中选项时更新选中状态并消费事件；未命中时收起弹层并返回 false 让事件继续分发。
func (d *Dispatcher) HandleSelectPopupDown(x, y float64) bool {
	pop, ok := d.SelectPopup()
	if !ok {
		return false
	}
	r := pop.Rect
	if x < r.X || x > r.X+r.W || y < r.Y || y > r.Y+r.H {
		d.CloseSelect()
		return false
	}
	idx := pop.ScrollOffset + int((y - r.Y)/pop.ItemH)
	if idx < 0 || idx >= pop.Total {
		d.CloseSelect()
		return true
	}
	sel := d.OpenSelect
	i := 0
	for _, c := range sel.Children {
		if c.Type != dom.ElementNode || c.Tag != "option" {
			continue
		}
		if i == idx {
			d.Doc.SetAttribute(c, "selected", "")
		} else {
			d.Doc.RemoveAttribute(c, "selected")
		}
		i++
	}
	d.CloseSelect()
	d.Dispatch(&Event{Type: "change", Target: sel})
	d.SyncValidity()
	return true
}

func boxViewportPos(d *Dispatcher, b *layout.Box) (float64, float64) {
	x, y := b.Rect.X, b.Rect.Y
	for p := b.Parent; p != nil; p = p.Parent {
		if p.Style.Position == "fixed" {
			continue
		}
		x -= p.ScrollX
		y -= p.ScrollY
	}
	return x, y
}
