// P4 中文字体支持：加载系统 CJK 字体，与内嵌拉丁字库组成字形回退链。
package render

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/gogpu/gg/text"
)

// cjkFontCandidate 描述一组候选系统字体文件（按字重区分）。
type cjkFontCandidate struct {
	regular []string
	bold    []string
}

func systemCJKCandidates() cjkFontCandidate {
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		if root == "" || !isDir(filepath.Join(root, "Fonts")) {
			root = `C:\Windows`
		}
		root = filepath.Join(root, "Fonts")
		return cjkFontCandidate{
			regular: []string{
				filepath.Join(root, "Noto Sans SC (TrueType).otf"),
				filepath.Join(root, "Deng.ttf"),
				filepath.Join(root, "msyh.ttc"),
				filepath.Join(root, "simhei.ttf"),
				filepath.Join(root, "simsun.ttc"),
			},
			bold: []string{
				filepath.Join(root, "Noto Sans SC Bold (TrueType).otf"),
				filepath.Join(root, "Dengb.ttf"),
				filepath.Join(root, "msyhbd.ttc"),
				filepath.Join(root, "simhei.ttf"),
				filepath.Join(root, "simsun.ttc"),
			},
		}
	}
	return cjkFontCandidate{
		regular: []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
		},
		bold: []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Bold.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
		},
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// firstExisting 返回第一个存在的候选文件路径。
func firstExisting(paths []string) string {
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

var cjkFontPathsCache = struct {
	once          sync.Once
	regular, bold string
}{}

// cjkFontPaths 返回当前平台 CJK 回退字体的常规/粗体实际路径（供行高指标读取复用）。
// 候选列表与系统字体运行期不变，用 sync.Once 缓存避免每条文本重复 os.Stat。
func cjkFontPaths() (regular, bold string) {
	cjkFontPathsCache.once.Do(func() {
		cand := systemCJKCandidates()
		cjkFontPathsCache.regular = firstExisting(cand.regular)
		cjkFontPathsCache.bold = firstExisting(cand.bold)
	})
	return cjkFontPathsCache.regular, cjkFontPathsCache.bold
}

// loadCJKSources 加载常规与粗体两份系统 CJK 字体源。
// cjkPath 非空时只加载该单一来源（显式指定，不再自动探测）；
// 为空时在常见系统字体目录中查找，找不到则返回空映射（退化为仅拉丁字库）。
func loadCJKSources(cjkPath string) map[bool]*text.FontSource {
	sources := make(map[bool]*text.FontSource)
	if cjkPath != "" {
		src, err := text.NewFontSourceFromFile(cjkPath)
		if err != nil {
			return sources
		}
		sources[false] = src
		sources[true] = src
		return sources
	}

	regular, bold := cjkFontPaths()
	var regSrc, boldSrc *text.FontSource
	if regular != "" {
		regSrc, _ = text.NewFontSourceFromFile(regular)
	}
	if bold != "" && bold != regular {
		boldSrc, _ = text.NewFontSourceFromFile(bold)
	}
	if boldSrc == nil {
		boldSrc = regSrc
	}
	if regSrc != nil {
		sources[false] = regSrc
	}
	if boldSrc != nil {
		sources[true] = boldSrc
	}
	return sources
}
