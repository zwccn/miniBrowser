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
)

var (
	hheaCacheMu sync.Mutex
	hheaCache   = make(map[string]float64)
)

// hheaLineHeightRatio 读取字体文件的 (ascent - descent + lineGap) / unitsPerEm。
// 解析失败返回 0，由调用方回退默认倍数（1.2）。
func hheaLineHeightRatio(path string) float64 {
	if path == "" {
		return 0
	}
	hheaCacheMu.Lock()
	if r, ok := hheaCache[path]; ok {
		hheaCacheMu.Unlock()
		return r
	}
	hheaCacheMu.Unlock()

	r := parseHheaRatioFile(path)
	hheaCacheMu.Lock()
	hheaCache[path] = r
	hheaCacheMu.Unlock()
	return r
}

func parseHheaRatioFile(path string) float64 {
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 20 {
		return 0
	}
	off := 0
	if string(data[:4]) == "ttcf" {
		// TTC 集合：取第一个字体的表目录偏移。
		if len(data) < 16 {
			return 0
		}
		off = int(binary.BigEndian.Uint32(data[12:16]))
	}
	if off+12 > len(data) {
		return 0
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
		return 0
	}
	upem := int(binary.BigEndian.Uint16(data[headOff+18 : headOff+20]))
	if upem <= 0 {
		return 0
	}
	ascent := int32(int16(binary.BigEndian.Uint16(data[hheaOff+4 : hheaOff+6])))
	descent := int32(int16(binary.BigEndian.Uint16(data[hheaOff+6 : hheaOff+8])))
	lineGap := int32(int16(binary.BigEndian.Uint16(data[hheaOff+8 : hheaOff+10])))
	ratio := float64(ascent-descent+lineGap) / float64(upem)
	if ratio <= 0.5 || ratio > 3 {
		return 0
	}
	return ratio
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
	ratio := 0.0
	if p := resolveSystemFontPath(fam, bold, italic); p != "" {
		ratio = hheaLineHeightRatio(p)
	}
	// 通用正文族在无显式字体名时，中文由 CJK 回退字体渲染，
	// normal 行高取主字体与 CJK 回退字体中的较大者（与 Chrome 默认字体一致）。
	if fam == "" || fam == "sans-serif" || fam == "serif" {
		reg, bd := cjkFontPaths()
		cjkPath := reg
		if bold && bd != "" {
			cjkPath = bd
		}
		if cr := hheaLineHeightRatio(cjkPath); cr > ratio {
			ratio = cr
		}
	}
	if ratio > 0 {
		return ratio * size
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
