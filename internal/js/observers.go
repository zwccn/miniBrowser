package js

import (
	"math"
	"strconv"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/layout"
)

type observerKind uint8

const (
	obsMutation observerKind = iota
	obsResize
	obsIntersection
)

type sizeSnapshot struct {
	w, h float64
}

type intersectionState struct {
	initialized bool
	lastRatio   float64
}

type observerState struct {
	kind   observerKind
	cb     moejs.Value
	obj    *engine.Object
	active bool

	// MutationObserver 选项
	childList, attributes, characterData, subtree bool
	attributeOldValue, characterDataOldValue      bool
	attributeFilter                               map[string]bool
	pending                                       []moejs.Value

	targets []*dom.Node
	sizes   map[*dom.Node]sizeSnapshot
	inters  map[*dom.Node]intersectionState

	// IntersectionObserver 选项
	root       *dom.Node
	rootMargin [4]float64 // top, right, bottom, left（px）
	thresholds []float64
}

// installObservers 注册 MutationObserver / ResizeObserver / IntersectionObserver 全局构造函数。
func (e *MoeEngine) installObservers(win *engine.Object) {
	r := e.rt.Realm()
	for _, item := range []struct {
		name string
		kind observerKind
		args int
	}{
		{"MutationObserver", obsMutation, 1},
		{"ResizeObserver", obsResize, 1},
		{"IntersectionObserver", obsIntersection, 1},
	} {
		k := item.kind
		ctor := r.NewNativeConstructor(r.InternGoString(item.name), item.args, nil,
			func(_ *engine.Realm, args []moejs.Value, _ *engine.Object) (moejs.Value, error) {
				return e.newObserver(k, item.name, args), nil
			})
		e.defineValue(win, item.name, engine.ObjectValue(ctor))
		_ = e.rt.SetGlobal(item.name, engine.ObjectValue(ctor))
	}
}

func (e *MoeEngine) newObserver(kind observerKind, name string, args []moejs.Value) moejs.Value {
	r := e.rt.Realm()
	st := &observerState{
		kind:       kind,
		active:     true,
		sizes:      make(map[*dom.Node]sizeSnapshot),
		inters:     make(map[*dom.Node]intersectionState),
		thresholds: []float64{0},
	}
	if len(args) > 0 && args[0].IsObject() {
		st.cb = args[0]
	}
	if kind == obsIntersection {
		applyIntersectionOptions(e, st, objectAt(args, 1))
	}
	obj := r.NewObject()
	st.obj = obj
	e.observers = append(e.observers, st)

	e.defineMethod(obj, "observe", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if !st.active || len(a) == 0 {
			return moejs.Undefined(), nil
		}
		target := e.nodeFromValue(a[0])
		if target == nil {
			return moejs.Undefined(), nil
		}
		opts := objectAt(a, 1)
		switch st.kind {
		case obsMutation:
			st.childList = objectBool(opts, r, "childList")
			st.attributes = objectBool(opts, r, "attributes")
			st.characterData = objectBool(opts, r, "characterData")
			st.subtree = objectBool(opts, r, "subtree")
			st.attributeOldValue = objectBool(opts, r, "attributeOldValue")
			st.characterDataOldValue = objectBool(opts, r, "characterDataOldValue")
			st.attributeFilter = nil
			if opts != nil {
				if v, err := opts.Get(r, r.KeyFromGoString("attributeFilter"), moejs.Undefined()); err == nil && v.IsObject() {
					arr := v.AsObject()
					if n := arrayLength(r, arr); n > 0 {
						st.attributeFilter = make(map[string]bool)
						for i := 0; i < n; i++ {
							if item, err := arr.Get(r, r.KeyFromGoString(strconv.Itoa(i)), moejs.Undefined()); err == nil {
								st.attributeFilter[strings.ToLower(item.String())] = true
							}
						}
					}
				}
			}
		case obsIntersection:
			if opts != nil {
				applyIntersectionOptions(e, st, opts)
			}
		}
		if !containsNode(st.targets, target) {
			st.targets = append(st.targets, target)
		}
		delete(st.sizes, target)
		delete(st.inters, target)
		return moejs.Undefined(), nil
	})

	e.defineMethod(obj, "unobserve", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) > 0 {
			if target := e.nodeFromValue(a[0]); target != nil {
				st.targets = removeNode(st.targets, target)
				delete(st.sizes, target)
				delete(st.inters, target)
			}
		}
		return moejs.Undefined(), nil
	})

	e.defineMethod(obj, "disconnect", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		st.active = false
		st.targets = nil
		st.pending = nil
		st.sizes = make(map[*dom.Node]sizeSnapshot)
		st.inters = make(map[*dom.Node]intersectionState)
		return moejs.Undefined(), nil
	})

	e.defineMethod(obj, "takeRecords", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		out := st.pending
		st.pending = nil
		return engine.ObjectValue(r.NewArrayFromSlice(out)), nil
	})
	_ = name
	return engine.ObjectValue(obj)
}

