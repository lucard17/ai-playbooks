package main

import (
	"fmt"
	"regexp"
	"strings"
)

// `when:` on a block step or recovery (plan_when.py of the tool): a condition on the values of a case, written
// `NAME=value` or `NAME in (a, b)` with terms joined by `and` (lower case), evaluated when the case is expanded. A false
// step is removed whole from the text; a kept step carries no `when:` line; an `after:` reference to a skipped step is
// replaced, transitively, by the skipped step's own `after:`. The shared vectors tests/vectors/assemble.json keep this the same as plan_source.expand of the tool.

var (
	reWhenName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	reWhenLit  = regexp.MustCompile(`^[A-Za-z0-9._:/@+-]+$`)
	reWhenKw   = regexp.MustCompile(`(?:^|[ \t])(not|or)(?:[ \t]|$)`)
)

type whenTerm struct {
	name string
	lits []string
}

func isWhenNameChar(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func isWhenAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// parseWhenCondition is plan_when.parse_condition: terms, or the reason the condition cannot be read.
func parseWhenCondition(text string) ([]whenTerm, string) {
	s := asciiTrim(text)
	if s == "" {
		return nil, "empty condition — write NAME=value or NAME in (a, b)"
	}
	if strings.Contains(s, "${") {
		return nil, "a placeholder ${…} is not allowed — name the value itself, values are not substituted into when"
	}
	if strings.Contains(s, "!") {
		return nil, "`!` is not allowed — write NAME=value or NAME in (a, b), terms joined by and"
	}
	if m := reWhenKw.FindStringSubmatch(s); m != nil {
		return nil, "`" + m[1] + "` is not allowed — write NAME=value or NAME in (a, b), terms joined by and"
	}
	var terms []whenTerm
	i, n := 0, len(s)
	skipWS := func() {
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
	}
	for i < n {
		skipWS()
		if i >= n {
			break
		}
		j := i
		for j < n && isWhenNameChar(s[j]) {
			j++
		}
		name := s[i:j]
		if name == "" || !reWhenName.MatchString(name) {
			return nil, fmt.Sprintf("expected NAME=value or NAME in (a, b) (NAME is capital letters, digits and _): %s", pyRepr(s[i:]))
		}
		i = j
		skipWS()
		if i < n && s[i] == '=' {
			i++
			skipWS()
			j = i
			for j < n && s[j] != ' ' && s[j] != '\t' {
				j++
			}
			lit := s[i:j]
			if lit == "" {
				return nil, fmt.Sprintf("expected a value after %s=: %s", name, pyRepr(s[i:]))
			}
			if !reWhenLit.MatchString(lit) {
				return nil, fmt.Sprintf("the value %s of %s is not a word of letters, digits and ._:/@+-", pyRepr(lit), name)
			}
			terms = append(terms, whenTerm{name, []string{lit}})
			i = j
		} else {
			j = i
			for j < n && isWhenAlnum(s[j]) {
				j++
			}
			word := s[i:j]
			if word != "in" {
				return nil, fmt.Sprintf("expected = or in after %s: %s", name, pyRepr(s[i:]))
			}
			i = j
			skipWS()
			if i >= n || s[i] != '(' {
				return nil, fmt.Sprintf("expected ( after %s in: %s", name, pyRepr(s[i:]))
			}
			i++
			closeAt := strings.Index(s[i:], ")")
			if closeAt < 0 {
				return nil, fmt.Sprintf("missing ) after %s in (…)", name)
			}
			closeAt += i
			inner := s[i:closeAt]
			if strings.Contains(inner, "(") {
				return nil, fmt.Sprintf("a ( inside %s in (…)", name)
			}
			var items []string
			for _, part := range strings.Split(inner, ",") {
				item := asciiTrim(part)
				if item == "" {
					return nil, fmt.Sprintf("an empty item in %s in (…)", name)
				}
				if !reWhenLit.MatchString(item) {
					return nil, fmt.Sprintf("the item %s of %s in (…) is not a word of letters, digits and ._:/@+-", pyRepr(item), name)
				}
				items = append(items, item)
			}
			terms = append(terms, whenTerm{name, items})
			i = closeAt + 1
		}
		skipWS()
		if i >= n {
			break
		}
		andAt := i
		j = i
		for j < n && isWhenAlnum(s[j]) {
			j++
		}
		if s[andAt:j] != "and" || j >= n || (s[j] != ' ' && s[j] != '\t') {
			return nil, fmt.Sprintf("expected and between terms: %s", pyRepr(s[andAt:]))
		}
		i = j
		skipWS()
		if i >= n {
			return nil, fmt.Sprintf("expected a term after and: %s", pyRepr(s))
		}
	}
	if len(terms) == 0 {
		return nil, "empty condition — write NAME=value or NAME in (a, b)"
	}
	return terms, ""
}

// ── block structure for scanning and filtering ─────────────────────────────────────────────────────────────────────────

type whenLine struct {
	body, end string
}

// splitWhenLines splits as Python's str.splitlines(keepends=True): the same line ends, each kept with its line.
func splitWhenLines(text string) []whenLine {
	rs := []rune(text)
	var out []whenLine
	start := 0
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, whenLine{string(rs[start:i]), string(rs[i : i+1])})
			start = i + 1
		case '\r':
			end := i + 1
			if i+1 < len(rs) && rs[i+1] == '\n' {
				end = i + 2
			}
			out = append(out, whenLine{string(rs[start:i]), string(rs[i:end])})
			i = end - 1
			start = end
		}
	}
	if start < len(rs) {
		out = append(out, whenLine{string(rs[start:]), ""})
	}
	return out
}

