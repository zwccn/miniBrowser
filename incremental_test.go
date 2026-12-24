package main

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

const incrTestHTML = `<!doctype html><html><head><title>incremental</title><style>
:root { --accent: #1a6dbb; }
body { background: #ffffff; color: #222222; }
#box { height: 140px; overflow: hidden; border: 1px solid #888; }
.note { font-size: 16px; }
</style></head><body>
<h1 id="title">Header</h1>
<p id="before" class="note" style="color: var(--accent);">Before paragraph</p>
<div id="box" style="height: 140px; overflow: hidden; border: 1px solid #888888;">
  <div id="inner" style="color: #123456;">Original text</div>
  <p id="inner2">Second line</p>
</div>
<p id="after" class="note">After paragraph</p>
</body></html>`

func newTestFontBook(t *testing.T) *render.FontBook {
	t.Helper()
	f, err := render.NewFontBook()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func newTestPipeline(doc *dom.Document, fonts *render.FontBook) *incrementalPipeline {
	return &incrementalPipeline{
		doc:      doc,
		Measurer: fonts,
	}
}

func renderPipelineFrame(p *incrementalPipeline, w, h int) (image.Image, frameResult) {
	fr := p.Frame(w, h, css.DefaultMediaEnv(), nil)
	cmds := paint.Build(fr.Box, paint.Rect{X: 0, Y: 0, W: float64(w), H: float64(h)})
	img := render.NewSurface(p.Measurer.(*render.FontBook)).RenderToImage(cmds, w, h)
	return img, fr
}

func assertImagesEqual(t *testing.T, got, want image.Image) {
	t.Helper()
	b := got.Bounds()
	if b != want.Bounds() {
		t.Fatalf("bounds mismatch: got=%v want=%v", b, want.Bounds())
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			gr, gg, gb, ga := got.At(x, y).RGBA()
			wr, wg, wb, wa := want.At(x, y).RGBA()
			if gr != wr || gg != wg || gb != wb || ga != wa {
				t.Fatalf("pixel mismatch at (%d,%d): got=(%d,%d,%d,%d) want=(%d,%d,%d,%d)",
					x, y, gr, gg, gb, ga, wr, wg, wb, wa)
			}
		}
	}
}

func TestIncrementalEquivalence(t *testing.T) {
	const W, H = 720, 480
	fonts := newTestFontBook(t)

	cases := []struct {
		name     string
		html     string
		mut      func(*dom.Document)
		wantMode string
	}{
		{
			name: "visual-only color",
			html: incrTestHTML,
			mut: func(d *dom.Document) {
				d.SetAttribute(d.FindByID("inner"), "style", "color: #abcdef;")
			},
			wantMode: "visual-only",
		},
		{
			name: "visual-only transform",
			html: incrTestHTML,
			mut: func(d *dom.Document) {
				d.SetAttribute(d.FindByID("inner"), "style", "color: #123456; transform: rotate(10deg);")
			},
			wantMode: "visual-only",
		},
		{
			name: "text change inside isolated container",
			html: incrTestHTML,
			mut: func(d *dom.Document) {
				d.SetTextContent(d.FindByID("inner"), "Much longer replacement text here")
			},
			wantMode: "subtree-layout",
		},
		{
			name: "structure change inside isolated container",
			html: incrTestHTML,
			mut: func(d *dom.Document) {
				_ = d.SetInnerHTML(d.FindByID("inner"), `<span style="font-weight:bold;font-size:18px">A</span><em>B</em>`)
			},
			wantMode: "subtree-layout",
		},
		{
			name: "change outside isolated container falls back to full",
			html: incrTestHTML,
			mut: func(d *dom.Document) {
				d.SetTextContent(d.FindByID("after"), "Changed after paragraph")
			},
			wantMode: "full",
		},
		{
			name: "stylesheet change falls back to full",
			html: incrTestHTML,
			mut: func(d *dom.Document) {
				for _, c := range d.Head().Children {
					if c.Type == dom.ElementNode && c.Tag == "style" {
						d.SetTextContent(c, "body { background: #f5f5f5; } h1 { color: green; }")
					}
				}
			},
			wantMode: "full",
		},
		{
			name: "relational selector falls back to full",
			html: `<html><head><style>.a:has(.b) { color: red; }</style></head><body><div id="x" class="a"><span class="b">hi</span></div></body></html>`,
			mut: func(d *dom.Document) {
				d.SetAttribute(d.FindByID("x"), "style", "color: blue;")
			},
			wantMode: "full",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, err := dom.Parse(c.html)
			if err != nil {
				t.Fatal(err)
			}
			pipe := newTestPipeline(doc, fonts)
			// 首帧全量
			_, first := renderPipelineFrame(pipe, W, H)
			if first.Mode != "full" {
				t.Fatalf("first frame mode = %s, want full", first.Mode)
			}

			c.mut(doc)
			gotImg, gotFr := renderPipelineFrame(pipe, W, H)

			// 用全新管线计算全量基线
			fullPipe := newTestPipeline(doc, fonts)
			wantImg, wantFr := renderPipelineFrame(fullPipe, W, H)
			if wantFr.Mode != "full" {
				t.Fatalf("baseline mode = %s, want full", wantFr.Mode)
			}

			assertImagesEqual(t, gotImg, wantImg)
			if gotFr.Mode != c.wantMode {
				t.Errorf("mode = %s, want %s", gotFr.Mode, c.wantMode)
			}
			if c.wantMode != "full" && gotFr.Recalculated >= wantFr.Recalculated {
				t.Errorf("incremental recalculated %d nodes, not less than full %d",
					gotFr.Recalculated, wantFr.Recalculated)
			}
		})
	}
}

