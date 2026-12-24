package css

import (
	"math"
	"strconv"
	"strings"
)

// Matrix2D 为 CSS 2D 仿射变换矩阵 [a, b, c, d, tx, ty]：
// x' = a*x + c*y + tx, y' = b*x + d*y + ty（与 Canvas 2D DOMMatrix 顺序一致）。
type Matrix2D [6]float64

var identityMatrix = Matrix2D{1, 0, 0, 1, 0, 0}

func (m Matrix2D) isIdentity() bool {
	return m == identityMatrix
}

// Mul 返回 m1 * m2（先应用 m2 再应用 m1）。
func (m1 Matrix2D) Mul(m2 Matrix2D) Matrix2D {
	return Matrix2D{
		m1[0]*m2[0] + m1[2]*m2[1],
		m1[1]*m2[0] + m1[3]*m2[1],
		m1[0]*m2[2] + m1[2]*m2[3],
		m1[1]*m2[2] + m1[3]*m2[3],
		m1[0]*m2[4] + m1[2]*m2[5] + m1[4],
		m1[1]*m2[4] + m1[3]*m2[5] + m1[5],
	}
}

func translationMatrix(tx, ty float64) Matrix2D {
	return Matrix2D{1, 0, 0, 1, tx, ty}
}

func scaleMatrix(sx, sy float64) Matrix2D {
	return Matrix2D{sx, 0, 0, sy, 0, 0}
}

func rotationMatrix(deg float64) Matrix2D {
	rad := deg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	return Matrix2D{c, s, -s, c, 0, 0}
}

func skewMatrix(ax, ay float64) Matrix2D {
	return Matrix2D{
		1, math.Tan(ay * math.Pi / 180),
		math.Tan(ax * math.Pi / 180), 1, 0, 0,
	}
}

// AroundOrigin 将矩阵包装为围绕 (ox, oy) Origin 的变换：T(o) * m * T(-o)。
func (m Matrix2D) AroundOrigin(ox, oy float64) Matrix2D {
	return translationMatrix(ox, oy).Mul(m).Mul(translationMatrix(-ox, -oy))
}

// Apply 将仿射矩阵作用于点 (x, y)，返回变换后的坐标。
func (m Matrix2D) Apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// Inverse 返回 2D 仿射矩阵的逆矩阵；行列式接近 0（不可逆）时返回 ok=false。
func (m Matrix2D) Inverse() (Matrix2D, bool) {
	det := m[0]*m[3] - m[1]*m[2]
	if math.Abs(det) < 1e-10 {
		return identityMatrix, false
	}
	inv := 1 / det
	return Matrix2D{
		m[3] * inv,
		-m[1] * inv,
		-m[2] * inv,
		m[0] * inv,
		(m[2]*m[5] - m[3]*m[4]) * inv,
		(m[1]*m[4] - m[0]*m[5]) * inv,
	}, true
}


// applyTransformFunction 解析单个 CSS transform 函数并左乘到 acc。
func applyTransformFunction(acc Matrix2D, fn, args string, ctx ResolveCtx, refW, refH float64) Matrix2D {
	parts := splitCommas(args)
	nums := func(i int, def float64) float64 {
		if i >= len(parts) {
			return def
		}
		return parseTransformNumber(strings.TrimSpace(parts[i]), ctx, refW, refH, def)
	}
	switch fn {
	case "matrix":
		if len(parts) != 6 {
			return acc
		}
		var v [6]float64
		for i := 0; i < 6; i++ {
			f, err := strconv.ParseFloat(strings.TrimSpace(parts[i]), 64)
			if err != nil {
				return acc
			}
			v[i] = f
		}
		return acc.Mul(Matrix2D(v))
	case "translate":
		return acc.Mul(translationMatrix(nums(0, 0), nums(1, 0)))
	case "translatex":
		return acc.Mul(translationMatrix(nums(0, 0), 0))
	case "translatey":
		return acc.Mul(translationMatrix(0, nums(0, 0)))
	case "scale":
		sx := nums(0, 1)
		sy := sx
		if len(parts) > 1 {
			sy = nums(1, 1)
		}
		return acc.Mul(scaleMatrix(sx, sy))
	case "scalex":
		return acc.Mul(scaleMatrix(nums(0, 1), 1))
	case "scaley":
		return acc.Mul(scaleMatrix(1, nums(0, 1)))
	case "rotate":
		return acc.Mul(rotationMatrix(parseAngle(strings.TrimSpace(args))))
	case "skewx":
		return acc.Mul(skewMatrix(parseAngle(strings.TrimSpace(args)), 0))
	case "skewy":
		return acc.Mul(skewMatrix(0, parseAngle(strings.TrimSpace(args))))
	}
	return acc
}

