// Package dom 负责把 HTML 解析为 DOM 树。
// 只依赖 golang.org/x/net/html，与渲染、布局完全解耦。
package dom

import (
	"io"
	"strings"

	"golang.org/x/net/html"
)

// NodeType 区分元素节点与文本节点。
type NodeType uint8

const (
	ElementNode NodeType = iota
	TextNode
)

// Node 是 DOM 树的最小单元。
type Node struct {
	Type     NodeType
	Tag      string            // 元素标签名，小写；文本节点为空
	Attr     map[string]string // 元素属性
	Text     string            // 文本内容（已 trim）
	Parent   *Node
	Children []*Node

	// htmlNode 保留原始 x/net/html 节点，供 cascadia 选择器匹配使用。
	// 由 dom 包内部维护，对外只读暴露。
	htmlNode *html.Node
}

// HTMLNode 返回供 CSS 选择器匹配使用的原始 html 节点（文本节点为 nil）。
func (n *Node) HTMLNode() *html.Node { return n.htmlNode }

// AttrValue 返回属性值，不存在时返回空串。
func (n *Node) AttrValue(key string) string {
	if n == nil || n.Attr == nil {
		return ""
	}
	return n.Attr[key]
}

// ID 返回 id 属性。
func (n *Node) ID() string { return n.AttrValue("id") }

// ClassList 返回 class 属性按空白切分的结果。
func (n *Node) ClassList() []string {
	raw := strings.TrimSpace(n.AttrValue("class"))
	if raw == "" {
		return nil
	}
	return strings.Fields(raw)
}

// Document 持有一棵完整 DOM 树。
type Document struct {
	Root     *Node // <html> 元素
	Revision uint64 // 每次 DOM 变更自增，供渲染层判断是否需要重排
	OnDirty  func() // DOM 变更回调，用于触发下一帧重排重绘
}

// MarkDirty 标记文档已变更并通知宿主。
func (d *Document) MarkDirty() {
	d.Revision++
	if d.OnDirty != nil {
		d.OnDirty()
	}
}

// Parse 从 HTML 字符串构建 DOM 树。
func Parse(src string) (*Document, error) {
	return ParseReader(strings.NewReader(src))
}

// ParseReader 从任意 reader 构建 DOM 树。
func ParseReader(r io.Reader) (*Document, error) {
	root, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	return &Document{Root: build(root, nil)}, nil
}

// build 把 x/net/html 的树转换为本内核的精简 Node 树，丢弃注释与空白文本。
func build(hn *html.Node, parent *Node) *Node {
	switch hn.Type {
	case html.DocumentNode, html.DoctypeNode:
		// 文档节点与 doctype 不产生 DOM 节点，直接下钻子节点
		var last *Node
		for c := hn.FirstChild; c != nil; c = c.NextSibling {
			if n := build(c, parent); n != nil {
				last = n
			}
		}
		return last
	case html.ElementNode:
		n := &Node{
			Type:     ElementNode,
			Tag:      strings.ToLower(hn.Data),
			Attr:     make(map[string]string, len(hn.Attr)),
			Parent:   parent,
			htmlNode: hn,
		}
		for _, a := range hn.Attr {
			n.Attr[strings.ToLower(a.Key)] = a.Val
		}
		for c := hn.FirstChild; c != nil; c = c.NextSibling {
			if child := build(c, n); child != nil {
				n.Children = append(n.Children, child)
			}
		}
		return n
	case html.TextNode:
		text := strings.TrimSpace(hn.Data)
		if text == "" {
			return nil
		}
		return &Node{Type: TextNode, Text: text, Parent: parent}
	default:
		return nil
	}
}

// Walk 深度优先遍历整棵树，对每个节点调用 fn。
func (d *Document) Walk(fn func(*Node)) {
	if d == nil || d.Root == nil {
		return
	}
	walk(d.Root, fn)
}

func walk(n *Node, fn func(*Node)) {
	fn(n)
	for _, c := range n.Children {
		walk(c, fn)
	}
}

// Dump 输出缩进的树结构，便于调试。
func (d *Document) Dump() string {
	var b strings.Builder
	if d == nil || d.Root == nil {
		return "<empty>"
	}
	dump(d.Root, 0, &b)
	return b.String()
}

func dump(n *Node, depth int, b *strings.Builder) {
	b.WriteString(strings.Repeat("  ", depth))
	if n.Type == TextNode {
		b.WriteString("#text ")
		b.WriteString(n.Text)
	} else {
		b.WriteString("<")
		b.WriteString(n.Tag)
		if id := n.ID(); id != "" {
			b.WriteString(" id=")
			b.WriteString(id)
		}
		b.WriteString(">")
	}
	b.WriteByte('\n')
	for _, c := range n.Children {
		dump(c, depth+1, b)
	}
}
