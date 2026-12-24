package css

import "testing"

func TestParseConicGradient(t *testing.T) {
	g, ok := ParseConicGradient("conic-gradient(from 45deg, #f00, #0f0 50%, #00f)")
	if !ok {
		t.Fatal("未能解析 conic-gradient")
	}
	if g.FromAngle != 45 {
		t.Fatalf("FromAngle = %v, want 45", g.FromAngle)
	}
	if len(g.Stops) != 3 {
		t.Fatalf("色标数 = %d, want 3", len(g.Stops))
	}
	if g.Stops[1].Offset != 0.5 {
		t.Fatalf("第二个色标偏移 = %v, want 0.5", g.Stops[1].Offset)
	}
	if _, ok := ParseConicGradient("conic-gradient(#f00)"); ok {
		t.Fatal("单个色标应解析失败")
	}
}

func TestMultiBackgroundLayers(t *testing.T) {
	st := DefaultStyle()
	st.Apply([]Declaration{{
		Property: "background",
		Value:    "url(a.png) no-repeat center / cover, linear-gradient(90deg, #f00, #00f) padding-box, #123456",
	}})
	if len(st.BackgroundLayers) != 3 {
		t.Fatalf("图层数 = %d, want 3", len(st.BackgroundLayers))
	}
	if st.BackgroundLayers[0].Image.Kind != "url" || st.BackgroundLayers[0].Repeat.X {
		t.Fatalf("首层解析错误: %+v", st.BackgroundLayers[0])
	}
	if st.BackgroundLayers[1].Image.Kind != "linear-gradient" || st.BackgroundLayers[1].Clip != "padding-box" {
		t.Fatalf("次层解析错误: %+v", st.BackgroundLayers[1])
	}
	if !st.BackgroundLayers[2].HasColor || st.BackgroundLayers[2].Image.Kind != "none" {
		t.Fatalf("末层解析错误: %+v", st.BackgroundLayers[2])
	}
	if st.BackgroundImage.Kind != "url" {
		t.Fatalf("同步的 BackgroundImage = %q, want url", st.BackgroundImage.Kind)
	}
}

func TestBackgroundShorthandResetsImage(t *testing.T) {
	st := DefaultStyle()
	st.Apply([]Declaration{{Property: "background-image", Value: "linear-gradient(90deg, #f00, #00f)"}})
	if st.BackgroundImage.Kind != "linear-gradient" {
		t.Fatal("未设置渐变")
	}
	st.Apply([]Declaration{{Property: "background", Value: "#1e2638"}})
	if st.BackgroundImage.Kind != "none" {
		t.Fatalf("background 简写未清空旧背景图: %q", st.BackgroundImage.Kind)
	}
	if st.BackgroundColor.R != 30.0/255 || st.BackgroundColor.G != 38.0/255 || st.BackgroundColor.B != 56.0/255 {
		t.Fatalf("背景色解析错误: %+v", st.BackgroundColor)
	}
}

func TestBackgroundClipOriginLonghands(t *testing.T) {
	st := DefaultStyle()
	st.Apply([]Declaration{
		{Property: "background-clip", Value: "content-box"},
		{Property: "background-origin", Value: "border-box"},
	})
	if st.BackgroundClip != "content-box" || st.BackgroundOrigin != "border-box" {
		t.Fatalf("clip/origin = %q/%q", st.BackgroundClip, st.BackgroundOrigin)
	}
}
