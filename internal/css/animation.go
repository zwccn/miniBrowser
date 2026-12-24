package css

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"gobrowser/internal/dom"
)

// Keyframe 表示 @keyframes 中的一个关键帧（Offset 为 0..1）。
type Keyframe struct {
	Offset float64
	Decls  []Declaration
}

// TimingFunc 表示 CSS 缓动函数（cubic-bezier / steps / 关键字）。
type TimingFunc struct {
	Kind   string // linear | ease | ease-in | ease-out | ease-in-out | cubic-bezier | steps
	P1, P2 float64
	P3, P4 float64
	Steps  int
}

func defaultTiming() TimingFunc { return TimingFunc{Kind: "ease"} }

// Ease 返回给定归一化时间 [0,1] 的缓动进度。
func (f TimingFunc) Ease(t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	switch f.Kind {
	case "linear":
		return t
	case "ease-in":
		return cubicBezier(t, 0.42, 0, 1, 1)
	case "ease-out":
		return cubicBezier(t, 0, 0, 0.58, 1)
	case "ease-in-out":
		return cubicBezier(t, 0.42, 0, 0.58, 1)
	case "cubic-bezier":
		return cubicBezier(t, f.P1, f.P2, f.P3, f.P4)
	case "steps":
		n := f.Steps
		if n < 1 {
			n = 1
		}
		return math.Floor(t*float64(n)+1e-9) / float64(n)
	default:
		return cubicBezier(t, 0.25, 0.1, 0.25, 1)
	}
}

func cubicBezier(x, x1, y1, x2, y2 float64) float64 {
	if x1 == y1 && x2 == y2 {
		return x
	}
	solve := func(a, b, target float64) float64 {
		lo, hi := 0.0, 1.0
		for i := 0; i < 24; i++ {
			t := (lo + hi) / 2
			v := 3*(1-t)*(1-t)*t*a + 3*(1-t)*t*t*b + t*t*t
			if v < target {
				lo = t
			} else {
				hi = t
			}
		}
		return (lo + hi) / 2
	}
	t := solve(x1, x2, x)
	return 3*(1-t)*(1-t)*t*y1 + 3*(1-t)*t*t*y2 + t*t*t
}

// AnimationSpec 是一条 animation 项的解析结果。
type AnimationSpec struct {
	Name       string
	Duration   float64 // 秒
	Delay      float64 // 秒
	Iterations float64 // -1 为 infinite
	Direction  string
	FillMode   string
	PlayState  string
	Timing     TimingFunc
}

// TransitionSpec 是一条 transition 项的解析结果。
type TransitionSpec struct {
	Properties []string // "all" 或属性名列表
	Duration   float64
	Delay      float64
	Timing     TimingFunc
}

func parseTime(s string) (float64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.HasSuffix(s, "ms") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "ms")), 64)
		return v / 1000, err == nil
	}
	if strings.HasSuffix(s, "s") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "s")), 64)
		return v, err == nil
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v, true
	}
	return 0, false
}

func parseTimingFunc(s string) (TimingFunc, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "linear", "ease", "ease-in", "ease-out", "ease-in-out":
		return TimingFunc{Kind: s}, true
	}
	if strings.HasPrefix(s, "cubic-bezier(") && strings.HasSuffix(s, ")") {
		parts := splitCommas(s[len("cubic-bezier(") : len(s)-1])
		if len(parts) == 4 {
			v := make([]float64, 4)
			for i := range parts {
				f, err := strconv.ParseFloat(strings.TrimSpace(parts[i]), 64)
				if err != nil {
					return defaultTiming(), false
				}
				v[i] = f
			}
			return TimingFunc{Kind: "cubic-bezier", P1: v[0], P2: v[1], P3: v[2], P4: v[3]}, true
		}
	}
	if strings.HasPrefix(s, "steps(") && strings.HasSuffix(s, ")") {
		parts := splitCommas(s[len("steps(") : len(s)-1])
		if len(parts) >= 1 {
			n, err := strconv.Atoi(strings.TrimSpace(parts[0]))
			if err == nil && n > 0 {
				return TimingFunc{Kind: "steps", Steps: n}, true
			}
		}
	}
	return defaultTiming(), false
}