type whenField struct {
	value string
	line  int
	body  string
}

type whenBranch struct {
	name    string
	line    int
	body    []*whenNode
	hadBody bool
	end     int
}

type whenNode struct {
	t        string
	id       string
	line     int
	start    int
	end      int
	fields   map[string]whenField
	branches []*whenBranch
	body     []*whenNode
	hadBody  bool
	bodySeen bool
	skip     bool
}

type whenEntry struct {
	li, indent int
	text, body string
}

type whenStructure struct {
	lines   []whenLine
	entries []whenEntry
	nodes   []*whenNode
}

type whenParser struct {
	E []whenEntry
	i int
}

func parseWhenStructure(text string) *whenStructure {
	st := &whenStructure{lines: splitWhenLines(text)}
	inside, started := false, false
	for li, lp := range st.lines {
		if !inside {
			if reFence.MatchString(lp.body) {
				inside, started = true, true
			}
			continue
		}
		if strings.HasPrefix(asciiTrim(lp.body), "```") {
			started = true
			inside = false
			break
		}
		if asciiTrim(lp.body) == "" {
			continue
		}
		indent := len(lp.body) - len(strings.TrimLeft(lp.body, " "))
		st.entries = append(st.entries, whenEntry{li, indent, asciiTrim(lp.body), lp.body})
	}
	if !started || inside {
		return nil
	}
	p := &whenParser{E: st.entries}
	indent := 0
	if len(st.entries) > 0 {
		indent = st.entries[0].indent
	}
	st.nodes = p.body(indent)
	return st
}

func (p *whenParser) body(indent int) []*whenNode {
	var nodes []*whenNode
	for p.i < len(p.E) {
		e := p.E[p.i]
		if e.indent < indent {
			break
		}
		if e.indent > indent {
			p.i++
			continue
		}
		head := headOf(e.text)
		p.i++
		if m := reStep.FindStringSubmatch(head); m != nil {
			n := &whenNode{t: m[1], id: m[2], line: e.li, start: e.li, end: e.li, fields: map[string]whenField{}}
			p.fields(indent, nil, n)
			nodes = append(nodes, n)
			continue
		}
		if m := reIf.FindStringSubmatch(head); m != nil {
			n := &whenNode{t: "if", id: m[1], line: e.li, start: e.li, end: e.li, fields: map[string]whenField{}}
			p.fields(indent, n, n)
			nodes = append(nodes, n)
			continue
		}
		if m := reWhile.FindStringSubmatch(head); m != nil || reDo.MatchString(head) {
			mode := "while"
			if m == nil {
				m = reDo.FindStringSubmatch(head)
				mode = "do"
			}
			n := &whenNode{t: mode, id: m[1], line: e.li, start: e.li, end: e.li, fields: map[string]whenField{}}
			p.fields(indent, n, n)
			if len(n.body) > 0 && n.body[len(n.body)-1].end > n.end {
				n.end = n.body[len(n.body)-1].end
			}
			nodes = append(nodes, n)
			continue
		}
		if reFor.FindStringSubmatch(head) != nil {
			n := &whenNode{t: "for", line: e.li, start: e.li, end: e.li, fields: map[string]whenField{}}
			nxt := indent
			if p.i < len(p.E) {
				nxt = p.E[p.i].indent
			}
			if nxt > indent {
				n.body = p.body(nxt)
				n.hadBody = len(n.body) > 0
			}
			if len(n.body) > 0 && n.body[len(n.body)-1].end > n.end {
				n.end = n.body[len(n.body)-1].end
			}
			nodes = append(nodes, n)
			continue
		}
		if m := reNoreturn.FindStringSubmatch(head); m != nil {
			nodes = append(nodes, &whenNode{t: "noreturn", id: m[1], line: e.li, start: e.li, end: e.li, fields: map[string]whenField{}})
			continue
		}
	}
	return nodes
}

