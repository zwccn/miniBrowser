// 跨平台系统字体族探测：把 CSS font-family 映射到本机已安装的字体文件。
//
// 设计约束：
//   - 零 CGO、纯 Go 解析 TTF/OTF/TTC（text.NewFontSourceFromFile），不引入系统库；
//   - 所有平台差异收敛在本文件的候选列表，渲染主链路无平台分支；
//   - 探测失败一律返回 nil，由 FontBook 回退内嵌 gofont，永不硬失败；
//   - 不打包任何字体文件，仅运行时探测系统已安装字体，规避授权问题。
//
// 与目标的关系：Chrome 本身随平台字体而变（Windows 用 Arial、macOS 用 Helvetica、
// Linux 用 Liberation Sans），因此这里追求的是「在每个平台上尽量贴近该平台 Chrome」，
// 而非跨平台像素级一致。
package render

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/gogpu/gg/text"
)

// fontSpec 描述一个字体族在三大平台的文件名四元组，顺序为
// [regular, bold, italic, boldItalic]；空字符串表示该变体回退到 regular。
// 文件名为纯文件名，在 systemFontDirs 返回的目录列表中依次查找。
type fontSpec struct {
	windows [4]string
	darwin  [4]string
	linux   [4]string
}

func (f fontSpec) forOS(goos string) [4]string {
	switch goos {
	case "windows":
		return f.windows
	case "darwin":
		return f.darwin
	default:
		return f.linux
	}
}

// systemFontSpecs 是最小常用集：CSS 通用族 + 常见西文/中文字体名。
// 中文回退链由 FontBook.cjk 承担；这里主要解决西文衬线/无衬线/等宽字形区分，
// 以及显式指定中文字体名（如 SimSun 宋体）时的字形匹配。
var systemFontSpecs = map[string]fontSpec{
	// --- CSS 通用族 ---
	"sans-serif": {
		windows: [4]string{"arial.ttf", "arialbd.ttf", "ariali.ttf", "arialbi.ttf"},
		darwin:  [4]string{"Arial.ttf", "Arial Bold.ttf", "", ""},
		linux:   [4]string{"LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSans-Italic.ttf", "LiberationSans-BoldItalic.ttf"},
	},
	"serif": {
		windows: [4]string{"times.ttf", "timesbd.ttf", "timesi.ttf", "timesbi.ttf"},
		darwin:  [4]string{"Times New Roman.ttf", "Times New Roman Bold.ttf", "", ""},
		linux:   [4]string{"LiberationSerif-Regular.ttf", "LiberationSerif-Bold.ttf", "LiberationSerif-Italic.ttf", "LiberationSerif-BoldItalic.ttf"},
	},
	"monospace": {
		windows: [4]string{"consola.ttf", "consolab.ttf", "consolai.ttf", "consolaz.ttf"},
		darwin:  [4]string{"Menlo.ttc", "Menlo Bold.ttc", "", ""},
		linux:   [4]string{"LiberationMono-Regular.ttf", "LiberationMono-Bold.ttf", "LiberationMono-Italic.ttf", "LiberationMono-BoldItalic.ttf"},
	},

	// --- 常见西文字体 ---
	"arial": {
		windows: [4]string{"arial.ttf", "arialbd.ttf", "ariali.ttf", "arialbi.ttf"},
		darwin:  [4]string{"Arial.ttf", "Arial Bold.ttf", "", ""},
		linux:   [4]string{"LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSans-Italic.ttf", "LiberationSans-BoldItalic.ttf"},
	},
	"helvetica": {
		windows: [4]string{"arial.ttf", "arialbd.ttf", "ariali.ttf", "arialbi.ttf"},
		darwin:  [4]string{"Helvetica.ttc", "Helvetica Bold.ttc", "", ""},
		linux:   [4]string{"LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSans-Italic.ttf", "LiberationSans-BoldItalic.ttf"},
	},
	"helvetica neue": {
		darwin: [4]string{"HelveticaNeue.ttc", "HelveticaNeue Bold.ttc", "", ""},
		linux:  [4]string{"LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSans-Italic.ttf", "LiberationSans-BoldItalic.ttf"},
	},
	"times new roman": {
		windows: [4]string{"times.ttf", "timesbd.ttf", "timesi.ttf", "timesbi.ttf"},
		darwin:  [4]string{"Times New Roman.ttf", "Times New Roman Bold.ttf", "", ""},
		linux:   [4]string{"LiberationSerif-Regular.ttf", "LiberationSerif-Bold.ttf", "LiberationSerif-Italic.ttf", "LiberationSerif-BoldItalic.ttf"},
	},
	"georgia": {
		windows: [4]string{"georgia.ttf", "georgiab.ttf", "georgiai.ttf", "georgiaz.ttf"},
		darwin:  [4]string{"Georgia.ttf", "Georgia Bold.ttf", "", ""},
		linux:   [4]string{"LiberationSerif-Regular.ttf", "LiberationSerif-Bold.ttf", "LiberationSerif-Italic.ttf", "LiberationSerif-BoldItalic.ttf"},
	},
	"verdana": {
		windows: [4]string{"verdana.ttf", "verdanab.ttf", "verdanai.ttf", "verdanaz.ttf"},
		darwin:  [4]string{"Verdana.ttf", "Verdana Bold.ttf", "", ""},
	},
	"tahoma": {
		windows: [4]string{"tahoma.ttf", "tahomabd.ttf", "", ""},
	},
	"segoe ui": {
		windows: [4]string{"segoeui.ttf", "segoeuib.ttf", "segoeuii.ttf", "segoeuiz.ttf"},
	},
	"consolas": {
		windows: [4]string{"consola.ttf", "consolab.ttf", "consolai.ttf", "consolaz.ttf"},
	},
	"courier new": {
		windows: [4]string{"cour.ttf", "courbd.ttf", "courbi.ttf", "couri.ttf"},
		darwin:  [4]string{"Courier New.ttf", "Courier New Bold.ttf", "", ""},
		linux:   [4]string{"LiberationMono-Regular.ttf", "LiberationMono-Bold.ttf", "LiberationMono-Italic.ttf", "LiberationMono-BoldItalic.ttf"},
	},

	// --- 常见中文字体名（含中文别名）---
	"microsoft yahei": {
		windows: [4]string{"msyh.ttc", "msyhbd.ttc", "", ""},
	},
	"微软雅黑": {
		windows: [4]string{"msyh.ttc", "msyhbd.ttc", "", ""},
	},
	"simsun": {
		windows: [4]string{"simsun.ttc", "simsun.ttc", "", ""},
	},
	"宋体": {
		windows: [4]string{"simsun.ttc", "simsun.ttc", "", ""},
	},
	"simhei": {
		windows: [4]string{"simhei.ttf", "simhei.ttf", "", ""},
	},
	"黑体": {
		windows: [4]string{"simhei.ttf", "simhei.ttf", "", ""},
	},
	"dengxian": {
		windows: [4]string{"Deng.ttf", "Dengb.ttf", "Dengl.ttf", ""},
	},
	"等线": {
		windows: [4]string{"Deng.ttf", "Dengb.ttf", "Dengl.ttf", ""},
	},
	"kaiti": {
		windows: [4]string{"simkai.ttf", "simkai.ttf", "", ""},
	},
	"楷体": {
		windows: [4]string{"simkai.ttf", "simkai.ttf", "", ""},
	},
	"fangsong": {
		windows: [4]string{"simfang.ttf", "simfang.ttf", "", ""},
	},
	"仿宋": {
		windows: [4]string{"simfang.ttf", "simfang.ttf", "", ""},
	},
	"pingfang sc": {
		darwin: [4]string{"PingFang.ttc", "PingFang.ttc", "", ""},
	},
	"苹方": {
		darwin: [4]string{"PingFang.ttc", "PingFang.ttc", "", ""},
	},
	"noto sans cjk sc": {
		linux: [4]string{"NotoSansCJK-Regular.ttc", "NotoSansCJK-Bold.ttc", "", ""},
	},
}

