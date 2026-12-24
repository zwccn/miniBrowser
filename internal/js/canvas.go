// P4/P5 Canvas 2D 子集：JS 桥接 <canvas>.getContext('2d') 与常用绘图 API。
package js

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

type canvasStyle struct {
	fill       canvas.Color
	stroke     canvas.Color
	fillGrad   int
	strokeGrad int
	lineWidth  float64
	alpha      float64
	fontSize   float64
	bold       bool
	italic     bool
	mono       bool
	surface    *canvas.Surface
	doc        *dom.Document
	node       *dom.Node
	path       []canvas.PathSeg
	saved      []canvasStyle
	gradObjs   map[*engine.Object]int
	gradByID   map[int]*engine.Object
	m          [6]float64 // DOMMatrix 顺序 a,b,c,d,e,f
}

func defaultCanvasStyle(s *canvas.Surface, doc *dom.Document, n *dom.Node) *canvasStyle {
	return &canvasStyle{
		fill: canvas.Black, stroke: canvas.Black,
		lineWidth: 1, alpha: 1, fontSize: 10,
		surface: s, doc: doc, node: n,
		gradObjs: make(map[*engine.Object]int),
		gradByID: make(map[int]*engine.Object),
		m:        [6]float64{1, 0, 0, 1, 0, 0},
	}
}

func identityMatrix(m [6]float64) bool {
	return m == [6]float64{1, 0, 0, 1, 0, 0}
}

// mulMatrix 按 Canvas 2D 规范计算 current * next（先应用 next 的变换）。
func mulMatrix(cur, next [6]float64) [6]float64 {
	return [6]float64{
		cur[0]*next[0] + cur[2]*next[1],
		cur[1]*next[0] + cur[3]*next[1],
		cur[0]*next[2] + cur[2]*next[3],
		cur[1]*next[2] + cur[3]*next[3],
		cur[0]*next[4] + cur[2]*next[5] + cur[4],
		cur[1]*next[4] + cur[3]*next[5] + cur[5],
	}
}

func (st *canvasStyle) snapshot() canvasStyle {
	cp := *st
	cp.path = append([]canvas.PathSeg(nil), st.path...)
	cp.saved = nil // 保存的栈本身不随快照复制
	return cp
}

// buildCanvasAPI 为 <canvas> 元素补充 width/height 与 getContext。
func (e *MoeEngine) buildCanvasAPI(n *dom.Node, obj *engine.Object) {
	ensureSurface := func() *canvas.Surface {
		if n.Canvas == nil {
			w, h := canvasAttrs(n)
			n.Canvas = canvas.New(w, h)
		}
		return n.Canvas
	}
	e.defineAccessor(obj, "width",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(float64(ensureSurface().Width)), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				w := int(args[0].AsNumber())
				if w < 1 {
					w = 300
				}
				s := ensureSurface()
				s.Width, s.Height = w, s.Height
				s.Clear()
				e.doc.MarkDirty()
			}
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "height",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(float64(ensureSurface().Height)), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				h := int(args[0].AsNumber())
				if h < 1 {
					h = 150
				}
				s := ensureSurface()
				s.Width, s.Height = s.Width, h
				s.Clear()
				e.doc.MarkDirty()
			}
			return moejs.Undefined(), nil
		})
	e.defineMethod(obj, "getContext", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 || strings.ToLower(args[0].String()) != "2d" {
			return moejs.Null(), nil
		}
		if e.canvasContexts == nil {
			e.canvasContexts = make(map[*dom.Node]*engine.Object)
		}
		if ctx, ok := e.canvasContexts[n]; ok {
			return engine.ObjectValue(ctx), nil
		}
		ctx := e.buildCanvasContext(defaultCanvasStyle(ensureSurface(), e.doc, n))
		e.canvasContexts[n] = ctx
		return engine.ObjectValue(ctx), nil
	})
}

func canvasAttrs(n *dom.Node) (int, int) {
	w, h := 300, 150
	if raw := n.AttrValue("width"); raw != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && v > 0 {
			w = v
		}
	}
	if raw := n.AttrValue("height"); raw != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && v > 0 {
			h = v
		}
	}
	return w, h
}