// splitStyleTokens 按空白切分，但保留圆括号内的函数参数（如 cubic-bezier(...)）。
func splitStyleTokens(s string) []string {
	var out []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r':
			if depth == 0 && start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

func parseAnimationItem(s string) AnimationSpec {
	sp := AnimationSpec{Duration: 0, Iterations: 1, Direction: "normal", FillMode: "none", PlayState: "running", Timing: defaultTiming()}
	times := 0
	for _, tok := range splitStyleTokens(s) {
		low := strings.ToLower(tok)
		switch {
		case low == "infinite":
			sp.Iterations = -1
		case low == "normal", low == "reverse", low == "alternate", low == "alternate-reverse":
			sp.Direction = low
		case low == "forwards", low == "backwards", low == "both", low == "none":
			sp.FillMode = low
		case low == "running", low == "paused":
			sp.PlayState = low
		case strings.HasPrefix(low, "cubic-bezier(") || strings.HasPrefix(low, "steps(") ||
			strings.HasPrefix(low, "linear"), strings.HasPrefix(low, "ease"):
			if tf, ok := parseTimingFunc(low); ok {
				sp.Timing = tf
			}
		default:
			if v, ok := parseTime(tok); ok {
				if times == 0 {
					sp.Duration = v
				} else {
					sp.Delay = v
				}
				times++
			} else if n, err := strconv.ParseFloat(low, 64); err == nil {
				sp.Iterations = math.Max(0, n)
			} else {
				sp.Name = tok
			}
		}
	}
	return sp
}

func parseTransitionItem(s string) TransitionSpec {
	sp := TransitionSpec{Properties: []string{"all"}, Timing: defaultTiming()}
	times := 0
	for _, tok := range splitStyleTokens(s) {
		low := strings.ToLower(tok)
		if v, ok := parseTime(tok); ok {
			if times == 0 {
				sp.Duration = v
			} else {
				sp.Delay = v
			}
			times++
			continue
		}
		if tf, ok := parseTimingFunc(low); ok {
			sp.Timing = tf
			continue
		}
		if strings.Contains(low, ",") || low == "all" || isAnimatableProp(low) {
			parts := splitCommas(low)
			props := make([]string, 0, len(parts))
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "" {
					props = append(props, p)
				}
			}
			if len(props) > 0 {
				sp.Properties = props
			}
		}
	}
	return sp
}

var animatableProps = map[string]bool{
	"opacity": true, "color": true, "background-color": true, "border-color": true,
	"font-size": true, "border-radius": true, "letter-spacing": true, "word-spacing": true,
	"width": true, "height": true, "min-width": true, "min-height": true,
	"max-width": true, "max-height": true, "left": true, "top": true, "right": true, "bottom": true,
	"margin-left": true, "margin-right": true, "margin-top": true, "margin-bottom": true,
	"padding-left": true, "padding-right": true, "padding-top": true, "padding-bottom": true,
	"transform": true, "translate": true, "rotate": true, "scale": true,
	"outline-color": true, "accent-color": true, "filter": true,
}

func isAnimatableProp(p string) bool {
	return animatableProps[strings.ToLower(strings.TrimSpace(p))]
}

// ParseKeyframes 从样式表文本中提取 @keyframes 规则（含 -webkit- 前缀）。
func ParseKeyframes(src string) map[string][]Keyframe {
	out := make(map[string][]Keyframe)
	_, blocks := scanStyleBlocks(stripComments(src))
	for _, blk := range blocks {
		head := strings.ToLower(strings.TrimSpace(blk.head))
		if !strings.HasPrefix(head, "@keyframes") && !strings.HasPrefix(head, "@-webkit-keyframes") {
			continue
		}
		name := strings.TrimSpace(blk.head[strings.IndexByte(blk.head, ' ')+1:])
		if idx := strings.IndexByte(name, ' '); idx >= 0 {
			name = name[:idx]
		}
		name = strings.Trim(name, `"'`)
		if name == "" {
			continue
		}
		_, frames := scanStyleBlocks(blk.body)
		var kfs []Keyframe
		for _, fr := range frames {
			for _, sel := range splitCommas(fr.head) {
				sel = strings.ToLower(strings.TrimSpace(sel))
				offset := 0.0
				switch sel {
				case "from":
					offset = 0
				case "to":
					offset = 1
				default:
					pct, err := strconv.ParseFloat(strings.TrimSuffix(sel, "%"), 64)
					if err != nil {
						continue
					}
					offset = pct / 100
				}
				kfs = append(kfs, Keyframe{Offset: clamp01(offset), Decls: ParseDeclarations(fr.body)})
			}
		}
		sort.SliceStable(kfs, func(i, j int) bool { return kfs[i].Offset < kfs[j].Offset })
		if len(kfs) > 0 {
			out[name] = kfs
		}
	}
	return out
}