func parseAngle(s string) float64 {
	low := strings.ToLower(strings.TrimSpace(s))
	if strings.HasSuffix(low, "deg") {
		v, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(low, "deg")), 64)
		return v
	}
	if strings.HasSuffix(low, "rad") {
		v, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(low, "rad")), 64)
		return v * 180 / math.Pi
	}
	if strings.HasSuffix(low, "turn") {
		v, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(low, "turn")), 64)
		return v * 360
	}
	v, _ := strconv.ParseFloat(low, 64)
	return v
}

func parseTransformNumber(s string, ctx ResolveCtx, refW, refH, def float64) float64 {
	return parseTransformValue(s, ctx, refW, def)
}

func parseTransformValue(s string, ctx ResolveCtx, ref, def float64) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return def
	}
	if strings.HasSuffix(s, "%") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err == nil {
			return v / 100 * ref
		}
	}
	if l, ok := parseLength(s); ok {
		return l.Resolve(ctx)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return def
	}
	return v
}

// ParseIndependentTransforms 解析 CSS Transforms Level 2 的独立属性 translate / rotate / scale。
// 按规范顺序组合：translate → rotate → scale（再与 transform 左乘）。
func ParseIndependentTransforms(trans, rot, scl string, ctx ResolveCtx, refW, refH float64) Matrix2D {
	m := identityMatrix
	if v := strings.TrimSpace(trans); v != "" && !strings.EqualFold(v, "none") {
		fields := strings.Fields(v)
		var tx, ty float64
		if len(fields) > 0 {
			tx = parseTransformValue(fields[0], ctx, refW, 0)
		}
		if len(fields) > 1 {
			ty = parseTransformValue(fields[1], ctx, refH, 0)
		}
		m = m.Mul(translationMatrix(tx, ty))
	}
	if v := strings.TrimSpace(rot); v != "" && !strings.EqualFold(v, "none") {
		fields := strings.Fields(v)
		axis2D := true
		if len(fields) > 1 {
			axis2D = strings.EqualFold(fields[len(fields)-1], "z")
		}
		if axis2D {
			m = m.Mul(rotationMatrix(parseAngle(fields[0])))
		}
	}
	if v := strings.TrimSpace(scl); v != "" && !strings.EqualFold(v, "none") {
		fields := strings.Fields(v)
		sx := parseTransformValue(fields[0], ctx, refW, 1)
		sy := sx
		if len(fields) > 1 {
			sy = parseTransformValue(fields[1], ctx, refH, 1)
		}
		m = m.Mul(scaleMatrix(sx, sy))
	}
	return m
}

// ParseTransformList 解析 CSS transform 函数列表（transform / translate / rotate / scale）。
func ParseTransformList(s string, ctx ResolveCtx, refW, refH float64) Matrix2D {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") {
		return identityMatrix
	}
	acc := identityMatrix
	pos := 0
	for pos < len(s) {
		open := strings.IndexByte(s[pos:], '(')
		if open < 0 {
			break
		}
		open += pos
		name := strings.ToLower(strings.TrimSpace(s[pos:open]))
		end := matchingParen(s, open)
		if end < 0 || end >= len(s) {
			break
		}
		acc = applyTransformFunction(acc, name, s[open+1:end], ctx, refW, refH)
		pos = end + 1
	}
	return acc
}

// ParseTransformOrigin 解析 transform-origin（一个或两个值，默认 50% 50%）。
func ParseTransformOrigin(s string) (Length, Length) {
	defX := Length{Val: 50, Unit: "%"}
	defY := Length{Val: 50, Unit: "%"}
	parts := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	if len(parts) == 0 {
		return defX, defY
	}
	toLen := func(p string) (Length, bool) {
		switch p {
		case "left", "top":
			return Px(0), true
		case "center":
			return defX, true
		case "right", "bottom":
			return Length{Val: 100, Unit: "%"}, true
		}
		return parseLength(p)
	}
	x, ok := toLen(parts[0])
	if !ok {
		x = defX
	}
	y := defY
	if len(parts) > 1 {
		if v, ok := toLen(parts[1]); ok {
			y = v
		}
	}
	return x, y
}
