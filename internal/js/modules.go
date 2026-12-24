package js

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/MoeForge/moejs"
	"gobrowser/internal/base"
	"gobrowser/internal/dom"
)

type moduleEntry struct {
	code string
	url  string
}

type importMap struct {
	Imports map[string]string            `json:"imports"`
	Scopes  map[string]map[string]string `json:"scopes"`
}

// SetModuleLoader 设置按绝对 URL 加载 ES 模块源码的回调。
func (e *MoeEngine) SetModuleLoader(fn func(ref string) (string, error)) {
	e.moduleLoader = fn
}

// SetImportMap 解析并合并 <script type="importmap"> 的映射表。
func (e *MoeEngine) SetImportMap(raw string) error {
	var m importMap
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return err
	}
	if e.importMap.Imports == nil {
		e.importMap.Imports = make(map[string]string)
	}
	if e.importMap.Scopes == nil {
		e.importMap.Scopes = make(map[string]map[string]string)
	}
	for k, v := range m.Imports {
		e.importMap.Imports[k] = v
	}
	for scope, kv := range m.Scopes {
		if e.importMap.Scopes[scope] == nil {
			e.importMap.Scopes[scope] = make(map[string]string)
		}
		for k, v := range kv {
			e.importMap.Scopes[scope][k] = v
		}
	}
	return nil
}

// ExecModule 执行 ES 模块脚本（通过同源 runtime 的动态 import 加载，共享全局 DOM）。
func (e *MoeEngine) ExecModule(name, source, baseRef string) (string, error) {
	if name == "" {
		name = "inline-module.js"
	}
	spec := "gbmod:" + name
	e.moduleEntries[spec] = moduleEntry{code: source, url: baseRef}
	script, err := moejs.CompileScript(name, "import("+strconv.Quote(spec)+")")
	if err != nil {
		return "", err
	}
	val, err := e.rt.RunScript(script)
	if err != nil {
		return "", err
	}
	if state, res, ok := moejs.PromiseResult(val); ok && state == moejs.PromiseRejected {
		msg := res.String()
		if res.IsObject() {
			if m, err := res.AsObject().Get(e.rt.Realm(), e.rt.Realm().KeyFromGoString("message"), moejs.Undefined()); err == nil && !m.IsUndefined() {
				msg = m.String()
			}
		}
		return "", fmt.Errorf("模块 %s 执行失败: %s", name, msg)
	}
	return "", nil
}

func (e *MoeEngine) newModuleImporter() *moejs.Importer {
	return &moejs.Importer{
		Resolve: func(referrer moejs.Referrer, specifier string) (*moejs.Module, error) {
			baseURL := e.locationURL
			if m, ok := referrer.(*moejs.Module); ok {
				if u, found := e.moduleByPtr[m]; found {
					baseURL = u
				}
			}
			if entry, ok := e.moduleEntries[specifier]; ok {
				baseURL = entry.url
			}
			mapped := e.mapSpecifier(specifier, baseURL)
			resolved := base.ResolveURL(baseURL, mapped)
			if cached, ok := e.moduleCache[resolved]; ok {
				return cached, nil
			}
			src := ""
			moduleName := resolved
			if entry, ok := e.moduleEntries[specifier]; ok {
				src = entry.code
				moduleName = entry.url
			} else if e.moduleLoader != nil {
				var err error
				src, err = e.moduleLoader(resolved)
				if err != nil {
					return nil, fmt.Errorf("加载模块 %s: %w", resolved, err)
				}
			} else {
				return nil, fmt.Errorf("无法加载模块 %s", resolved)
			}
			mod, err := moejs.Compile(moduleName, src)
			if err != nil {
				return nil, err
			}
			e.moduleByPtr[mod] = moduleName
			e.moduleCache[resolved] = mod
			return mod, nil
		},
	}
}

func (e *MoeEngine) mapSpecifier(specifier, referrerURL string) string {
	lookup := func(table map[string]string) (string, bool) {
		if v, ok := table[specifier]; ok {
			return v, true
		}
		for k, v := range table {
			if strings.HasSuffix(k, "/") && strings.HasPrefix(specifier, k) {
				return v + strings.TrimPrefix(specifier, k), true
			}
		}
		return "", false
	}
	// 作用域映射优先（最长作用域前缀匹配）
	bestLen := -1
	for scope, table := range e.importMap.Scopes {
		if referrerURL == scope || strings.HasPrefix(referrerURL, scope) {
			if len(scope) > bestLen {
				if v, ok := lookup(table); ok {
					bestLen = len(scope)
					if strings.HasPrefix(v, "/") || strings.Contains(v, "://") || strings.HasPrefix(v, "./") || strings.HasPrefix(v, "../") {
						return v
					}
					return base.ResolveURL(referrerURL, v)
				}
			}
		}
	}
	if v, ok := lookup(e.importMap.Imports); ok {
		return v
	}
	return specifier
}

// ModuleScript 描述 <script type="module"> 的源码或外链地址。
type ModuleScript struct {
	Src  string
	Code string
	Name string
}

// CollectModuleScripts 收集文档中所有 type="module" 脚本。
func CollectModuleScripts(doc *dom.Document) []ModuleScript {
	var out []ModuleScript
	idx := 0
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode || n.Tag != "script" {
			return
		}
		if strings.ToLower(strings.TrimSpace(n.AttrValue("type"))) != "module" {
			return
		}
		idx++
		name := n.AttrValue("src")
		if name == "" {
			name = "inline-module-" + strconv.Itoa(idx) + ".js"
		}
		if src := n.AttrValue("src"); src != "" {
			out = append(out, ModuleScript{Src: src, Name: name})
			return
		}
		var b strings.Builder
		for _, c := range n.Children {
			if c.Type == dom.TextNode {
				b.WriteString(c.Text)
				b.WriteByte('\n')
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			out = append(out, ModuleScript{Code: b.String(), Name: name})
		}
	})
	return out
}

// CollectImportMaps 收集所有 <script type="importmap"> 的 JSON 文本。
func CollectImportMaps(doc *dom.Document) []string {
	var out []string
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.ElementNode || n.Tag != "script" {
			return
		}
		if strings.ToLower(strings.TrimSpace(n.AttrValue("type"))) != "importmap" {
			return
		}
		var b strings.Builder
		for _, c := range n.Children {
			if c.Type == dom.TextNode {
				b.WriteString(c.Text)
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			out = append(out, b.String())
		}
	})
	return out
}
