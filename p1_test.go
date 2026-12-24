package main

import (
	"image"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
)

type memLoader struct {
	files map[string]string
}

func (m memLoader) Fetch(ref string) ([]byte, error) {
	return []byte(m.files[ref]), nil
}

type fakeImages struct{}

func (fakeImages) LoadImage(src string) (image.Image, float64, float64, bool) {
	if src != "ok.png" {
		return nil, 0, 0, false
	}
	img := image.NewRGBA(image.Rect(0, 0, 120, 60))
	return img, 120, 60, true
}

func TestP1ImageReplacement(t *testing.T) {
	const src = `<html><body>
		<p>Inline <img src="ok.png" alt="ok"> tail</p>
		<img src="ok.png" style="width: 60px;">
		<img src="missing.png" alt="fallback">
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngine(doc).Compute(doc)
	eng := &layout.Engine{Measurer: stubMeasurer{}, Images: fakeImages{}}
	box := eng.Layout(doc, styles, 800, 600)
	cmds := paint.Build(box)

	var imgs []paint.Command
	var texts []string
	for _, c := range cmds {
		switch c.Kind {
		case paint.CmdImage:
			imgs = append(imgs, c)
		case paint.CmdText:
			texts = append(texts, c.Text)
		}
	}
	if len(imgs) != 2 {
		t.Fatalf("期望 2 张图片，实际 %d", len(imgs))
	}
	if imgs[0].Rect.W != 120 || imgs[0].Rect.H != 60 {
		t.Errorf("固有尺寸期望 120x60，实际 %vx%v", imgs[0].Rect.W, imgs[0].Rect.H)
	}
	if imgs[1].Rect.W != 60 || imgs[1].Rect.H != 30 {
		t.Errorf("CSS width=60 期望等比 60x30，实际 %vx%v", imgs[1].Rect.W, imgs[1].Rect.H)
	}
	foundAlt := false
	for _, s := range texts {
		if s == "fallback" {
			foundAlt = true
		}
	}
	if !foundAlt {
		t.Errorf("缺失图片未渲染 alt 文本: %v", texts)
	}
}

func TestP1ExternalStylesheetAndBase(t *testing.T) {
	loader := memLoader{files: map[string]string{
		"https://example.com/assets/theme.css": "h1 { color: #c0392b; } .tag { font-size: 22px; }",
	}}
	const src = `<html><head>
		<base href="https://example.com/assets/">
		<link rel="stylesheet" href="theme.css">
		<style>.tag { color: #1a6dbb; }</style>
	</head><body><h1>Head</h1><p class="tag">Tag</p></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	baseRef := "https://example.com/assets/"
	styles := css.NewEngineWithLoader(doc, loader, baseRef).Compute(doc)
	var h1, tag *dom.Node
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.ElementNode {
			if n.Tag == "h1" {
				h1 = n
			}
			if n.AttrValue("class") == "tag" {
				tag = n
			}
		}
	})
	if h1 == nil || tag == nil {
		t.Fatal("未找到 h1 或 .tag")
	}
	if styles[h1].Color.R < 0.6 || styles[h1].Color.G > 0.3 {
		t.Errorf("外部样式表 h1 颜色未生效: %+v", styles[h1].Color)
	}
	if styles[tag].FontSize != 22 || styles[tag].Color.B < 0.6 {
		t.Errorf("层叠样式不正确: %+v", styles[tag])
	}
}
