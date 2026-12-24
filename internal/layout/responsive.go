package layout

import (
	"strconv"
	"strings"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

// selectImageSrc 按 HTML 响应式图片规范选择 <img> 或 <picture> 的最终资源 URL：
// <picture> 按 media/type 选择首个匹配的 <source>，再由 srcset + sizes 选择候选。
func selectImageSrc(n *dom.Node, ctx css.ResolveCtx) string {
	if n == nil || n.Tag != "img" {
		return ""
	}
	env := css.MediaEnv{ViewportW: ctx.ViewportW, ViewportH: ctx.ViewportH}
	target := n
	if n.Parent != nil && n.Parent.Type == dom.ElementNode && n.Parent.Tag == "picture" {
		for _, c := range n.Parent.Children {
			if c.Type != dom.ElementNode || c.Tag != "source" {
				continue
			}
			if media := c.AttrValue("media"); media != "" && !css.MediaMatches(media, env) {
				continue
			}
			if typ := strings.ToLower(strings.TrimSpace(c.AttrValue("type"))); typ != "" && !supportedImageMIME(typ) {
				continue
			}
			if c.AttrValue("srcset") != "" || c.AttrValue("src") != "" {
				target = c
				break
			}
		}
		// <picture> 下始终从 <img> 读取 sizes 与 loading，除非 <source> 提供 sizes。
	}
	srcset := target.AttrValue("srcset")
	sizes := target.AttrValue("sizes")
	if sizes == "" {
		sizes = n.AttrValue("sizes")
	}
	if srcset == "" {
		return target.AttrValue("src")
	}
	return chooseSrcset(srcset, sizes, ctx.ViewportW)
}

func supportedImageMIME(typ string) bool {
	typ = strings.TrimSpace(strings.Split(typ, ";")[0])
	switch typ {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/bmp":
		return true
	}
	return false
}

type srcCandidate struct {
	url      string
	width    float64 // w 描述符
	density  float64 // x 描述符
	hasW     bool
	hasX     bool
}

func parseSrcset(s string) []srcCandidate {
	var out []srcCandidate
	for _, part := range strings.Split(s, ",") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) == 0 {
			continue
		}
		c := srcCandidate{url: fields[0]}
		if len(fields) > 1 {
			d := strings.ToLower(strings.TrimSuffix(fields[1], ","))
			if strings.HasSuffix(d, "w") {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(d, "w"), 64); err == nil && v > 0 {
					c.width, c.hasW = v, true
				}
			} else if strings.HasSuffix(d, "x") {
				if v, err := strconv.ParseFloat(strings.TrimSuffix(d, "x"), 64); err == nil && v > 0 {
					c.density, c.hasX = v, true
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// parseSizes 返回 sizes 属性在给定视口下的目标 CSS 像素宽度。
func parseSizes(s string, viewportW float64) float64 {
	if viewportW <= 0 {
		viewportW = 800
	}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "(") {
			close := strings.IndexByte(part, ')')
			if close < 0 {
				continue
			}
			if !css.MediaMatches(part[:close+1], css.MediaEnv{ViewportW: viewportW, ViewportH: 600}) {
				continue
			}
			part = strings.TrimSpace(part[close+1:])
		}
		if v := parseSizeLength(part, viewportW); v > 0 {
			return v
		}
	}
	return viewportW
}

func parseSizeLength(s string, viewportW float64) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0
	}
	if strings.HasSuffix(s, "vw") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(s, "vw"), 64); err == nil {
			return v * viewportW / 100
		}
	}
	if strings.HasSuffix(s, "px") {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64); err == nil {
			return v
		}
	}
	return 0
}

func chooseSrcset(srcset, sizes string, viewportW float64) string {
	cands := parseSrcset(srcset)
	if len(cands) == 0 {
		return ""
	}
	allW := true
	allX := true
	for _, c := range cands {
		if !c.hasW {
			allW = false
		}
		if !c.hasX {
			allX = false
		}
	}
	if allW {
		target := parseSizes(sizes, viewportW)
		best := cands[0]
		for _, c := range cands[1:] {
			if c.width >= target && (best.width < target || c.width < best.width) {
				best = c
			}
		}
		if best.width < target {
			for _, c := range cands {
				if c.width > best.width {
					best = c
				}
			}
		}
		return best.url
	}
	if allX {
		best := cands[0]
		for _, c := range cands[1:] {
			if c.density >= 1 && (best.density < 1 || c.density < best.density) {
				best = c
			}
		}
		if best.density < 1 {
			for _, c := range cands {
				if c.density > best.density {
					best = c
				}
			}
		}
		return best.url
	}
	return cands[len(cands)-1].url
}