func (p *whenParser) fields(indent int, branches *whenNode, node *whenNode) {
	fi := -1
	last := ""
	for p.i < len(p.E) {
		e := p.E[p.i]
		if e.indent <= indent {
			break
		}
		if e.li > node.end {
			node.end = e.li
		}
		if fi < 0 {
			fi = e.indent
		}
		if e.indent > fi && last != "" {
			p.i++
			continue
		}
		if e.indent != fi {
			p.i++
			continue
		}
		if branches != nil && branches.t == "if" && (e.text == "then" || e.text == "otherwise") {
			p.i++
			nxt := indent
			if p.i < len(p.E) {
				nxt = p.E[p.i].indent
			}
			var b []*whenNode
			if nxt > e.indent {
				b = p.body(nxt)
			}
			br := &whenBranch{name: e.text, line: e.li, body: b, hadBody: len(b) > 0, end: e.li}
			if len(b) > 0 {
				br.end = b[len(b)-1].end
			}
			branches.branches = append(branches.branches, br)
			if br.end > node.end {
				node.end = br.end
			}
			last = ""
			continue
		}
		if branches != nil && (branches.t == "while" || branches.t == "do") && e.text == "body" {
			p.i++
			nxt := indent
			if p.i < len(p.E) {
				nxt = p.E[p.i].indent
			}
			var b []*whenNode
			if nxt > e.indent {
				b = p.body(nxt)
			}
			branches.body = b
			branches.hadBody = len(b) > 0
			branches.bodySeen = true
			if len(b) > 0 && b[len(b)-1].end > branches.end {
				branches.end = b[len(b)-1].end
			}
			if branches.end > node.end {
				node.end = branches.end
			}
			last = ""
			continue
		}
		m := reField.FindStringSubmatch(e.text)
		key := ""
		if m != nil {
			key = m[1]
		}
		if branches != nil && (branches.t == "while" || branches.t == "do") {
			switch {
			case m != nil && m[2] != "" && has(blockLoop, key):
				node.fields[key] = whenField{value: asciiTrim(m[3]), line: e.li, body: e.body}
				last = ""
			case m != nil && m[2] != "" && key == "max":
				node.fields[key] = whenField{value: asciiTrim(m[3]), line: e.li, body: e.body}
				last = ""
			case m != nil && key == "else":
				node.fields[key] = whenField{value: asciiTrim(m[3]), line: e.li, body: e.body}
				last = key
			}
		} else if m != nil && m[2] != "" && has(blockOne, key) {
			if key == "when" && branches != nil {
				// the parser refuses `when:` on an if; leave the line for it
			} else {
				node.fields[key] = whenField{value: asciiTrim(m[3]), line: e.li, body: e.body}
			}
			last = ""
		} else if branches == nil && has(blockSect, key) {
			node.fields[key] = whenField{value: asciiTrim(m[3]), line: e.li, body: e.body}
			last = key
		}
		p.i++
	}
}

func walkWhen(nodes []*whenNode, f func(*whenNode)) {
	for _, n := range nodes {
		f(n)
		if n.t == "for" || n.t == "while" || n.t == "do" {
			walkWhen(n.body, f)
		}
		if n.t == "if" {
			for _, b := range n.branches {
				walkWhen(b.body, f)
			}
		}
	}
}

