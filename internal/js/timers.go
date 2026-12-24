// P4 定时器：WHATWG HTML 标准 window.setTimeout / setInterval 子集。
package js

import (
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
)

type timer struct {
	id       int
	fn       moejs.Value
	args     []moejs.Value
	next     time.Time
	interval time.Duration // 0 表示一次性定时器
}

// installWindowTimers 将定时器 API 同时挂到 window 对象与全局作用域。
func (e *MoeEngine) installWindowTimers(winObj *engine.Object) {
	methods := []struct {
		name  string
		arity int
		fn    moejs.NativeFunc
	}{
		{"setTimeout", 2, e.nativeSetTimeout},
		{"clearTimeout", 1, e.nativeClearTimer},
		{"setInterval", 2, e.nativeSetInterval},
		{"clearInterval", 1, e.nativeClearTimer},
	}
	for _, m := range methods {
		m := m
		e.defineMethod(winObj, m.name, m.arity, m.fn)
		f := e.rt.Function(m.name, m.arity, m.fn).AsObject()
		_ = e.rt.SetGlobal(m.name, engine.ObjectValue(f))
	}
}

// SetClock 替换定时器时钟来源（用于测试与虚拟时间推进）。
func (e *MoeEngine) SetClock(fn func() time.Time) {
	e.clock = fn
}

func (e *MoeEngine) now() time.Time {
	if e.clock != nil {
		return e.clock()
	}
	return time.Now()
}

func (e *MoeEngine) nativeSetTimeout(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	return engine.NumberValue(float64(e.addTimer(args, false))), nil
}

func (e *MoeEngine) nativeSetInterval(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	return engine.NumberValue(float64(e.addTimer(args, true))), nil
}

func (e *MoeEngine) nativeClearTimer(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	if len(args) == 0 || !args[0].IsNumber() {
		return moejs.Undefined(), nil
	}
	e.ClearTimer(int(args[0].AsNumber()))
	return moejs.Undefined(), nil
}

func (e *MoeEngine) addTimer(args []moejs.Value, repeating bool) int {
	if len(args) == 0 || !engine.IsCallable(args[0]) {
		return 0
	}
	delay := 0.0
	if len(args) > 1 && args[1].IsNumber() {
		delay = args[1].AsNumber()
	}
	if delay < 0 {
		delay = 0
	}
	d := time.Duration(delay * float64(time.Millisecond))
	var interval time.Duration
	if repeating {
		interval = d
		if interval < time.Millisecond {
			interval = time.Millisecond
		}
	}
	e.nextTimerID++
	id := e.nextTimerID
	e.timers = append(e.timers, &timer{
		id:       id,
		fn:       args[0],
		args:     append([]moejs.Value(nil), args[2:]...),
		next:     e.now().Add(d),
		interval: interval,
	})
	return id
}

// ClearTimer 按 ID 取消定时器。
func (e *MoeEngine) ClearTimer(id int) {
	if id <= 0 {
		return
	}
	for i, t := range e.timers {
		if t.id == id {
			e.timers = append(e.timers[:i], e.timers[i+1:]...)
			return
		}
	}
}

// RunDueTimers 执行所有已到期的定时器，返回本次执行的回调数量。
// 单次调用上限 64 次，避免 0ms 周期定时器阻塞事件循环。
func (e *MoeEngine) RunDueTimers() int {
	e.stepSmoothScrolls()
	now := e.now()
	executed := 0
	for executed < 64 {
		idx := -1
		for i, t := range e.timers {
			if !t.next.After(now) && (idx < 0 || t.next.Before(e.timers[idx].next)) {
				idx = i
			}
		}
		if idx < 0 {
			break
		}
		t := e.timers[idx]
		if t.interval == 0 {
			e.timers = append(e.timers[:idx], e.timers[idx+1:]...)
		} else {
			t.next = t.next.Add(t.interval)
			if t.next.Before(now) {
				t.next = now.Add(t.interval)
			}
		}
		executed++
		r := e.rt.Realm()
		if _, err := r.Call(t.fn, moejs.Undefined(), t.args); err != nil {
			e.report(err)
		}
	}
	if executed > 0 {
		e.FlushObservers()
	}
	return executed
}

// HasTimers 报告是否还有未执行的定时器。
func (e *MoeEngine) HasTimers() bool { return len(e.timers) > 0 }

// AdvanceVirtualTime 在虚拟时间轴上推进 duration，按到期顺序执行定时器。
// 用于离屏截图前的确定性时间推进，无需真实等待。
func (e *MoeEngine) AdvanceVirtualTime(duration time.Duration) {
	prev := e.clock
	start := e.now()
	target := start.Add(duration)
	cur := start
	e.SetClock(func() time.Time { return cur })
	defer e.SetClock(prev)

	for steps := 0; steps < 1000; steps++ {
		next := time.Time{}
		found := false
		for _, t := range e.timers {
			if !t.next.After(target) && (!found || t.next.Before(next)) {
				next = t.next
				found = true
			}
		}
		if !found {
			break
		}
		if next.After(cur) {
			cur = next
		}
		e.RunDueTimers()
	}
	cur = target
	e.stepSmoothScrolls()
	e.FlushObservers()
}
