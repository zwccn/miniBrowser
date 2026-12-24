// Package browser 实现浏览器外壳 UI（地址栏、导航控件）与地址规范化。
package browser

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var domainLike = regexp.MustCompile(`^[a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)+(:[0-9]+)?(/[^\s]*)?$`)

// NormalizeAddress 把用户在地址栏输入的文本规范化为可加载的页面引用。
// 支持 http(s)://、file://、本地绝对/相对路径（含目录自动补 index.html）、
// 以及裸域名（自动补 https://）。currentRef 为当前页面引用，用于解析相对路径。
func NormalizeAddress(raw, currentRef string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("请输入网址或本地 HTML 文件路径")
	}
	low := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(low, "http://"), strings.HasPrefix(low, "https://"):
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("无效的 HTTP(S) 地址: %s", raw)
		}
		return raw, nil
	case strings.HasPrefix(low, "file://"):
		return fileURLToPath(raw)
	case strings.HasPrefix(low, "about:"):
		return raw, nil
	}
	return normalizeLocalPath(raw, currentRef)
}

func fileURLToPath(ref string) (string, error) {
	u, err := url.Parse(ref)
	if err != nil || u.Host == "" && u.Path == "" {
		return "", fmt.Errorf("无效的 file:// 地址: %s", ref)
	}
	path := u.Path
	if u.Host != "" && u.Host != "localhost" {
		// Windows 形态 file://C:/dir/page.html
		path = "/" + u.Host + path
	}
	if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	path = filepath.FromSlash(path)
	if path == "" {
		return "", fmt.Errorf("无效的 file:// 地址: %s", ref)
	}
	return path, nil
}

func normalizeLocalPath(raw, currentRef string) (string, error) {
	candidates := []string{}
	if filepath.IsAbs(raw) {
		candidates = append(candidates, raw)
	} else {
		candidates = append(candidates, raw)
		if abs, err := filepath.Abs(raw); err == nil {
			candidates = append(candidates, abs)
		}
		if currentRef != "" && !strings.HasPrefix(currentRef, "http://") && !strings.HasPrefix(currentRef, "https://") {
			base := currentRef
			if u, err := url.Parse(base); err == nil && strings.HasPrefix(base, "file://") {
				if p, e := fileURLToPath(base); e == nil {
					base = p
				} else {
					_ = u
				}
			}
			if !strings.HasPrefix(base, "about:") {
				candidates = append(candidates, filepath.Join(filepath.Dir(base), raw))
			}
		}
	}
	for _, c := range candidates {
		info, err := os.Stat(c)
		if err != nil {
			continue
		}
		if info.IsDir() {
			idx := filepath.Join(c, "index.html")
			if st, e := os.Stat(idx); e == nil && !st.IsDir() {
				return idx, nil
			}
			return "", fmt.Errorf("目录中没有 index.html: %s", c)
		}
		return c, nil
	}
	if !filepath.IsAbs(raw) && domainLike.MatchString(raw) {
		return "https://" + raw, nil
	}
	return "", fmt.Errorf("找不到本地文件: %s", raw)
}