type whenCondition struct {
	line       int
	step, text string
	index      int
}

func whenConditions(text string) []whenCondition {
	st := parseWhenStructure(text)
	if st == nil {
		return nil
	}
	var out []whenCondition
	walkWhen(st.nodes, func(n *whenNode) {
		if n.t != "step" && n.t != "recovery" {
			return
		}
		f, ok := n.fields["when"]
		if !ok {
			return
		}
		out = append(out, whenCondition{line: f.line + 1, step: n.id, text: f.value, index: f.line})
	})
	return out
}

func whenLineIndexes(text string) map[int]bool {
	m := map[int]bool{}
	for _, c := range whenConditions(text) {
		m[c.index] = true
	}
	return m
}

func whenConditionTexts(text string) map[int]string {
	m := map[int]string{}
	for _, c := range whenConditions(text) {
		m[c.index] = c.text
	}
	return m
}

func whenUsedNames(text string) map[string]bool {
	m := map[string]bool{}
	for _, c := range whenConditions(text) {
		if terms, err := parseWhenCondition(c.text); err == "" {
			for _, t := range terms {
				m[t.name] = true
			}
		}
	}
	return m
}

func whenAfterRefs(f whenField, has bool) []string {
	if !has {
		return nil
	}
	var refs []string
	for _, x := range strings.Split(f.value, ",") {
		if x = asciiTrim(x); x != "" {
			refs = append(refs, x)
		}
	}
	return refs
}

func containsString(list []string, x string) bool {
	for _, y := range list {
		if y == x {
			return true
		}
	}
	return false
}

