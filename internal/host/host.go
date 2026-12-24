// Package host 是宿主层：窗口管理、事件循环与系统交互。
// 通过回调把绘制与尺寸变化转发给上层，不感知 DOM/布局/渲染细节。
package host

import (
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
)

// Callbacks 是宿主层向上暴露的回调集合。
type Callbacks struct {
	OnDraw   func(dc *gogpu.Context)
	OnResize func(w, h int)
	OnInput  func(ev gpucontext.InputEvent)
	// OnUpdate 在每帧输入事件消费后调用，供宿主驱动定时器等异步任务。
	OnUpdate func(dt float64)
}

// Host 封装 gogpu.App 的生命周期。
type Host struct {
	app        *gogpu.App
	cursor     gpucontext.CursorShape
	cursorInit bool
}

// New 创建窗口宿主，api 为指定的图形 API（"" 表示自动选择）。
func New(title string, width, height int, api string, cb Callbacks) *Host {
	cfg := gogpu.DefaultConfig().
		WithTitle(title).
		WithSize(width, height)
	switch api {
	case "vulkan":
		cfg = cfg.WithGraphicsAPI(gogpu.GraphicsAPIVulkan)
	case "dx12":
		cfg = cfg.WithGraphicsAPI(gogpu.GraphicsAPIDX12)
	case "software":
		cfg = cfg.WithGraphicsAPI(gogpu.GraphicsAPISoftware)
	}
	app := gogpu.NewApp(cfg)
	if cb.OnDraw != nil {
		app.OnDraw(cb.OnDraw)
	}
	if cb.OnResize != nil {
		app.OnResize(cb.OnResize)
	}
	// gogpu 每帧清空输入队列，OnUpdate 在清空与填充之后执行，是消费队列的正确时机。
	app.OnUpdate(func(dt float64) {
		for ev, ok := app.PollInputEvent(); ok; ev, ok = app.PollInputEvent() {
			if cb.OnInput != nil {
				cb.OnInput(ev)
			}
		}
		if cb.OnUpdate != nil {
			cb.OnUpdate(dt)
		}
	})
	return &Host{app: app}
}

// Run 进入事件循环，直到窗口关闭。
func (h *Host) Run() error {
	return h.app.Run()
}

// App 返回底层 gogpu.App，供需要 GPUContextProvider 的渲染层使用。
func (h *Host) App() *gogpu.App { return h.app }

// SetTitle 更新窗口标题（如 JS 修改 document.title 时同步）。
func (h *Host) SetTitle(title string) { h.app.SetTitle(title) }

// SetIMEEnabled 控制原生输入法是否接管键盘。
// 地址栏需要直接接收 ASCII 键（URL / 本地路径），应传 false：
// 否则中文输入法会拦截 WM_KEYDOWN/WM_CHAR，导致地址栏无法输入。
func (h *Host) SetIMEEnabled(enabled bool) { h.app.SetIMEEnabled(enabled) }

// ClipboardRead 读取系统剪贴板文本，用于地址栏粘贴。
func (h *Host) ClipboardRead() (string, error) { return h.app.ClipboardRead() }

// SetCursor 更新鼠标光标形状（同一形状不重复设置系统光标）。
func (h *Host) SetCursor(shape gpucontext.CursorShape) {
	if h.cursorInit && h.cursor == shape {
		return
	}
	h.cursorInit, h.cursor = true, shape
	h.app.SetCursor(shape)
}

// RequestRedraw 请求下一帧绘制。gogpu 采用事件驱动渲染，
// DOM / 地址栏 / 滚动状态变化后必须调用它，否则画面不会刷新。
func (h *Host) RequestRedraw() { h.app.RequestRedraw() }
