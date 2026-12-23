// Package base 是基础服务层：网络加载、媒体接口等与内核无关的通用能力。
package base

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

// Loader 负责获取资源字节，可被 HTTP、缓存、file:// 等实现替换。
type Loader interface {
	Fetch(url string) ([]byte, error)
}

// HTTPLoader 是基于 net/http 的默认加载器。
type HTTPLoader struct {
	Client *http.Client
}

// NewHTTPLoader 创建带超时的 HTTP 加载器。
func NewHTTPLoader() *HTTPLoader {
	return &HTTPLoader{
		Client: &http.Client{Timeout: 15 * time.Second},
	}
}

// Fetch 获取 URL 内容，非 2xx 状态码返回错误。
func (l *HTTPLoader) Fetch(url string) ([]byte, error) {
	client := l.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch %s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20)) // 限制 16 MiB
}
