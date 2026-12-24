package css

import (
	"math"
	"testing"

	"gobrowser/internal/dom"
)

const animTestCSS = `
@keyframes fade {
  from { opacity: 0; background-color: #ff0000; transform: translateX(0px); }
  50% { opacity: 0.5; }
  to { opacity: 1; background-color: #0000ff; transform: translateX(100px); }
}
@-webkit-keyframes slide { 0% { top: 0px; } 100% { top: 80px; } }
`

func TestParseKeyframesAndAnimationShorthand(t *testing.T) {
	kfs := ParseKeyframes(animTestCSS)
	if len(kfs["fade"]) != 3 {
		t.Fatalf("fade 关键帧数量错误: %d", len(kfs["fade"]))
	}
	if len(kfs["slide"]) != 2 || kfs["slide"][1].Offset != 1 {
		t.Fatalf("webkit 关键帧解析失败: %+v", kfs["slide"])
	}
	st := DefaultStyle()
	st.Apply(ParseDeclarations("animation: fade 2s ease-in-out 0.5s infinite alternate both;"))
	specs := st.AnimationSpecs()
	if len(specs) != 1 {
		t.Fatalf("animation 简写未解析: %+v", specs)
	}
	sp := specs[0]
	if sp.Name != "fade" || sp.Duration != 2 || sp.Delay != 0.5 || sp.Iterations != -1 ||
		sp.Direction != "alternate" || sp.FillMode != "both" {
		t.Fatalf("animation 参数错误: %+v", sp)
	}
}

func TestParseTransitionShorthand(t *testing.T) {
	st := DefaultStyle()
	st.Apply(ParseDeclarations("transition: opacity 300ms ease-out, transform 0.5s linear;"))
	specs := st.TransitionSpecs()
	if len(specs) != 2 {
		t.Fatalf("transition 项数错误: %+v", specs)
	}
	if specs[0].Properties[0] != "opacity" || math.Abs(specs[0].Duration-0.3) > 1e-9 {
		t.Fatalf("transition 第一项错误: %+v", specs[0])
	}
	if specs[1].Properties[0] != "transform" || math.Abs(specs[1].Duration-0.5) > 1e-9 || specs[1].Timing.Kind != "linear" {
		t.Fatalf("transition 第二项错误: %+v", specs[1])
	}
}

func TestAnimatorKeyframes(t *testing.T) {
	doc, err := dom.Parse(`<html><head><style>` + animTestCSS + `</style></head><body><div id="a" style="animation: fade 2s linear both"></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(doc)
	styles := eng.Compute(doc)
	anim := NewAnimator(eng.Keyframes())
	node := doc.FindByID("a")
	anim.Apply(doc, styles, 0)
	if styles[node].Opacity > 0.01 {
		t.Fatalf("t=0 应为透明: %v", styles[node].Opacity)
	}
	anim.Apply(doc, styles, 1)
	if math.Abs(styles[node].Opacity-0.5) > 0.02 {
		t.Fatalf("t=1s 应为 0.5: %v", styles[node].Opacity)
	}
	anim.Apply(doc, styles, 1.8)
	if styles[node].Opacity < 0.85 || !anim.Active() {
		t.Fatalf("t=1.8s 应接近不透明且动画仍活跃: %v active=%v", styles[node].Opacity, anim.Active())
	}
	anim.Apply(doc, styles, 2.5)
	if anim.Active() {
		t.Fatal("forwards 填充结束后动画应停止驱动重绘")
	}
	if styles[node].Opacity < 0.98 {
		t.Fatalf("forwards 结束后应保持终态: %v", styles[node].Opacity)
	}
}

func TestAnimatorTransition(t *testing.T) {
	doc, err := dom.Parse(`<html><head><style>
	#a { opacity: 0; transition: opacity 1s linear; }
	#a.on { opacity: 1; }
	</style></head><body><div id="a"></div></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(doc)
	anim := NewAnimator(eng.Keyframes())
	node := doc.FindByID("a")
	styles := eng.Compute(doc)
	anim.Apply(doc, styles, 0)
	if styles[node].Opacity > 0.01 {
		t.Fatalf("初始透明度应为 0: %v", styles[node].Opacity)
	}
	// 模拟 JS 切换 class，触发 opacity 过渡
	doc.SetAttribute(node, "class", "on")
	styles = eng.Compute(doc)
	anim.Apply(doc, styles, 0.2)
	if styles[node].Opacity > 0.01 {
		t.Fatalf("过渡起点应保持 0: %v", styles[node].Opacity)
	}
	styles = eng.Compute(doc)
	anim.Apply(doc, styles, 0.7)
	if math.Abs(styles[node].Opacity-0.5) > 0.02 {
		t.Fatalf("过渡中点应为 0.5: %v", styles[node].Opacity)
	}
	styles = eng.Compute(doc)
	anim.Apply(doc, styles, 1.3)
	if styles[node].Opacity < 0.99 || anim.Active() {
		t.Fatalf("过渡应结束于 1: %v active=%v", styles[node].Opacity, anim.Active())
	}
}
