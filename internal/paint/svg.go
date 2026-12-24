package paint

import (
	"math"
	"strconv"
	"strings"

	"gobrowser/internal/canvas"
	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

// BuildSVG 把内联 SVG 的常用子集（path 直线命令 / circle / line / rect / polyline）
// 按 viewBox 映射到 w×h 的 canvas.Surface 绘图命令，复用 Canvas 2D 光栅化管线。
func BuildSVG(n *dom.Node, w, h float64, currentColor css.Color) *canvas.Surface {
	sw, sh := int(math.Ceil(w)), int(math.Ceil(h))
	if sw < 1 {
		sw = 1
	}
	if sh < 1 {
		sh = 1
	}
	s := canvas.New(sw, sh)
	s.Commands = nil // 不含默认 Clear

	minX, minY, vw, vh := 0.0, 0.0, w, h
	if vb := strings.Fields(strings.ReplaceAll(n.AttrValue("viewbox"), ",", " ")); len(vb) == 4 {
		a, e1 := strconv.ParseFloat(vb[0], 64)
		b, e2 := strconv.ParseFloat(vb[1], 64)
		c, e3 := strconv.ParseFloat(vb[2], 64)
		d, e4 := strconv.ParseFloat(vb[3], 64)
		if e1 == nil && e2 == nil && e3 == nil && e4 == nil && c > 0 && d > 0 {
			minX, minY, vw, vh = a, b, c, d
		}
	}
	sx, sy := float64(sw)/vw, float64(sh)/vh
	// preserveAspectRatio 默认 xMidYMid meet：等比缩放并居中
	scale := math.Min(sx, sy)
	offX, offY := (float64(sw)-vw*scale)/2, (float64(sh)-vh*scale)/2
	tx := func(x float64) float64 { return offX + (x-minX)*scale }
	ty := func(y float64) float64 { return offY + (y-minY)*scale }

	rootOpacity := svgOpacity(n.AttrValue("opacity"))
	inheritStroke := svgColor(n.AttrValue("stroke"), toCanvasColor(currentColor))
	inheritFill := svgColor(n.AttrValue("fill"), canvas.Color{})
	baseStrokeW := svgFloat(n.AttrValue("stroke-width"), 1)

	base := canvas.Command{Alpha: rootOpacity}
	var walk func(*dom.Node, float64, canvas.Color, canvas.Color)
	walk = func(node *dom.Node, swBase float64, strokeCol, fillCol canvas.Color) {
		if node == nil {
			return
		}
		stroke := svgColor(node.Attr["stroke"], strokeCol)
		fill := svgColor(node.Attr["fill"], fillCol)
		strokeW := svgFloat(node.Attr["stroke-width"], swBase)
		alpha := rootOpacity * svgOpacity(node.Attr["opacity"])
		cmd := base
		cmd.Alpha = alpha
		cmd.Fill, cmd.Stroke, cmd.LineWidth = fill, stroke, strokeW

		switch node.Tag {
		case "path":
			pc := cmd
			pc.Stroke.A *= svgOpacity(node.Attr["stroke-opacity"])
			pc.Fill.A *= svgOpacity(node.Attr["fill-opacity"])
			svgPath(s, node.Attr["d"], tx, ty, pc)
		case "circle":
			cx := svgFloat(node.Attr["cx"], 0)
			cy := svgFloat(node.Attr["cy"], 0)
			r := svgFloat(node.Attr["r"], 0)
			if r > 0 {
				cmd.Alpha *= svgOpacity(node.Attr["fill-opacity"])
				s.Append(canvas.Command{Op: canvas.OpBeginPath, Alpha: alpha})
				s.Append(canvas.Command{Op: canvas.OpArc, X: tx(cx), Y: ty(cy), R: r * scale, Start: 0, End: 2 * math.Pi, Alpha: alpha})
				s.Append(canvas.Command{Op: canvas.OpClosePath, Alpha: alpha})
				if fill.A > 0 {
					c := cmd
					c.Op = canvas.OpFill
					c.Alpha *= svgOpacity(node.Attr["fill-opacity"])
					s.Append(c)
				}
				if stroke.A > 0 && strokeW > 0 {
					c := cmd
					c.Op = canvas.OpStroke
					c.Alpha *= svgOpacity(node.Attr["stroke-opacity"])
					c.LineWidth = strokeW * scale
					s.Append(c)
				}
			}
		case "line":
			x1, y1 := svgFloat(node.Attr["x1"], 0), svgFloat(node.Attr["y1"], 0)
			x2, y2 := svgFloat(node.Attr["x2"], 0), svgFloat(node.Attr["y2"], 0)
			s.Append(canvas.Command{Op: canvas.OpBeginPath, Alpha: alpha})
			s.Append(canvas.Command{Op: canvas.OpMoveTo, X: tx(x1), Y: ty(y1), Alpha: alpha})
			s.Append(canvas.Command{Op: canvas.OpLineTo, X: tx(x2), Y: ty(y2), Alpha: alpha})
			if stroke.A > 0 && strokeW > 0 {
				c := cmd
				c.Op = canvas.OpStroke
				c.Alpha *= svgOpacity(node.Attr["stroke-opacity"])
				c.LineWidth = strokeW * scale
				s.Append(c)
			}
		case "rect":
			x, y := svgFloat(node.Attr["x"], 0), svgFloat(node.Attr["y"], 0)
			rw, rh := svgFloat(node.Attr["width"], 0), svgFloat(node.Attr["height"], 0)
			if rw > 0 && rh > 0 {
				s.Append(canvas.Command{Op: canvas.OpBeginPath, Alpha: alpha})
				s.Append(canvas.Command{Op: canvas.OpRect, X: tx(x), Y: ty(y), W: rw * scale, H: rh * scale, Alpha: alpha})
				if fill.A > 0 {
					c := cmd
					c.Op = canvas.OpFill
					c.Alpha *= svgOpacity(node.Attr["fill-opacity"])
					s.Append(c)
				}
				if stroke.A > 0 && strokeW > 0 {
					c := cmd
					c.Op = canvas.OpStroke
					c.Alpha *= svgOpacity(node.Attr["stroke-opacity"])
					c.LineWidth = strokeW * scale
					s.Append(c)
				}
			}
		}
		for _, ch := range node.Children {
			walk(ch, strokeW, stroke, fill)
		}
	}
	walk(n, baseStrokeW, inheritStroke, inheritFill)
	return s
}

// svgPath 解析 SVG path 的 d 属性（M/m/L/l/H/h/V/v/Z/z，以及 C/c/Q/q 近似为直线）。
func svgPath(s *canvas.Surface, d string, tx, ty func(float64) float64, cmd canvas.Command) {
	tokens := tokenizePath(d)
	i := 0
	var curX, curY, startX, startY float64
	prevCmd := byte(0)
	flush := func() {
		if cmd.Fill.A > 0 {
			c := cmd
			c.Op = canvas.OpFill
			s.Append(c)
		}
		if cmd.Stroke.A > 0 && cmd.LineWidth > 0 {
			c := cmd
			c.Op = canvas.OpStroke
			c.LineWidth *= scaleFrom(tx, ty)
			s.Append(c)
		}
	}
	atSubpathEnd := func() bool {
		return i >= len(tokens) || tokens[i] == "M" || tokens[i] == "m"
	}
	for i < len(tokens) {
		if isPathCommand(tokens[i]) {
			prevCmd = tokens[i][0]
			i++
			if prevCmd == 'Z' || prevCmd == 'z' {
				s.Append(canvas.Command{Op: canvas.OpClosePath, Alpha: cmd.Alpha})
				curX, curY = startX, startY
				if atSubpathEnd() {
					flush()
				}
				continue
			}
		}
		if prevCmd == 0 || i >= len(tokens) {
			break
		}
		op := prevCmd
		rel := op >= 'a' && op <= 'z'
		upper := op
		if rel {
			upper = op - ('a' - 'A')
		}
		switch upper {
		case 'M', 'L', 'T':
			if i+1 >= len(tokens) {
				return
			}
			x, e1 := strconv.ParseFloat(tokens[i], 64)
			y, e2 := strconv.ParseFloat(tokens[i+1], 64)
			if e1 != nil || e2 != nil {
				return
			}
			i += 2
			if rel {
				x, y = curX+x, curY+y
			}
			if upper == 'M' {
				s.Append(canvas.Command{Op: canvas.OpBeginPath, Alpha: cmd.Alpha})
				s.Append(canvas.Command{Op: canvas.OpMoveTo, X: tx(x), Y: ty(y), Alpha: cmd.Alpha})
				startX, startY = x, y
				prevCmd = 'L' // 后续隐式坐标对为 LineTo
				if rel {
					prevCmd = 'l'
				}
			} else {
				s.Append(canvas.Command{Op: canvas.OpLineTo, X: tx(x), Y: ty(y), Alpha: cmd.Alpha})
			}
			curX, curY = x, y
		case 'H':
			x, err := strconv.ParseFloat(tokens[i], 64)
			if err != nil {
				return
			}
			i++
			if rel {
				x += curX
			}
			s.Append(canvas.Command{Op: canvas.OpLineTo, X: tx(x), Y: ty(curY), Alpha: cmd.Alpha})
			curX = x
		case 'V':
			y, err := strconv.ParseFloat(tokens[i], 64)
			if err != nil {
				return
			}
			i++
			if rel {
				y += curY
			}
			s.Append(canvas.Command{Op: canvas.OpLineTo, X: tx(curX), Y: ty(y), Alpha: cmd.Alpha})
			curY = y
		case 'C', 'S', 'Q':
			// 贝塞尔控制点与终点：近似为到终点的直线（图标多为短段）。
			n := 6
			if upper == 'Q' {
				n = 4
			}
			if i+n > len(tokens) {
				return
			}
			vals := make([]float64, n)
			ok := true
			for k := 0; k < n; k++ {
				v, err := strconv.ParseFloat(tokens[i+k], 64)
				if err != nil {
					ok = false
					break
				}
				vals[k] = v
			}
			if !ok {
				return
			}
			i += n
			x, y := vals[n-2], vals[n-1]
			if rel {
				x, y = curX+x, curY+y
			}
			s.Append(canvas.Command{Op: canvas.OpLineTo, X: tx(x), Y: ty(y), Alpha: cmd.Alpha})
			curX, curY = x, y
		default:
			return
		}
		// 到达末尾或下一个 M/m（新子路径）时提交当前路径的 fill/stroke。
		if atSubpathEnd() {
			flush()
		}
	}
}

func scaleFrom(tx, ty func(float64) float64) float64 {
	return tx(1) - tx(0)
}

func isPathCommand(s string) bool {
	return len(s) == 1 && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z'))
}

// tokenizePath 把 d 属性拆为命令字母与数字 token（含负数与科学计数法）。
func tokenizePath(d string) []string {
	var out []string
	i := 0
	for i < len(d) {
		c := d[i]
		if c == ',' || c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			i++
			continue
		}
		if isPathCommand(string(c)) {
			out = append(out, string(c))
			i++
			continue
		}
		j := i
		if c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9') {
			// 数字内部仅在指数符号（e/E）后可跟 +/-；否则紧邻的 +/- 是下一个数的符号。
			j++
			for j < len(d) {
				ch := d[j]
				if (ch >= '0' && ch <= '9') || ch == '.' {
					j++
					continue
				}
				if (ch == 'e' || ch == 'E') && j+1 < len(d) {
					next := d[j+1]
					if (next >= '0' && next <= '9') || next == '+' || next == '-' {
						j += 2
						continue
					}
				}
				break
			}
			out = append(out, d[i:j])
			i = j
			continue
		}
		i++
	}
	return out
}

func svgFloat(s string, def float64) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "px"))
	if s == "" {
		return def
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return def
	}
	return v
}

func svgOpacity(s string) float64 {
	if s == "" {
		return 1
	}
	v := svgFloat(s, 1)
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func toCanvasColor(c css.Color) canvas.Color {
	return canvas.Color{R: c.R, G: c.G, B: c.B, A: c.A}
}

func svgColor(s string, def canvas.Color) canvas.Color {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "currentcolor" {
		return def
	}
	if c, ok := css.ParseColor(s); ok {
		return canvas.Color{R: c.R, G: c.G, B: c.B, A: c.A}
	}
	return def
}
