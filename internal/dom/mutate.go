package dom

import (
	"errors"
	"strings"

	"github.com/andybalholm/cascadia"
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
	d.MarkDirtyAt(titleEl)
}

// SetTextContent 替换元素的所有子节点为单个文本节点，同步 htmlNode 树并标记脏。
func (d *Document) SetTextContent(n *Node, text string) {
	if n == nil || n.Type != ElementNode {
		return
	}
	old := n.TextContent()
	removed := append([]*Node(nil), n.Children...)
	var added []*Node
	setTextChildren(n, text)
	added = append(added, n.Children...)
	d.recordMutation(MutationRecord{
		Type: "characterData", Target: n, OldValue: old, HasOldValue: true,
		Added: added, Removed: removed,
	})
	d.MarkDirtyAt(n)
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
	removed := append([]*Node(nil), n.Children...)
	n.Children = nil
	for c := hn.FirstChild; c != nil; c = c.NextSibling {
		if built := build(c, n); built != nil {
			n.Children = append(n.Children, built)
		}
	}
	d.recordMutation(MutationRecord{
		Type: "childList", Target: n,
		Added: append([]*Node(nil), n.Children...), Removed: removed,
	})
	d.MarkDirtyAt(n)
	return nil
}

// SetAttribute 更新元素属性，同步 htmlNode 树并标记脏。
func (d *Document) SetAttribute(n *Node, key, value string) {
	if n == nil || n.Type != ElementNode {
		return
	}
	key = strings.ToLower(key)
	old, existed := n.Attr[key]
	if n.Attr == nil {
		n.Attr = make(map[string]string)
	}
	n.Attr[key] = value
	if hn := n.htmlNode; hn != nil {
		for i := range hn.Attr {
			if strings.ToLower(hn.Attr[i].Key) == key {
				hn.Attr[i].Val = value
				if !existed || old != value {
					d.recordMutation(MutationRecord{
						Type: "attributes", Target: n, AttributeName: key,
						OldValue: old, HasOldValue: existed,
					})
				}
				d.MarkDirtyAt(n)
				return
			}
		}
		hn.Attr = append(hn.Attr, html.Attribute{Key: key, Val: value})
	}
	if !existed || old != value {
		d.recordMutation(MutationRecord{
			Type: "attributes", Target: n, AttributeName: key,
			OldValue: old, HasOldValue: existed,
		})
	}
	d.MarkDirtyAt(n)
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

// CreateElement 创建游离的元素节点，供 JS document.createElement 使用。
func (d *Document) CreateElement(tag string) *Node {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if tag == "" {
		return nil
	}
	hn := &html.Node{Type: html.ElementNode, Data: tag, DataAtom: atom.Lookup([]byte(tag))}
	return &Node{Type: ElementNode, Tag: tag, Attr: make(map[string]string), htmlNode: hn}
}

// CreateTextNode 创建游离的文本节点。
func (d *Document) CreateTextNode(text string) *Node {
	return &Node{Type: TextNode, Text: text}
}

// AppendChild 把 child 追加到 parent 末尾，并同步 htmlNode 树与脏标记。
func (d *Document) AppendChild(parent, child *Node) error {
	if parent == nil || child == nil || parent.Type != ElementNode {
		return errors.New("appendChild: parent 必须是元素节点")
	}
	if child == parent || isAncestor(parent, child) {
		return errors.New("appendChild: 不能把祖先节点追加到自身后代下")
	}
	if child.Parent != nil {
		d.RemoveChild(child.Parent, child)
	}
	parent.Children = append(parent.Children, child)
	child.Parent = parent
	if child.Type == ElementNode && child.htmlNode != nil && parent.htmlNode != nil {
		parent.htmlNode.AppendChild(child.htmlNode)
	}
	d.recordMutation(MutationRecord{Type: "childList", Target: parent, Added: []*Node{child}})
	d.MarkDirtyAt(parent)
	return nil
}

// InsertBefore 把 child 插入到 parent 的 ref 节点之前；ref 为 nil 时等价 AppendChild。
func (d *Document) InsertBefore(parent, child, ref *Node) error {
	if parent == nil || child == nil || parent.Type != ElementNode {
		return errors.New("insertBefore: parent 必须是元素节点")
	}
	if ref != nil && ref.Parent != parent {
		return errors.New("insertBefore: ref 不是 parent 的子节点")
	}
	if ref == nil {
		return d.AppendChild(parent, child)
	}
	if child == parent || isAncestor(parent, child) {
		return errors.New("insertBefore: 不能把祖先节点插入到自身后代下")
	}
	if child.Parent != nil {
		d.RemoveChild(child.Parent, child)
	}
	idx := -1
	for i, c := range parent.Children {
		if c == ref {
			idx = i
			break
		}
	}
	if idx < 0 {
		return errors.New("insertBefore: ref 不是 parent 的子节点")
	}
	parent.Children = append(parent.Children, nil)
	copy(parent.Children[idx+1:], parent.Children[idx:])
	parent.Children[idx] = child
	child.Parent = parent
	if child.Type == ElementNode && child.htmlNode != nil && parent.htmlNode != nil {
		parent.htmlNode.InsertBefore(child.htmlNode, htmlNodeAt(parent, idx))
	}
	d.recordMutation(MutationRecord{Type: "childList", Target: parent, Added: []*Node{child}})
	d.MarkDirtyAt(parent)
	return nil
}

// htmlNodeAt 返回 parent.Children[idx] 对应的 html.Node（文本节点在 htmlNode 树中不存在）。
func htmlNodeAt(parent *Node, idx int) *html.Node {
	if parent.htmlNode == nil || idx < 0 || idx >= len(parent.Children) {
		return nil
	}
	hi := 0
	for ci := 0; ci < idx; ci++ {
		if parent.Children[ci].Type == ElementNode && parent.Children[ci].htmlNode != nil {
			hi++
		}
	}
	for cur := parent.htmlNode.FirstChild; cur != nil; cur = cur.NextSibling {
		if cur.Type == html.ElementNode {
			if hi == 0 {
				return cur
			}
			hi--
		}
	}
	return nil
}

// ReplaceChild 用 newChild 替换 parent 中的 oldChild，并返回被替换的节点。
func (d *Document) ReplaceChild(parent, newChild, oldChild *Node) (*Node, error) {
	if parent == nil || newChild == nil || oldChild == nil || oldChild.Parent != parent {
		return nil, errors.New("replaceChild: 非法节点参数")
	}
	if newChild == parent || isAncestor(parent, newChild) {
		return nil, errors.New("replaceChild: 不能把祖先节点插入到自身后代下")
	}
	d.muteMutations = true
	err := d.InsertBefore(parent, newChild, oldChild)
	if err == nil {
		d.RemoveChild(parent, oldChild)
	}
	d.muteMutations = false
	if err != nil {
		return nil, err
	}
	d.recordMutation(MutationRecord{
		Type: "childList", Target: parent,
		Added: []*Node{newChild}, Removed: []*Node{oldChild},
	})
	return oldChild, nil
}

// RemoveChild 从 parent 移除 child，并同步 htmlNode 树与脏标记。
func (d *Document) RemoveChild(parent, child *Node) {
	if parent == nil || child == nil || child.Parent != parent {
		return
	}
	for i, c := range parent.Children {
		if c == child {
			parent.Children = append(parent.Children[:i], parent.Children[i+1:]...)
			break
		}
	}
	child.Parent = nil
	if child.htmlNode != nil && parent.htmlNode != nil {
		parent.htmlNode.RemoveChild(child.htmlNode)
	}
	d.recordMutation(MutationRecord{Type: "childList", Target: parent, Removed: []*Node{child}})
	d.MarkDirtyAt(parent)
}

func isAncestor(n, target *Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p == target {
			return true
		}
	}
	return false
}

