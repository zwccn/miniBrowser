package render

import (
	"image"
	"strconv"
	"strings"
	"sync"

	"gobrowser/internal/css"
)

// 渐变位图缓存：CSS 渐变在动画帧间通常参数不变（变化的只是 background-position），
// 逐像素光栅化 800x600 的全屏渐变每帧重算代价高。按参数签名缓存位图，命中直接复用。
const gradientCacheCap = 64

var gradCache = struct {
	mu    sync.Mutex
	items map[string]image.Image
	order []string
}{items: make(map[string]image.Image)}

// ClearGradientCache 在页面导航时清空渐变缓存，避免跨页参数碰撞与内存累积。
func ClearGradientCache() {
	gradCache.mu.Lock()
	gradCache.items = make(map[string]image.Image)
	gradCache.order = nil
	gradCache.mu.Unlock()
}

func gradientCacheGet(key string) image.Image {
	gradCache.mu.Lock()
	img, ok := gradCache.items[key]
	gradCache.mu.Unlock()
	if ok {
		return img
	}
	return nil
}

func gradientCachePut(key string, img image.Image) {
	if img == nil {
		return
	}
	gradCache.mu.Lock()
	if _, exists := gradCache.items[key]; !exists {
		gradCache.order = append(gradCache.order, key)
		if len(gradCache.order) > gradientCacheCap {
			// 淘汰最早的一半，避免每次插入都做 O(n) 搬迁。
			drop := len(gradCache.order) - gradientCacheCap/2
			for _, k := range gradCache.order[:drop] {
				delete(gradCache.items, k)
			}
			gradCache.order = append([]string(nil), gradCache.order[drop:]...)
		}
	}
	gradCache.items[key] = img
	gradCache.mu.Unlock()
}

// 参数签名序列化：包含所有影响光栅化结果的字段，避免不同渐变误命中。
func stopSignature(sb *strings.Builder, stops []css.GradientStop) {
	for _, s := range stops {
		sb.WriteString(strconv.FormatFloat(s.Offset, 'g', -1, 64))
		sb.WriteByte(',')
		sb.WriteString(strconv.FormatFloat(s.Color.R, 'g', -1, 64))
		sb.WriteByte(',')
		sb.WriteString(strconv.FormatFloat(s.Color.G, 'g', -1, 64))
		sb.WriteByte(',')
		sb.WriteString(strconv.FormatFloat(s.Color.B, 'g', -1, 64))
		sb.WriteByte(',')
		sb.WriteString(strconv.FormatFloat(s.Color.A, 'g', -1, 64))
		sb.WriteByte(',')
		if s.HasLen {
			sb.WriteByte('1')
			sb.WriteString(strconv.FormatFloat(s.Len.Val, 'g', -1, 64))
			sb.WriteString(s.Len.Unit)
		} else {
			sb.WriteByte('0')
		}
		sb.WriteByte(';')
	}
}

func linearKey(g *css.LinearGradient, iw, ih int) string {
	var sb strings.Builder
	sb.WriteString("L|")
	sb.WriteString(strconv.FormatFloat(g.Angle, 'g', -1, 64))
	sb.WriteByte('|')
	sb.WriteString(strconv.Itoa(iw))
	sb.WriteByte('x')
	sb.WriteString(strconv.Itoa(ih))
	sb.WriteByte('|')
	stopSignature(&sb, g.Stops)
	return sb.String()
}

func radialKey(g *css.RadialGradient, w, h float64, iw, ih int) string {
	var sb strings.Builder
	sb.WriteString("R|")
	for _, v := range []float64{g.CX, g.CY, g.RX, g.RY, w, h} {
		sb.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
		sb.WriteByte(',')
	}
	if g.IsCircle {
		sb.WriteByte('1')
	} else {
		sb.WriteByte('0')
	}
	if g.HasSize {
		sb.WriteByte('1')
	} else {
		sb.WriteByte('0')
	}
	sb.WriteByte('|')
	sb.WriteString(strconv.Itoa(iw))
	sb.WriteByte('x')
	sb.WriteString(strconv.Itoa(ih))
	sb.WriteByte('|')
	stopSignature(&sb, g.Stops)
	return sb.String()
}

func conicKey(g *css.ConicGradient, iw, ih int) string {
	var sb strings.Builder
	sb.WriteString("C|")
	sb.WriteString(strconv.FormatFloat(g.FromAngle, 'g', -1, 64))
	sb.WriteByte('|')
	sb.WriteString(strconv.Itoa(iw))
	sb.WriteByte('x')
	sb.WriteString(strconv.Itoa(ih))
	sb.WriteByte('|')
	stopSignature(&sb, g.Stops)
	return sb.String()
}
