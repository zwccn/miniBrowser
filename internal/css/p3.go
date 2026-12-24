package css

import (
	"strconv"
	"strings"
)

// applyP3Property 解析 CSS 2.1 Positioned Layout / Float 与
// CSS Flexible Box Layout Module Level 1 (2018-11-06 CR) 的属性子集。
// 这些属性全部不继承；调用方已负责继承处理。
func applyP3Property(s *ComputedStyle, prop, raw string, ctx ResolveCtx) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return
	}
	switch prop {
	case "position":
		switch v {
		case "static", "relative", "absolute", "fixed", "sticky":
			s.Position = v
		}
	case "overflow", "overflow-x", "overflow-y":
		switch v {
		case "visible", "hidden", "auto", "scroll":
			s.Overflow = v
		}
	case "inset":
		// inset 是 top/right/bottom/left 的简写（CSS Positioned Layout L3），
		// 遵循 1/2/3/4 值规则，允许负值（如 inset:-26px 扩展绝对定位盒）。
		fields := strings.Fields(v)
		if len(fields) >= 1 && len(fields) <= 4 {
			var ls []Length
			ok := true
			for _, f := range fields {
				l, good := parseSignedLength(f)
				if !good {
					ok = false
					break
				}
				ls = append(ls, l)
			}
			if ok {
				switch len(ls) {
				case 1:
					s.Top, s.Right, s.Bottom, s.Left = ls[0], ls[0], ls[0], ls[0]
				case 2:
					s.Top, s.Right, s.Bottom, s.Left = ls[0], ls[1], ls[0], ls[1]
				case 3:
					s.Top, s.Right, s.Bottom, s.Left = ls[0], ls[1], ls[2], ls[1]
				case 4:
					s.Top, s.Right, s.Bottom, s.Left = ls[0], ls[1], ls[2], ls[3]
				}
			}
		}
	case "top", "right", "bottom", "left":
		if l, ok := parseSignedLength(v); ok {
			switch prop {
			case "top":
				s.Top = l
			case "right":
				s.Right = l
			case "bottom":
				s.Bottom = l
			case "left":
				s.Left = l
			}
		}
	case "z-index":
		if n, err := strconv.Atoi(v); err == nil {
			s.ZIndex = n
			s.ZIndexAuto = false
		} else if v == "auto" {
			s.ZIndexAuto = true
			s.ZIndex = 0
		}
	case "float":
		switch v {
		case "none", "left", "right":
			s.Float = v
		}
	case "clear":
		switch v {
		case "none", "left", "right", "both":
			s.Clear = v
		}
	case "flex-direction":
		switch v {
		case "row", "row-reverse", "column", "column-reverse":
			s.FlexDirection = v
		}
	case "flex-wrap":
		switch v {
		case "nowrap", "wrap", "wrap-reverse":
			s.FlexWrap = v
		}
	case "flex-flow":
		applyFlexFlow(s, v)
	case "justify-content":
		if validJustify(v) {
			s.JustifyContent = v
		}
	case "align-items":
		if validAlign(v) {
			s.AlignItems = v
		}
	case "align-content":
		if validAlignContent(v) {
			s.AlignContent = v
		}
	case "align-self":
		if v == "auto" || validAlign(v) {
			s.AlignSelf = v
		}
	case "flex-grow":
		if f, ok := parseCSSFloat(v); ok && f >= 0 {
			s.FlexGrow = f
		}
	case "flex-shrink":
		if f, ok := parseCSSFloat(v); ok && f >= 0 {
			s.FlexShrink = f
		}
	case "flex-basis":
		if v == "content" {
			s.FlexBasis = AutoLength()
		} else if l, ok := parseLength(v); ok {
			s.FlexBasis = l
		}
	case "flex":
		applyFlexShorthand(s, v)
	case "order":
		if n, err := strconv.Atoi(v); err == nil {
			s.Order = n
		}
	case "gap":
		fields := strings.Fields(v)
		if len(fields) >= 1 {
			if l, ok := parseLength(fields[0]); ok {
				s.RowGap = l
			}
		}
		if len(fields) >= 2 {
			if l, ok := parseLength(fields[1]); ok {
				s.ColumnGap = l
			}
		} else if len(fields) == 1 {
			s.ColumnGap = s.RowGap
		}
	case "row-gap":
		if l, ok := parseLength(v); ok {
			s.RowGap = l
		}
	case "column-gap":
		if l, ok := parseLength(v); ok {
			s.ColumnGap = l
		}
	}
}

