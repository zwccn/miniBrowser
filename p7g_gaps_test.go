package main

import (
	"image"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/layout"
)

// TestP7GTransformHitTest 验证变换后的命中测试与绘制 CTM 一致。
func TestP7GTransformHitTest(t *testing.T) {
	const src = `<html><head><style>
		body { margin: 0; }
		#moved { position: absolute; left: 100px; top: 100px; width: 100px; height: 100px;
			transform: translate(200px, 0); }
		#rot { position: absolute; left: 400px; top: 100px; width: 200px; height: 50px;
			transform-origin: 50% 50%; transform: rotate(90deg); }
	</style></head><body><div id="moved"></div><div id="rot"></div></body></html>`
	doc, disp, _ := setupP7(t, src)
	if got := disp.HitTest(350, 150); got != doc.FindByID("moved") {
		t.Fatalf("位移后命中失败: got=%v", got)
	}
	if got := disp.HitTest(150, 150); got == doc.FindByID("moved") {
		t.Fatal("位移前的原始位置仍命中元素")
	}
	// #rot 原盒 (400,100)-(600,150)，绕中心 (500,125) 旋转 90° 后占据 (475,25)-(525,225)。
	if got := disp.HitTest(500, 200); got != doc.FindByID("rot") {
		t.Fatalf("旋转后命中失败: got=%v", got)
	}
	if got := disp.HitTest(440, 125); got == doc.FindByID("rot") {
		t.Fatal("旋转前的左侧位置仍命中元素")
	}
}

// TestP7GDatasetProxy 验证 dataset 新增字段直接双向同步到 data-* 属性。
func TestP7GDatasetProxy(t *testing.T) {
	const src = `<html><body><div id="box" data-foo="1"></div></body></html>`
	_, _, eng := setupP7(t, src)
	got := evalP7(t, eng, `(() => {
		var el = document.getElementById('box');
		var ds = el.dataset;
		var a = ds.foo;
		ds.newKey = 'hello';
		var b = el.getAttribute('data-new-key');
		var c = ('newKey' in ds);
		var keys = Object.keys(ds).sort().join(',');
		delete ds.foo;
		var d = el.hasAttribute('data-foo');
		return [a, b, c, keys, d].join('|');
	})()`)
	if got != "1|hello|true|foo,newKey|false" {
		t.Fatalf("dataset Proxy 行为异常: got=%q", got)
	}
}

// TestP7GSelectPopupScroll 验证超过 8 项的 <select> 弹层可滚动与选择。
func TestP7GSelectPopupScroll(t *testing.T) {
	const src = `<html><body><select id="s">` +
		`<option>A0</option><option>A1</option><option>A2</option><option>A3</option>` +
		`<option>A4</option><option>A5</option><option>A6</option><option>A7</option>` +
		`<option>A8</option><option>A9</option><option>A10</option><option>A11</option>` +
		`</select></body></html>`
	doc, disp, _ := setupP7(t, src)
	sel := doc.FindByID("s")
	disp.ToggleSelect(sel)
	pop, ok := disp.SelectPopup()
	if !ok || pop.Total != 12 || len(pop.Options) != 8 || pop.Options[0] != "A0" {
		t.Fatalf("初始弹层异常: ok=%v total=%d visible=%d", ok, pop.Total, len(pop.Options))
	}
	if !disp.HandleWheel(pop.Rect.X+20, pop.Rect.Y+10, 0, 120, 0, event.Modifiers{}) {
		t.Fatal("弹层滚轮未消费")
	}
	pop, _ = disp.SelectPopup()
	if pop.ScrollOffset != 1 || pop.Options[0] != "A1" {
		t.Fatalf("弹层滚动异常: offset=%d first=%s", pop.ScrollOffset, pop.Options[0])
	}
	if !disp.HandleSelectPopupDown(pop.Rect.X+20, pop.Rect.Y+pop.ItemH/2) {
		t.Fatal("弹层点击未被消费")
	}
	found := ""
	for _, c := range sel.Children {
		if _, ok := c.Attr["selected"]; ok {
			found = c.TextContent()
		}
	}
	if found != "A1" {
		t.Fatalf("滚动后点击选中项错误: got=%q want=A1", found)
	}
}

type recordingImageProvider struct {
	urls []string
}

func (p *recordingImageProvider) LoadImage(src string) (image.Image, float64, float64, bool) {
	p.urls = append(p.urls, src)
	return image.NewRGBA(image.Rect(0, 0, 100, 50)), 100, 50, true
}

// TestP7GSrcsetReevalOnResize 验证 resize 重新布局时重新选择响应式图片资源。
func TestP7GSrcsetReevalOnResize(t *testing.T) {
	const src = `<html><body><img id="pic"
		srcset="small.png 400w, large.png 1000w" sizes="100vw"></body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	provider := &recordingImageProvider{}
	lay := &layout.Engine{Measurer: stubMeasurer{}, Images: provider}
	var round [][]string
	for _, vw := range []float64{400, 1000} {
		start := len(provider.urls)
		styles := css.NewEngine(doc).ComputeWithViewport(doc, vw, 600)
		lay.Layout(doc, styles, vw, 600)
		round = append(round, provider.urls[start:])
	}
	if len(round[0]) == 0 || len(round[1]) == 0 {
		t.Fatal("布局未加载图片资源")
	}
	for _, u := range round[0] {
		if u != "small.png" {
			t.Fatalf("400px 视口应选 small.png: %v", round[0])
		}
	}
	for _, u := range round[1] {
		if u != "large.png" {
			t.Fatalf("1000px 视口应选 large.png: %v", round[1])
		}
	}
}
