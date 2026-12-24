package js

import (
	"strings"
	"testing"

	"gobrowser/internal/dom"
)

func TestJSBridgeExtendedDOM(t *testing.T) {
	const src = `<html><head><title>old</title></head><body>
		<div id="app" class="card active"><p class="title">Hello</p></div>
		<script>
			document.title = "DOM API";
			var app = document.getElementById("app");
			if (app.tagName !== "DIV") throw new Error("tagName failed: " + app.tagName);
			if (app.textContent !== "Hello") throw new Error("textContent failed: " + app.textContent);
			if (app.children.length !== 1) throw new Error("children failed");
			app.classList.remove("active");
			app.classList.add("highlight");
			app.setAttribute("data-x", "42");
			if (app.getAttribute("data-x") !== "42") throw new Error("getAttribute failed");
			app.removeAttribute("data-x");
			if (app.getAttribute("data-x") !== null) throw new Error("removeAttribute failed");
			var found = document.querySelectorAll("#app .title");
			if (found.length !== 1) throw new Error("querySelectorAll failed");
			var el = document.createElement("span");
			el.className = "new";
			el.textContent = "Created";
			document.body.appendChild(el);
			var t = document.createTextNode("!");
			el.appendChild(t);
			var bySel = document.querySelector("span.new");
			if (bySel === null || bySel.textContent !== "Created!") throw new Error("createElement failed");
			el.removeChild(t);
			if (bySel.textContent !== "Created") throw new Error("removeChild failed");
			document.body.removeChild(el);
		</script>
	</body></html>`
	doc, err := dom.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewMoeEngine(doc)
	for _, code := range ExtractScripts(doc) {
		if _, err := eng.Exec(code); err != nil {
			t.Fatalf("Exec: %v", err)
		}
	}
	if doc.Title() != "DOM API" {
		t.Errorf("title = %q", doc.Title())
	}
	app := doc.FindByID("app")
	if !strings.Contains(app.AttrValue("class"), "highlight") || strings.Contains(app.AttrValue("class"), "active") {
		t.Errorf("classList 未生效: %q", app.AttrValue("class"))
	}
	elems := 0
	for _, c := range doc.Body().Children {
		if c.Type == dom.ElementNode {
			elems++
		}
	}
	if elems != 2 {
		t.Errorf("body 元素子节点期望 2（div、script），实际 %d", elems)
	}
	if len(doc.QuerySelectorAll("span.new")) != 0 {
		t.Errorf("removeChild 后仍存在 span.new")
	}
}
