package browser

import (
	"testing"
	"time"

	"gobrowser/internal/paint"
)

// TestFPSMeterToggleAndStats 锁定 F12 面板的开关、滑动窗口统计与 HUD 命令生成。
func TestFPSMeterToggleAndStats(t *testing.T) {
	var m FPSMeter
	if m.Enabled() {
		t.Fatal("初始应关闭")
	}
	if cmds := m.Commands(800, 44); len(cmds) != 0 {
		t.Fatalf("关闭时不应生成 HUD 命令，实得 %d", len(cmds))
	}
	if !m.Toggle() {
		t.Fatal("Toggle 应开启")
	}
	// 模拟 60 FPS 的连续帧（每帧 16.67ms，管线 2ms）。
	base := time.Now()
	for i := 0; i <= 30; i++ {
		m.recordAt(base.Add(time.Duration(i)*16_670_000*time.Nanosecond), 2*time.Millisecond, 128)
	}
	fps, frameMs, pipeMs, cmds := m.Stats()
	if fps < 58 || fps > 62 {
		t.Errorf("FPS 应在 60 附近，实得 %.1f", fps)
	}
	if frameMs < 16 || frameMs > 17.5 {
		t.Errorf("frameMs 异常: %.2f", frameMs)
	}
	if pipeMs < 1.9 || pipeMs > 2.1 {
		t.Errorf("pipeMs 异常: %.2f", pipeMs)
	}
	if cmds != 128 {
		t.Errorf("指令数应为 128，实得 %d", cmds)
	}
	hud := m.Commands(800, 44)
	if len(hud) < 6 {
		t.Fatalf("HUD 命令过少: %d", len(hud))
	}
	// 面板应位于右上角（地址栏下方），不越界。
	for _, c := range hud {
		if c.Kind == paint.CmdRect && c.Rect.W > 100 {
			if c.Rect.X+c.Rect.W > 800 || c.Rect.Y < 44 {
				t.Errorf("HUD 面板位置越界: %+v", c.Rect)
			}
		}
	}
	if m.Toggle() {
		t.Error("再次 Toggle 应关闭")
	}
	if m.Enabled() {
		t.Error("关闭状态未生效")
	}
	if len(m.Commands(800, 44)) != 0 {
		t.Error("关闭后不应再生成 HUD")
	}
}
