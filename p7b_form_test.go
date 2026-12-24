package main

import (
	"testing"

	"gobrowser/internal/dom"
	"gobrowser/internal/event"
	"gobrowser/internal/js"
)

func TestP7BTextareaMultilineEdit(t *testing.T) {
	const src = `<html><head><title>t</title></head><body>
		<textarea id="ta">Hi</textarea>
	</body></html>`
	doc, disp, _, _ := setupP6(t, src, 400, 300)
	ta := doc.FindByID("ta")
	disp.SetFocus(ta)
	disp.HandleKeyDown("Enter", "Enter", event.Modifiers{})
	disp.HandleChar('!')
	if got := ta.TextContent(); got != "Hi\n!" {
		t.Fatalf("textarea 多行输入异常: %q", got)
	}
	disp.HandleKeyDown("Backspace", "Backspace", event.Modifiers{})
	if got := ta.TextContent(); got != "Hi\n" {
		t.Fatalf("textarea 退格异常: %q", got)
	}
}

func TestP7BSelectDropdown(t *testing.T) {
	const src = `<html><head><title>t</title></head><body>
		<select id="s"><option value="a">Apple</option><option value="b">Banana</option><option value="c">Cherry</option></select>
	</body></html>`
	doc, disp, _, _ := setupP6(t, src, 600, 500)
	sel := doc.FindByID("s")
	m, ok := disp.Metrics(sel)
	if !ok {
		t.Fatal("select 未参与布局")
	}
	changed := 0
	disp.AddListener(sel, "change", func(*event.Event) { changed++ })
	clickX := m.Border.X + m.Border.W/2
	clickY := m.Border.Y + m.Border.H/2
	disp.HandlePointerDown(clickX, clickY, 0, event.Modifiers{})
	disp.HandlePointerUp(clickX, clickY, 0, event.Modifiers{})
	pop, ok := disp.SelectPopup()
	if !ok || len(pop.Options) != 3 {
		t.Fatalf("下拉菜单未展开: %+v ok=%v", pop, ok)
	}
	if !disp.HandleSelectPopupDown(pop.Rect.X+10, pop.Rect.Y+2*pop.ItemH+10) {
		t.Fatal("未命中下拉选项")
	}
	if _, still := disp.SelectPopup(); still {
		t.Fatal("选中后应收起下拉菜单")
	}
	if changed != 1 {
		t.Fatalf("change 事件数量错误: %d", changed)
	}
	if got := selectedOptionAttr(sel); got != "c" {
		t.Fatalf("select 选中值错误: %q", got)
	}
}

func selectedOptionAttr(sel *dom.Node) string {
	for _, c := range sel.Children {
		if c.Type == dom.ElementNode && c.Tag == "option" {
			if _, ok := c.Attr["selected"]; ok {
				return c.AttrValue("value")
			}
		}
	}
	return ""
}

func TestP7BFormValidation(t *testing.T) {
	const src = `<html><head><title>init</title></head><body>
		<form id="f">
			<input id="n" required pattern="[A-Za-z]+" minlength="2">
			<input id="e" type="email">
			<button type="submit">Go</button>
		</form>
		<script>
			var f = document.getElementById('f');
			var n = document.getElementById('n');
			var e = document.getElementById('e');
			var invalidCount = 0;
			var submitCount = 0;
			f.addEventListener('invalid', function() { invalidCount++; });
			f.addEventListener('submit', function(ev) { submitCount++; ev.preventDefault(); });
			document.title = [
				f.checkValidity(), n.validity.valueMissing,
				n.matches(':invalid'),
				(n.value = 'A', n.checkValidity()), n.validity.tooShort,
				(n.value = 'Ab', f.checkValidity()),
				(e.value = 'bad', e.validity.typeMismatch),
				f.reportValidity(), invalidCount, submitCount,
				(n.setCustomValidity('custom'), n.validity.customError),
				(n.setCustomValidity(''), e.value = 'a@b.com', f.checkValidity())
			].join('|');
		</script>
	</body></html>`
	doc, disp, eng, _ := setupP6(t, src, 600, 400)
	for _, code := range js.ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatal(err)
		}
	}
	disp.SyncValidity()
	want := "false|true|true|false|true|true|true|false|1|0|true|true"
	if got := doc.Title(); got != want {
		t.Fatalf("表单校验结果异常:\n got=%s\nwant=%s", got, want)
	}
	submits := 0
	disp.AddListener(doc.FindByID("f"), "submit", func(*event.Event) { submits++ })
	disp.SubmitForm(doc.FindByID("f"))
	if submits != 1 {
		t.Fatalf("有效表单应派发 submit 事件: %d", submits)
	}
}
