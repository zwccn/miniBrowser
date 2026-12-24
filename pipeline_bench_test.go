package main

import (
	"os"
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/paint"
	"gobrowser/internal/render"
)

// benchHTML 从 demo 文件加载，若不存在则退回内置简单页面。
func benchHTML(b *testing.B) string {
	b.Helper()
	data, err := os.ReadFile("demo_p7_css.html")
	if err != nil {
		return `<!doctype html><html><body><h1>Hello</h1><p>text</p></body></html>`
	}
	return string(data)
}

func benchFonts(b *testing.B) *render.FontBook {
	b.Helper()
	f, err := render.NewFontBook()
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { f.Close() })
	return f
}

func BenchmarkPipeline(b *testing.B) {
	src := benchHTML(b)
	doc, err := dom.Parse(src)
	if err != nil {
		b.Fatal(err)
	}
	fonts := benchFonts(b)
	env := css.MediaEnv{ViewportW: 800, ViewportH: 600}

	b.Run("DOMParse", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := dom.Parse(src); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("CSSCompute", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			css.NewEngineWithEnv(doc, nil, "", env).ComputeWithPseudo(doc, 800, 600)
		}
	})
	styles, pseudos := css.NewEngineWithEnv(doc, nil, "", env).ComputeWithPseudo(doc, 800, 600)
	lay := &layout.Engine{Measurer: fonts, PseudoStyles: pseudos}
	b.Run("Layout", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = lay.Layout(doc, styles, 800, 600)
		}
	})
	box := lay.Layout(doc, styles, 800, 600)
	b.Run("Paint", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = paint.Build(box)
		}
	})
	b.Run("Full", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			s, p := css.NewEngineWithEnv(doc, nil, "", env).ComputeWithPseudo(doc, 800, 600)
			bx := (&layout.Engine{Measurer: fonts, PseudoStyles: p}).Layout(doc, s, 800, 600)
			_ = paint.Build(bx)
		}
	})
}