func resolveWhenAfter(refs []string, gone map[string][]string) []string {
	var out []string
	seen := map[string]bool{}
	var add func(ref string, active map[string]bool)
	add = func(ref string, active map[string]bool) {
		if deps, isGone := gone[ref]; isGone {
			if active[ref] {
				return
			}
			active[ref] = true
			for _, x := range deps {
				add(x, active)
			}
			delete(active, ref)
		} else if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	for _, ref := range refs {
		add(ref, map[string]bool{})
	}
	return out
}

// filterWhenText is plan_when.filter_text: the text with and only with the kept steps, and ok false when a condition or
// its references are wrong. A skipped step's id in another step's `after:` is replaced by the skipped step's own `after:`
// list, transitively; an `if` whose branches all became empty is dropped the same way.
func filterWhenText(text string, values map[string]string, builtin map[string]bool) (string, bool) {
	st := parseWhenStructure(text)
	if st == nil {
		return text, true
	}
	ok := true
	remove := map[int]bool{}
	rewrite := map[int]string{}
	skipped := map[string]bool{}
	walkWhen(st.nodes, func(n *whenNode) {
		if n.t != "step" && n.t != "recovery" {
			return
		}
		f, has := n.fields["when"]
		if !has {
			return
		}
		terms, err := parseWhenCondition(f.value)
		if err != "" {
			ok = false
			return
		}
		for _, t := range terms {
			if builtin[t.name] {
				ok = false
				return
			}
			if _, there := values[t.name]; !there {
				ok = false
				return
			}
		}
		good := true
		for _, t := range terms {
			v := values[t.name]
			hit := false
			for _, lit := range t.lits {
				if v == lit {
					hit = true
					break
				}
			}
			if !hit {
				good = false
				break
			}
		}
		if good {
			remove[f.line] = true
		} else {
			n.skip = true
			skipped[n.id] = true
		}
	})
	if len(skipped) == 0 && ok && len(remove) == 0 {
		return text, true
	}
	deps := map[string][]string{}
	var collect func(nodes []*whenNode, branch string)
	collect = func(nodes []*whenNode, branch string) {
		for _, n := range nodes {
			switch n.t {
			case "step", "recovery", "if", "while", "do":
				af, hasAfter := n.fields["after"]
				refs := whenAfterRefs(af, hasAfter)
				if branch != "" && !containsString(refs, branch) {
					refs = append(refs, branch)
				}
				if _, exists := deps[n.id]; !exists {
					deps[n.id] = refs
				}
				if n.t == "if" {
					for _, b := range n.branches {
						collect(b.body, n.id)
					}
				} else if n.t == "while" || n.t == "do" {
					collect(n.body, branch)
				}
			case "for":
				collect(n.body, branch)
			}
		}
	}
	collect(st.nodes, "")
	var droppedIf []*whenNode
	var prune func([]*whenNode) []*whenNode
	prune = func(nodes []*whenNode) []*whenNode {
		var kept []*whenNode
		for _, n := range nodes {
			switch n.t {
			case "step", "recovery":
				if n.skip {
					for li := n.start; li <= n.end; li++ {
						remove[li] = true
					}
					continue
				}
				kept = append(kept, n)
			case "for":
				n.body = prune(n.body)
				if n.hadBody && len(n.body) == 0 {
					remove[n.line] = true
					continue
				}
				kept = append(kept, n)
			case "while", "do":
				n.body = prune(n.body)
				if n.hadBody && len(n.body) == 0 {
					for li := n.start; li <= n.end; li++ {
						remove[li] = true
					}
					droppedIf = append(droppedIf, n)
					continue
				}
				kept = append(kept, n)
			case "if":
				hadAny := false
				for _, b := range n.branches {
					if b.hadBody {
						hadAny = true
					}
				}
				var bs []*whenBranch
				for _, b := range n.branches {
					b.body = prune(b.body)
					if b.hadBody && len(b.body) == 0 {
						remove[b.line] = true
						continue
					}
					bs = append(bs, b)
				}
				n.branches = bs
				anyBody := false
				for _, b := range bs {
					if len(b.body) > 0 {
						anyBody = true
					}
				}
				if hadAny && !anyBody {
					for li := n.start; li <= n.end; li++ {
						remove[li] = true
					}
					droppedIf = append(droppedIf, n)
					continue
				}
				kept = append(kept, n)
			default:
				kept = append(kept, n)
			}
		}
		return kept
	}
	kept := prune(st.nodes)
	gone := map[string][]string{}
	for id := range skipped {
		gone[id] = deps[id]
	}
	for _, n := range droppedIf {
		if _, exists := gone[n.id]; !exists {
			gone[n.id] = deps[n.id]
		}
	}
	walkWhen(kept, func(n *whenNode) {
		if n.t == "noreturn" {
			if _, isGone := gone[n.id]; isGone {
				ok = false
				remove[n.line] = true
			}
		}
	})
	walkWhen(kept, func(n *whenNode) {
		if n.t != "step" && n.t != "recovery" && n.t != "while" && n.t != "do" {
			return
		}
		f, has := n.fields["else"]
		if !has {
			return
		}
		if target, _ := elseOf(f.value)["run"].(string); target != "" {
			if _, isGone := gone[target]; isGone {
				ok = false
			}
		}
	})
	walkWhen(kept, func(n *whenNode) {
		if n.t != "step" && n.t != "recovery" && n.t != "if" && n.t != "while" && n.t != "do" {
			return
		}
		f, has := n.fields["after"]
		if !has {
			return
		}
		refs := whenAfterRefs(f, has)
		if len(refs) == 0 {
			return
		}
		left := resolveWhenAfter(refs, gone)
		same := len(left) == len(refs)
		if same {
			for i := range left {
				if left[i] != refs[i] {
					same = false
					break
				}
			}
		}
		if same {
			return
		}
		if len(left) == 0 {
			remove[f.line] = true
			return
		}
		prefix := "after: "
		if ix := strings.Index(f.body, "after:"); ix >= 0 {
			j := ix + len("after:")
			for j < len(f.body) && (f.body[j] == ' ' || f.body[j] == '\t') {
				j++
			}
			prefix = f.body[:j]
		}
		rewrite[f.line] = prefix + strings.Join(left, ", ")
	})
	if len(gone) > 0 {
		remaining := 0
		walkWhen(kept, func(n *whenNode) {
			if n.t == "step" || n.t == "recovery" || n.t == "if" || n.t == "while" || n.t == "do" {
				remaining++
			}
		})
		if remaining == 0 {
			ok = false
		}
	}
	var b strings.Builder
	for li, lp := range st.lines {
		if remove[li] {
			continue
		}
		if rw, has := rewrite[li]; has {
			b.WriteString(rw)
		} else {
			b.WriteString(lp.body)
		}
		b.WriteString(lp.end)
	}
	return b.String(), ok
}
