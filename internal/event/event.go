// Package event 实现 DOM 事件模型的最小子集（对齐 W3C UI Events Level 3）：
// 命中测试、冒泡分发、hover/active/focus 状态与 :hover/:active/:focus 伪类。
package event

import (
	"math"
	"sort"
	"strings"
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
	DeltaX        float64 // wheel 事件的水平增量
	DeltaY        float64 // wheel 事件的垂直增量
	DeltaMode     int     // 0=像素, 1=行, 2=页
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
	id      uint64
	capture bool
	fn      Listener
}

// Dispatcher 持有布局树、交互状态与监听器表，负责事件分发。
type Dispatcher struct {
	Doc      *dom.Document
	Root     *layout.Box
	Viewport *layout.Rect // 视口矩形，供 fixed 元素裁剪与命中测试使用

	Hover  *dom.Node
	Active *dom.Node
	Focus  *dom.Node

	OnDefaultAction func(*Event)      // 可选：表单控件默认行为钩子
	OnLinkClick     func(href string) // 可选：<a href> 点击导航钩子
	OnScroll        func(*dom.Node)   // 可选：滚动发生时通知 JS 派发 scroll 事件
	OnInvalid       func(*dom.Node)   // 可选：表单校验失败时通知宿主
	OnSmoothScroll  func(*dom.Node, float64, float64) // 可选：scroll-behavior: smooth 的插值滚动钩子
	OpenSelect      *dom.Node         // 当前展开的 <select> 下拉菜单
	SelectScroll    int               // 下拉弹层当前滚动偏移（选项索引）
	defaultValues   map[*dom.Node]string
	customValidity  map[*dom.Node]string
	boxByNode       map[*dom.Node]*layout.Box

	mu        sync.Mutex
	listeners map[listenerKey][]listenerEntry
	nextID    uint64

	pressTarget *dom.Node
	pressButton int
	scrollDrag  *scrollbarDrag
}

// NewDispatcher 创建事件分发器。
func NewDispatcher(doc *dom.Document) *Dispatcher {
	return &Dispatcher{
		Doc:           doc,
		listeners:     make(map[listenerKey][]listenerEntry),
		defaultValues: make(map[*dom.Node]string),
		boxByNode:     make(map[*dom.Node]*layout.Box),
	}
}

// SetBoxTree 更新当前帧的布局树，供命中测试与滚动范围查询使用。
func (d *Dispatcher) SetBoxTree(b *layout.Box) {
	d.Root = b
	d.boxByNode = make(map[*dom.Node]*layout.Box)
	var index func(*layout.Box)
	index = func(x *layout.Box) {
		if x == nil {
			return
		}
		if x.Node != nil && x.Node.Type == dom.ElementNode {
			if _, ok := d.boxByNode[x.Node]; !ok {
				d.boxByNode[x.Node] = x
			}
		}
		for _, c := range x.Children {
			index(c)
		}
	}
	index(b)
}

// Metrics 是节点的布局盒度量（布局坐标，未减滚动偏移），供 JS 几何 API 使用。
type Metrics struct {
	Border             layout.Rect // border box 绝对坐标与尺寸
	Clip               layout.Rect // padding box（可视区）
	ScrollX, ScrollY   float64
	ContentW, ContentH float64
	ClientW, ClientH   float64
	Scrollable         bool
	Fixed              bool
}

// Metrics 返回节点对应的盒度量；节点不参与布局时返回 false。
func (d *Dispatcher) Metrics(n *dom.Node) (Metrics, bool) {
	b := d.boxByNode[n]
	if b == nil {
		return Metrics{}, false
	}
	m := Metrics{
		Border: layout.Rect{
			X: b.Rect.X - b.Padding.Left - b.BorderWidth,
			Y: b.Rect.Y - b.Padding.Top - b.BorderWidth,
			W: b.Rect.W + b.Padding.Left + b.Padding.Right + 2*b.BorderWidth,
			H: b.Rect.H + b.Padding.Top + b.Padding.Bottom + 2*b.BorderWidth,
		},
		ScrollX: b.ScrollX, ScrollY: b.ScrollY,
		ContentW: b.ContentW, ContentH: b.ContentH,
		ClientW: b.ClientW, ClientH: b.ClientH,
		Scrollable: b.Scrollable,
		Fixed:      b.Style.Position == "fixed",
	}
	if b.Clip != nil {
		m.Clip = *b.Clip
		m.ClientW, m.ClientH = b.Clip.W, b.Clip.H
	}
	return m, true
}