// AnimationSpecs 按 CSS 级联合并 animation 简写与长手属性。
func (s ComputedStyle) AnimationSpecs() []AnimationSpec {
	if strings.TrimSpace(s.AnimName) == "" || strings.EqualFold(strings.TrimSpace(s.AnimName), "none") {
		return nil
	}
	names := splitCommas(s.AnimName)
	durs := splitCommas(s.AnimDuration)
	delays := splitCommas(s.AnimDelay)
	iters := splitCommas(s.AnimIteration)
	dirs := splitCommas(s.AnimDirection)
	fills := splitCommas(s.AnimFill)
	plays := splitCommas(s.AnimPlay)
	timings := splitCommas(s.AnimTiming)
	specs := make([]AnimationSpec, 0, len(names))
	for i, raw := range names {
		sp := parseAnimationItem(raw)
		sp.Name = strings.Trim(strings.TrimSpace(raw), `"'`)
		if v := pickCycle(durs, i); v != "" {
			if d, ok := parseTime(v); ok {
				sp.Duration = d
			}
		}
		if v := pickCycle(delays, i); v != "" {
			if d, ok := parseTime(v); ok {
				sp.Delay = d
			}
		}
		if v := pickCycle(iters, i); v != "" {
			if strings.EqualFold(v, "infinite") {
				sp.Iterations = -1
			} else if n, err := strconv.ParseFloat(v, 64); err == nil {
				sp.Iterations = math.Max(0, n)
			}
		}
		if v := pickCycle(dirs, i); v != "" {
			sp.Direction = strings.ToLower(v)
		}
		if v := pickCycle(fills, i); v != "" {
			sp.FillMode = strings.ToLower(v)
		}
		if v := pickCycle(plays, i); v != "" {
			sp.PlayState = strings.ToLower(v)
		}
		if v := pickCycle(timings, i); v != "" {
			if tf, ok := parseTimingFunc(v); ok {
				sp.Timing = tf
			}
		}
		if sp.Name == "" || sp.Name == "none" {
			continue
		}
		specs = append(specs, sp)
	}
	return specs
}

func pickCycle(list []string, i int) string {
	if len(list) == 0 {
		return ""
	}
	return strings.TrimSpace(list[i%len(list)])
}

// TransitionSpecs 按 CSS 级联合并 transition 简写与长手属性。
func (s ComputedStyle) TransitionSpecs() []TransitionSpec {
	if strings.TrimSpace(s.TransProperty) == "" || strings.EqualFold(strings.TrimSpace(s.TransProperty), "none") {
		return nil
	}
	items := splitCommas(s.TransProperty)
	specs := make([]TransitionSpec, 0, len(items))
	durs := splitCommas(s.TransDuration)
	delays := splitCommas(s.TransDelay)
	timings := splitCommas(s.TransTiming)
	for i, raw := range items {
		sp := parseTransitionItem(raw)
		if v := pickCycle(durs, i); v != "" {
			if d, ok := parseTime(v); ok {
				sp.Duration = d
			}
		}
		if v := pickCycle(delays, i); v != "" {
			if d, ok := parseTime(v); ok {
				sp.Delay = d
			}
		}
		if v := pickCycle(timings, i); v != "" {
			if tf, ok := parseTimingFunc(v); ok {
				sp.Timing = tf
			}
		}
		specs = append(specs, sp)
	}
	return specs
}

