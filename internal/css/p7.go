package css

import "strings"

// applyP7Property 应用 P7-A 新增的 CSS 属性（Chrome 109 高频子集）。
func applyP7Property(s *ComputedStyle, prop, raw string, ctx ResolveCtx) {
	v := strings.TrimSpace(raw)
	switch prop {
	case "min-height":
		if l, ok := parseLength(v); ok {
			s.MinHeight = l
		}
	case "max-height":
		if l, ok := parseLength(v); ok {
			s.MaxHeight = l
		}
	case "text-indent":
		if l, ok := parseLength(v); ok {
			s.TextIndent = l
		}
	case "letter-spacing":
		if l, ok := parseLength(v); ok {
			s.LetterSpacing = l
		}
	case "word-spacing":
		if l, ok := parseLength(v); ok {
			s.WordSpacing = l
		}
	case "text-overflow":
		low := strings.ToLower(v)
		if low == "ellipsis" || low == "clip" {
			s.TextOverflow = low
		}
	case "text-transform":
		switch strings.ToLower(v) {
		case "none", "uppercase", "lowercase", "capitalize":
			s.TextTransform = strings.ToLower(v)
		}
	case "word-break":
		switch strings.ToLower(v) {
		case "normal", "break-all", "keep-all":
			s.WordBreak = strings.ToLower(v)
		}
	case "overflow-wrap", "word-wrap":
		switch strings.ToLower(v) {
		case "normal", "break-word", "anywhere":
			s.OverflowWrap = strings.ToLower(v)
		}
	case "box-shadow":
		s.Shadows = ParseShadows(v)
	case "text-shadow":
		s.TextShadows = ParseShadows(v)
	case "background-image", "background-size", "background-position", "background-repeat",
		"background-clip", "background-origin", "-webkit-background-clip":
		applyBackgroundProperty(s, prop, v)
	case "outline":
		fields := strings.Fields(v)
		for _, f := range fields {
			low := strings.ToLower(f)
			if validBorderStyle(low) {
				s.OutlineStyle = low
				continue
			}
			if l, ok := parseLength(low); ok {
				s.OutlineWidth = l.Resolve(ctx)
				continue
			}
			if col, ok := ParseColor(f); ok {
				s.OutlineColor = col
			}
		}
		if s.OutlineStyle == "none" {
			s.OutlineWidth = 0
		} else if s.OutlineWidth == 0 {
			s.OutlineWidth = 3 // medium
		}
	case "outline-width":
		if l, ok := parseLength(v); ok {
			s.OutlineWidth = l.Resolve(ctx)
		}
	case "outline-style":
		if validBorderStyle(v) {
			s.OutlineStyle = strings.ToLower(v)
		}
	case "outline-color":
		if col, ok := ParseColor(v); ok {
			s.OutlineColor = col
		} else if strings.EqualFold(v, "invert") {
			s.OutlineColor = Color{0, 0, 0, 1}
		}
	case "outline-offset":
		if l, ok := parseLength(v); ok {
			s.OutlineOffset = l.Resolve(ctx)
		}
	case "accent-color":
		if strings.EqualFold(v, "auto") {
			s.HasAccentColor = false
		} else if col, ok := ParseColor(v); ok {
			s.AccentColor = col
			s.HasAccentColor = true
		}
	case "cursor":
		low := strings.ToLower(v)
		switch low {
		case "auto", "default", "pointer", "text", "move", "wait", "help", "not-allowed", "grab", "grabbing", "crosshair", "progress":
			s.Cursor = low
		}
	case "aspect-ratio":
		low := strings.ToLower(v)
		if low == "auto" || low == "" {
			s.AspectRatio = 0
			break
		}
		parts := strings.Split(low, "/")
		if len(parts) == 1 {
			if f, ok := parseCSSFloat(parts[0]); ok && f > 0 {
				s.AspectRatio = f
			}
		} else if len(parts) == 2 {
			w, ok1 := parseCSSFloat(strings.TrimSpace(parts[0]))
			h, ok2 := parseCSSFloat(strings.TrimSpace(parts[1]))
			if ok1 && ok2 && w > 0 && h > 0 {
				s.AspectRatio = w / h
			}
		}
	case "scroll-behavior":
		low := strings.ToLower(v)
		if low == "auto" || low == "smooth" {
			s.ScrollBehavior = low
		}
	case "scroll-snap-type":
		low := strings.ToLower(v)
		if low == "none" {
			s.ScrollSnapType = "none"
			break
		}
		parts := strings.Fields(low)
		if len(parts) > 0 && (parts[0] == "x" || parts[0] == "y" || parts[0] == "both") {
			strict := "proximity"
			if len(parts) > 1 && parts[1] == "mandatory" {
				strict = "mandatory"
			}
			s.ScrollSnapType = parts[0] + " " + strict
		}
	case "scroll-snap-align":
		low := strings.ToLower(v)
		if low == "none" || low == "start" || low == "center" || low == "end" {
			s.ScrollSnapAlign = low
		}
	case "scroll-padding", "scroll-margin":
		if e, ok := parseEdges(strings.Fields(v)); ok {
			r := e.Resolve(ctx)
			if prop == "scroll-padding" {
				s.ScrollPadding = r
			} else {
				s.ScrollMargin = r
			}
		}
	case "scroll-padding-top", "scroll-margin-top":
		if l, ok := parseLength(v); ok {
			if prop == "scroll-padding-top" {
				s.ScrollPadding.Top = l.Resolve(ctx)
			} else {
				s.ScrollMargin.Top = l.Resolve(ctx)
			}
		}
	case "scroll-padding-bottom", "scroll-margin-bottom":
		if l, ok := parseLength(v); ok {
			if prop == "scroll-padding-bottom" {
				s.ScrollPadding.Bottom = l.Resolve(ctx)
			} else {
				s.ScrollMargin.Bottom = l.Resolve(ctx)
			}
		}
	case "scroll-padding-left", "scroll-margin-left":
		if l, ok := parseLength(v); ok {
			if prop == "scroll-padding-left" {
				s.ScrollPadding.Left = l.Resolve(ctx)
			} else {
				s.ScrollMargin.Left = l.Resolve(ctx)
			}
		}
	case "scroll-padding-right", "scroll-margin-right":
		if l, ok := parseLength(v); ok {
			if prop == "scroll-padding-right" {
				s.ScrollPadding.Right = l.Resolve(ctx)
			} else {
				s.ScrollMargin.Right = l.Resolve(ctx)
			}
		}
	case "transform":
		s.TransformBase = v
	case "translate":
		s.TransTranslate = v
	case "rotate":
		s.TransRotate = v
	case "scale":
		s.TransScale = v
	case "transform-origin":
		s.TransformOriginX, s.TransformOriginY = ParseTransformOrigin(v)
		s.HasTransformOrigin = true
	case "mix-blend-mode":
		low := strings.ToLower(v)
		switch low {
		case "normal", "multiply", "screen", "overlay", "darken", "lighten":
			s.MixBlendMode = low
		}
	case "isolation":
		low := strings.ToLower(v)
		if low == "auto" || low == "isolate" {
			s.Isolation = low
		}
	case "filter", "backdrop-filter":
		if strings.EqualFold(v, "none") {
			s.Filter = ""
		} else if prop == "filter" {
			s.Filter = v
		}
	}
}

