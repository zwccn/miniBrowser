package event

import (
	"math"

	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
)

// scrollbarHit 记录命中的滚动条及其沿滚动轴的几何参数。
type scrollbarHit struct {
	node      *dom.Node
	vertical  bool
	trackPos  float64 // 轨道沿滚动轴的起点（Y 或 X）
	trackLen  float64
	crossPos  float64 // 轨道厚度轴的起点（X 或 Y）
	crossLen  float64
	thumbPos  float64 // 滑块相对轨道起点的偏移
	thumbLen  float64
	maxScroll float64
	scroll    float64 // 当前滚动偏移
}

type scrollbarZone int

const (
	scrollbarNone scrollbarZone = iota
	scrollbarThumb
	scrollbarBefore
	scrollbarAfter
)

type scrollbarDrag struct {
	hit         scrollbarHit
	mode        scrollbarZone // thumb 拖动或 track 按下后转为拖动
	startPos    float64
	startScroll float64
}

// scrollbarHits 按绘制顺序（后序：子盒优先，父盒在后）收集所有可见滚动条，
// 使逆序遍历即为从上层到下层的命中顺序。
func (d *Dispatcher) scrollbarHits() []scrollbarHit {
	if d.Root == nil {
		return nil
	}
	var hits []scrollbarHit
	var walk func(*layout.Box, *layout.Rect)
	walk = func(b *layout.Box, parentClip *layout.Rect) {
		if b == nil {
			return
		}
		clip := parentClip
		if b.Style.Position == "fixed" {
			clip = d.Viewport
		}
		if b.Clip != nil {
			clip = intersectRect(clip, b.Clip)
		}
		if b.Style.Inert {
			return
		}
		for _, c := range b.Children {
			walk(c, clip)
		}
		if b.Node == nil {
			return
		}
		for _, g := range b.Scrollbars(clip) {
			if !g.Interactive {
				continue
			}
			hit := scrollbarHit{
				node: b.Node, vertical: g.Vertical, maxScroll: g.MaxScroll,
			}
			if g.Vertical {
				hit.trackPos, hit.trackLen = g.Track.Y, g.Track.H
				hit.crossPos, hit.crossLen = g.Track.X, g.Track.W
				hit.thumbPos, hit.thumbLen = g.Thumb.Y-g.Track.Y, g.Thumb.H
				hit.scroll = b.ScrollY
			} else {
				hit.trackPos, hit.trackLen = g.Track.X, g.Track.W
				hit.crossPos, hit.crossLen = g.Track.Y, g.Track.H
				hit.thumbPos, hit.thumbLen = g.Thumb.X-g.Track.X, g.Thumb.W
				hit.scroll = b.ScrollX
			}
			hits = append(hits, hit)
		}
	}
	walk(d.Root, d.Viewport)
	return hits
}

func (d *Dispatcher) hitScrollbar(x, y float64) (scrollbarHit, scrollbarZone) {
	hits := d.scrollbarHits()
	for i := len(hits) - 1; i >= 0; i-- {
		h := hits[i]
		pos, cross := x, y
		if h.vertical {
			pos, cross = y, x
		}
		if h.thumbLen <= 0 || pos < h.trackPos || pos > h.trackPos+h.trackLen ||
			cross < h.crossPos || cross > h.crossPos+h.crossLen {
			continue
		}
		switch {
		case pos < h.thumbPos:
			return h, scrollbarBefore
		case pos > h.thumbPos+h.thumbLen:
			return h, scrollbarAfter
		default:
			return h, scrollbarThumb
		}
	}
	return scrollbarHit{}, scrollbarNone
}

// ScrollbarCursor 返回坐标处滚动条应显示的光标方向；ok 为 false 表示不在滚动条上。
func (d *Dispatcher) ScrollbarCursor(x, y float64) (vertical bool, ok bool) {
	h, zone := d.hitScrollbar(x, y)
	if zone == scrollbarNone {
		return false, false
	}
	return h.vertical, true
}

// IsScrollDragging 返回当前是否正在拖动滚动条。
func (d *Dispatcher) IsScrollDragging() bool { return d.scrollDrag != nil }

// HandleScrollbarPointerDown 优先处理滚动条按下：滑块进入拖动，轨道点击翻页。
// 返回 true 表示事件已被滚动条消费，不再派发 DOM 事件。
func (d *Dispatcher) HandleScrollbarPointerDown(x, y float64) bool {
	h, zone := d.hitScrollbar(x, y)
	if zone == scrollbarNone {
		return false
	}
	pos := x
	if h.vertical {
		pos = y
	}
	drag := &scrollbarDrag{hit: h, mode: zone, startPos: pos, startScroll: h.scroll}
	if zone == scrollbarBefore || zone == scrollbarAfter {
		// 点击轨道：按一页（90% 可视高度/宽度）滚动，按住继续拖动时跳到指针处。
		page := h.trackLen * 0.9
		if page < 1 {
			page = 1
		}
		delta := page
		if zone == scrollbarBefore {
			delta = -page
		}
		d.setScrollAxis(h.node, h.scroll+delta, h.vertical)
		drag.startScroll = d.scrollAxis(h.node, h.vertical)
	}
	d.scrollDrag = drag
	d.pressTarget = nil
	d.SetActive(nil)
	d.SetHover(nil, x, y)
	return true
}

// HandleScrollbarPointerMove 在拖动滚动条时更新滚动偏移，返回是否需要重绘。
func (d *Dispatcher) HandleScrollbarPointerMove(x, y float64) bool {
	drag := d.scrollDrag
	if drag == nil {
		return false
	}
	h := drag.hit
	pos := x
	if h.vertical {
		pos = y
	}
	travel := h.trackLen - h.thumbLen
	if travel <= 0 || h.maxScroll <= 0 {
		return false
	}
	var target float64
	if drag.mode == scrollbarThumb {
		target = drag.startScroll + (pos-drag.startPos)/travel*h.maxScroll
	} else {
		// 从轨道按下并拖动后，滑块中心跟随指针。
		target = (pos - h.trackPos - h.thumbLen/2) / travel * h.maxScroll
	}
	return d.setScrollAxis(h.node, target, h.vertical)
}

// HandleScrollbarPointerUp 结束滚动条拖动，避免误派发 click。
func (d *Dispatcher) HandleScrollbarPointerUp() bool {
	if d.scrollDrag == nil {
		return false
	}
	d.scrollDrag = nil
	return true
}

func (d *Dispatcher) scrollAxis(n *dom.Node, vertical bool) float64 {
	if n == nil {
		return 0
	}
	if vertical {
		return n.ScrollY
	}
	return n.ScrollX
}

func (d *Dispatcher) setScrollAxis(n *dom.Node, v float64, vertical bool) bool {
	if n == nil {
		return false
	}
	v = math.Max(0, v)
	if vertical {
		return d.SetScroll(n, n.ScrollX, v)
	}
	return d.SetScroll(n, v, n.ScrollY)
}