// applyAnimationProperty 处理 animation / transition 简写与长手。
func applyAnimationProperty(s *ComputedStyle, prop, v string) {
	switch prop {
	case "animation":
		s.AnimName, s.AnimDuration, s.AnimDelay = "", "", ""
		s.AnimIteration, s.AnimDirection, s.AnimFill, s.AnimPlay, s.AnimTiming = "", "", "", "", ""
		for _, item := range splitCommas(v) {
			sp := parseAnimationItem(item)
			if sp.Name == "" {
				continue
			}
			s.AnimName = appendComma(s.AnimName, sp.Name)
			s.AnimDuration = appendComma(s.AnimDuration, fmt.Sprintf("%gs", sp.Duration))
			s.AnimDelay = appendComma(s.AnimDelay, fmt.Sprintf("%gs", sp.Delay))
			if sp.Iterations < 0 {
				s.AnimIteration = appendComma(s.AnimIteration, "infinite")
			} else {
				s.AnimIteration = appendComma(s.AnimIteration, fmt.Sprintf("%g", sp.Iterations))
			}
			s.AnimDirection = appendComma(s.AnimDirection, sp.Direction)
			s.AnimFill = appendComma(s.AnimFill, sp.FillMode)
			s.AnimPlay = appendComma(s.AnimPlay, sp.PlayState)
			s.AnimTiming = appendComma(s.AnimTiming, timingString(sp.Timing))
		}
	case "animation-name":
		s.AnimName = v
	case "animation-duration":
		s.AnimDuration = v
	case "animation-delay":
		s.AnimDelay = v
	case "animation-iteration-count":
		s.AnimIteration = v
	case "animation-direction":
		s.AnimDirection = v
	case "animation-fill-mode":
		s.AnimFill = v
	case "animation-play-state":
		s.AnimPlay = v
	case "animation-timing-function":
		s.AnimTiming = v
	case "transition":
		s.TransProperty = ""
		s.TransDuration, s.TransDelay, s.TransTiming = "", "", ""
		if strings.EqualFold(strings.TrimSpace(v), "none") {
			s.TransProperty = "none"
			return
		}
		for _, item := range splitCommas(v) {
			sp := parseTransitionItem(item)
			s.TransProperty = appendCommaStrict(s.TransProperty, strings.Join(sp.Properties, " "))
			s.TransDuration = appendCommaStrict(s.TransDuration, fmt.Sprintf("%gs", sp.Duration))
			s.TransDelay = appendCommaStrict(s.TransDelay, fmt.Sprintf("%gs", sp.Delay))
			s.TransTiming = appendCommaStrict(s.TransTiming, timingString(sp.Timing))
		}
	case "transition-property":
		s.TransProperty = v
	case "transition-duration":
		s.TransDuration = v
	case "transition-delay":
		s.TransDelay = v
	case "transition-timing-function":
		s.TransTiming = v
	}
}

func appendComma(a, b string) string {
	if a == "" {
		return b
	}
	return a + ", " + b
}

func appendCommaStrict(a, b string) string {
	if a == "" {
		return b
	}
	return a + "," + b
}

func timingString(t TimingFunc) string {
	switch t.Kind {
	case "linear", "ease", "ease-in", "ease-out", "ease-in-out":
		return t.Kind
	case "steps":
		return fmt.Sprintf("steps(%d)", t.Steps)
	default:
		return fmt.Sprintf("cubic-bezier(%g, %g, %g, %g)", t.P1, t.P2, t.P3, t.P4)
	}
}

// --- 运行时：动画与过渡状态机 ---

type animStateKey struct {
	node *dom.Node
	idx  int
}

type transitionState struct {
	from, to string
	start    float64 // 秒
	duration float64
	timing   TimingFunc
}

// Animator 维护 @keyframes 动画与 transition 的时钟和插值状态。
type Animator struct {
	Keyframes   map[string][]Keyframe
	Now         float64
	animStart   map[animStateKey]float64
	transitions map[*dom.Node]map[string]*transitionState
	prev        map[*dom.Node]ComputedStyle
	active      bool
}

