package main

import (
	"testing"

	"gobrowser/internal/css"
	"gobrowser/internal/dom"
)

func TestP7CLayers(t *testing.T) {
	const src = `<html><head><style>
		@layer reset, theme;
		@layer reset { #a { color: #ff0000; } }
		@layer theme { #a { color: #00ff00; } }
		#a { font-size: 20px; }
		@layer theme { #b { color: #0000ff !important; } }
		@layer reset { #b { color: #ff0000 !important; } }
		#b { color: #00ff00 !important; }
	</style></head>
	<body><div id="a"></div><div id="b"></div></body></html>`
	a := p7FindStyle(t, src, "a", css.DefaultMediaEnv())
	if !approxEq(a.Color.G, 1, 0.01) || a.Color.R != 0 {
		t.Fatalf("后声明的 @layer theme 应覆盖 reset，得到 %+v", a.Color)
	}
	if a.FontSize != 20 {
		t.Fatalf("未分层规则应覆盖所有分层规则，font-size = %v", a.FontSize)
	}
	b := p7FindStyle(t, src, "b", css.DefaultMediaEnv())
	if !approxEq(b.Color.R, 1, 0.01) || b.Color.B != 0 {
		t.Fatalf("@layer !important 应反转层顺序：先声明的 reset 层胜出，得到 %+v", b.Color)
	}
}

func TestP7CLayerAcrossStyleSheets(t *testing.T) {
	const src = `<html><head>
		<style>@layer base { #x { color: #ff0000; } }</style>
		<style>@layer override { #x { color: #0000ff; } }</style>
	</head><body><div id="x"></div></body></html>`
	x := p7FindStyle(t, src, "x", css.DefaultMediaEnv())
	if !approxEq(x.Color.B, 1, 0.01) || x.Color.R != 0 {
		t.Fatalf("跨 <style> 的全局层顺序不成立: %+v", x.Color)
	}
}

func TestP7CPropertyRule(t *testing.T) {
	const src = `<html><head><style>
		@property --brand {
			syntax: "<color>";
			inherits: true;
			initial-value: #336699;
		}
		@property --local {
			syntax: "<length>";
			inherits: false;
			initial-value: 10px;
		}
		#p { --brand: #ff0000; --local: 24px; }
		#bad { --brand: not-a-color; --local: 40px; }
		#child { color: var(--brand); width: var(--local); }
	</style></head><body>
		<div id="p"><div id="child"></div></div>
		<div id="bad"></div>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	styles := css.NewEngineWithEnv(doc, nil, "", css.DefaultMediaEnv()).ComputeWithViewport(doc, 800, 600)
	p := styles[doc.FindByID("p")]
	child := styles[doc.FindByID("child")]
	bad := styles[doc.FindByID("bad")]
	if p.CustomProps["--brand"] != "#ff0000" || p.CustomProps["--local"] != "24px" {
		t.Fatalf("自定义属性计算值错误: %+v", p.CustomProps)
	}
	if !approxEq(child.Color.R, 1, 0.01) || child.Color.B != 0 {
		t.Fatalf("inherits:true 的 @property 未继承: %+v", child.Color)
	}
	if child.CustomProps["--local"] != "10px" {
		t.Fatalf("inherits:false 应使用 initial-value，得到 %q", child.CustomProps["--local"])
	}
	if bad.CustomProps["--brand"] != "#336699" {
		t.Fatalf("非法 <color> 应回退 initial-value，得到 %q", bad.CustomProps["--brand"])
	}
	if bad.CustomProps["--local"] != "40px" {
		t.Fatalf("合法 <length> 应保留，得到 %q", bad.CustomProps["--local"])
	}
}

func TestP7CLHUnits(t *testing.T) {
	const src = `<html><head><style>
		html { font-size: 20px; line-height: 1.5; }
		#a { font-size: 16px; line-height: 2; height: 2lh; margin-top: 1rlh; padding-left: calc(1lh + 4px); }
	</style></head><body><div id="a"></div></body></html>`
	a := p7FindStyle(t, src, "a", css.DefaultMediaEnv())
	ctx := css.ResolveCtx{FontSize: a.FontSize, RootFontSize: 20, LineHeight: a.FontSize * a.LineHeight, RootLineHeight: 30, ViewportW: 800, ViewportH: 600, ContainingW: 800}
	if got := a.Height.Resolve(ctx); !approxEq(got, 64, 0.01) {
		t.Fatalf("2lh = %v, want 64", got)
	}
	if got := a.Margin.Top.Resolve(ctx); !approxEq(got, 30, 0.01) {
		t.Fatalf("1rlh = %v, want 30", got)
	}
	if got := a.Padding.Left.Resolve(ctx); !approxEq(got, 36, 0.01) {
		t.Fatalf("calc(1lh + 4px) = %v, want 36", got)
	}
}

func TestP7CLogicalProperties(t *testing.T) {
	const src = `<html><head><style>
		#a {
			inline-size: 240px; block-size: 80px;
			margin-inline: 10px 20px; margin-block: 5px;
			padding-inline-start: 12px; padding-inline-end: 14px;
			padding-block: 6px 8px;
			inset-inline-start: 30px; inset-block-end: 40px;
			position: absolute;
		}
	</style></head><body><div id="a"></div></body></html>`
	a := p7FindStyle(t, src, "a", css.DefaultMediaEnv())
	if a.Width.Val != 240 || a.Height.Val != 80 {
		t.Fatalf("inline-size / block-size 映射失败: %v x %v", a.Width, a.Height)
	}
	if a.Margin.Left.Val != 10 || a.Margin.Right.Val != 20 || a.Margin.Top.Val != 5 || a.Margin.Bottom.Val != 5 {
		t.Fatalf("margin-inline / margin-block 映射失败: %+v", a.Margin)
	}
	if a.Padding.Left.Val != 12 || a.Padding.Right.Val != 14 || a.Padding.Top.Val != 6 || a.Padding.Bottom.Val != 8 {
		t.Fatalf("padding 逻辑属性映射失败: %+v", a.Padding)
	}
	if a.Left.Val != 30 || a.Bottom.Val != 40 {
		t.Fatalf("inset 逻辑属性映射失败: left=%v bottom=%v", a.Left, a.Bottom)
	}
}
