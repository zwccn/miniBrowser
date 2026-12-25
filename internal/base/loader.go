// Package base 是基础服务层：网络加载、图片解码、媒体接口等与内核无关的通用能力。
package base

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	_ "golang.org/x/image/webp"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Loader 负责获取资源字节，可被 HTTP、缓存、file:// 等实现替换。
type Loader interface {
	Fetch(url string) ([]byte, error)
}

// ImageLoader 负责把资源解码为图片。
type ImageLoader interface {
	FetchImage(ref string) (image.Image, error)
}

// ResponseLoader 是可选扩展：返回 HTTP 状态码、响应头与响应体（供 fetch/XHR 使用）。
type ResponseLoader interface {
	FetchResponse(ref string) (int, http.Header, []byte, error)
}

// ResolveURL 按 base 解析相对资源引用；base 为 URL 或本地文件路径。
func ResolveURL(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if base == "" || ref == "" {
		return ref
	}
	if strings.Contains(ref, "://") || strings.HasPrefix(ref, "data:") || filepath.IsAbs(ref) {
		return ref
	}
	if strings.HasPrefix(base, "http://") || strings.HasPrefix(base, "https://") {
		b, err := url.Parse(base)
		if err != nil {
			return ref
		}
		r, err := url.Parse(ref)
		if err != nil {
			return ref
		}
		return b.ResolveReference(r).String()
	}
	if strings.HasPrefix(ref, "/") && strings.HasPrefix(base, "http") {
		return ref
	}
	return filepath.ToSlash(filepath.Join(filepath.Dir(base), ref))
}

// DefaultUserAgent 是 HTTP 请求的默认 User-Agent。
// Go 默认的 "Go-http-client/1.1" 会被部分 CDN/WAF 以 403 拒绝，
// 因此需要显式设置一个标识自身的 UA。
const DefaultUserAgent = "miniBrowser/1.0"

// HTTPLoader 是基于 net/http 的默认加载器。
type HTTPLoader struct {
	Client    *http.Client
	Base      string        // 页面 URL，用于解析相对资源
	UserAgent string        // 留空则使用 DefaultUserAgent
	Jar       http.CookieJar // 可选：与 JS 引擎共享的 CookieJar
}

// NewHTTPLoader 创建带超时的 HTTP 加载器。
func NewHTTPLoader() *HTTPLoader {
	return &HTTPLoader{
		Client: &http.Client{Timeout: 15 * time.Second},
	}
}

// httpClient 返回实际使用的 http.Client，并按需挂载共享 CookieJar。
func (l *HTTPLoader) httpClient() *http.Client {
	c := l.Client
	if c == nil {
		c = http.DefaultClient
	}
	if l.Jar != nil && c.Jar == nil {
		// 克隆避免污染调用方共享的 Client（如 http.DefaultClient）。
		cp := *c
		cp.Jar = l.Jar
		return &cp
	}
	return c
}

// doGet 发起带默认 User-Agent 的 GET 请求。
func (l *HTTPLoader) doGet(target string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", target, err)
	}
	ua := l.UserAgent
	if ua == "" {
		ua = DefaultUserAgent
	}
	req.Header.Set("User-Agent", ua)
	return l.httpClient().Do(req)
}

// Fetch 获取 URL 内容，非 2xx 状态码返回错误。
func (l *HTTPLoader) Fetch(ref string) ([]byte, error) {
	target := ResolveURL(l.Base, ref)
	resp, err := l.doGet(target)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", target, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch %s: HTTP %d", target, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20)) // 限制 16 MiB
}

// FetchResponse 返回完整 HTTP 响应（状态码、响应头与响应体）。
func (l *HTTPLoader) FetchResponse(ref string) (int, http.Header, []byte, error) {
	target := ResolveURL(l.Base, ref)
	resp, err := l.doGet(target)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("fetch %s: %w", target, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, resp.Header, nil, err
	}
	return resp.StatusCode, resp.Header, body, nil
}

// FetchImage 从 HTTP(S) 加载并解码图片。
func (l *HTTPLoader) FetchImage(ref string) (image.Image, error) {
	data, err := l.Fetch(ref)
	if err != nil {
		return nil, err
	}
	return decodeImage(data)
}

// FileLoader 从本地文件系统加载页面与资源。
type FileLoader struct {
	Dir string // 页面所在目录
}

// NewFileLoader 创建本地文件加载器。
func NewFileLoader(dir string) *FileLoader { return &FileLoader{Dir: dir} }

// Fetch 读取本地文件。
func (l *FileLoader) Fetch(ref string) ([]byte, error) {
	target := l.resolve(ref)
	return os.ReadFile(target)
}

// FetchResponse 返回本地文件响应（成功 200，缺失 404）。
func (l *FileLoader) FetchResponse(ref string) (int, http.Header, []byte, error) {
	target := l.resolve(ref)
	data, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			return 404, http.Header{}, nil, err
		}
		return 0, nil, nil, err
	}
	h := make(http.Header)
	h.Set("content-type", http.DetectContentType(data))
	return 200, h, data, nil
}

// FetchImage 解码本地图片文件。
func (l *FileLoader) FetchImage(ref string) (image.Image, error) {
	data, err := l.Fetch(ref)
	if err != nil {
		return nil, err
	}
	return decodeImage(data)
}

func (l *FileLoader) resolve(ref string) string {
	if filepath.IsAbs(ref) {
		return ref
	}
	if l.Dir == "" {
		return ref
	}
	return filepath.Join(l.Dir, ref)
}

func decodeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	return img, nil
}
