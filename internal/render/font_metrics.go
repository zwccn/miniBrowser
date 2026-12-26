// 字体行高指标（hhea）：Chrome 计算 line-height: normal 使用字体的
// hhea (ascent - descent + lineGap) / unitsPerEm，而非 OS/2 sTypo 指标。
// gg/text 的 Face.Metrics() 走 OS/2 sTypo，数值偏小，因此这里轻量解析
// sfnt/TTF/OTF/TTC 的 head + hhea 表，取得与 Chrome 一致的 normal 行高倍数。
//
// 纯 Go 实现，零 CGO，不引入外部依赖；结果按文件路径进程级缓存。
package render

import (
	"encoding/binary"
	"os"
	"sync"

	"gobrowser/internal/paint"
)

// hheaInfo 保存字体 hhea 表的纵向度量（字体单位）。
type hheaInfo struct {
	upem, ascent, descent, lineGap int32
	valid                          bool
}

func (m hheaInfo) validRatio() float64 {
	if !m.valid {
		return 0
	}
	ratio := float64(m.ascent-m.descent+m.lineGap) / float64(m.upem)
	if ratio <= 0.5 || ratio > 3 {
		return 0
	}
	return ratio
}

var (
	hheaCacheMu sync.Mutex
	hheaCache   = make(map[string]hheaInfo)
)

// hheaMetrics 读取字体文件的 head+hhea 纵向度量，按路径进程级缓存。
func hheaMetrics(path string) hheaInfo {
	if path == "" {
		return hheaInfo{}
	}
	hheaCacheMu.Lock()
	if m, ok := hheaCache[path]; ok {
		hheaCacheMu.Unlock()
		return m
	}
	hheaCacheMu.Unlock()

	m := parseHheaFile(path)
	hheaCacheMu.Lock()
	hheaCache[path] = m
	hheaCacheMu.Unlock()
	return m
}

// hheaLineHeightRatio 读取字体文件的 (ascent - descent + lineGap) / unitsPerEm。
// 解析失败返回 0，由调用方回退默认倍数（1.2）。
func hheaLineHeightRatio(path string) float64 {
	return hheaMetrics(path).validRatio()
}

func parseHheaFile(path string) hheaInfo {
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 20 {
		return hheaInfo{}
	}
	off := 0
	if string(data[:4]) == "ttcf" {
		// TTC 集合：取第一个字体的表目录偏移。
		if len(data) < 16 {
			return hheaInfo{}
		}
		off = int(binary.BigEndian.Uint32(data[12:16]))
	}
	if off+12 > len(data) {
		return hheaInfo{}
	}
	numTables := int(binary.BigEndian.Uint16(data[off+4 : off+6]))
	headOff, hheaOff := -1, -1
	for i := 0; i < numTables; i++ {
		p := off + 12 + i*16
		if p+16 > len(data) {
			break
		}
		tag := string(data[p : p+4])
		tblOff := int(binary.BigEndian.Uint32(data[p+8 : p+12]))
		switch tag {
		case "head":
			headOff = tblOff
		case "hhea":
			hheaOff = tblOff
		}
	}
	if headOff < 0 || hheaOff < 0 || headOff+20 > len(data) || hheaOff+10 > len(data) {
		return hheaInfo{}
	}
	upem := int32(binary.BigEndian.Uint16(data[headOff+18 : headOff+20]))
	if upem <= 0 {
		return hheaInfo{}
	}
	ascent := int32(int16(binary.BigEndian.Uint16(data[hheaOff+4 : hheaOff+6])))
	descent := int32(int16(binary.BigEndian.Uint16(data[hheaOff+6 : hheaOff+8])))
	lineGap := int32(int16(binary.BigEndian.Uint16(data[hheaOff+8 : hheaOff+10])))
	return hheaInfo{upem: upem, ascent: ascent, descent: descent, lineGap: lineGap, valid: true}
}