func NewAnimator(keyframes map[string][]Keyframe) *Animator {
	if keyframes == nil {
		keyframes = map[string][]Keyframe{}
	}
	return &Animator{
		Keyframes:   keyframes,
		animStart:   make(map[animStateKey]float64),
		transitions: make(map[*dom.Node]map[string]*transitionState),
		prev:        make(map[*dom.Node]ComputedStyle),
	}
}

// Active 报告当前是否存在进行中的动画或过渡（主循环据此持续重绘）。
func (a *Animator) Active() bool { return a != nil && a.active }

// Reset 清空运行状态（页面跳转时调用）。
func (a *Animator) Reset() {
	a.animStart = make(map[animStateKey]float64)
	a.transitions = make(map[*dom.Node]map[string]*transitionState)
	a.prev = make(map[*dom.Node]ComputedStyle)
	a.active = false
}

// Apply 在样式计算完成后叠加动画/过渡结果，返回是否有样式变化。
func (a *Animator) Apply(doc *dom.Document, styles map[*dom.Node]ComputedStyle, now float64) bool {
	if a == nil || doc == nil {
		return false
	}
	a.Now = now
	a.active = false
	changed := false
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			return
		}
		st, ok := styles[n]
		if !ok {
			return
		}
		orig := st
		ctx := ResolveCtx{FontSize: st.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600, ContainingW: 800}
		c1 := a.applyTransitions(n, &st, orig, ctx, now)
		c2 := a.applyAnimations(n, &st, ctx, now)
		if c1 || c2 {
			styles[n] = st
			changed = true
		}
		a.prev[n] = orig
	})
	return changed
}

func (a *Animator) applyTransitions(n *dom.Node, st *ComputedStyle, orig ComputedStyle, ctx ResolveCtx, now float64) bool {
	specs := orig.TransitionSpecs()
	states := a.transitions[n]
	prev, hadPrev := a.prev[n]
	if hadPrev && len(specs) > 0 {
		for _, sp := range specs {
			for _, prop := range sp.Properties {
				if prop != "all" && !isAnimatableProp(prop) {
					continue
				}
				props := []string{prop}
				if prop == "all" {
					props = allAnimatableProps()
				}
				for _, p := range props {
					from, ok1 := getAnimProp(prev, p, ctx)
					to, ok2 := getAnimProp(orig, p, ctx)
					if !ok1 || !ok2 || from == to || sp.Duration <= 0 {
						continue
					}
					if states == nil {
						states = make(map[string]*transitionState)
						a.transitions[n] = states
					}
					states[p] = &transitionState{from: from, to: to, start: now + sp.Delay, duration: sp.Duration, timing: sp.Timing}
				}
			}
		}
	}
	if len(states) == 0 {
		return false
	}
	decls := make([]Declaration, 0, len(states))
	for prop, ts := range states {
		if now < ts.start {
			decls = append(decls, Declaration{Property: prop, Value: ts.from})
			a.active = true
			continue
		}
		t := clamp01((now - ts.start) / ts.duration)
		if t >= 1 {
			decls = append(decls, Declaration{Property: prop, Value: ts.to})
			delete(states, prop)
			continue
		}
		decls = append(decls, Declaration{Property: prop, Value: interpolateValue(prop, ts.from, ts.to, ts.timing.Ease(t), ctx)})
		a.active = true
	}
	st.ApplyWith(ctx, decls)
	if len(states) == 0 {
		delete(a.transitions, n)
	}
	return true
}