func (e *MoeEngine) buildCanvasContext(st *canvasStyle) *engine.Object {
	obj := e.rt.Realm().NewObject()
	emit := func(c canvas.Command) {
		c.Fill, c.Stroke = st.fill, st.stroke
		c.FillGrad, c.StrokeGrad = st.fillGrad, st.strokeGrad
		c.LineWidth, c.Alpha = st.lineWidth, st.alpha
		c.FontSize, c.Bold, c.Italic, c.Mono = st.fontSize, st.bold, st.italic, st.mono
		if !identityMatrix(st.m) {
			c.Matrix, c.HasMatrix = st.m, true
		}
		st.surface.Append(c)
		st.doc.MarkDirty()
	}
	num := func(args []moejs.Value, i int) float64 {
		if i < len(args) && args[i].IsNumber() {
			return args[i].AsNumber()
		}
		return 0
	}
	setStyle := func(v moejs.Value, stroke bool) {
		if v.IsObject() {
			if id, ok := st.gradObjs[v.AsObject()]; ok {
				if stroke {
					st.strokeGrad = id
				} else {
					st.fillGrad = id
				}
				return
			}
		}
		if c, ok := parseCanvasColor(v.String()); ok {
			if stroke {
				st.stroke, st.strokeGrad = c, 0
			} else {
				st.fill, st.fillGrad = c, 0
			}
		}
	}
	getStyle := func(gradID int, fallback canvas.Color) moejs.Value {
		if obj, ok := st.gradByID[gradID]; ok {
			return engine.ObjectValue(obj)
		}
		return moejs.String(colorCSS(fallback))
	}
	makeGradientObj := func(g *canvas.Gradient) moejs.Value {
		id := st.surface.AddGradient(g)
		gObj := e.rt.Realm().NewObject()
		e.defineMethod(gObj, "addColorStop", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			if len(a) > 0 {
				col, ok := parseCanvasColor(a[1].String())
				if !ok {
					col = canvas.Black
				}
				g.AddColorStop(num(a, 0), col)
				st.doc.MarkDirty()
			}
			return moejs.Undefined(), nil
		})
		st.gradObjs[gObj] = id
		st.gradByID[id] = gObj
		return engine.ObjectValue(gObj)
	}

	e.defineAccessor(obj, "fillStyle",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return getStyle(st.fillGrad, st.fill), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				setStyle(args[0], false)
			}
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "strokeStyle",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return getStyle(st.strokeGrad, st.stroke), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				setStyle(args[0], true)
			}
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "lineWidth",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(st.lineWidth), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 && args[0].IsNumber() {
				st.lineWidth = args[0].AsNumber()
			}
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "globalAlpha",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return engine.NumberValue(st.alpha), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 && args[0].IsNumber() {
				v := args[0].AsNumber()
				if v >= 0 && v <= 1 {
					st.alpha = v
				}
			}
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "font",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(fontCSS(st)), nil
		},
		func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(args) > 0 {
				parseCanvasFont(args[0].String(), st)
			}
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "lineCap",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String("butt"), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		})
	e.defineAccessor(obj, "lineJoin",
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String("miter"), nil
		},
		func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), nil
		})

	methods := []struct {
		name  string
		arity int
		fn    moejs.NativeFunc
	}{
		{"fillRect", 4, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			emit(canvas.Command{Op: canvas.OpFillRect, X: num(a, 0), Y: num(a, 1), W: num(a, 2), H: num(a, 3)})
			return moejs.Undefined(), nil
		}},
		{"strokeRect", 4, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			emit(canvas.Command{Op: canvas.OpStrokeRect, X: num(a, 0), Y: num(a, 1), W: num(a, 2), H: num(a, 3)})
			return moejs.Undefined(), nil
		}},
		{"clearRect", 4, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			x, y, w, h := num(a, 0), num(a, 1), num(a, 2), num(a, 3)
			// 全屏 clearRect 丢弃此前所有命令：既符合 Canvas 2D 语义，
			// 又避免动画逐帧累积命令导致透明描边反复叠加、越画越亮。
			if x <= 0 && y <= 0 && w >= float64(st.surface.Width) && h >= float64(st.surface.Height) {
				st.surface.Clear()
				st.doc.MarkDirty()
				return moejs.Undefined(), nil
			}
			emit(canvas.Command{Op: canvas.OpClearRect, X: x, Y: y, W: w, H: h})
			return moejs.Undefined(), nil
		}},
		{"beginPath", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			st.path = nil
			emit(canvas.Command{Op: canvas.OpBeginPath})
			return moejs.Undefined(), nil
		}},
		{"moveTo", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			seg := canvas.PathSeg{Op: canvas.OpMoveTo, X: num(a, 0), Y: num(a, 1)}
			st.path = append(st.path, seg)
			emit(canvas.Command{Op: canvas.OpMoveTo, X: seg.X, Y: seg.Y})
			return moejs.Undefined(), nil
		}},
		{"lineTo", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			seg := canvas.PathSeg{Op: canvas.OpLineTo, X: num(a, 0), Y: num(a, 1)}
			st.path = append(st.path, seg)
			emit(canvas.Command{Op: canvas.OpLineTo, X: seg.X, Y: seg.Y})
			return moejs.Undefined(), nil
		}},
		{"rect", 4, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			seg := canvas.PathSeg{Op: canvas.OpRect, X: num(a, 0), Y: num(a, 1), W: num(a, 2), H: num(a, 3)}
			st.path = append(st.path, seg)
			emit(canvas.Command{Op: canvas.OpRect, X: seg.X, Y: seg.Y, W: seg.W, H: seg.H})
			return moejs.Undefined(), nil
		}},
		{"arc", 6, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			start, end := num(a, 3), num(a, 4)
			if len(a) > 5 && (strings.EqualFold(a[5].String(), "true") || (a[5].IsNumber() && a[5].AsNumber() != 0)) {
				start, end = end, start // 逆时针等价于反向顺时针
			}
			for end < start {
				end += 2 * math.Pi
			}
			seg := canvas.PathSeg{
				Op: canvas.OpArc, X: num(a, 0), Y: num(a, 1), R: num(a, 2),
				Start: start, End: end,
			}
			st.path = append(st.path, seg)
			emit(canvas.Command{
				Op: canvas.OpArc, X: seg.X, Y: seg.Y, R: seg.R, Start: seg.Start, End: seg.End,
			})
			return moejs.Undefined(), nil
		}},
		{"closePath", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			st.path = append(st.path, canvas.PathSeg{Op: canvas.OpClosePath})
			emit(canvas.Command{Op: canvas.OpClosePath})
			return moejs.Undefined(), nil
		}},
		{"fill", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			emit(canvas.Command{Op: canvas.OpFill})
			return moejs.Undefined(), nil
		}},
		{"stroke", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			emit(canvas.Command{Op: canvas.OpStroke})
			return moejs.Undefined(), nil
		}},
		{"fillText", 3, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			text := ""
			if len(a) > 0 {
				text = a[0].String()
			}
			emit(canvas.Command{Op: canvas.OpFillText, Text: text, X: num(a, 1), Y: num(a, 2)})
			return moejs.Undefined(), nil
		}},
		{"strokeText", 3, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			text := ""
			if len(a) > 0 {
				text = a[0].String()
			}
			emit(canvas.Command{Op: canvas.OpStrokeText, Text: text, X: num(a, 1), Y: num(a, 2)})
			return moejs.Undefined(), nil
		}},
		{"createLinearGradient", 4, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			g := &canvas.Gradient{Linear: true, X0: num(a, 0), Y0: num(a, 1), X1: num(a, 2), Y1: num(a, 3)}
			return makeGradientObj(g), nil
		}},
		{"createRadialGradient", 6, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			g := &canvas.Gradient{
				Linear: false,
				X0: num(a, 0), Y0: num(a, 1), R0: num(a, 2),
				X1: num(a, 3), Y1: num(a, 4), R1: num(a, 5),
			}
			return makeGradientObj(g), nil
		}},
		{"save", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			st.saved = append(st.saved, st.snapshot())
			emit(canvas.Command{Op: canvas.OpSave})
			return moejs.Undefined(), nil
		}},
		{"restore", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			if len(st.saved) > 0 {
				prev := st.saved[len(st.saved)-1]
				st.saved = st.saved[:len(st.saved)-1]
				prev.saved = st.saved
				*st = prev
			}
			emit(canvas.Command{Op: canvas.OpRestore})
			return moejs.Undefined(), nil
		}},
		{"clip", 0, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			if len(a) > 0 && a[0].IsString() && strings.EqualFold(a[0].String(), "nonzero") {
				// 默认即为 nonzero
			}
			if r, ok := pathBounds(st.path); ok {
				emit(canvas.Command{Op: canvas.OpClipRect, X: r[0], Y: r[1], W: r[2], H: r[3]})
			}
			return moejs.Undefined(), nil
		}},
		{"isPointInPath", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			hit := canvas.PathPointIn(st.path, num(a, 0), num(a, 1))
			return engine.Bool(hit), nil
		}},
		{"drawImage", 3, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			img, sub := e.resolveCanvasSource(st, a)
			if img == nil && sub == nil {
				return moejs.Undefined(), nil
			}
			w, h := canvasSourceSize(img, sub)
			dw, dh := w, h
			var dx, dy, sx, sy, sw, sh float64
			switch len(a) {
			case 3, 4:
				dx, dy = num(a, 1), num(a, 2)
				if len(a) == 4 {
					dw, dh = num(a, 3), dh
				}
			case 5:
				dx, dy, dw, dh = num(a, 1), num(a, 2), num(a, 3), num(a, 4)
			case 8, 9:
				sx, sy, sw, sh = num(a, 1), num(a, 2), num(a, 3), num(a, 4)
				dx, dy = num(a, 5), num(a, 6)
				if len(a) == 9 {
					dw, dh = num(a, 7), num(a, 8)
				} else {
					dw, dh = sw, sh
				}
			default:
				return moejs.Undefined(), nil
			}
			if dw == 0 || dh == 0 {
				return moejs.Undefined(), nil
			}
			emit(canvas.Command{
				Op: canvas.OpDrawImage, Image: img, Draw: sub,
				X: dx, Y: dy, W: dw, H: dh,
				SX: sx, SY: sy, SW: sw, SH: sh, HasSrc: len(a) >= 8,
			})
			return moejs.Undefined(), nil
		}},
		{"translate", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			st.m = mulMatrix(st.m, [6]float64{1, 0, 0, 1, num(a, 0), num(a, 1)})
			return moejs.Undefined(), nil
		}},
		{"scale", 2, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			st.m = mulMatrix(st.m, [6]float64{num(a, 0), 0, 0, num(a, 1), 0, 0})
			return moejs.Undefined(), nil
		}},
		{"rotate", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			ang := num(a, 0)
			st.m = mulMatrix(st.m, [6]float64{math.Cos(ang), math.Sin(ang), -math.Sin(ang), math.Cos(ang), 0, 0})
			return moejs.Undefined(), nil
		}},
		{"transform", 6, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			st.m = mulMatrix(st.m, [6]float64{num(a, 0), num(a, 1), num(a, 2), num(a, 3), num(a, 4), num(a, 5)})
			return moejs.Undefined(), nil
		}},
		{"setTransform", 6, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			if len(a) == 0 {
				st.m = [6]float64{1, 0, 0, 1, 0, 0}
			} else if len(a) == 1 && a[0].IsObject() {
				st.m = e.matrixFromObject(a[0].AsObject())
			} else {
				st.m = [6]float64{num(a, 0), num(a, 1), num(a, 2), num(a, 3), num(a, 4), num(a, 5)}
			}
			return moejs.Undefined(), nil
		}},
		{"resetTransform", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			st.m = [6]float64{1, 0, 0, 1, 0, 0}
			return moejs.Undefined(), nil
		}},
		{"getTransform", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return matrixObject(e.rt.Realm(), st.m), nil
		}},
		{"roundRect", 5, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			r := e.canvasRoundRadius(a, 4)
			seg := canvas.PathSeg{Op: canvas.OpRoundRect, X: num(a, 0), Y: num(a, 1), W: num(a, 2), H: num(a, 3), R: r}
			st.path = append(st.path, seg)
			emit(canvas.Command{Op: canvas.OpRoundRect, X: seg.X, Y: seg.Y, W: seg.W, H: seg.H, R: seg.R})
			return moejs.Undefined(), nil
		}},
		{"measureText", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
			text := ""
			if len(a) > 0 {
				text = a[0].String()
			}
			res := e.rt.Realm().NewObject()
			e.defineValue(res, "width", engine.NumberValue(estimateTextWidth(text, st.fontSize)))
			return engine.ObjectValue(res), nil
		}},
	}
	for _, m := range methods {
		e.defineMethod(obj, m.name, m.arity, m.fn)
	}
	e.installCanvasPixels(obj, st)
	return obj
}