// verticalMetricsPath 返回与 normal 行高计算一致的字体文件路径：
// 系统字体族按其名解析，通用正文族取与 CJK 回退字体中 normal 行高较大者。
func verticalMetricsPath(family string, bold, italic bool) string {
	fam := normalizeFamily(family)
	path := resolveSystemFontPath(fam, bold, italic)
	best := hheaLineHeightRatio(path)
	// 通用正文族在无显式字体名时，中文由 CJK 回退字体渲染，
	// 行高/基线由行内最大行高者决定（与 Chrome 默认字体一致）。
	if fam == "" || fam == "sans-serif" || fam == "serif" {
		reg, bd := cjkFontPaths()
		cjkPath := reg
		if bold && bd != "" {
			cjkPath = bd
		}
		if cr := hheaLineHeightRatio(cjkPath); cr > best {
			best, path = cr, cjkPath
		}
	}
	if best <= 0 {
		return ""
	}
	return path
}

// NormalLineHeight 返回给定字体在 normal 行高下的像素值。
// 走与绘制一致的选源优先级（@font-face 自定义 > 系统字体族 > 内嵌 gofont），
// 对有文件路径的系统字体用 hhea 指标；通用正文族（sans-serif/serif）还需考虑
// CJK 回退字体的行高（CSS 行盒由行内最大行高决定），其余回退 1.2 * size。
func (fb *FontBook) NormalLineHeight(family string, size float64, weight int, italic bool) float64 {
	if size <= 0 {
		size = 16
	}
	fam := normalizeFamily(family)
	bold := weight >= 600
	if p := verticalMetricsPath(family, bold, italic); p != "" {
		return hheaLineHeightRatio(p) * size
	}
	// 自定义字体或内嵌 gofont：无稳定文件路径，用 gg 的度量或保守回退。
	if fb != nil {
		fb.mu.Lock()
		src := fb.customFace(fam, bold, italic)
		fb.mu.Unlock()
		if src != nil {
			if m := src.Face(size).Metrics().LineHeight(); m > 0 {
				return m
			}
		}
	}
	return 1.2 * size
}

// FontAscentDescent 返回给定字体样式、字号的 hhea ascent 与 descent（像素），
// 供布局层做行内基线对齐（CSS inline-block baseline）。无 hhea 度量时回退
// 0.85 / 0.2 倍字号的近似值。
func (fb *FontBook) FontAscentDescent(family string, size float64, weight int, italic bool) (float64, float64) {
	if size <= 0 {
		size = 16
	}
	p := verticalMetricsPath(family, weight >= 600, italic)
	if m := hheaMetrics(p); m.valid {
		scale := size / float64(m.upem)
		return float64(m.ascent) * scale, -float64(m.descent) * scale
	}
	return 0.85 * size, 0.2 * size
}

// BaselineOffset 返回从文本片段盒顶端到基线的距离，对齐 Chrome 的行内盒基线。
//
// Chrome 行盒基线 = halfLeading + ascent，其中
// halfLeading = (lineH - (ascent + descent)) / 2（ascent/descent 来自字体 hhea，
// lineGap 已隐含在 normal 行高中）。而布局层文本片段盒顶端为
// lineBoxTop + (lineH - ggH)/2（ggH 为 gg 度量的字体行高），两者相减消去 lineH：
//
//	offset = ascent + (ggH - (ascent + descent)) / 2
//
// 无 hhea 度量（自定义/内嵌字体）时回退旧的 0.85 * size 近似。
func (fb *FontBook) BaselineOffset(family string, size, ggH float64, weight int, italic bool) float64 {
	if size <= 0 {
		size = 16
	}
	if ggH <= 0 {
		ggH = size * 1.2
	}
	p := verticalMetricsPath(family, weight >= 600, italic)
	if m := hheaMetrics(p); m.valid {
		scale := size / float64(m.upem)
		ascent := float64(m.ascent) * scale
		descent := -float64(m.descent) * scale
		return ascent + (ggH-ascent-descent)/2
	}
	return 0.85 * size
}

// textBaselineY 计算一条文本绘制指令的基线 Y 坐标。
func textBaselineY(cmd paint.Command, fonts *FontBook) float64 {
	if fonts == nil || !cmd.HheaBaseline || cmd.FontSize <= 0 {
		return cmd.Rect.Y + cmd.FontSize*0.85
	}
	weight := 400
	if cmd.Bold {
		weight = 700
	}
	return cmd.Rect.Y + fonts.BaselineOffset(cmd.FontFamily, cmd.FontSize, cmd.Rect.H, weight, cmd.Italic)
}