// RemoveAttribute 删除元素属性并同步 htmlNode 树。
func (d *Document) RemoveAttribute(n *Node, key string) {
	if n == nil || n.Type != ElementNode {
		return
	}
	key = strings.ToLower(key)
	old, existed := n.Attr[key]
	delete(n.Attr, key)
	if hn := n.htmlNode; hn != nil {
		for i := range hn.Attr {
			if strings.ToLower(hn.Attr[i].Key) == key {
				hn.Attr = append(hn.Attr[:i], hn.Attr[i+1:]...)
				break
			}
		}
	}
	if existed {
		d.recordMutation(MutationRecord{
			Type: "attributes", Target: n, AttributeName: key,
			OldValue: old, HasOldValue: true,
		})
	}
	d.MarkDirtyAt(n)
}

// Body 返回 <body> 元素。
func (d *Document) Body() *Node { return d.findByTag("body") }

// Head 返回 <head> 元素。
func (d *Document) Head() *Node { return d.findByTag("head") }

func (d *Document) findByTag(tag string) *Node {
	var found *Node
	d.Walk(func(n *Node) {
		if found == nil && n.Type == ElementNode && n.Tag == tag {
			found = n
		}
	})
	return found
}

// QuerySelector 返回匹配 CSS 选择器的第一个元素。
func (d *Document) QuerySelector(sel string) *Node {
	all := d.QuerySelectorAll(sel)
	if len(all) == 0 {
		return nil
	}
	return all[0]
}

// QuerySelectorAll 返回匹配 CSS 选择器的所有元素（按文档顺序）。
func (d *Document) QuerySelectorAll(sel string) []*Node {
	compiled, err := cascadia.Parse(sel)
	if err != nil {
		return nil
	}
	var out []*Node
	d.Walk(func(n *Node) {
		if n.Type == ElementNode && n.HTMLNode() != nil && compiled.Match(n.HTMLNode()) {
			out = append(out, n)
		}
	})
	return out
}

// TextContent 返回节点及其后代所有文本内容的拼接。
func (n *Node) TextContent() string {
	if n == nil {
		return ""
	}
	if n.Type == TextNode {
		return n.Text
	}
	var b strings.Builder
	for _, c := range n.Children {
		b.WriteString(c.TextContent())
	}
	return b.String()
}

// TagName 返回大写标签名（文本节点返回空串）。
func (n *Node) TagName() string {
	if n == nil || n.Type != ElementNode {
		return ""
	}
	return strings.ToUpper(n.Tag)
}
