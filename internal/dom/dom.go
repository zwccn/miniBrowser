// Package dom 负责把 HTML 解析为 DOM 树。
// 只依赖 golang.org/x/net/html，与渲染、布局完全解耦。
package dom

import (
	"io"
	"strings"
	"unicode"

	"gobrowser/internal/canvas"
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

	// Canvas 为 <canvas> 元素的 2D 绘图命令表面（非 canvas 元素为 nil）。
	Canvas *canvas.Surface

	// ScrollX / ScrollY 是 overflow 容器内容区的滚动偏移（像素）。
	ScrollX, ScrollY float64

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

// MutationRecord 描述一次 DOM 变更（供 MutationObserver 使用）。
type MutationRecord struct {
	Type          string // "attributes" | "childList" | "characterData"
	Target        *Node
	AttributeName string
	OldValue      string
	HasOldValue   bool
	Added         []*Node
	Removed       []*Node
}

// Document 持有一棵完整 DOM 树。
type Document struct {
	Root      *Node // <html> 元素
	Revision  uint64 // 每次 DOM 变更自增，供渲染层判断是否需要重排
	OnDirty   func() // DOM 变更回调，用于触发下一帧重排重绘
	Mutations []MutationRecord // 待投递的 DOM 变更记录（由 MutationObserver 消费）
	muteMutations bool         // ReplaceChild 内部合并记录时使用

	// DirtyRoots 记录自上次 TakeDirtyRoots 以来发生变更的目标节点，
	// 供增量样式级联与局部重排确定受影响子树。
	DirtyRoots []*Node
}

// MarkDirty 标记文档已变更并通知宿主。
func (d *Document) MarkDirty() {
	d.Revision++
	if d.OnDirty != nil {
		d.OnDirty()
	}
}

// MarkDirtyAt 记录变更目标节点并标记脏，供 dom 与 js 包变更 DOM 时调用。
func (d *Document) MarkDirtyAt(n *Node) {
	if n != nil {
		d.DirtyRoots = append(d.DirtyRoots, n)
	}
	d.MarkDirty()
}

// TakeDirtyRoots 取出并清空累积的变更目标节点。
func (d *Document) TakeDirtyRoots() []*Node {
	roots := d.DirtyRoots
	d.DirtyRoots = nil
	return roots
}

func (d *Document) recordMutation(r MutationRecord) {
	if !d.muteMutations {
		d.Mutations = append(d.Mutations, r)
	}
}

// TakeMutations 取出并清空待投递的 DOM 变更记录。
func (d *Document) TakeMutations() []MutationRecord {
	out := d.Mutations
	d.Mutations = nil
	return out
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

// build 把 x/net/html 的树转换为本内核的精简 Node 树，丢弃注释与空文本。
func build(hn *html.Node, parent *Node) *Node {
	return buildWith(hn, parent, false)
}

// buildWith 在 pre/textarea 等元素内保留原始空白，其余位置折叠连续空白。
func buildWith(hn *html.Node, parent *Node, preserveWS bool) *Node {
	switch hn.Type {
	case html.DocumentNode, html.DoctypeNode:
		// 文档节点与 doctype 不产生 DOM 节点，直接下钻子节点
		var last *Node
		for c := hn.FirstChild; c != nil; c = c.NextSibling {
			if n := buildWith(c, parent, preserveWS); n != nil {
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
		childPreserve := preserveWS || n.Tag == "pre" || n.Tag == "textarea" ||
			n.Tag == "listing" || n.Tag == "plaintext" || n.Tag == "style" || n.Tag == "script"
		for c := hn.FirstChild; c != nil; c = c.NextSibling {
			if child := buildWith(c, n, childPreserve); child != nil {
				n.Children = append(n.Children, child)
			}
		}
		return n
	case html.TextNode:
		text := normalizeText(hn.Data, preserveWS)
		if text == "" {
			return nil
		}
		return &Node{Type: TextNode, Text: text, Parent: parent}
	default:
		return nil
	}
}

// normalizeText 折叠连续空白为单个空格，并保留行内元素边界处的空格。
func normalizeText(s string, preserve bool) string {
	if preserve {
		return strings.ReplaceAll(s, "\r\n", "\n")
	}
	var b strings.Builder
	pendingSpace := false
	leadingSpace := len(s) > 0 && unicode.IsSpace(rune(s[0]))
	for _, r := range s {
		if unicode.IsSpace(r) {
			pendingSpace = true
			continue
		}
		if pendingSpace {
			b.WriteByte(' ')
			pendingSpace = false
		}
		b.WriteRune(r)
	}
	if pendingSpace {
		b.WriteByte(' ')
	}
	if b.Len() == 0 {
		return ""
	}
	out := b.String()
	if leadingSpace && out[0] != ' ' {
		return " " + out
	}
	return out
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
	// HTML <template> 的内容属于独立的 content 片段，不参与主文档的
	// 选择器查询、样式表收集与脚本执行；访问 template 节点本身后停止递归。
	if n.Type == ElementNode && n.Tag == "template" {
		return
	}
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
