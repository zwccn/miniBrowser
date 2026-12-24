package js

import (
	"time"

	"gobrowser/internal/dom"
)

type smoothScrollJob struct {
	node                *dom.Node
	fromX, fromY        float64
	toX, toY            float64
	start               time.Time
	duration            time.Duration
}

// smoothScroll 为 scroll-behavior: smooth 登记一次插值滚动任务。
func (e *MoeEngine) smoothScroll(n *dom.Node, x, y float64) {
	if e.dispatcher == nil || n == nil {
		return
	}
	kept := e.smoothJobs[:0]
	for _, j := range e.smoothJobs {
		if j.node != n {
			kept = append(kept, j)
		}
	}
	e.smoothJobs = append(kept, &smoothScrollJob{
		node: n, fromX: n.ScrollX, fromY: n.ScrollY,
		toX: x, toY: y, start: e.now(), duration: 300 * time.Millisecond,
	})
}

// stepSmoothScrolls 推进所有正在进行的平滑滚动（由主循环与虚拟时钟驱动）。
func (e *MoeEngine) stepSmoothScrolls() {
	if e.dispatcher == nil || len(e.smoothJobs) == 0 {
		return
	}
	now := e.now()
	kept := e.smoothJobs[:0]
	for _, j := range e.smoothJobs {
		var t float64
		if j.duration > 0 {
			t = float64(now.Sub(j.start)) / float64(j.duration)
		}
		if t >= 1 || t < 0 {
			e.dispatcher.SetScroll(j.node, j.toX, j.toY)
			continue
		}
		ease := t * t * (3 - 2*t)
		e.dispatcher.SetScroll(j.node,
			j.fromX+(j.toX-j.fromX)*ease,
			j.fromY+(j.toY-j.fromY)*ease)
		kept = append(kept, j)
	}
	e.smoothJobs = kept
}