func TestIncrementalViewportChangeFull(t *testing.T) {
	fonts := newTestFontBook(t)
	doc, err := dom.Parse(incrTestHTML)
	if err != nil {
		t.Fatal(err)
	}
	pipe := newTestPipeline(doc, fonts)
	renderPipelineFrame(pipe, 720, 480)
	_, fr := renderPipelineFrame(pipe, 600, 400)
	if fr.Mode != "full" {
		t.Fatalf("viewport change mode = %s, want full", fr.Mode)
	}
}

// 构造带大量兄弟节点与一个隔离容器的页面，用于性能基准。
func incrBenchHTML(n int) string {
	var b strings.Builder
	b.WriteString(`<html><head><style>.row { padding: 2px 4px; color: #333; } #box { height: 200px; overflow: hidden; }</style></head><body>`)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, `<p class="row">Row %d with some text content to measure.</p>`, i)
	}
	b.WriteString(`<div id="box"><div id="inner" style="color: #111;">Original</div></div>`)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, `<p class="row">Tail %d with some text content to measure.</p>`, i)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}

func BenchmarkIncrementalPipeline(b *testing.B) {
	fonts, err := render.NewFontBook()
	if err != nil {
		b.Fatal(err)
	}
	defer fonts.Close()
	const W, H = 800, 600

	// 全量基线
	docFull, _ := dom.Parse(incrBenchHTML(100))
	innerFull := docFull.FindByID("inner")
	b.Run("Full/VisualOnly", func(b *testing.B) {
		fp := newTestPipeline(docFull, fonts)
		fp.Frame(W, H, css.DefaultMediaEnv(), nil)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			docFull.SetAttribute(innerFull, "style", "color: #112233;")
			fp.prevBox, fp.prevStyles, fp.prevPseudo = nil, nil, nil
			fp.Frame(W, H, css.DefaultMediaEnv(), nil)
		}
	})
	b.Run("Incr/VisualOnly", func(b *testing.B) {
		doc, _ := dom.Parse(incrBenchHTML(100))
		inner := doc.FindByID("inner")
		fp := newTestPipeline(doc, fonts)
		fp.Frame(W, H, css.DefaultMediaEnv(), nil)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			doc.SetAttribute(inner, "style", "color: #112233;")
			fp.Frame(W, H, css.DefaultMediaEnv(), nil)
		}
	})
	b.Run("Incr/SubtreeLayout", func(b *testing.B) {
		doc, _ := dom.Parse(incrBenchHTML(100))
		inner := doc.FindByID("inner")
		fp := newTestPipeline(doc, fonts)
		fp.Frame(W, H, css.DefaultMediaEnv(), nil)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			doc.SetTextContent(inner, fmt.Sprintf("Updated text %d with varying length", i))
			fp.Frame(W, H, css.DefaultMediaEnv(), nil)
		}
	})
}