func (a *Animator) applyAnimations(n *dom.Node, st *ComputedStyle, ctx ResolveCtx, now float64) bool {
	specs := st.AnimationSpecs()
	applied := false
	for idx, sp := range specs {
		frames := a.Keyframes[sp.Name]
		if len(frames) == 0 || sp.Duration <= 0 {
			continue
		}
		key := animStateKey{node: n, idx: idx}
		start, seen := a.animStart[key]
		if !seen {
			start = now
			a.animStart[key] = start
		}
		elapsed := now - start - sp.Delay
		if elapsed < 0 {
			if sp.FillMode == "backwards" || sp.FillMode == "both" {
				applyKeyframeDecls(st, frames[0].Decls, ctx)
				a.active = true
				applied = true
			}
			continue
		}
		raw := elapsed / sp.Duration
		if sp.Iterations > 0 && raw >= sp.Iterations {
			if sp.FillMode == "forwards" || sp.FillMode == "both" {
				forward := sp.Iterations
				if sp.Iterations == math.Trunc(sp.Iterations) && forward > 0 {
					forward -= 1e-9
				}
				p := iterationProgress(forward, sp.Direction)
				applyInterpolatedFrame(st, frames, p, ctx)
				applied = true
			}
			continue
		}
		if sp.PlayState == "paused" {
			applyInterpolatedFrame(st, frames, iterationProgress(raw, sp.Direction), ctx)
			applied = true
			continue
		}
		a.active = true
		applied = true
		applyInterpolatedFrame(st, frames, iterationProgress(raw, sp.Direction), ctx)
	}
	return applied
}

func iterationProgress(raw float64, direction string) float64 {
	p := raw - math.Floor(raw)
	even := int(math.Floor(raw))%2 == 0
	switch direction {
	case "reverse":
		return 1 - p
	case "alternate":
		if !even {
			return 1 - p
		}
	case "alternate-reverse":
		if even {
			return 1 - p
		}
	}
	return p
}

func applyInterpolatedFrame(st *ComputedStyle, frames []Keyframe, p float64, ctx ResolveCtx) {
	if len(frames) == 1 || p <= frames[0].Offset {
		applyKeyframeDecls(st, frames[0].Decls, ctx)
		return
	}
	last := frames[len(frames)-1]
	if p >= last.Offset {
		applyKeyframeDecls(st, last.Decls, ctx)
		return
	}
	i := 0
	for i+1 < len(frames) && frames[i+1].Offset < p {
		i++
	}
	a, b := frames[i], frames[i+1]
	span := b.Offset - a.Offset
	t := 0.0
	if span > 1e-9 {
		t = clamp01((p - a.Offset) / span)
	}
	from := make(map[string]string)
	to := make(map[string]string)
	for _, d := range a.Decls {
		from[strings.ToLower(d.Property)] = strings.TrimSpace(d.Value)
	}
	for _, d := range b.Decls {
		to[strings.ToLower(d.Property)] = strings.TrimSpace(d.Value)
	}
	props := make(map[string]bool)
	for k := range from {
		props[k] = true
	}
	for k := range to {
		props[k] = true
	}
	decls := make([]Declaration, 0, len(props))
	for prop := range props {
		fv := from[prop]
		tv := to[prop]
		if fv == "" {
			if v, ok := getAnimProp(*st, prop, ctx); ok {
				fv = v
			} else {
				fv = tv
			}
		}
		if tv == "" {
			if v, ok := getAnimProp(*st, prop, ctx); ok {
				tv = v
			} else {
				tv = fv
			}
		}
		decls = append(decls, Declaration{Property: prop, Value: interpolateValue(prop, fv, tv, t, ctx)})
	}
	st.ApplyWith(ctx, decls)
}

func applyKeyframeDecls(st *ComputedStyle, decls []Declaration, ctx ResolveCtx) {
	st.ApplyWith(ctx, decls)
}

