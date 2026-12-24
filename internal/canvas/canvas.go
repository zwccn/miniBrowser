// Package canvas 定义与图形库无关的 2D 绘图命令记录，供 JS 桥接写入、
// layout/paint 传递、render 层光栅化。零外部依赖，便于各层引用。
package canvas

import (
	"image"
	"math"
)

// Color 是 RGBA 颜色分量（0~1）。
type Color struct{ R, G, B, A float64 }

// Black 与 White 是 Canvas 2D 的默认填充/描边色。
var (
	Black = Color{0, 0, 0, 1}
	White = Color{1, 1, 1, 1}
)

// Stop 是渐变上的一个色标。
type Stop struct {
	Offset float64
	Color  Color
}

// Gradient 描述线性或径向渐变（HTML Canvas 2D Context §4.2）。
// Linear 时 (X0,Y0)→(X1,Y1) 为起止点；径向时 (X0,Y0,R0) 与 (X1,Y1,R1) 为起止圆。
type Gradient struct {
	Linear     bool
	X0, Y0, R0 float64
	X1, Y1, R1 float64
	Stops      []Stop
}

// AddColorStop 追加色标并保持偏移有序。
func (g *Gradient) AddColorStop(offset float64, c Color) {
	if math.IsNaN(offset) {
		offset = 0
	}
	if offset < 0 {
		offset = 0
	} else if offset > 1 {
		offset = 1
	}
	g.Stops = append(g.Stops, Stop{Offset: offset, Color: c})
}

// Op 是 Canvas 2D 绘图操作类型（子集）。
type Op uint8

const (
	OpFillRect Op = iota
	OpStrokeRect
	OpClearRect
	OpBeginPath
	OpMoveTo
	OpLineTo
	OpArc
	OpRect
	OpClosePath
	OpFill
	OpStroke
	OpFillText
	OpStrokeText
	OpSave
	OpRestore
	OpClipRect
	OpDrawImage
	OpRoundRect
	OpPutImageData
)

// Command 是一条已快照当前绘图状态的 2D 命令。
type Command struct {
	Op                 Op
	X, Y, W, H         float64
	R, Start, End      float64
	Fill, Stroke       Color
	FillGrad           int // Surface.Gradients 的 ID，0 表示使用纯色 Fill
	StrokeGrad         int // 同上，对应 Stroke
	LineWidth          float64
	Alpha              float64
	Text               string
	FontSize           float64
	Bold, Italic, Mono bool

	// OpDrawImage 的图像与源矩形（HasSrc 为 false 时绘制整幅图像）。
	Image          image.Image
	Draw           *Surface // 源为另一个 <canvas> 时的命令快照
	SX, SY, SW, SH float64
	HasSrc         bool

	// Matrix 是命令执行时的 CTM（DOMMatrix 顺序 a,b,c,d,e,f）。
	Matrix    [6]float64
	HasMatrix bool
}

// Surface 保存 <canvas> 的位图尺寸、渐变表与绘图命令序列。
type Surface struct {
	Width, Height int
	Commands      []Command
	Gradients     map[int]*Gradient
	nextGradID    int
	Revision      uint64
}

// New 创建一个指定尺寸的 Canvas 2D 表面。
func New(w, h int) *Surface {
	if w < 1 {
		w = 300
	}
	if h < 1 {
		h = 150
	}
	return &Surface{Width: w, Height: h, Gradients: make(map[int]*Gradient)}
}

// AddGradient 登记渐变并返回 1 起始的 ID。
func (s *Surface) AddGradient(g *Gradient) int {
	if s.Gradients == nil {
		s.Gradients = make(map[int]*Gradient)
	}
	s.nextGradID++
	s.Gradients[s.nextGradID] = g
	return s.nextGradID
}

// SetGradient 按指定 ID 登记渐变（用于复制已有 Surface 的渐变表）。
func (s *Surface) SetGradient(id int, g *Gradient) {
	if s.Gradients == nil {
		s.Gradients = make(map[int]*Gradient)
	}
	s.Gradients[id] = g
	if id > s.nextGradID {
		s.nextGradID = id
	}
}

// GradientByID 查询已登记的渐变。
func (s *Surface) GradientByID(id int) *Gradient {
	if s == nil || s.Gradients == nil {
		return nil
	}
	return s.Gradients[id]
}