// resolveCanvasSource 从 JS 参数解析 <img> 或 <canvas> 作为 drawImage 数据源。
func (e *MoeEngine) resolveCanvasSource(st *canvasStyle, a []moejs.Value) (image.Image, *canvas.Surface) {
	if len(a) == 0 || !a[0].IsObject() {
		return nil, nil
	}
	n := e.objToNode[a[0].AsObject()]
	if n == nil {
		return nil, nil
	}
	switch n.Tag {
	case "img":
		if e.ImageResolver != nil {
			return e.ImageResolver(n.AttrValue("src")), nil
		}
	case "canvas":
		if n.Canvas != nil && n.Canvas != st.surface {
			cp := canvas.New(n.Canvas.Width, n.Canvas.Height)
			cp.Commands = append([]canvas.Command(nil), n.Canvas.Commands...)
			for id, g := range n.Canvas.Gradients {
				clone := *g
				clone.Stops = append([]canvas.Stop(nil), g.Stops...)
				cp.SetGradient(id, &clone)
			}
			return nil, cp
		}
	}
	return nil, nil
}

func canvasSourceSize(img image.Image, sub *canvas.Surface) (float64, float64) {
	if img != nil {
		b := img.Bounds()
		return float64(b.Dx()), float64(b.Dy())
	}
	if sub != nil {
		return float64(sub.Width), float64(sub.Height)
	}
	return 0, 0
}

