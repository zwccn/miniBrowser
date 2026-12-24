package host

import (
	"fmt"

	"github.com/gogpu/gpucontext"
	"gobrowser/internal/event"
)

// KeyToWeb 把平台物理键映射为 W3C UI Events 的 key/code 值。
func KeyToWeb(k gpucontext.Key) (key, code string) {
	switch k {
	case gpucontext.KeyEscape:
		return "Escape", "Escape"
	case gpucontext.KeyTab:
		return "Tab", "Tab"
	case gpucontext.KeyBackspace:
		return "Backspace", "Backspace"
	case gpucontext.KeyEnter:
		return "Enter", "Enter"
	case gpucontext.KeySpace:
		return " ", "Space"
	case gpucontext.KeyInsert:
		return "Insert", "Insert"
	case gpucontext.KeyDelete:
		return "Delete", "Delete"
	case gpucontext.KeyHome:
		return "Home", "Home"
	case gpucontext.KeyEnd:
		return "End", "End"
	case gpucontext.KeyPageUp:
		return "PageUp", "PageUp"
	case gpucontext.KeyPageDown:
		return "PageDown", "PageDown"
	case gpucontext.KeyLeft:
		return "ArrowLeft", "ArrowLeft"
	case gpucontext.KeyRight:
		return "ArrowRight", "ArrowRight"
	case gpucontext.KeyUp:
		return "ArrowUp", "ArrowUp"
	case gpucontext.KeyDown:
		return "ArrowDown", "ArrowDown"
	case gpucontext.KeyLeftShift, gpucontext.KeyRightShift:
		return "Shift", "ShiftLeft"
	case gpucontext.KeyLeftControl, gpucontext.KeyRightControl:
		return "Control", "ControlLeft"
	case gpucontext.KeyLeftAlt, gpucontext.KeyRightAlt:
		return "Alt", "AltLeft"
	case gpucontext.KeyLeftSuper, gpucontext.KeyRightSuper:
		return "Meta", "MetaLeft"
	case gpucontext.KeyCapsLock:
		return "CapsLock", "CapsLock"
	case gpucontext.KeyNumLock:
		return "NumLock", "NumLock"
	case gpucontext.KeyScrollLock:
		return "ScrollLock", "ScrollLock"
	case gpucontext.KeyMinus:
		return "-", "Minus"
	case gpucontext.KeyEqual:
		return "=", "Equal"
	case gpucontext.KeyLeftBracket:
		return "[", "BracketLeft"
	case gpucontext.KeyRightBracket:
		return "]", "BracketRight"
	case gpucontext.KeyBackslash:
		return "\\", "Backslash"
	case gpucontext.KeySemicolon:
		return ";", "Semicolon"
	case gpucontext.KeyApostrophe:
		return "'", "Quote"
	case gpucontext.KeyGrave:
		return "`", "Backquote"
	case gpucontext.KeyComma:
		return ",", "Comma"
	case gpucontext.KeyPeriod:
		return ".", "Period"
	case gpucontext.KeySlash:
		return "/", "Slash"
	case gpucontext.KeyNumpadEnter:
		return "Enter", "NumpadEnter"
	case gpucontext.KeyNumpadDecimal:
		return ".", "NumpadDecimal"
	}

	if k >= gpucontext.KeyA && k <= gpucontext.KeyZ {
		r := rune('a' + (k - gpucontext.KeyA))
		return string(r), "Key" + string(r-32)
	}
	if k >= gpucontext.Key0 && k <= gpucontext.Key9 {
		r := rune('0' + (k - gpucontext.Key0))
		return string(r), "Digit" + string(r)
	}
	if k >= gpucontext.KeyF1 && k <= gpucontext.KeyF24 {
		return fmt.Sprintf("F%d", k-gpucontext.KeyF1+1), fmt.Sprintf("F%d", k-gpucontext.KeyF1+1)
	}
	if k >= gpucontext.KeyNumpad0 && k <= gpucontext.KeyNumpad9 {
		r := rune('0' + (k - gpucontext.KeyNumpad0))
		return string(r), "Numpad" + string(r)
	}
	return "Unidentified", ""
}

// ModsToWeb 把平台修饰键位掩码转换为事件层修饰键状态。
func ModsToWeb(m gpucontext.Modifiers) event.Modifiers {
	return event.Modifiers{
		Ctrl:  m.HasControl(),
		Shift: m.HasShift(),
		Alt:   m.HasAlt(),
		Meta:  m.HasSuper(),
	}
}