// FlushObservers 投递待处理的 DOM 变更与尺寸/可见性变化（微任务近似，由主循环与虚拟时钟驱动）。
func (e *MoeEngine) FlushObservers() {
	if len(e.observers) == 0 || e.doc == nil {
		return
	}
	records := e.doc.TakeMutations()
	for _, st := range e.observers {
		if !st.active {
			continue
		}
		switch st.kind {
		case obsMutation:
			for _, rec := range records {
				if entry, ok := e.mutationRecordValue(st, rec); ok {
					st.pending = append(st.pending, entry)
				}
			}
			if len(st.pending) > 0 {
				out := st.pending
				st.pending = nil
				e.callObserver(st, out)
			}
		case obsResize:
			e.flushResizeObserver(st)
		case obsIntersection:
			e.flushIntersectionObserver(st)
		}
	}
}

func (e *MoeEngine) callObserver(st *observerState, entries []moejs.Value) {
	if st.cb.IsUndefined() || st.cb.IsNull() {
		return
	}
	r := e.rt.Realm()
	_, _ = r.Call(st.cb, engine.ObjectValue(st.obj), []moejs.Value{engine.ObjectValue(r.NewArrayFromSlice(entries))})
}

func (e *MoeEngine) mutationRecordValue(st *observerState, rec dom.MutationRecord) (moejs.Value, bool) {
	if !observerWatches(st, rec.Target) {
		return moejs.Undefined(), false
	}
	r := e.rt.Realm()
	switch rec.Type {
	case "attributes":
		if !st.attributes {
			return moejs.Undefined(), false
		}
		if st.attributeFilter != nil && !st.attributeFilter[rec.AttributeName] {
			return moejs.Undefined(), false
		}
	case "childList":
		if !st.childList {
			return moejs.Undefined(), false
		}
	case "characterData":
		if !st.characterData {
			return moejs.Undefined(), false
		}
	default:
		return moejs.Undefined(), false
	}
	obj := r.NewObject()
	e.defineValue(obj, "type", moejs.String(rec.Type))
	e.defineValue(obj, "target", e.valueForNode(rec.Target))
	if rec.Type == "attributes" {
		e.defineValue(obj, "attributeName", moejs.String(rec.AttributeName))
	} else {
		e.defineValue(obj, "attributeName", moejs.Null())
	}
	if (rec.Type == "attributes" && st.attributeOldValue) || (rec.Type == "characterData" && st.characterDataOldValue) {
		if rec.HasOldValue {
			e.defineValue(obj, "oldValue", moejs.String(rec.OldValue))
		} else {
			e.defineValue(obj, "oldValue", moejs.Null())
		}
	} else {
		e.defineValue(obj, "oldValue", moejs.Null())
	}
	e.defineValue(obj, "addedNodes", e.nodeListValue(rec.Added))
	e.defineValue(obj, "removedNodes", e.nodeListValue(rec.Removed))
	e.defineValue(obj, "previousSibling", moejs.Null())
	e.defineValue(obj, "nextSibling", moejs.Null())
	return engine.ObjectValue(obj), true
}

func observerWatches(st *observerState, target *dom.Node) bool {
	for _, t := range st.targets {
		if t == target {
			return true
		}
		if st.subtree && isNodeAncestor(t, target) {
			return true
		}
	}
	return false
}

func isNodeAncestor(anc, n *dom.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p == anc {
			return true
		}
	}
	return false
}

func (e *MoeEngine) nodeListValue(nodes []*dom.Node) moejs.Value {
	r := e.rt.Realm()
	vals := make([]moejs.Value, 0, len(nodes))
	for _, n := range nodes {
		vals = append(vals, e.valueForNode(n))
	}
	return engine.ObjectValue(r.NewArrayFromSlice(vals))
}