// pathBounds 计算当前路径的包围盒，供 clip() 使用。
func pathBounds(segs []canvas.PathSeg) ([4]float64, bool) {
	var minX, minY, maxX, maxY float64
	has := false
	include := func(x, y float64) {
		if !has {
			minX, maxX, minY, maxY = x, x, y, y
			has = true
			return
		}
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
	}
	for _, s := range segs {
		switch s.Op {
		case canvas.OpMoveTo, canvas.OpLineTo:
			include(s.X, s.Y)
		case canvas.OpRect:
			include(s.X, s.Y)
			include(s.X+s.W, s.Y+s.H)
		case canvas.OpArc:
			include(s.X-s.R, s.Y-s.R)
			include(s.X+s.R, s.Y+s.R)
		}
	}
	if !has {
		return [4]float64{}, false
	}
	return [4]float64{minX, minY, maxX - minX, maxY - minY}, maxX > minX && maxY > minY
}

func parseCanvasColor(s string) (canvas.Color, bool) {
	c, ok := css.ParseColor(s)
	if !ok {
		return canvas.Color{}, false
	}
	return canvas.Color{R: c.R, G: c.G, B: c.B, A: c.A}, true
}

func colorCSS(c canvas.Color) string {
	return "rgba(" + strconv.Itoa(int(c.R*255+0.5)) + "," +
		strconv.Itoa(int(c.G*255+0.5)) + "," +
		strconv.Itoa(int(c.B*255+0.5)) + "," +
		strconv.FormatFloat(math.Round(c.A*100)/100, 'f', 2, 64) + ")"
}

func parseCanvasFont(s string, st *canvasStyle) {
	lower := strings.ToLower(s)
	st.bold = strings.Contains(lower, "bold") || strings.Contains(lower, "bolder")
	st.italic = strings.Contains(lower, "italic") || strings.Contains(lower, "oblique")
	st.mono = strings.Contains(lower, "mono")
	for _, field := range strings.Fields(lower) {
		if strings.HasSuffix(field, "px") {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(field, "px"), 64); err == nil && v > 0 {
				st.fontSize = v
			}
			break
		}
	}
}

func fontCSS(st *canvasStyle) string {
	var parts []string
	if st.bold {
		parts = append(parts, "bold")
	}
	if st.italic {
		parts = append(parts, "italic")
	}
	parts = append(parts, strconv.FormatFloat(st.fontSize, 'f', -1, 64)+"px")
	if st.mono {
		parts = append(parts, "monospace")
	} else {
		parts = append(parts, "sans-serif")
	}
	return strings.Join(parts, " ")
}