// systemFontDirs 返回当前平台搜索系统字体文件的目录列表。
func systemFontDirs(goos string) []string {
	switch goos {
	case "windows":
		root := os.Getenv("SystemRoot")
		if root == "" || !isDir(filepath.Join(root, "Fonts")) {
			root = `C:\Windows`
		}
		return []string{filepath.Join(root, "Fonts")}
	case "darwin":
		home, _ := os.UserHomeDir()
		return []string{
			"/System/Library/Fonts",
			"/System/Library/Fonts/Supplemental",
			"/Library/Fonts",
			filepath.Join(home, "Library", "Fonts"),
		}
	default:
		return []string{
			"/usr/share/fonts/truetype/liberation2",
			"/usr/share/fonts/truetype/liberation",
			"/usr/share/fonts/truetype/dejavu",
			"/usr/share/fonts/truetype",
			"/usr/share/fonts/opentype/noto",
			"/usr/share/fonts/truetype/noto",
			"/usr/share/fonts",
			"/usr/local/share/fonts",
		}
	}
}

// 系统字体文件运行期不变，路径探测结果按 (family,bold,italic) 进程级缓存。
// 文本基线/行高每条命令都会查此路径，Windows 下 os.Stat 约 0.4ms/次，
// 缓存后降为纳秒级 map 查找；空结果同样缓存，避免未安装字体反复探测。
type sysFontPathKey struct {
	family       string
	bold, italic bool
}

var sysFontPathCache = struct {
	mu    sync.Mutex
	items map[sysFontPathKey]string
}{items: make(map[sysFontPathKey]string)}

// resolveSystemFontPath 按字体族与字形查找系统字体文件路径，找不到返回空串。
// 与 resolveSystemFont 共用候选表，供行高指标（hhea）读取复用。
func resolveSystemFontPath(family string, bold, italic bool) string {
	k := sysFontPathKey{family: family, bold: bold, italic: italic}
	sysFontPathCache.mu.Lock()
	if p, ok := sysFontPathCache.items[k]; ok {
		sysFontPathCache.mu.Unlock()
		return p
	}
	sysFontPathCache.mu.Unlock()

	p := probeSystemFontPath(family, bold, italic)
	sysFontPathCache.mu.Lock()
	sysFontPathCache.items[k] = p
	sysFontPathCache.mu.Unlock()
	return p
}

func probeSystemFontPath(family string, bold, italic bool) string {
	spec, ok := systemFontSpecs[family]
	if !ok {
		return ""
	}
	names := spec.forOS(runtime.GOOS)
	idx := 0
	if bold {
		idx |= 1
	}
	if italic {
		idx |= 2
	}
	name := names[idx]
	if name == "" {
		name = names[0]
	}
	if name == "" {
		return ""
	}
	for _, dir := range systemFontDirs(runtime.GOOS) {
		p := filepath.Join(dir, name)
		info, err := os.Stat(p)
		if err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// resolveSystemFont 按字体族与字形查找并加载系统字体文件。
// 找不到或解析失败返回 nil，交由 FontBook 回退内嵌 gofont。
func resolveSystemFont(family string, bold, italic bool) *text.FontSource {
	p := resolveSystemFontPath(family, bold, italic)
	if p == "" {
		return nil
	}
	src, err := text.NewFontSourceFromFile(p)
	if err != nil {
		return nil
	}
	return src
}
