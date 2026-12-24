package css

import "strings"

// normalizeLogicalDecls 把 CSS Logical Properties Level 1 的 inline/block 属性
// 映射为物理属性（当前仅支持水平书写模式 horizontal-tb，与 CSS 规范在该模式下的
// 映射一致：inline -> left/right，block -> top/bottom）。
// 映射保持声明的原有先后顺序，因此后声明覆盖先声明的层叠规则自然成立。
func normalizeLogicalDecls(decls []Declaration) []Declaration {
	out := make([]Declaration, 0, len(decls))
	for _, d := range decls {
		prop := strings.ToLower(strings.TrimSpace(d.Property))
		val := strings.TrimSpace(d.Value)
		switch prop {
		case "margin-inline-start":
			out = append(out, Declaration{Property: "margin-left", Value: val, Important: d.Important})
		case "margin-inline-end":
			out = append(out, Declaration{Property: "margin-right", Value: val, Important: d.Important})
		case "margin-block-start":
			out = append(out, Declaration{Property: "margin-top", Value: val, Important: d.Important})
		case "margin-block-end":
			out = append(out, Declaration{Property: "margin-bottom", Value: val, Important: d.Important})
		case "margin-inline":
			out = append(out, expandInlineBlock(val, "margin-left", "margin-right", d.Important)...)
		case "margin-block":
			out = append(out, expandInlineBlock(val, "margin-top", "margin-bottom", d.Important)...)

		case "padding-inline-start":
			out = append(out, Declaration{Property: "padding-left", Value: val, Important: d.Important})
		case "padding-inline-end":
			out = append(out, Declaration{Property: "padding-right", Value: val, Important: d.Important})
		case "padding-block-start":
			out = append(out, Declaration{Property: "padding-top", Value: val, Important: d.Important})
		case "padding-block-end":
			out = append(out, Declaration{Property: "padding-bottom", Value: val, Important: d.Important})
		case "padding-inline":
			out = append(out, expandInlineBlock(val, "padding-left", "padding-right", d.Important)...)
		case "padding-block":
			out = append(out, expandInlineBlock(val, "padding-top", "padding-bottom", d.Important)...)

		case "inset-inline-start":
			out = append(out, Declaration{Property: "left", Value: val, Important: d.Important})
		case "inset-inline-end":
			out = append(out, Declaration{Property: "right", Value: val, Important: d.Important})
		case "inset-block-start":
			out = append(out, Declaration{Property: "top", Value: val, Important: d.Important})
		case "inset-block-end":
			out = append(out, Declaration{Property: "bottom", Value: val, Important: d.Important})
		case "inset-inline":
			out = append(out, expandInlineBlock(val, "left", "right", d.Important)...)
		case "inset-block":
			out = append(out, expandInlineBlock(val, "top", "bottom", d.Important)...)

		case "inline-size":
			out = append(out, Declaration{Property: "width", Value: val, Important: d.Important})
		case "block-size":
			out = append(out, Declaration{Property: "height", Value: val, Important: d.Important})
		case "min-inline-size":
			out = append(out, Declaration{Property: "min-width", Value: val, Important: d.Important})
		case "min-block-size":
			out = append(out, Declaration{Property: "min-height", Value: val, Important: d.Important})
		case "max-inline-size":
			out = append(out, Declaration{Property: "max-width", Value: val, Important: d.Important})
		case "max-block-size":
			out = append(out, Declaration{Property: "max-height", Value: val, Important: d.Important})

		case "border-inline-start", "border-inline-end", "border-block-start", "border-block-end",
			"border-inline", "border-block":
			out = append(out, Declaration{Property: "border", Value: val, Important: d.Important})
		case "border-inline-width", "border-inline-start-width", "border-inline-end-width",
			"border-block-width", "border-block-start-width", "border-block-end-width":
			out = append(out, Declaration{Property: "border-width", Value: firstField(val), Important: d.Important})
		case "border-inline-style", "border-inline-start-style", "border-inline-end-style",
			"border-block-style", "border-block-start-style", "border-block-end-style":
			out = append(out, Declaration{Property: "border-style", Value: firstField(val), Important: d.Important})
		case "border-inline-color", "border-inline-start-color", "border-inline-end-color",
			"border-block-color", "border-block-start-color", "border-block-end-color":
			out = append(out, Declaration{Property: "border-color", Value: val, Important: d.Important})

		default:
			// 水平书写模式下 start/end 等价于 left/right。
			if prop == "text-align" {
				low := strings.ToLower(val)
				if low == "start" {
					val = "left"
				} else if low == "end" {
					val = "right"
				}
				out = append(out, Declaration{Property: prop, Value: val, Important: d.Important})
			} else {
				out = append(out, d)
			}
		}
	}
	return out
}

func firstField(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// expandInlineBlock 展开 1~2 值的 *-inline / *-block 简写。
func expandInlineBlock(val, first, second string, important bool) []Declaration {
	fields := strings.Fields(val)
	if len(fields) == 0 || len(fields) > 2 {
		return nil
	}
	a, b := fields[0], fields[0]
	if len(fields) == 2 {
		b = fields[1]
	}
	return []Declaration{
		{Property: first, Value: a, Important: important},
		{Property: second, Value: b, Important: important},
	}
}
