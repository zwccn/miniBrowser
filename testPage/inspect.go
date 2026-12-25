//go:build ignore

// inspect.go 打印测试页的布局盒几何（标签、Y、高度、margin），用于与 Chrome 对比。
// 用法: go run testPage/inspect.go testPage/03_inline_style.html
package main

import (
	"fmt"
	"os"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
	"gobrowser/internal/layout"
	"gobrowser/internal/render"
)

type stubMeasurer struct{ fb *render.FontBook }

func (m stubMeasurer) MeasureText(s string, size float64, weight int) (float64, float64) {
	return m.fb.MeasureText(s, size, weight)
}

func walk(b *layout.Box, depth int) {
	if b == nil {
		return
	}
	tag := ""
	if b.Node != nil {
		tag = b.Node.Tag
		if tag == "" {
			tag = "#text"
		}
	}
	if tag != "#text" && tag != "" {
		fmt.Printf("%*s%-10s x=%7.2f y=%7.2f w=%7.2f h=%7.2f  mt=%6.2f mb=%6.2f\n",
			depth*2, "", tag, b.Rect.X, b.Rect.Y, b.Rect.W, b.Rect.H, b.Margin.Top, b.Margin.Bottom)
	}
	for _, c := range b.Children {
		walk(c, depth+1)
	}
}

func main() {
	if len(os.Args) != 2 {
		fmt.Println("usage: inspect.go <html>")
		os.Exit(1)
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	doc, err := dom.Parse(string(data))
	if err != nil {
		panic(err)
	}
	fb, err := render.NewFontBook()
	if err != nil {
		panic(err)
	}
	defer fb.Close()
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).Compute(doc)
	box := (&layout.Engine{Measurer: stubMeasurer{fb}}).Layout(doc, styles, 800, 600)
	walk(box, 0)
}
