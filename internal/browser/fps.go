package browser

import (
	"fmt"
	"time"

	"gobrowser/internal/css"
	"gobrowser/internal/paint"
)

// fpsHistory 是 FPS 面板保留的最近帧数（用于滑动平均与帧时间直方图）。
const fpsHistory = 48

// FPSMeter 统计实际绘制帧率与管线耗时，并生成右上角 HUD 绘制指令（F12 切换）。
// 与页面指令分离，仅作为浏览器 chrome 覆盖层追加在最上层，不参与页面布局。
type FPSMeter struct {
	enabled  bool
	lastDraw time.Time
	frames   []frameSample
}

type frameSample struct {
	interval time.Duration // 距上一帧的墙钟间隔
	pipe     time.Duration // 该帧 CSS+Layout+Paint+命令刷新耗时
	cmds     int           // 该帧页面绘制指令数
}

// Toggle 切换 FPS 面板显示状态，返回切换后的状态。
func (m *FPSMeter) Toggle() bool {
	m.enabled = !m.enabled
	m.frames = nil
	m.lastDraw = time.Time{}
	return m.enabled
}

// Enabled 报告 FPS 面板是否开启。
func (m *FPSMeter) Enabled() bool { return m.enabled }

// Record 在每帧 OnDraw 记录帧间隔与管线耗时。
func (m *FPSMeter) Record(pipe time.Duration, cmdCount int) {
	m.recordAt(time.Now(), pipe, cmdCount)
}

// recordAt 以指定时刻记录一帧，供测试精确注入帧间隔。
func (m *FPSMeter) recordAt(now time.Time, pipe time.Duration, cmdCount int) {
	if !m.lastDraw.IsZero() {
		dt := now.Sub(m.lastDraw)
		if dt > 0 && dt < time.Second {
			m.frames = append(m.frames, frameSample{interval: dt, pipe: pipe, cmds: cmdCount})
			if len(m.frames) > fpsHistory {
				m.frames = m.frames[1:]
			}
		}
	}
	m.lastDraw = now
}

// Stats 返回滑动窗口的平均 FPS、平均帧间隔(ms)、平均管线耗时(ms) 与最近一帧指令数。
func (m *FPSMeter) Stats() (fps, frameMs, pipeMs float64, cmds int) {
	n := len(m.frames)
	if n == 0 {
		return 0, 0, 0, 0
	}
	var sumInterval, sumPipe time.Duration
	for _, s := range m.frames {
		sumInterval += s.interval
		sumPipe += s.pipe
	}
	frameMs = float64(sumInterval) / float64(n) / float64(time.Millisecond)
	pipeMs = float64(sumPipe) / float64(n) / float64(time.Millisecond)
	if frameMs > 0 {
		fps = 1000 / frameMs
	}
	return fps, frameMs, pipeMs, m.frames[n-1].cmds
}

func fpsColor(fps float64) string {
	switch {
	case fps >= 50:
		return "#3fb950"
	case fps >= 30:
		return "#d29922"
	default:
		return "#f85149"
	}
}

// Commands 生成右上角 FPS HUD 绘制指令；top 为地址栏高度（面板位于地址栏下方）。
func (m *FPSMeter) Commands(w, top int) []paint.Command {
	if !m.enabled || w < 120 {
		return nil
	}
	const panelW, panelH, margin = 196.0, 86.0, 10.0
	px := float64(w) - panelW - margin
	py := float64(top) + margin
	bg := css.Color{R: 0.08, G: 0.10, B: 0.14, A: 0.86}
	fps, frameMs, pipeMs, cmds := m.Stats()

	cmdsOut := []paint.Command{
		{Kind: paint.CmdRect, Rect: paint.Rect{X: px, Y: py, W: panelW, H: panelH}, Color: bg, Radius: 6},
		{Kind: paint.CmdBorder, Rect: paint.Rect{X: px, Y: py, W: panelW, H: panelH}, Color: rgb("#303a4a"), LineWidth: 1, Radius: 6},
		textCmd(paint.Rect{X: px + 10, Y: py + 7, W: 60, H: 24}, "FPS", "#9aa7b8", 11, true),
		{Kind: paint.CmdText, Rect: paint.Rect{X: px + 42, Y: py + 3, W: 70, H: 28},
			Text: fmt.Sprintf("%.0f", fps), Color: rgb(fpsColor(fps)), FontSize: 20, Bold: true},
		textCmd(paint.Rect{X: px + 10, Y: py + 30, W: panelW - 20, H: 16},
			fmt.Sprintf("frame %.1f ms  pipe %.1f ms", frameMs, pipeMs), "#c9d4e3", 10, false),
		textCmd(paint.Rect{X: px + 10, Y: py + 44, W: panelW - 20, H: 14},
			fmt.Sprintf("%d cmds  |  F12 hide", cmds), "#7f8da0", 9, false),
	}

	// 帧时间直方图：底部条带，每条宽 3px，高度按 0..50ms 归一化（上限截断）。
	const barW, barGap, barMaxH = 3.0, 1.0, 20.0
	baseY := py + panelH - 5
	startX := px + 10
	maxBars := int((panelW - 20) / (barW + barGap))
	n := len(m.frames)
	begin := 0
	if n > maxBars {
		begin = n - maxBars
	}
	for i := begin; i < n; i++ {
		ms := float64(m.frames[i].interval) / float64(time.Millisecond)
		hh := ms / 50.0 * barMaxH
		if hh < 1 {
			hh = 1
		}
		if hh > barMaxH {
			hh = barMaxH
		}
		bx := startX + float64(i-begin)*(barW+barGap)
		cmdsOut = append(cmdsOut, paint.Command{
			Kind: paint.CmdRect,
			Rect: paint.Rect{X: bx, Y: baseY - hh, W: barW, H: hh},
			Color: rgb(fpsColor(1000 / ms)),
		})
	}
	return cmdsOut
}
