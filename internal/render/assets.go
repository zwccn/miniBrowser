package render

import (
	"image"
	"sync"

	"gobrowser/internal/base"
)

// AssetBook 缓存图片资源，实现 layout.ImageProvider。
type AssetBook struct {
	Loader base.ImageLoader
	Base   string // 页面 URL 或绝对路径，用于解析相对资源
	mu     sync.Mutex
	cache  map[string]image.Image
}

// NewAssetBook 创建资源缓存。
func NewAssetBook(loader base.ImageLoader, pageRef string) *AssetBook {
	return &AssetBook{Loader: loader, Base: pageRef, cache: make(map[string]image.Image)}
}

// LoadImage 按相对引用加载图片，返回图片及固有宽高。
func (a *AssetBook) LoadImage(src string) (image.Image, float64, float64, bool) {
	if a == nil || src == "" || a.Loader == nil {
		return nil, 0, 0, false
	}
	key := base.ResolveURL(a.Base, src)
	a.mu.Lock()
	img, ok := a.cache[key]
	a.mu.Unlock()
	if !ok {
		var err error
		img, err = a.Loader.FetchImage(key)
		if err != nil {
			return nil, 0, 0, false
		}
		a.mu.Lock()
		a.cache[key] = img
		a.mu.Unlock()
	}
	b := img.Bounds()
	return img, float64(b.Dx()), float64(b.Dy()), true
}
