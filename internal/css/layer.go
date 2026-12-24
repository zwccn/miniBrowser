package css

import "strings"

// layerState 维护单张样式表内 @layer 名称的首次声明顺序（CSS Cascade Layers）。
type layerState struct {
	order  map[string]int
	next   int
	anonID int
}

func newLayerState() *layerState {
	return &layerState{order: make(map[string]int)}
}

func (s *layerState) register(name string) int {
	if n, ok := s.order[name]; ok {
		return n
	}
	n := s.next
	s.next++
	s.order[name] = n
	return n
}

func (s *layerState) anonymous() string {
	s.anonID++
	name := "@anon:" + itoa(s.anonID)
	s.register(name)
	return name
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// parseLayerStatement 处理 "@layer a, b, c;" 形式的层顺序声明，返回是否匹配。
func (s *layerState) parseLayerStatement(head string) bool {
	low := strings.ToLower(strings.TrimSpace(head))
	if !strings.HasPrefix(low, "@layer") {
		return false
	}
	rest := strings.TrimSpace(head[len("@layer"):])
	if rest == "" {
		return false
	}
	if !strings.HasPrefix(rest, "(") {
		for _, name := range splitCommas(rest) {
			if name = strings.TrimSpace(name); name != "" {
				s.register(name)
			}
		}
		return true
	}
	return false
}

// parseStylesheetWithLayer 是 ParseStylesheetWithEnv 的级联层感知实现。
func parseStylesheetWithLayer(src string, env MediaEnv, layer string, layerOrder int, state *layerState) []Rule {
	src = stripComments(src)
	preamble, blocks := scanStyleBlocks(src)
	for _, stmt := range preamble {
		state.parseLayerStatement(stmt)
	}
	var rules []Rule
	for _, blk := range blocks {
		head := strings.TrimSpace(blk.head)
		if head == "" {
			continue
		}
		low := strings.ToLower(head)
		switch {
		case strings.HasPrefix(low, "@media"):
			cond := strings.TrimSpace(head[len("@media"):])
			if MediaMatches(cond, env) {
				rules = append(rules, parseStylesheetWithLayer(blk.body, env, layer, layerOrder, state)...)
			}
			continue
		case strings.HasPrefix(low, "@layer"):
			rest := strings.TrimSpace(head[len("@layer"):])
			childLayer, childOrder := layer, layerOrder
			if rest == "" {
				childLayer = state.anonymous()
				childOrder = state.order[childLayer]
			} else if !strings.HasPrefix(rest, "(") {
				for _, name := range splitCommas(rest) {
					if name = strings.TrimSpace(name); name != "" {
						childLayer = name
						childOrder = state.register(name)
					}
				}
			}
			rules = append(rules, parseStylesheetWithLayer(blk.body, env, childLayer, childOrder, state)...)
			continue
		case strings.HasPrefix(head, "@"):
			continue
		}
		for _, sel := range splitCommas(head) {
			sel = strings.TrimSpace(sel)
			if sel != "" {
				rules = append(rules, Rule{
					Selector:   sel,
					Decls:      ParseDeclarations(blk.body),
					Layer:      layer,
					LayerOrder: layerOrder,
				})
			}
		}
	}
	return rules
}