func allAnimatableProps() []string {
	out := make([]string, 0, len(animatableProps))
	for k := range animatableProps {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// getAnimProp 读取可用于插值的属性序列化值。
func getAnimProp(s ComputedStyle, prop string, ctx ResolveCtx) (string, bool) {
	switch prop {
	case "opacity":
		return strconv.FormatFloat(s.Opacity, 'f', 4, 64), true
	case "color":
		return colorString(s.Color), true
	case "background-color":
		return colorString(s.BackgroundColor), true
	case "border-color":
		return colorString(s.BorderColor), true
	case "font-size":
		return fmt.Sprintf("%gpx", s.FontSize), true
	case "border-radius":
		return fmt.Sprintf("%gpx", s.BorderRadius), true
	case "letter-spacing":
		return lengthString(s.LetterSpacing), true
	case "word-spacing":
		return lengthString(s.WordSpacing), true
	case "width":
		return lengthString(s.Width), true
	case "height":
		return lengthString(s.Height), true
	case "left":
		return lengthString(s.Left), true
	case "top":
		return lengthString(s.Top), true
	case "right":
		return lengthString(s.Right), true
	case "bottom":
		return lengthString(s.Bottom), true
	case "margin-left":
		return lengthString(s.Margin.Left), true
	case "margin-right":
		return lengthString(s.Margin.Right), true
	case "margin-top":
		return lengthString(s.Margin.Top), true
	case "margin-bottom":
		return lengthString(s.Margin.Bottom), true
	case "padding-left":
		return lengthString(s.Padding.Left), true
	case "padding-right":
		return lengthString(s.Padding.Right), true
	case "padding-top":
		return lengthString(s.Padding.Top), true
	case "padding-bottom":
		return lengthString(s.Padding.Bottom), true
	case "transform":
		if m, ok := s.TransformMatrix(800, 600); ok {
			return fmt.Sprintf("matrix(%g, %g, %g, %g, %g, %g)", m[0], m[1], m[2], m[3], m[4], m[5]), true
		}
		return "none", true
	case "filter":
		return s.Filter, true
	}
	return "", false
}

func colorString(c Color) string {
	return fmt.Sprintf("rgba(%d, %d, %d, %g)", int(c.R*255+0.5), int(c.G*255+0.5), int(c.B*255+0.5), c.A)
}

func lengthString(l Length) string {
	if l.IsAuto() {
		return "auto"
	}
	if l.Unit == "" {
		return strconv.FormatFloat(l.Val, 'f', 4, 64)
	}
	return fmt.Sprintf("%g%s", l.Val, l.Unit)
}

func interpolateValue(prop, from, to string, t float64, ctx ResolveCtx) string {
	a, b := strings.TrimSpace(from), strings.TrimSpace(to)
	if t <= 0 || a == b {
		return a
	}
	if t >= 1 {
		return b
	}
	low := strings.ToLower(prop)
	switch low {
	case "color", "background-color", "border-color", "outline-color", "accent-color":
		c1, ok1 := ParseColor(a)
		c2, ok2 := ParseColor(b)
		if ok1 && ok2 {
			return colorString(Color{
				R: lerp(c1.R, c2.R, t), G: lerp(c1.G, c2.G, t),
				B: lerp(c1.B, c2.B, t), A: lerp(c1.A, c2.A, t),
			})
		}
	case "transform":
		m1 := ParseTransformList(a, ctx, 800, 600)
		m2 := ParseTransformList(b, ctx, 800, 600)
		var out [6]float64
		for i := range out {
			out[i] = lerp(m1[i], m2[i], t)
		}
		return fmt.Sprintf("matrix(%g, %g, %g, %g, %g, %g)", out[0], out[1], out[2], out[3], out[4], out[5])
	case "opacity", "font-size", "border-radius":
		if f1, e1 := strconv.ParseFloat(strings.TrimSuffix(a, "px"), 64); e1 == nil {
			if f2, e2 := strconv.ParseFloat(strings.TrimSuffix(b, "px"), 64); e2 == nil {
				unit := ""
				if strings.HasSuffix(a, "px") || strings.HasSuffix(b, "px") {
					unit = "px"
				}
				return fmt.Sprintf("%g%s", lerp(f1, f2, t), unit)
			}
		}
	}
	if l1, ok1 := parseLength(a); ok1 {
		if l2, ok2 := parseLength(b); ok2 {
			if l1.Unit == l2.Unit || l1.Val == 0 || l2.Val == 0 {
				unit := l2.Unit
				if l1.Unit != "" {
					unit = l1.Unit
				}
				return fmt.Sprintf("%g%s", lerp(l1.Val, l2.Val, t), unit)
			}
			r1, r2 := l1.Resolve(ctx), l2.Resolve(ctx)
			return fmt.Sprintf("%gpx", lerp(r1, r2, t))
		}
	}
	return b
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