// Append 追加一条命令并递增修订号。
func (s *Surface) Append(c Command) {
	s.Commands = append(s.Commands, c)
	s.Revision++
}

// Clear 清空命令序列与画布，保留渐变表（JS 侧 Gradient 对象仍可能引用）。
func (s *Surface) Clear() {
	s.Commands = nil
	s.Revision++
}

// PathSeg 是路径的一段，用于 isPointInPath 的纯几何命中测试。
type PathSeg struct {
	Op                 Op // OpMoveTo / OpLineTo / OpArc / OpRect / OpClosePath
	X, Y, W, H         float64
	R, Start, End      float64
}

// PathPointIn 判断点 (px,py) 是否位于给定路径内（射线法 + 圆弧扇形）。
// 复合路径按各闭合子路径分别判定后取并集，符合 Canvas 2D 非零环绕规则的常见场景。
func PathPointIn(segs []PathSeg, px, py float64) bool {
	var cx, cy float64
	var poly [][2]float64
	var subpaths [][][2]float64
	var arcs []PathSeg
	flush := func() {
		if len(poly) > 0 {
			subpaths = append(subpaths, poly)
			poly = nil
		}
	}
	for _, s := range segs {
		switch s.Op {
		case OpMoveTo:
			flush()
			cx, cy = s.X, s.Y
			poly = append(poly, [2]float64{cx, cy})
		case OpLineTo:
			poly = append(poly, [2]float64{s.X, s.Y})
			cx, cy = s.X, s.Y
		case OpRect:
			flush()
			subpaths = append(subpaths, [][2]float64{
				{s.X, s.Y}, {s.X + s.W, s.Y}, {s.X + s.W, s.Y + s.H}, {s.X, s.Y + s.H},
			})
		case OpRoundRect:
			flush()
			if pointInRoundRect(s, px, py) {
				return true
			}
		case OpArc:
			arcs = append(arcs, s)
		case OpClosePath:
			flush()
		}
	}
	flush()
	for _, sp := range subpaths {
		if pointInPolygon(sp, px, py) {
			return true
		}
	}
	for _, a := range arcs {
		if pointInArc(a, px, py) {
			return true
		}
	}
	return false
}

func pointInPolygon(poly [][2]float64, px, py float64) bool {
	inside := false
	for i, j := 0, len(poly)-1; i < len(poly); {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if (yi > py) != (yj > py) {
			x := (xj-xi)*(py-yi)/(yj-yi) + xi
			if px < x {
				inside = !inside
			}
		}
		j, i = i, i+1
	}
	return inside
}

func pointInRoundRect(s PathSeg, px, py float64) bool {
	if px < s.X || px > s.X+s.W || py < s.Y || py > s.Y+s.H {
		return false
	}
	r := s.R
	if r <= 0 {
		return true
	}
	if r > s.W/2 {
		r = s.W / 2
	}
	if r > s.H/2 {
		r = s.H / 2
	}
	cx, cy := px, py
	switch {
	case px < s.X+r && py < s.Y+r:
		cx, cy = s.X+r, s.Y+r
	case px > s.X+s.W-r && py < s.Y+r:
		cx, cy = s.X+s.W-r, s.Y+r
	case px > s.X+s.W-r && py > s.Y+s.H-r:
		cx, cy = s.X+s.W-r, s.Y+s.H-r
	case px < s.X+r && py > s.Y+s.H-r:
		cx, cy = s.X+r, s.Y+s.H-r
	default:
		return true
	}
	dx, dy := px-cx, py-cy
	return dx*dx+dy*dy <= r*r
}

func pointInArc(a PathSeg, px, py float64) bool {
	dx, dy := px-a.X, py-a.Y
	r := a.R
	if r <= 0 {
		return false
	}
	if dx*dx+dy*dy > r*r {
		return false
	}
	sweep := a.End - a.Start
	for sweep < 0 {
		sweep += 2 * math.Pi
	}
	if sweep >= 2*math.Pi-1e-6 {
		return true
	}
	ang := math.Atan2(dy, dx)
	for ang < a.Start {
		ang += 2 * math.Pi
	}
	for ang > a.Start+2*math.Pi {
		ang -= 2 * math.Pi
	}
	return ang <= a.Start+sweep+1e-6
}