// parseSignedLength 解析允许负值的偏移量（top/right/bottom/left）。
func parseSignedLength(s string) (Length, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "auto" {
		return AutoLength(), true
	}
	if strings.HasSuffix(s, "px") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
		return Length{Val: v, Unit: "px"}, err == nil
	}
	if strings.HasSuffix(s, "pt") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "pt"), 64)
		return Length{Val: v, Unit: "pt"}, err == nil
	}
	if strings.HasSuffix(s, "rem") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "rem"), 64)
		return Length{Val: v, Unit: "rem"}, err == nil
	}
	if strings.HasSuffix(s, "em") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "em"), 64)
		return Length{Val: v, Unit: "em"}, err == nil
	}
	if strings.HasSuffix(s, "vh") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "vh"), 64)
		return Length{Val: v, Unit: "vh"}, err == nil
	}
	if strings.HasSuffix(s, "vw") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "vw"), 64)
		return Length{Val: v, Unit: "vw"}, err == nil
	}
	if strings.HasSuffix(s, "%") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		return Length{Val: v, Unit: "%"}, err == nil
	}
	if f, ok := parseCSSFloat(s); ok {
		return Px(f), true
	}
	return Length{}, false
}

func applyFlexFlow(s *ComputedStyle, v string) {
	for _, tok := range strings.Fields(v) {
		switch tok {
		case "row", "row-reverse", "column", "column-reverse":
			s.FlexDirection = tok
		case "nowrap", "wrap", "wrap-reverse":
			s.FlexWrap = tok
		}
	}
}

// applyFlexShorthand 解析 flex: <grow> <shrink>? <basis>?，
// 以及 none / auto / initial 关键字（CSS Flexbox L1 §7.1）。
func applyFlexShorthand(s *ComputedStyle, v string) {
	switch v {
	case "none":
		s.FlexGrow, s.FlexShrink, s.FlexBasis = 0, 0, AutoLength()
		return
	case "auto":
		s.FlexGrow, s.FlexShrink, s.FlexBasis = 1, 1, AutoLength()
		return
	case "initial":
		s.FlexGrow, s.FlexShrink, s.FlexBasis = 0, 1, AutoLength()
		return
	}
	fields := strings.Fields(v)
	// CSS Flexbox L1 §7.1：单个无单位数字 <number> 等价于 <number> 1 0%。
	if len(fields) == 1 {
		if num, ok := parseCSSFloat(fields[0]); ok && num >= 0 {
			s.FlexGrow = num
			s.FlexShrink = 1
			s.FlexBasis = Length{Val: 0, Unit: "%"}
			return
		}
	}
	growSet, shrinkSet, basisSet := false, false, false
	for _, f := range fields {
		if !basisSet && isFlexBasisToken(f) {
			if l, ok := parseLength(f); ok {
				s.FlexBasis = l
				basisSet = true
				continue
			}
		}
		if num, ok := parseCSSFloat(f); ok && num >= 0 {
			if !growSet {
				s.FlexGrow = num
				growSet = true
			} else if !shrinkSet {
				s.FlexShrink = num
				shrinkSet = true
			}
		}
	}
	if !basisSet {
		s.FlexBasis = AutoLength()
	}
	if !shrinkSet && growSet {
		s.FlexShrink = 1
	}
}

func validJustify(v string) bool {
	switch v {
	case "flex-start", "flex-end", "center", "space-between", "space-around", "space-evenly",
		"start", "end", "left", "right", "normal", "stretch":
		return true
	}
	return false
}

func validAlign(v string) bool {
	switch v {
	case "stretch", "flex-start", "flex-end", "center", "baseline", "start", "end", "self-start", "self-end":
		return true
	}
	return false
}

func validAlignContent(v string) bool {
	switch v {
	case "stretch", "flex-start", "flex-end", "center", "space-between", "space-around", "space-evenly",
		"start", "end", "normal":
		return true
	}
	return false
}

// isFlexBasisToken 判断 flex 简写中的某一项是否为 flex-basis（带单位或 auto）。
// 无单位数字按 CSS 语法优先作为 flex-grow / flex-shrink。
func isFlexBasisToken(s string) bool {
	if s == "auto" || s == "content" {
		return true
	}
	for _, unit := range []string{"px", "pt", "em", "rem", "%", "vw", "vh"} {
		if strings.HasSuffix(s, unit) {
			return true
		}
	}
	return false
}