// AddListener 注册冒泡阶段监听器，返回可用于移除的 ID。
func (d *Dispatcher) AddListener(n *dom.Node, typ string, fn Listener) uint64 {
	return d.AddListenerEx(n, typ, false, fn)
}

// AddListenerEx 注册监听器，capture 为 true 时注册到捕获阶段。
func (d *Dispatcher) AddListenerEx(n *dom.Node, typ string, capture bool, fn Listener) uint64 {
	if n == nil || typ == "" || fn == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.nextID++
	id := d.nextID
	k := listenerKey{node: n, typ: typ}
	d.listeners[k] = append(d.listeners[k], listenerEntry{id: id, capture: capture, fn: fn})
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
	return hitTestBox(d.Root, x, y, nil, 0, 0, d.Viewport, true)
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

// inverseTransformRect 返回矩形经逆仿射矩阵变换后的轴对齐包围盒。
func inverseTransformRect(r *layout.Rect, inv css.Matrix2D) *layout.Rect {
	if r == nil {
		return nil
	}
	xs := [4]float64{r.X, r.X + r.W, r.X, r.X + r.W}
	ys := [4]float64{r.Y, r.Y, r.Y + r.H, r.Y + r.H}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for i := 0; i < 4; i++ {
		px, py := inv.Apply(xs[i], ys[i])
		if px < minX {
			minX = px
		}
		if px > maxX {
			maxX = px
		}
		if py < minY {
			minY = py
		}
		if py > maxY {
			maxY = py
		}
	}
	return &layout.Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

func hitTestBox(b *layout.Box, x, y float64, clip *layout.Rect, scrollX, scrollY float64, viewport *layout.Rect, isRoot bool) *dom.Node {
	if b == nil {
		return nil
	}
	if b.Style.Visibility == "hidden" || b.Style.Inert {
		return nil
	}
	// CSS transform：用绘制 CTM 的逆矩阵把命中坐标与裁剪区变换回未变换的布局坐标系，
	// 使旋转/缩放/位移后的元素及其后代命中与视觉一致（支持嵌套 transform）。
	bg := layout.Rect{
		X: b.Rect.X - b.Padding.Left - b.BorderWidth,
		Y: b.Rect.Y - b.Padding.Top - b.BorderWidth,
		W: b.Rect.W + b.Padding.Left + b.Padding.Right + 2*b.BorderWidth,
		H: b.Rect.H + b.Padding.Top + b.Padding.Bottom + 2*b.BorderWidth,
	}
	if b.CollapseMode {
		bg = b.CollapseRect
	}
	if m, ok := b.Style.TransformMatrix(bg.W, bg.H); ok {
		ox, oy := b.Style.TransformOrigin(bg.W, bg.H)
		if inv, ok := m.AroundOrigin(bg.X+ox, bg.Y+oy).Inverse(); ok {
			x, y = inv.Apply(x, y)
			if clip != nil {
				clip = inverseTransformRect(clip, inv)
			}
		}
	}
	// 命中范围扩展到 padding + border，与表单控件可点击区域一致。
	r := bg
	// 根盒高度按普通流内容计算；纯绝对定位页面下可能为 0，需覆盖整个视口才能命中后代。
	if isRoot && viewport != nil {
		x2 := math.Max(r.X+r.W, viewport.X+viewport.W)
		y2 := math.Max(r.Y+r.H, viewport.Y+viewport.H)
		r.X = math.Min(r.X, viewport.X)
		r.Y = math.Min(r.Y, viewport.Y)
		r.W = x2 - r.X
		r.H = y2 - r.Y
	}
	inside := !(x < r.X || x > r.X+r.W || y < r.Y || y > r.Y+r.H)
	if clip != nil && (x < clip.X || x > clip.X+clip.W || y < clip.Y || y > clip.Y+clip.H) {
		return nil
	}
	// 无 overflow 裁剪的盒允许绝对定位/transform 后代溢出盒外并被命中；
	// 坐标落在盒外时仅跳过该盒自身，仍继续遍历后代。
	if !inside && (b.Clip != nil || b.Style.Overflow == "hidden" ||
		b.Style.Overflow == "auto" || b.Style.Overflow == "scroll") {
		return nil
	}
	deltaX, deltaY := b.ScrollX, b.ScrollY
	nextClip := clip
	nextScrollX, nextScrollY := scrollX+b.ScrollX, scrollY+b.ScrollY
	if b.Style.Position == "fixed" {
		deltaX, deltaY = -scrollX, -scrollY
		nextScrollX, nextScrollY = 0, 0
		if viewport != nil {
			nextClip = &layout.Rect{X: viewport.X + scrollX, Y: viewport.Y + scrollY, W: viewport.W, H: viewport.H}
		}
	}
	if b.Clip != nil {
		nextClip = intersectRect(nextClip, b.Clip)
	}
	if nextClip != nil && (x < nextClip.X || x > nextClip.X+nextClip.W ||
		y < nextClip.Y || y > nextClip.Y+nextClip.H) {
		return nil
	}
	cx, cy := x+deltaX, y+deltaY
	var moved *layout.Rect
	if nextClip != nil {
		mc := *nextClip
		mc.X += deltaX
		mc.Y += deltaY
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
		if n := hitTestBox(c, cx, cy, moved, nextScrollX, nextScrollY, viewport, false); n != nil {
			return n
		}
	}
	if inside {
		if b.Node != nil && b.Node.Type == dom.ElementNode {
			return b.Node
		}
		if b.Parent != nil && b.Parent.Node != nil && b.Parent.Node.Type == dom.ElementNode {
			return b.Parent.Node
		}
	}
	return nil
}

// Dispatch 沿 DOM 祖先链按冒泡顺序调用监听器。
// DispatchEvent 派发事件并返回是否未被 preventDefault 取消。
func (d *Dispatcher) DispatchEvent(ev *Event) bool {
	d.Dispatch(ev)
	return ev == nil || !ev.DefaultPrevented()
}

func (d *Dispatcher) Dispatch(ev *Event) {
	if ev == nil || ev.Target == nil || ev.Type == "" {
		return
	}
	ev.Bubbles = true
	// 捕获阶段：从文档根向目标传播
	var chain []*dom.Node
	for n := ev.Target; n != nil; n = n.Parent {
		chain = append(chain, n)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		n := chain[i]
		ev.CurrentTarget = n
		d.mu.Lock()
		entries := append([]listenerEntry(nil), d.listeners[listenerKey{node: n, typ: ev.Type}]...)
		d.mu.Unlock()
		for _, entry := range entries {
			if !entry.capture {
				continue
			}
			entry.fn(ev)
			if ev.stopped {
				return
			}
		}
	}
	// 冒泡阶段：从目标向文档根传播
	for _, n := range chain {
		ev.CurrentTarget = n
		d.mu.Lock()
		entries := append([]listenerEntry(nil), d.listeners[listenerKey{node: n, typ: ev.Type}]...)
		d.mu.Unlock()
		for _, entry := range entries {
			if entry.capture {
				continue
			}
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
	if n != nil && d.isInert(n) {
		return false
	}
	old, next := d.Focus, n
	d.Focus = next
	changed := d.setAttrState(old, css.FocusAttr, false)
	if d.setAttrState(old, css.FocusVisibleAttr, false) {
		changed = true
	}
	if d.setAttrState(next, css.FocusAttr, true) {
		changed = true
	}
	if d.setAttrState(next, css.FocusVisibleAttr, true) {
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

// isInert 判断节点或其任一祖先是否处于 inert 状态。
func (d *Dispatcher) isInert(n *dom.Node) bool {
	for cur := n; cur != nil; cur = cur.Parent {
		if b := d.boxByNode[cur]; b != nil && b.Style.Inert {
			return true
		}
	}
	return false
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
// 返回 keydown 是否被 preventDefault。
func (d *Dispatcher) HandleKeyDown(key, code string, mods Modifiers) bool {
	target := d.Focus
	if target == nil && d.Doc != nil {
		target = d.Doc.Body()
	}
	if target == nil {
		return false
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
	return down.DefaultPrevented()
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

// ScrollRange 返回节点可滚动的最大水平/垂直偏移。
func (d *Dispatcher) ScrollRange(n *dom.Node) (maxX, maxY float64) {
	b := d.boxByNode[n]
	if b == nil || !b.Scrollable {
		return 0, 0
	}
	return math.Max(0, b.ContentW-b.ClientW), math.Max(0, b.ContentH-b.ClientH)
}

// NearestScrollable 返回从 n 向上最近的可滚动祖先（含文档根回退）。
func (d *Dispatcher) NearestScrollable(n *dom.Node) *dom.Node {
	if s := d.nextScrollable(n); s != nil {
		return s
	}
	if d.Doc != nil && d.Doc.Root != nil {
		if b := d.boxByNode[d.Doc.Root]; b != nil && b.Scrollable {
			return d.Doc.Root
		}
	}
	return nil
}

// nextScrollable 从 n 自身开始向上查找最近的可滚动容器。
func (d *Dispatcher) nextScrollable(n *dom.Node) *dom.Node {
	for cur := n; cur != nil; cur = cur.Parent {
		if b := d.boxByNode[cur]; b != nil && b.Scrollable {
			return cur
		}
	}
	return nil
}

// SetScroll 将节点滚动偏移钳制到内容范围内，发生变化时标脏并通知 OnScroll。
func (d *Dispatcher) SetScroll(n *dom.Node, x, y float64) bool {
	if n == nil || d.Doc == nil {
		return false
	}
	maxX, maxY := d.ScrollRange(n)
	if x < 0 {
		x = 0
	}
	if x > maxX {
		x = maxX
	}
	if y < 0 {
		y = 0
	}
	if y > maxY {
		y = maxY
	}
	x, y = d.applyScrollSnap(n, x, y, maxX, maxY)
	if x == n.ScrollX && y == n.ScrollY {
		return false
	}
	n.ScrollX, n.ScrollY = x, y
	if b := d.boxByNode[n]; b != nil {
		b.ScrollX, b.ScrollY = x, y
	}
	d.Doc.MarkDirty()
	if d.OnScroll != nil {
		d.OnScroll(n)
	}
	return true
}

// ScrollTo 按 scroll-behavior 执行程序化滚动（smooth 时交由 OnSmoothScroll 插值）。
func (d *Dispatcher) ScrollTo(n *dom.Node, x, y float64) bool {
	if n == nil {
		return false
	}
	maxX, maxY := d.ScrollRange(n)
	x = clampFloat(x, 0, maxX)
	y = clampFloat(y, 0, maxY)
	if b := d.boxByNode[n]; b != nil && b.Style.ScrollBehavior == "smooth" && d.OnSmoothScroll != nil {
		if x == n.ScrollX && y == n.ScrollY {
			return false
		}
		d.OnSmoothScroll(n, x, y)
		return true
	}
	return d.SetScroll(n, x, y)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// applyScrollSnap 按 CSS Scroll Snap 规范将滚动偏移吸附到最近的子元素吸附点。
func (d *Dispatcher) applyScrollSnap(n *dom.Node, x, y, maxX, maxY float64) (float64, float64) {
	b := d.boxByNode[n]
	if b == nil || b.Style.ScrollSnapType == "none" {
		return x, y
	}
	parts := strings.Fields(strings.ToLower(b.Style.ScrollSnapType))
	if len(parts) == 0 {
		return x, y
	}
	axis, strict := parts[0], "proximity"
	if len(parts) > 1 {
		strict = parts[1]
	}
	clientW, clientH := b.ClientW, b.ClientH
	if b.Clip != nil {
		clientW, clientH = b.Clip.W, b.Clip.H
	}
	threshX, threshY := math.Inf(1), math.Inf(1)
	if strict != "mandatory" {
		threshX, threshY = clientW*0.25, clientH*0.25
	}
	bestX, bestY := x, y
	distX, distY := threshX, threshY
	for _, child := range b.Children {
		align := child.Style.ScrollSnapAlign
		if align == "none" {
			continue
		}
		w := child.Rect.W + child.Padding.Left + child.Padding.Right + child.BorderWidth*2
		h := child.Rect.H + child.Padding.Top + child.Padding.Bottom + child.BorderWidth*2
		ox := child.Rect.X - b.Rect.X - child.Padding.Left - child.BorderWidth
		oy := child.Rect.Y - b.Rect.Y - child.Padding.Top - child.BorderWidth
		if axis == "x" || axis == "both" {
			var target float64
			switch align {
			case "start":
				target = ox - b.Style.ScrollPadding.Left
			case "center":
				target = ox + w/2 - clientW/2
			case "end":
				target = ox + w - clientW + b.Style.ScrollPadding.Right
			}
			target = clampFloat(target, 0, maxX)
			if diff := math.Abs(target - x); diff < distX {
				distX, bestX = diff, target
			}
		}
		if axis == "y" || axis == "both" {
			var target float64
			switch align {
			case "start":
				target = oy - b.Style.ScrollPadding.Top
			case "center":
				target = oy + h/2 - clientH/2
			case "end":
				target = oy + h - clientH + b.Style.ScrollPadding.Bottom
			}
			target = clampFloat(target, 0, maxY)
			if diff := math.Abs(target - y); diff < distY {
				distY, bestY = diff, target
			}
		}
	}
	return bestX, bestY
}

// ScrollByNode 在节点上叠加滚动增量，返回是否实际滚动。
func (d *Dispatcher) ScrollByNode(n *dom.Node, dx, dy float64) bool {
	if n == nil {
		return false
	}
	return d.SetScroll(n, n.ScrollX+dx, n.ScrollY+dy)
}

// ScrollIntoView 逐级调整祖先滚动容器的偏移，使节点进入可视区域。
func (d *Dispatcher) ScrollIntoView(n *dom.Node) bool {
	b := d.boxByNode[n]
	if b == nil || d.Doc == nil {
		return false
	}
	changed := false
	tx := b.Rect.X - b.Padding.Left - b.BorderWidth - b.Style.ScrollMargin.Left
	ty := b.Rect.Y - b.Padding.Top - b.BorderWidth - b.Style.ScrollMargin.Top
	tw := b.Rect.W + b.Padding.Left + b.Padding.Right + 2*b.BorderWidth + b.Style.ScrollMargin.Left + b.Style.ScrollMargin.Right
	th := b.Rect.H + b.Padding.Top + b.Padding.Bottom + 2*b.BorderWidth + b.Style.ScrollMargin.Top + b.Style.ScrollMargin.Bottom
	for s := n.Parent; s != nil; s = s.Parent {
		sb := d.boxByNode[s]
		if sb == nil || !sb.Scrollable {
			continue
		}
		view := *sb.Clip
		view.X += sb.ScrollX + sb.Style.ScrollPadding.Left
		view.Y += sb.ScrollY + sb.Style.ScrollPadding.Top
		view.W -= sb.Style.ScrollPadding.Left + sb.Style.ScrollPadding.Right
		view.H -= sb.Style.ScrollPadding.Top + sb.Style.ScrollPadding.Bottom
		var dx, dy float64
		if tx < view.X {
			dx = tx - view.X
		} else if tx+tw > view.X+view.W {
			dx = tx + tw - (view.X + view.W)
		}
		if ty < view.Y {
			dy = ty - view.Y
		} else if ty+th > view.Y+view.H {
			dy = ty + th - (view.Y + view.H)
		}
		if dx != 0 || dy != 0 {
			if d.ScrollTo(s, s.ScrollX+dx, s.ScrollY+dy) {
				changed = true
			}
		}
	}
	return changed
}

// HandleWheel 处理滚轮/触控板滚动：先派发可取消的 wheel 事件，再执行默认滚动。
func (d *Dispatcher) HandleWheel(x, y, deltaX, deltaY float64, mode int, mods Modifiers) bool {
	if d.HandleSelectPopupWheel(x, y, deltaY) {
		return true
	}
	target := d.HitTest(x, y)
	if target == nil && d.Doc != nil {
		target = d.Doc.Root
	}
	if target == nil {
		return false
	}
	ev := &Event{
		Type: "wheel", Target: target, ClientX: x, ClientY: y,
		DeltaX: deltaX, DeltaY: deltaY, DeltaMode: mode, Cancelable: true,
		CtrlKey: mods.Ctrl, ShiftKey: mods.Shift, AltKey: mods.Alt, MetaKey: mods.Meta,
	}
	d.Dispatch(ev)
	if ev.DefaultPrevented() {
		return false
	}
	scroller := d.NearestScrollable(target)
	if scroller == nil {
		return false
	}
	sb := d.boxByNode[scroller]
	px, py := deltaX, deltaY
	switch mode {
	case 1: // DOM_DELTA_LINE
		px, py = deltaX*40, deltaY*40
	case 2: // DOM_DELTA_PAGE
		page := 600.0
		if sb != nil && sb.ClientH > 0 {
			page = sb.ClientH * 0.9
		}
		px, py = deltaX*page, deltaY*page
	}
	// CSS Overscroll Behavior Module Level 1：滚动到边界后按 overflow 链向上传播，
	// 除非当前容器的 overscroll-behavior 为 contain / none（阻止滚动链）。
	remX, remY := px, py
	consumed := false
	for cur := scroller; cur != nil && (remX != 0 || remY != 0); cur = d.nextScrollable(cur.Parent) {
		beforeX, beforeY := cur.ScrollX, cur.ScrollY
		if d.ScrollByNode(cur, remX, remY) {
			consumed = true
		}
		remX -= cur.ScrollX - beforeX
		remY -= cur.ScrollY - beforeY
		if sb := d.boxByNode[cur]; sb != nil {
			if sb.Style.OverscrollBehaviorY != "auto" {
				remY = 0
			}
			if sb.Style.OverscrollBehaviorX != "auto" {
				remX = 0
			}
		}
	}
	return consumed
}

// HandleScrollKey 处理方向键/翻页键/Home/End/Space 的默认文档滚动。
func (d *Dispatcher) HandleScrollKey(key string) bool {
	switch key {
	case "ArrowDown", "ArrowUp", "ArrowLeft", "ArrowRight",
		"PageDown", "PageUp", "Home", "End", " ":
	default:
		return false
	}
	// 焦点在可编辑控件中时不抢占按键。
	if d.Focus != nil && d.Focus.Type == dom.ElementNode {
		switch d.Focus.Tag {
		case "input", "textarea", "select":
			return false
		}
	}
	scroller := d.NearestScrollable(d.Focus)
	if scroller == nil {
		return false
	}
	sb := d.boxByNode[scroller]
	line, page := 40.0, 540.0
	if sb != nil && sb.ClientH > 0 {
		page = sb.ClientH * 0.9
	}
	_, maxY := d.ScrollRange(scroller)
	switch key {
	case "ArrowDown":
		return d.ScrollByNode(scroller, 0, line)
	case "ArrowUp":
		return d.ScrollByNode(scroller, 0, -line)
	case "ArrowLeft":
		return d.ScrollByNode(scroller, -line, 0)
	case "ArrowRight":
		return d.ScrollByNode(scroller, line, 0)
	case "PageDown", " ":
		return d.ScrollByNode(scroller, 0, page)
	case "PageUp":
		return d.ScrollByNode(scroller, 0, -page)
	case "Home":
		return d.SetScroll(scroller, scroller.ScrollX, 0)
	case "End":
		return d.SetScroll(scroller, scroller.ScrollX, maxY)
	}
	return false
}
