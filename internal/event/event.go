// Package event 实现 DOM 事件模型的最小子集（对齐 W3C UI Events Level 3）：
// 命中测试、冒泡分发、hover/active/focus 状态与 :hover/:active/:focus 伪类。
package event

import (
	"math"
	"sort"
	"sync"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

// Event 是分发给 DOM 监听器的事件对象。
type Event struct {
	Type          string
	Target        *dom.Node
	CurrentTarget *dom.Node
	ClientX       float64
	ClientY       float64
	Button        int
	Key           string
	Code          string
	Char          rune
	CtrlKey       bool
	ShiftKey      bool
	AltKey        bool
	MetaKey       bool
	Bubbles       bool
	Cancelable    bool

	prevented bool
	stopped   bool
}

// PreventDefault 标记事件的默认行为被取消。
func (ev *Event) PreventDefault() { ev.prevented = true }

// StopPropagation 阻止事件继续沿祖先链冒泡。
func (ev *Event) StopPropagation() { ev.stopped = true }

// DefaultPrevented 返回是否调用了 PreventDefault。
func (ev *Event) DefaultPrevented() bool { return ev.prevented }

// Listener 是 Go 侧事件监听器。
type Listener func(*Event)

type listenerKey struct {
	node *dom.Node
	typ  string
}

type listenerEntry struct {
	id uint64
	fn Listener
}

// Dispatcher 持有布局树、交互状态与监听器表，负责事件分发。
type Dispatcher struct {
	Doc  *dom.Document
	Root *layout.Box

	Hover  *dom.Node
	Active *dom.Node
	Focus  *dom.Node

	OnDefaultAction func(*Event) // 可选：表单控件默认行为钩子
	defaultValues   map[*dom.Node]string

	mu        sync.Mutex
	listeners map[listenerKey][]listenerEntry
	nextID    uint64

	pressTarget *dom.Node
	pressButton int
}

// NewDispatcher 创建事件分发器。
func NewDispatcher(doc *dom.Document) *Dispatcher {
	return &Dispatcher{
		Doc:           doc,
		listeners:     make(map[listenerKey][]listenerEntry),
		defaultValues: make(map[*dom.Node]string),
	}
}

// SetBoxTree 更新当前帧的布局树，供命中测试使用。
func (d *Dispatcher) SetBoxTree(b *layout.Box) {
	d.Root = b
}

// AddListener 注册监听器，返回可用于移除的 ID。
func (d *Dispatcher) AddListener(n *dom.Node, typ string, fn Listener) uint64 {
	if n == nil || typ == "" || fn == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.nextID++
	id := d.nextID
	k := listenerKey{node: n, typ: typ}
	d.listeners[k] = append(d.listeners[k], listenerEntry{id: id, fn: fn})
	return id
}

// RemoveListener 按 AddListener 返回的 ID 移除监听器。
func (d *Dispatcher) RemoveListener(n *dom.Node, typ string, id uint64) {
	if n == nil || id == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	k := listenerKey{node: n, typ: typ}
	entries := d.listeners[k]
	for i, e := range entries {
		if e.id == id {
			d.listeners[k] = append(entries[:i], entries[i+1:]...)
			if len(d.listeners[k]) == 0 {
				delete(d.listeners, k)
			}
			return
		}
	}
}

// HitTest 返回包含坐标 (x, y) 的最深可见元素节点。
func (d *Dispatcher) HitTest(x, y float64) *dom.Node {
	return hitTestBox(d.Root, x, y, nil)
}

func intersectRect(a, b *layout.Rect) *layout.Rect {
	if a == nil {
		if b == nil {
			return nil
		}
		cp := *b
		return &cp
	}
	if b == nil {
		cp := *a
		return &cp
	}
	x := math.Max(a.X, b.X)
	y := math.Max(a.Y, b.Y)
	r := math.Min(a.X+a.W, b.X+b.W)
	bottom := math.Min(a.Y+a.H, b.Y+b.H)
	if r < x || bottom < y {
		return &layout.Rect{X: x, Y: y, W: 0, H: 0}
	}
	return &layout.Rect{X: x, Y: y, W: r - x, H: bottom - y}
}

func hitTestBox(b *layout.Box, x, y float64, clip *layout.Rect) *dom.Node {
	if b == nil {
		return nil
	}
	if b.Style.Visibility == "hidden" {
		return nil
	}
	// 命中范围扩展到 padding + border，与表单控件可点击区域一致。
	pad := b.Style.Padding.Resolve(css.ResolveCtx{FontSize: b.Style.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600})
	bw := b.BorderWidth
	r := layout.Rect{
		X: b.Rect.X - pad.Left - bw,
		Y: b.Rect.Y - pad.Top - bw,
		W: b.Rect.W + pad.Left + pad.Right + 2*bw,
		H: b.Rect.H + pad.Top + pad.Bottom + 2*bw,
	}
	if x < r.X || x > r.X+r.W || y < r.Y || y > r.Y+r.H {
		return nil
	}
	childClip := intersectRect(clip, b.Clip)
	if childClip != nil && (x < childClip.X || x > childClip.X+childClip.W ||
		y < childClip.Y || y > childClip.Y+childClip.H) {
		return nil
	}
	cx, cy := x+b.ScrollX, y+b.ScrollY
	var moved *layout.Rect
	if childClip != nil {
		mc := *childClip
		mc.X += b.ScrollX
		mc.Y += b.ScrollY
		moved = &mc
	}
	// 与绘制顺序一致：z-index 高者优先，同层级后绘制者（文档序大）优先。
	children := append([]*layout.Box(nil), b.Children...)
	sort.SliceStable(children, func(i, j int) bool {
		if children[i].StackZ != children[j].StackZ {
			return children[i].StackZ > children[j].StackZ
		}
		return children[i].PaintOrder > children[j].PaintOrder
	})
	for _, c := range children {
		if n := hitTestBox(c, cx, cy, moved); n != nil {
			return n
		}
	}
	if b.Node != nil && b.Node.Type == dom.ElementNode {
		return b.Node
	}
	if b.Parent != nil && b.Parent.Node != nil && b.Parent.Node.Type == dom.ElementNode {
		return b.Parent.Node
	}
	return nil
}

// Dispatch 沿 DOM 祖先链按冒泡顺序调用监听器。
func (d *Dispatcher) Dispatch(ev *Event) {
	if ev == nil || ev.Target == nil {
		return
	}
	if ev.Type == "" {
		return
	}
	ev.Bubbles = true
	for n := ev.Target; n != nil; n = n.Parent {
		ev.CurrentTarget = n
		d.mu.Lock()
		entries := append([]listenerEntry(nil), d.listeners[listenerKey{node: n, typ: ev.Type}]...)
		d.mu.Unlock()
		for _, entry := range entries {
			entry.fn(ev)
			if ev.stopped {
				return
			}
		}
	}
}

func (d *Dispatcher) setAttrState(n *dom.Node, attr string, on bool) bool {
	if n == nil || n.Type != dom.ElementNode || d.Doc == nil {
		return false
	}
	_, has := n.Attr[attr]
	if on && !has {
		d.Doc.SetAttribute(n, attr, "")
		return true
	}
	if !on && has {
		d.Doc.RemoveAttribute(n, attr)
		return true
	}
	return false
}

// SetHover 更新 hover 状态并派发 mouseover/mouseout、mouseenter/mouseleave。
func (d *Dispatcher) SetHover(n *dom.Node, x, y float64) bool {
	if n == d.Hover {
		return false
	}
	old, next := d.Hover, n
	d.Hover = next
	changed := d.setAttrState(old, css.HoverAttr, false)
	if d.setAttrState(next, css.HoverAttr, true) {
		changed = true
	}
	if old != nil {
		d.Dispatch(&Event{Type: "mouseout", Target: old, ClientX: x, ClientY: y})
	}
	if next != nil {
		d.Dispatch(&Event{Type: "mouseover", Target: next, ClientX: x, ClientY: y})
	}
	return changed
}

// SetActive 更新 active 伪类状态。
func (d *Dispatcher) SetActive(n *dom.Node) bool {
	if n == d.Active {
		return false
	}
	old, next := d.Active, n
	d.Active = next
	changed := d.setAttrState(old, css.ActiveAttr, false)
	if d.setAttrState(next, css.ActiveAttr, true) {
		changed = true
	}
	return changed
}

// SetFocus 更新 focus 状态并派发 blur/focus 事件。
func (d *Dispatcher) SetFocus(n *dom.Node) bool {
	if n == d.Focus {
		return false
	}
	old, next := d.Focus, n
	d.Focus = next
	changed := d.setAttrState(old, css.FocusAttr, false)
	if d.setAttrState(next, css.FocusAttr, true) {
		changed = true
	}
	if old != nil {
		d.Dispatch(&Event{Type: "blur", Target: old})
	}
	if next != nil {
		d.Dispatch(&Event{Type: "focus", Target: next})
	}
	return changed
}

// HandlePointerMove 处理鼠标移动，更新 hover 并派发 mousemove。
func (d *Dispatcher) HandlePointerMove(x, y float64) bool {
	target := d.HitTest(x, y)
	changed := d.SetHover(target, x, y)
	if target != nil {
		d.Dispatch(&Event{Type: "mousemove", Target: target, ClientX: x, ClientY: y})
	}
	return changed
}

// HandlePointerDown 处理按下，更新 active/focus 并派发 mousedown。
func (d *Dispatcher) HandlePointerDown(x, y float64, button int, mods Modifiers) bool {
	target := d.HitTest(x, y)
	d.SetHover(target, x, y)
	d.pressTarget = target
	d.pressButton = button
	if target != nil {
		if focusable(target) {
			d.SetFocus(target)
		} else {
			d.SetFocus(nil)
		}
	}
	changed := d.SetActive(target)
	if target != nil {
		d.Dispatch(&Event{
			Type: "mousedown", Target: target, ClientX: x, ClientY: y,
			Button: button, CtrlKey: mods.Ctrl, ShiftKey: mods.Shift,
			AltKey: mods.Alt, MetaKey: mods.Meta,
		})
	}
	return changed
}

// HandlePointerUp 处理抬起，清除 active 并在同节点按下时派发 mouseup/click。
func (d *Dispatcher) HandlePointerUp(x, y float64, button int, mods Modifiers) bool {
	target := d.HitTest(x, y)
	changed := d.SetActive(nil)
	if target != nil {
		d.Dispatch(&Event{
			Type: "mouseup", Target: target, ClientX: x, ClientY: y,
			Button: button, CtrlKey: mods.Ctrl, ShiftKey: mods.Shift,
			AltKey: mods.Alt, MetaKey: mods.Meta,
		})
	}
	if d.pressTarget != nil && d.pressTarget == target && d.pressButton == button {
		ev := &Event{
			Type: "click", Target: target, ClientX: x, ClientY: y,
			Button: button, Cancelable: true,
			CtrlKey: mods.Ctrl, ShiftKey: mods.Shift,
			AltKey: mods.Alt, MetaKey: mods.Meta,
		}
		d.Dispatch(ev)
		if !ev.DefaultPrevented() && d.OnDefaultAction != nil {
			d.OnDefaultAction(ev)
		}
	}
	d.pressTarget = nil
	return changed
}

// HandleKeyDown 处理按键按下（目标为当前焦点节点，无焦点时为 body）。
func (d *Dispatcher) HandleKeyDown(key, code string, mods Modifiers) {
	target := d.Focus
	if target == nil && d.Doc != nil {
		target = d.Doc.Body()
	}
	if target == nil {
		return
	}
	down := &Event{
		Type: "keydown", Target: target, Key: key, Code: code, Cancelable: true,
		CtrlKey: mods.Ctrl, ShiftKey: mods.Shift, AltKey: mods.Alt, MetaKey: mods.Meta,
	}
	d.Dispatch(down)
	if !down.DefaultPrevented() && (key == "Backspace" || key == "Delete" || key == "Enter") && d.OnDefaultAction != nil {
		d.OnDefaultAction(&Event{Type: "default-edit", Target: target, Key: key})
		d.Dispatch(&Event{Type: "input", Target: target, Key: key})
	}
}

// HandleKeyUp 处理按键抬起。
func (d *Dispatcher) HandleKeyUp(key, code string, mods Modifiers) {
	target := d.Focus
	if target == nil && d.Doc != nil {
		target = d.Doc.Body()
	}
	if target == nil {
		return
	}
	d.Dispatch(&Event{
		Type: "keyup", Target: target, Key: key, Code: code,
		CtrlKey: mods.Ctrl, ShiftKey: mods.Shift, AltKey: mods.Alt, MetaKey: mods.Meta,
	})
}

// HandleChar 处理已提交的文本字符（输入法提交后的最终字符）。
func (d *Dispatcher) HandleChar(ch rune) bool {
	target := d.Focus
	if target == nil {
		return false
	}
	ev := &Event{Type: "keypress", Target: target, Char: ch, Cancelable: true}
	d.Dispatch(ev)
	if ev.DefaultPrevented() {
		return false
	}
	if d.OnDefaultAction != nil {
		d.OnDefaultAction(&Event{Type: "default-edit", Target: target, Char: ch})
	}
	d.Dispatch(&Event{Type: "input", Target: target, Char: ch})
	return true
}

// Modifiers 是跨平台的修饰键状态。
type Modifiers struct {
	Ctrl, Shift, Alt, Meta bool
}

func focusable(n *dom.Node) bool {
	if n == nil || n.Type != dom.ElementNode {
		return false
	}
	switch n.Tag {
	case "input", "button", "textarea", "select", "a":
		return true
	}
	return n.AttrValue("tabindex") != ""
}
