package dom

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// FindByID 按 id 属性查找元素节点，找不到返回 nil。
func (d *Document) FindByID(id string) *Node {
	if id == "" {
		return nil
	}
	var found *Node
	d.Walk(func(n *Node) {
		if found == nil && n.Type == ElementNode && n.ID() == id {
			found = n
		}
	})
	return found
}

// Title 读取 <title> 文本；不存在返回空串。
func (d *Document) Title() string {
	var title string
	d.Walk(func(n *Node) {
		if n.Type == ElementNode && n.Tag == "title" {
			for _, c := range n.Children {
				if c.Type == TextNode {
					title += c.Text
				}
			}
		}
	})
	return title
}

// SetTitle 更新 <title> 文本并标记脏。
func (d *Document) SetTitle(title string) {
	var titleEl *Node
	d.Walk(func(n *Node) {
		if titleEl == nil && n.Type == ElementNode && n.Tag == "title" {
			titleEl = n
		}
	})
	if titleEl == nil {
		return
	}
	setTextChildren(titleEl, title)
	d.MarkDirty()
}

// SetTextContent 替换元素的所有子节点为单个文本节点，同步 htmlNode 树并标记脏。
func (d *Document) SetTextContent(n *Node, text string) {
	if n == nil || n.Type != ElementNode {
		return
	}
	setTextChildren(n, text)
	d.MarkDirty()
}

// SetInnerHTML 用 HTML 片段替换元素内容，同步 htmlNode 树并标记脏。
func (d *Document) SetInnerHTML(n *Node, src string) error {
	if n == nil || n.Type != ElementNode || n.htmlNode == nil {
		return nil
	}
	hn := n.htmlNode
	// 清空原 htmlNode 子节点
	for hn.FirstChild != nil {
		hn.RemoveChild(hn.FirstChild)
	}
	// 以当前元素为上下文解析 HTML 片段
	ctx := &html.Node{Type: html.ElementNode, Data: n.Tag, DataAtom: atom.Lookup([]byte(n.Tag))}
	frag, err := html.ParseFragment(strings.NewReader(src), ctx)
	if err != nil {
		return err
	}
	for _, child := range frag {
		hn.AppendChild(child)
	}
	// 从更新后的 htmlNode 重建本节点的 Node 子树
	n.Children = nil
	for c := hn.FirstChild; c != nil; c = c.NextSibling {
		if built := build(c, n); built != nil {
			n.Children = append(n.Children, built)
		}
	}
	d.MarkDirty()
	return nil
}

// SetAttribute 更新元素属性，同步 htmlNode 树并标记脏。
func (d *Document) SetAttribute(n *Node, key, value string) {
	if n == nil || n.Type != ElementNode {
		return
	}
	key = strings.ToLower(key)
	if n.Attr == nil {
		n.Attr = make(map[string]string)
	}
	n.Attr[key] = value
	if hn := n.htmlNode; hn != nil {
		for i := range hn.Attr {
			if strings.ToLower(hn.Attr[i].Key) == key {
				hn.Attr[i].Val = value
				d.MarkDirty()
				return
			}
		}
		hn.Attr = append(hn.Attr, html.Attribute{Key: key, Val: value})
	}
	d.MarkDirty()
}

// InnerHTML 返回元素内部 HTML 的近似表示（用于调试与 innerHTML 读取）。
func (n *Node) InnerHTML() string {
	if n == nil || n.Type != ElementNode {
		return ""
	}
	var b strings.Builder
	for _, c := range n.Children {
		writeNodeHTML(c, &b)
	}
	return b.String()
}

// OuterHTML 返回元素及其子树的近似 HTML 表示。
func (n *Node) OuterHTML() string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	writeNodeHTML(n, &b)
	return b.String()
}

func writeNodeHTML(n *Node, b *strings.Builder) {
	if n.Type == TextNode {
		b.WriteString(html.EscapeString(n.Text))
		return
	}
	b.WriteByte('<')
	b.WriteString(n.Tag)
	for k, v := range n.Attr {
		b.WriteByte(' ')
		b.WriteString(k)
		b.WriteString(`="`)
		b.WriteString(html.EscapeString(v))
		b.WriteByte('"')
	}
	b.WriteByte('>')
	for _, c := range n.Children {
		writeNodeHTML(c, b)
	}
	b.WriteString("</")
	b.WriteString(n.Tag)
	b.WriteByte('>')
}

// setTextChildren 同步更新 Node 与其 htmlNode 的文本子节点。
func setTextChildren(n *Node, text string) {
	n.Children = nil
	if n.htmlNode != nil {
		for n.htmlNode.FirstChild != nil {
			n.htmlNode.RemoveChild(n.htmlNode.FirstChild)
		}
	}
	if text == "" {
		return
	}
	tn := &Node{Type: TextNode, Text: text, Parent: n}
	n.Children = append(n.Children, tn)
	if n.htmlNode != nil {
		ht := &html.Node{Type: html.TextNode, Data: text}
		n.htmlNode.AppendChild(ht)
		tn.htmlNode = ht
	}
}