func (e *MoeEngine) flushResizeObserver(st *observerState) {
	var entries []moejs.Value
	r := e.rt.Realm()
	for _, n := range st.targets {
		m, ok := e.dispatcherMetrics(n)
		if !ok {
			continue
		}
		snap := sizeSnapshot{w: m.Border.W, h: m.Border.H}
		last, seen := st.sizes[n]
		st.sizes[n] = snap
		if seen && last == snap {
			continue
		}
		obj := r.NewObject()
		e.defineValue(obj, "target", e.valueForNode(n))
		e.defineValue(obj, "contentRect", e.rectObject(layout.Rect{X: m.Border.X, Y: m.Border.Y,
			W: math.Max(0, m.Border.W), H: math.Max(0, m.Border.H)}))
		e.defineValue(obj, "borderBoxSize", e.sizeArray(snap.w, snap.h))
		e.defineValue(obj, "contentBoxSize", e.sizeArray(math.Max(0, m.ClientW), math.Max(0, m.ClientH)))
		entries = append(entries, engine.ObjectValue(obj))
	}
	if len(entries) > 0 {
		e.callObserver(st, entries)
	}
}

func (e *MoeEngine) sizeArray(w, h float64) moejs.Value {
	r := e.rt.Realm()
	o := r.NewObject()
	e.defineValue(o, "inlineSize", engine.NumberValue(w))
	e.defineValue(o, "blockSize", engine.NumberValue(h))
	return engine.ObjectValue(r.NewArrayFromSlice([]moejs.Value{engine.ObjectValue(o)}))
}

func (e *MoeEngine) flushIntersectionObserver(st *observerState) {
	var entries []moejs.Value
	r := e.rt.Realm()
	rootRect := e.intersectionRootRect(st)
	for _, n := range st.targets {
		rect, ok := e.viewportRect(n)
		if !ok {
			continue
		}
		inter := intersectRect(rect, rootRect)
		area := math.Max(0, rect.W) * math.Max(0, rect.H)
		ratio := 0.0
		if area > 0 && inter.W > 0 && inter.H > 0 {
			ratio = math.Min(1, inter.W*inter.H/area)
		}
		prev, seen := st.inters[n]
		crossed := false
		if !seen || !prev.initialized {
			crossed = true
		} else {
			for _, th := range st.thresholds {
				if (prev.lastRatio < th && ratio >= th) || (prev.lastRatio >= th && ratio < th) {
					crossed = true
					break
				}
			}
		}
		st.inters[n] = intersectionState{initialized: true, lastRatio: ratio}
		if !crossed {
			continue
		}
		obj := r.NewObject()
		e.defineValue(obj, "target", e.valueForNode(n))
		e.defineValue(obj, "isIntersecting", engine.Bool(ratio > 0))
		e.defineValue(obj, "intersectionRatio", engine.NumberValue(ratio))
		e.defineValue(obj, "boundingClientRect", e.rectObject(rect))
		e.defineValue(obj, "intersectionRect", e.rectObject(inter))
		e.defineValue(obj, "rootBounds", e.rectObject(rootRect))
		entries = append(entries, engine.ObjectValue(obj))
	}
	if len(entries) > 0 {
		e.callObserver(st, entries)
	}
}

func (e *MoeEngine) intersectionRootRect(st *observerState) layout.Rect {
	var root layout.Rect
	if st.root != nil {
		if m, ok := e.dispatcherMetrics(st.root); ok {
			root = m.Border
		}
	} else if e.viewport != nil {
		w, h := e.viewport()
		root = layout.Rect{X: 0, Y: 0, W: w, H: h}
	}
	// rootMargin：top, right, bottom, left（px），扩展根矩形
	root.X -= st.rootMargin[3]
	root.Y -= st.rootMargin[0]
	root.W += st.rootMargin[3] + st.rootMargin[1]
	root.H += st.rootMargin[0] + st.rootMargin[2]
	return root
}

func (e *MoeEngine) dispatcherMetrics(n *dom.Node) (event.Metrics, bool) {
	if e.dispatcher == nil {
		return event.Metrics{}, false
	}
	return e.dispatcher.Metrics(n)
}

