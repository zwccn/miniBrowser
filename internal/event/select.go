package event

import (
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

// SelectPopup 是展开中的 <select> 下拉弹层几何与选项内容。
type SelectPopup struct {
	Rect     layout.Rect
	Options  []string
	Selected int
	ItemH    float64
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
	if d.Doc != nil {
		d.Doc.MarkDirty()
	}
}

// CloseSelect 收起下拉菜单。
func (d *Dispatcher) CloseSelect() {
	if d.OpenSelect != nil {
		d.OpenSelect = nil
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
	visible := len(texts)
	if visible > maxItems {
		visible = maxItems
	}
	w := b.Rect.W
	if w < 120 {
		w = 120
	}
	x, y := boxViewportPos(d, b)
	popY := y + b.Rect.H
	if d.Viewport != nil && popY+float64(visible)*itemH > d.Viewport.Y+d.Viewport.H {
		popY = y - float64(visible)*itemH
	}
	return SelectPopup{
		Rect:     layout.Rect{X: x, Y: popY, W: w, H: float64(visible) * itemH},
		Options:  texts,
		Selected: selected,
		ItemH:    itemH,
	}, true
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
	idx := int((y - r.Y) / pop.ItemH)
	if idx < 0 || idx >= len(pop.Options) {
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