// TransformMatrix 按元素 border box 尺寸解析最终 2D 变换矩阵。
func (s ComputedStyle) TransformMatrix(refW, refH float64) (Matrix2D, bool) {
	ctx := ResolveCtx{
		FontSize: s.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600,
		ContainingW: refW, ContainingH: refH,
	}
	m := ParseIndependentTransforms(s.TransTranslate, s.TransRotate, s.TransScale, ctx, refW, refH)
	if list := strings.TrimSpace(s.TransformBase); list != "" {
		m = m.Mul(ParseTransformList(list, ctx, refW, refH))
	}
	if m.isIdentity() {
		return identityMatrix, false
	}
	return m, true
}

// TransformOrigin 返回相对元素 border box 左上角的原点绝对坐标。
func (s ComputedStyle) TransformOrigin(refW, refH float64) (float64, float64) {
	ctx := ResolveCtx{FontSize: s.FontSize, RootFontSize: 16, ViewportW: 800, ViewportH: 600,
		ContainingW: refW, ContainingH: refH}
	return resolveAxisLength(s.TransformOriginX, ctx, refW), resolveAxisLength(s.TransformOriginY, ctx, refH)
}

func resolveAxisLength(l Length, ctx ResolveCtx, ref float64) float64 {
	if l.Unit == "%" {
		return l.Val / 100 * ref
	}
	return l.Resolve(ctx)
}