func intersectRect(a, b layout.Rect) layout.Rect {
	x1 := math.Max(a.X, b.X)
	y1 := math.Max(a.Y, b.Y)
	x2 := math.Min(a.X+a.W, b.X+b.W)
	y2 := math.Min(a.Y+a.H, b.Y+b.H)
	if x2 <= x1 || y2 <= y1 {
		return layout.Rect{X: x1, Y: y1}
	}
	return layout.Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}
}

// viewportRect 返回节点扣除祖先滚动后的视口坐标矩形。
func (e *MoeEngine) viewportRect(n *dom.Node) (layout.Rect, bool) {
	m, ok := e.dispatcherMetrics(n)
	if !ok {
		return layout.Rect{}, false
	}
	x, y := m.Border.X, m.Border.Y
	if !m.Fixed {
		for p := n.Parent; p != nil; p = p.Parent {
			if pm, ok := e.dispatcherMetrics(p); ok {
				x -= pm.ScrollX
				y -= pm.ScrollY
			}
		}
	}
	return layout.Rect{X: x, Y: y, W: m.Border.W, H: m.Border.H}, true
}

func (e *MoeEngine) rectObject(r layout.Rect) moejs.Value {
	obj := e.rt.Realm().NewObject()
	e.defineValue(obj, "x", engine.NumberValue(r.X))
	e.defineValue(obj, "y", engine.NumberValue(r.Y))
	e.defineValue(obj, "top", engine.NumberValue(r.Y))
	e.defineValue(obj, "left", engine.NumberValue(r.X))
	e.defineValue(obj, "width", engine.NumberValue(r.W))
	e.defineValue(obj, "height", engine.NumberValue(r.H))
	e.defineValue(obj, "right", engine.NumberValue(r.X+r.W))
	e.defineValue(obj, "bottom", engine.NumberValue(r.Y+r.H))
	return engine.ObjectValue(obj)
}

func objectAt(args []moejs.Value, i int) *engine.Object {
	if i < len(args) && args[i].IsObject() {
		return args[i].AsObject()
	}
	return nil
}

func arrayLength(r *engine.Realm, o *engine.Object) int {
	v, err := o.Get(r, r.KeyFromGoString("length"), engine.ObjectValue(o))
	if err != nil || !v.IsNumber() {
		return 0
	}
	return int(v.AsNumber())
}

func containsNode(list []*dom.Node, target *dom.Node) bool {
	for _, n := range list {
		if n == target {
			return true
		}
	}
	return false
}

func removeNode(list []*dom.Node, target *dom.Node) []*dom.Node {
	out := list[:0]
	for _, n := range list {
		if n != target {
			out = append(out, n)
		}
	}
	return out
}

func applyIntersectionOptions(e *MoeEngine, st *observerState, opts *engine.Object) {
	if opts == nil {
		return
	}
	r := e.rt.Realm()
	st.root = nil
	st.rootMargin = [4]float64{}
	st.thresholds = []float64{0}
	if v, err := opts.Get(r, r.KeyFromGoString("root"), moejs.Undefined()); err == nil && v.IsObject() {
		st.root = e.nodeFromValue(v)
	}
	if v, err := opts.Get(r, r.KeyFromGoString("rootMargin"), moejs.Undefined()); err == nil && !v.IsUndefined() {
		st.rootMargin = parseRootMargin(v.String())
	}
	if v, err := opts.Get(r, r.KeyFromGoString("threshold"), moejs.Undefined()); err == nil && !v.IsUndefined() {
		if v.IsNumber() {
			st.thresholds = []float64{clamp01(v.AsNumber())}
		} else if v.IsObject() {
			arr := v.AsObject()
			var ts []float64
			for i := 0; i < arrayLength(r, arr); i++ {
				if item, err := arr.Get(r, r.KeyFromGoString(strconv.Itoa(i)), moejs.Undefined()); err == nil && item.IsNumber() {
					ts = append(ts, clamp01(item.AsNumber()))
				}
			}
			if len(ts) > 0 {
				st.thresholds = ts
			}
		}
	}
}

func parseRootMargin(s string) [4]float64 {
	var out [4]float64
	fields := strings.Fields(s)
	for i := 0; i < len(fields) && i < 4; i++ {
		v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(fields[i]), "px"), 64)
		if err == nil {
			out[i] = v
		}
	}
	if len(fields) == 2 {
		out[2], out[3] = out[0], out[1]
	} else if len(fields) == 3 {
		out[3] = out[1]
	}
	return out
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
