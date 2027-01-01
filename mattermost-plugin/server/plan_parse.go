package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
)

// The plugin's own parse of the plan text: a port of plan_format.parse and plan_blocks.parse_steps of the Python tool, so
// that what a person agrees to is what the server understood (design.md, Stage 1: "the plugin parses the text itself").
// The two are kept equal by the shared vectors (tests/vectors/plan-parse.json). Both read white space, digits and letters
// as ASCII only (the tool's ascii_re): a no-break space is not white space, an Arabic-Indic digit is not a number.

// Step is one step of a plan as the Python tool has it: a table step or a block step, with the same keys and the same
// value types (string, int, nil, []any, map[string]any), so that its fingerprint is the same.
type Step map[string]any

// Plan is a parsed plan text.
type Plan struct {
	Title, Goal, Curator, Channel string
	Approvers                     []string
	// Tags is the `tags:` line of the concept (plan_format.parse): lowercase tags, [] when the text has none.
	Tags []string
	// Go and Lock are the headers `Go:` and `Lock:` as written ("" when the plan has none); GoOf reads the default.
	Go, Lock string
	// GoWithin and AgreeWithin are the headers `Go within:` and `Agree within:` as written: how long the go card of a run and the
	// agreement card of a version can be pressed ("" when the plan has none; GoLife and AgreeLife read them).
	GoWithin, AgreeWithin string
	// Night is the header `Night:` as written (`go` lets the go card of a request inside the quiet hours be ordered at once); "" when none.
	Night string
	Modes map[string]string
	// Mode is `flexible` or `draft` when the block playbook carries that `Mode:` line; "" for strict (absent in its parsed form).
	Mode string
	// Frame is the frame of a `Mode: draft` playbook (the frame headers as parsed); nil otherwise.
	Frame    *DraftFrame
	Blocks   bool
	Steps    []Step
	Noreturn []string
	Proposal []string
}

// Canon is the plan as the vectors store it (and as the tool's `parse` returns it, branch tuples as lists).
func (p *Plan) Canon() map[string]any {
	steps := make([]any, len(p.Steps))
	for i, s := range p.Steps {
		own := map[string]any{}
		for k, v := range s {
			if k != "_variants_order" {
				own[k] = v
			}
		}
		steps[i] = own
	}
	modes := map[string]any{}
	for k, v := range p.Modes {
		modes[k] = v
	}
	approvers := make([]any, len(p.Approvers))
	for i, x := range p.Approvers {
		approvers[i] = x
	}
	tags := make([]any, len(p.Tags))
	for i, x := range p.Tags {
		tags[i] = x
	}
	out := map[string]any{"title": p.Title, "goal": p.Goal, "curator": p.Curator, "approvers": approvers, "tags": tags, "modes": modes, "steps": steps}
	if p.Go != "" { // absent when the header is: the vectors of older plans stay as they were
		out["go"] = p.Go
	}
	if p.Lock != "" {
		out["lock"] = p.Lock
	}
	if p.Night != "" {
		out["night"] = p.Night
	}
	if p.GoWithin != "" {
		out["go_within"] = p.GoWithin
	}
	if p.AgreeWithin != "" {
		out["agree_within"] = p.AgreeWithin
	}
	if p.Channel != "" { // absent when the plan names none, as in the tool
		out["channel"] = p.Channel
	}
	if p.Mode != "" {
		out["mode"] = p.Mode
	}
	if p.Mode == "draft" && p.Frame != nil {
		out["frame"] = p.Frame.Canon()
	}
	if p.Blocks {
		nr := make([]any, len(p.Noreturn))
		for i, x := range p.Noreturn {
			nr[i] = x
		}
		pr := make([]any, len(p.Proposal))
		for i, x := range p.Proposal {
			pr[i] = x
		}
		out["format"], out["noreturn"], out["proposal"] = "blocks", nr, pr
	}
	return out
}

// pySplitLines splits as Python's str.splitlines does (the line ends it knows, no empty last line).
func pySplitLines(s string) []string {
	var out []string
	start := 0
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
		case '\r':
			out = append(out, string(rs[start:i]))
			if i+1 < len(rs) && rs[i+1] == '\n' {
				i++
			}
			start = i + 1
			continue
		default:
			continue
		}
		out = append(out, string(rs[start:i]))
		start = i + 1
	}
	if start < len(rs) {
		out = append(out, string(rs[start:]))
	}
	return out
}

var (
	reActors    = regexp.MustCompile(`^Actors:\s*(.+?)\s*$`)
	reCurator   = regexp.MustCompile(`^Curator:\s*(\S+)\s*$`)
	reGoHead    = regexp.MustCompile(`^Go:\s*(.+?)\s*$`)
	reLockHead  = regexp.MustCompile(`^Lock:\s*(.+?)\s*$`)
	reNightHead = regexp.MustCompile(`^Night:\s*(.+?)\s*$`)
	reGoWithin  = regexp.MustCompile(`^Go within:\s*(.+?)\s*$`)
	reAgreeWith = regexp.MustCompile(`^Agree within:\s*(.+?)\s*$`)
	reChannel   = regexp.MustCompile(`^Channel:[ \t]*(\S.*?)\s*$`)
	reTitle     = regexp.MustCompile(`^#\s+(Playbook|Plan):\s*(.+?)\s*$`)
	reGoal      = regexp.MustCompile(`^Goal:\s*(.+?)\s*$`)
	reApprover  = regexp.MustCompile(`^Approvers:\s*(.+?)\s*$`)
	reTags      = regexp.MustCompile(`^tags:[ \t]*(.*?)[ \t]*$`)
	reIfNot     = regexp.MustCompile(`(?i)^(fix\s+(\d{1,18})|rollback|stop)\s*(?::\s*(.*))?$`)
	reMode      = regexp.MustCompile(`^Mode:[ \t\f\r\v]*(.*?)[ \t\f\r\v]*$`)

	planColumns = []string{"#", "Step", "Who", "After", "Done when", "If not"}
)

func has(list []string, x string) bool {
	for _, y := range list {
		if y == x {
			return true
		}
	}
	return false
}

// cells splits a table row; `\|` is a pipe inside a cell.
func cells(line string) []string {
	body := asciiTrim(line)
	body = strings.TrimPrefix(body, "|")
	if strings.HasSuffix(body, "|") && !strings.HasSuffix(body, `\|`) {
		body = body[:len(body)-1]
	}
	var parts []string
	from := 0 // slices of the bytes: a multi-byte character must stay whole
	for i := 0; i < len(body); i++ {
		if body[i] == '|' && !(i > 0 && body[i-1] == '\\') {
			parts = append(parts, body[from:i])
			from = i + 1
		}
	}
	parts = append(parts, body[from:])
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(asciiTrim(p), `\|`, "|")
	}
	return parts
}

// ParseApprovers reads the `Approvers:` line of the plan text (the same line and the same list as the Python tool).
func ParseApprovers(text string) []string {
	for _, l := range pySplitLines(text) {
		if m := reApprover.FindStringSubmatch(l); m != nil {
			var out []string
			for _, x := range strings.Split(m[1], ",") {
				if x = asciiTrim(x); x != "" && !has(out, x) {
					out = append(out, x)
				}
			}
			if len(out) > 0 { // the tool reads the first line that names someone
				return out
			}
		}
	}
	return nil
}

// planParses counts the calls of ParsePlan: a test reads it to see that a request does not parse what it has parsed before.
var planParses atomic.Int64

// ParsePlan is plan_format.parse: the plan, or the errors that keep it from being read.
func ParsePlan(text string) (*Plan, []string) {
	planParses.Add(1)
	var errs []string
	lines := pySplitLines(text)
	p := &Plan{Modes: map[string]string{}}
	frame, frameErrs, frameFirst := draftFrameParse(lines)
	errs = append(errs, frameErrs...)
	titleForms := map[string]bool{}
	tagsSeen := false
	var modeLines []string
	for _, l := range lines {
		if m := reMode.FindStringSubmatch(l); m != nil {
			modeLines = append(modeLines, m[1])
		}
		if m := reTags.FindStringSubmatch(l); m != nil && !tagsSeen {
			tagsSeen = true
			if asciiTrim(m[1]) != "" {
				for _, x := range strings.Split(m[1], ",") {
					p.Tags = append(p.Tags, asciiTrim(x))
				}
			}
		}
		if m := reActors.FindStringSubmatch(l); m != nil && len(p.Modes) == 0 {
			for _, part := range strings.Split(m[1], ",") {
				k, v, _ := strings.Cut(asciiTrim(part), "=")
				if k = asciiTrim(k); k != "" {
					p.Modes[k] = asciiTrim(v)
				}
			}
		}
		if m := reGoHead.FindStringSubmatch(l); m != nil && p.Go == "" {
			p.Go = m[1]
		}
		if m := reLockHead.FindStringSubmatch(l); m != nil && p.Lock == "" {
			p.Lock = m[1]
		}
		if m := reNightHead.FindStringSubmatch(l); m != nil && p.Night == "" {
			p.Night = m[1]
		}
		if m := reGoWithin.FindStringSubmatch(l); m != nil && p.GoWithin == "" {
			p.GoWithin = m[1]
		}
		if m := reAgreeWith.FindStringSubmatch(l); m != nil && p.AgreeWithin == "" {
			p.AgreeWithin = m[1]
		}
		if m := reCurator.FindStringSubmatch(l); m != nil && p.Curator == "" {
			p.Curator = m[1]
		}
		if m := reChannel.FindStringSubmatch(l); m != nil && p.Channel == "" {
			p.Channel = m[1]
		}
		if m := reTitle.FindStringSubmatch(l); m != nil {
			titleForms[m[1]] = true
			if p.Title == "" {
				p.Title = m[2]
			}
		}
		if m := reGoal.FindStringSubmatch(l); m != nil && p.Goal == "" {
			p.Goal = m[1]
		}
	}
	p.Approvers = ParseApprovers(text)
	if p.Title == "" {
		errs = append(errs, "no title: the first heading must be '# Playbook: <title>'")
	}
	if p.Goal == "" {
		errs = append(errs, "no Goal: line")
	}
	// an old text has one title line and one block name: a mixed text is not read (D45)
	if len(titleForms) > 1 {
		errs = append(errs, "two title lines — the old `# Plan:` and `# Playbook:`: keep `# Playbook:`")
	}
	if len(fenceNames(text)) > 1 {
		errs = append(errs, "a ```playbook block and an old ```plan block in one text — keep one")
	}
	if len(titleForms) > 1 || len(fenceNames(text)) > 1 {
		return nil, errs
	}
	if hasBlock(text) {
		mode := ""
		if len(modeLines) > 1 {
			errs = append(errs, "Mode: given twice")
		} else if len(modeLines) == 1 {
			switch v := modeLines[0]; v {
			case "flexible", "draft":
				mode = v
			case "strict":
			default:
				errs = append(errs, fmt.Sprintf("Mode: %s — use strict, flexible or draft", pyRepr(v)))
			}
		}
		if frameFirst != "" && mode != "draft" {
			errs = append(errs, frameFirst+": is a frame header of a draft playbook — add Mode: draft")
		}
		steps, noreturn, berr := parseBlockSteps(text)
		errs = append(errs, berr...)
		if len(errs) > 0 {
			return nil, errs
		}
		p.Blocks, p.Steps, p.Noreturn, p.Proposal, p.Mode = true, steps, noreturn, proposalProblems(text), mode
		if mode == "draft" {
			p.Frame = frame
		}
		return p, nil
	}
	if len(modeLines) > 0 {
		errs = append(errs, "Mode: is for a playbook written as blocks")
	}
	if frameFirst != "" {
		errs = append(errs, frameFirst+": is a frame header of a draft playbook — add Mode: draft")
	}
	head, width := -1, 0
	var extra []string
	for i, l := range lines {
		if !strings.HasPrefix(asciiTrim(l), "|") {
			continue
		}
		c := cells(l)
		if len(c) < len(planColumns) {
			continue
		}
		ok := true
		for j, col := range planColumns {
			ok = ok && c[j] == col
		}
		seen := map[string]bool{}
		for _, x := range c[len(planColumns):] {
			ok = ok && (x == "Within" || x == "Confirm") && !seen[x]
			seen[x] = true
		}
		if ok {
			head, width, extra = i, len(c), c[len(planColumns):]
			break
		}
	}
	if head < 0 {
		errs = append(errs, "no step table with the columns: "+strings.Join(planColumns, " | "))
		return nil, errs
	}
	rows := lines[min(head+2, len(lines)):]
	for _, l := range rows {
		if !strings.HasPrefix(asciiTrim(l), "|") {
			break
		}
		c := cells(l)
		if len(c) != width {
			errs = append(errs, fmt.Sprintf("a row with %d cells instead of %d: %s", len(c), width, asciiTrim(l)))
			continue
		}
		num, err := atoiASCII(c[0])
		if err != nil {
			errs = append(errs, fmt.Sprintf("step number is not a number: %s", pyRepr(c[0])))
			continue
		}
		after, bad := []any{}, false
		for _, a := range strings.Split(c[3], ",") {
			if a = asciiTrim(a); a == "" {
				continue
			}
			n, err := atoiASCII(a)
			if err != nil {
				errs = append(errs, fmt.Sprintf("step %d: After %s is not a step number", num, pyRepr(a)))
				bad = true
				continue
			}
			after = append(after, n)
		}
		ifNot := map[string]any{"kind": "", "n": 0, "text": c[5]}
		// `(?i)` folds some non-ASCII letters (a long s is an s); the tool's ignore-case is ASCII only
		if m := reIfNot.FindStringSubmatch(c[5]); m != nil && isASCII(m[1]) {
			kind, n := asciiLower(m[1]), 0
			if m[2] != "" {
				kind = "fix"
				n, _ = atoiASCII(m[2])
			}
			ifNot = map[string]any{"kind": kind, "n": n, "text": m[3]}
		}
		if !bad {
			opt := map[string]string{}
			for j, k := range extra {
				opt[k] = c[len(planColumns)+j]
			}
			p.Steps = append(p.Steps, Step{"num": num, "what": c[1], "who": c[2], "after": after, "done": c[4], "if_not": ifNot,
				"within": opt["Within"], "confirm": asciiLower(opt["Confirm"]), "kind": "step", "branch": nil, "group": ""})
		}
	}
	if len(p.Steps) == 0 {
		errs = append(errs, "the step table has no steps")
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return p, nil
}

// whenLeftover names a step of a parsed plan that still carries `when:` (evaluation removed the field from an expanded
// case; a plan that still holds one is refused rather than run without the condition).
func whenLeftover(plan *Plan) string {
	if plan == nil {
		return ""
	}
	for _, s := range plan.Steps {
		if w, has := s["when"]; has {
			line := ""
			if l, ok := s["line"].(int); ok {
				line = fmt.Sprintf("line %d: ", l)
			}
			return fmt.Sprintf("%sstep %s: when: %v — a when: condition is evaluated only from the values of a run; it is refused in a playbook that still carries it", line, StepNum(s), w)
		}
	}
	return ""
}

// asciiLower lower-cases A-Z only (the tool's `ascii_re.lower`).
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	}, s)
}

// atoiASCII is `ascii_re.to_int`: an optional sign and ASCII digits that fit 64 bits.
func atoiASCII(s string) (int, error) {
	for i := 0; i < len(s); i++ {
		if !(s[i] >= '0' && s[i] <= '9') && !(i == 0 && (s[i] == '+' || s[i] == '-') && len(s) > 1) {
			return 0, fmt.Errorf("not an integer: %q", s)
		}
	}
	return strconv.Atoi(s)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// pyRepr is Python's repr of a string for the messages that quote one (single quotes unless the text holds one).
func pyRepr(s string) string {
	q := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		q = `"`
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", `\r`)
	s = strings.ReplaceAll(s, "\t", `\t`)
	if q == "'" {
		s = strings.ReplaceAll(s, "'", `\'`)
	}
	return q + s + q
}

// ── block plans (plan_blocks) ─────────────────────────────────────────────────────────────────────────────────────────

const blockID = `(?:[0-9]{4}(?:\.[0-9]{4})*-)?[a-z][a-z0-9-]*`

var (
	reFence       = regexp.MustCompile("^```(playbook|plan)\\s*$")
	reStep        = regexp.MustCompile(`^(step|recovery)\s+(` + blockID + `)(\s+confirm)?$`)
	reIf          = regexp.MustCompile(`^if\s+(` + blockID + `)\s*:\s*(.+)$`)
	reWhile       = regexp.MustCompile(`^while\s+(` + blockID + `)\s*:\s*(.+)$`)
	reDo          = regexp.MustCompile(`^do\s+(` + blockID + `)\s*:\s*(.+)$`)
	reFor         = regexp.MustCompile(`^for\s+([a-z][a-z0-9_]*)\s+in\s+(.+?)(\s+confirm)?\s*:$`)
	reNoreturn    = regexp.MustCompile(`^noreturn\s+(` + blockID + `)$`)
	reElse        = regexp.MustCompile(`(?s)^(?:fix\s+(\d{1,18})|rollback(?:\s*\((.*)\))?|stop|run\s+(` + blockID + `))\s*$`)
	reField       = regexp.MustCompile(`^([a-z]+(?:-[a-z]+)?)(:?)(?:\s+(.*))?$`)
	reComment     = regexp.MustCompile(`\s+#.*$`)
	reLoopVar     = regexp.MustCompile(`\$\{([a-z][a-z0-9_]*)\}`)
	reSplitSep    = regexp.MustCompile(`[\s,]+`)
	reH2          = regexp.MustCompile(`^##\s`)
	reProposal    = regexp.MustCompile(`^##\s+Proposal\s*$`)
	reForHead     = regexp.MustCompile(`^for\b`)
	reLoopMode    = regexp.MustCompile(`^(while|do)\b`)
	reAnyLoop     = regexp.MustCompile(`^(while|do|for)\b`)
	reWhenAt      = regexp.MustCompile(`\bwhen\s*:`)
	reWhenStmt    = regexp.MustCompile(`^when\s*:`)
	reDigits      = regexp.MustCompile(`^[0-9]+$`)
	reVariant     = regexp.MustCompile(`^variant\s+(\S+)\s*$`)
	reVariantStrt = regexp.MustCompile(`^variant\b`)
	reVariantName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,23}$`)
	blockOne      = []string{"who", "after", "within", "say", "not-before", "not-after", "when"}
	blockLoop     = []string{"who", "after", "within", "say", "not-before", "not-after"}
	blockRefuse   = []string{"when", "confirm", "do", "require", "ensure"}
	blockSect     = []string{"require", "do", "ensure", "else"}
	blockLoopSect = []string{"else"}
	proposal      = []string{"Why", "What changes", "What does not change", "Risks", "Rollback"}
)

// fenceNames is plan_blocks.fence_names: the names of the block fences of the text.
func fenceNames(text string) map[string]bool {
	out := map[string]bool{}
	for _, l := range pySplitLines(text) {
		if m := reFence.FindStringSubmatch(l); m != nil {
			out[m[1]] = true
		}
	}
	return out
}

func hasBlock(text string) bool {
	for _, l := range pySplitLines(text) {
		if reFence.MatchString(l) {
			return true
		}
	}
	return false
}

type blockLine struct {
	no, indent int
	text       string
}

func blockLines(text string) ([]blockLine, []string) {
	var out []blockLine
	var errs []string
	inside := false
	for i, raw := range pySplitLines(text) {
		no := i + 1
		if !inside {
			inside = reFence.MatchString(raw)
			continue
		}
		if strings.HasPrefix(asciiTrim(raw), "```") {
			return out, errs
		}
		if asciiTrim(raw) == "" {
			continue
		}
		lead := raw[:len(raw)-len(strings.TrimLeft(raw, asciiWhite))]
		if strings.Contains(lead, "\t") {
			errs = append(errs, fmt.Sprintf("line %d: a tab in the indent — use spaces", no))
		}
		out = append(out, blockLine{no, len(raw) - len(strings.TrimLeft(raw, " ")), asciiTrim(raw)})
	}
	errs = append(errs, "the ```playbook block is not closed")
	return out, errs
}

func headOf(text string) string { return asciiTrim(reComment.ReplaceAllString(text, "")) }

type node struct {
	t, id, cond, v string
	confirm        bool
	line           int
	f              map[string]string // the fields of a step or an if
	variants       map[string]map[string]string
	variantOrder   []string
	then, other    []*node
	items          []string
	body           []*node
	bodySeen       bool
}

type blockSpan struct {
	Kind       string
	Line       int
	Start, End int
}

type blockParser struct {
	L     []blockLine
	i     int
	errs  []string
	spans []blockSpan
}

func (p *blockParser) err(no int, msg string) {
	p.errs = append(p.errs, fmt.Sprintf("line %d: %s", no, msg))
}

func (p *blockParser) body(indent int, inLoop bool) []*node {
	var nodes []*node
	for p.i < len(p.L) {
		l := p.L[p.i]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			p.err(l.no, "unexpected indent: "+l.text)
			p.i++
			continue
		}
		head := headOf(l.text)
		p.i++
		if inLoop && reAnyLoop.MatchString(head) {
			p.err(l.no, "a loop inside a loop is not allowed")
			for p.i < len(p.L) && p.L[p.i].indent > indent {
				p.i++
			}
			continue
		}
		if reForHead.MatchString(head) && reWhenAt.MatchString(head) {
			p.err(l.no, "when: is not allowed on a for — put when: on the steps inside the loop")
			for p.i < len(p.L) && p.L[p.i].indent > indent {
				p.i++
			}
			continue
		}
		if m := reLoopMode.FindStringSubmatch(head); m != nil && reWhenAt.MatchString(head) {
			p.err(l.no, "when: is not allowed on a "+m[1]+" — put when: on the steps inside the loop")
			for p.i < len(p.L) && p.L[p.i].indent > indent {
				p.i++
			}
			continue
		}
		if m := reStep.FindStringSubmatch(head); m != nil {
			n := &node{t: m[1], id: m[2], confirm: m[3] != "", line: l.no}
			n.f = p.fields(indent, n, nil, nil, inLoop)
			nodes = append(nodes, n)
			continue
		}
		if m := reIf.FindStringSubmatch(head); m != nil {
			n := &node{t: "if", id: m[1], cond: asciiTrim(m[2]), line: l.no}
			n.f = p.fields(indent, n, n, nil, inLoop)
			nodes = append(nodes, n)
			continue
		}
		if m := reWhile.FindStringSubmatch(head); m != nil || reDo.MatchString(head) {
			if m == nil {
				m = reDo.FindStringSubmatch(head)
			}
			mode := "while"
			if reDo.MatchString(head) && !reWhile.MatchString(head) {
				mode = "do"
			}
			n := &node{t: mode, id: m[1], cond: asciiTrim(m[2]), line: l.no}
			n.f = p.fields(indent, n, n, n, true)
			if !n.bodySeen {
				p.err(l.no, mode+" "+n.id+": no body (a body block is required)")
			}
			nodes = append(nodes, n)
			continue
		}
		if m := reFor.FindStringSubmatch(head); m != nil {
			n := &node{t: "for", v: m[1], confirm: m[3] != "", line: l.no}
			for _, x := range reSplitSep.Split(m[2], -1) {
				if x != "" {
					n.items = append(n.items, x)
				}
			}
			nxt := indent
			if p.i < len(p.L) {
				nxt = p.L[p.i].indent
			}
			if nxt > indent {
				n.body = p.body(nxt, true)
			}
			if len(n.body) == 0 {
				p.err(l.no, "for without a body")
			}
			nodes = append(nodes, n)
			continue
		}
		if m := reNoreturn.FindStringSubmatch(head); m != nil {
			nodes = append(nodes, &node{t: "noreturn", id: m[1], line: l.no})
			continue
		}
		if reWhenStmt.MatchString(head) {
			p.err(l.no, "when: is a field of a step or recovery, not a statement of its own — a for takes no when:")
		} else {
			p.err(l.no, "not a statement (step, recovery, if, for, while, do, noreturn): "+l.text)
		}
	}
	return nodes
}

func (p *blockParser) fields(indent int, own *node, branches *node, loop *node, inLoop bool) map[string]string {
	if branches != nil && branches.t == "if" && loop != nil {
		loop = nil
	}
	out := map[string]string{}
	last, fi := "", -1
	for p.i < len(p.L) {
		l := p.L[p.i]
		if l.indent <= indent {
			break
		}
		if fi < 0 {
			fi = l.indent
		}
		if l.indent > fi && last != "" {
			out[last] += "\n" + l.text
			if last == "note" && len(p.spans) > 0 {
				p.spans[len(p.spans)-1].End = l.no
			}
			p.i++
			continue
		}
		if l.indent != fi {
			p.err(l.no, "unexpected indent: "+l.text)
			p.i++
			continue
		}
		if loop == nil && branches != nil && (l.text == "then" || l.text == "otherwise") {
			p.i++
			nxt := l.indent
			if p.i < len(p.L) {
				nxt = p.L[p.i].indent
			}
			var b []*node
			if nxt > l.indent {
				b = p.body(nxt, inLoop)
			}
			if l.text == "then" {
				branches.then = b
			} else {
				branches.other = b
			}
			if len(b) == 0 {
				p.err(l.no, l.text+" without a body")
			}
			last = ""
			continue
		}
		if loop != nil && l.text == "body" {
			p.i++
			nxt := l.indent
			if p.i < len(p.L) {
				nxt = p.L[p.i].indent
			}
			var b []*node
			if nxt > l.indent {
				b = p.body(nxt, true)
			}
			loop.body = b
			loop.bodySeen = true
			if len(b) == 0 {
				p.err(l.no, "body without a body")
			}
			last = ""
			continue
		}
		if branches != nil || loop != nil {
			if reVariantStrt.MatchString(headOf(l.text)) {
				if branches != nil {
					p.err(l.no, "variant is not allowed on an if — variants are for a step or a recovery")
				} else {
					p.err(l.no, "variant is not allowed on a "+loop.t+" — variants are for a step or a recovery")
				}
				p.i++
				for p.i < len(p.L) && p.L[p.i].indent > l.indent {
					p.i++
				}
				last = ""
				continue
			}
		} else if m := reVariant.FindStringSubmatch(headOf(l.text)); m != nil {
			p.i++
			p.variantBlock(l.indent, l.no, own, m[1])
			last = ""
			continue
		}
		m := reField.FindStringSubmatch(l.text)
		key := ""
		if m != nil {
			key = m[1]
		}
		switch {
		case loop != nil && m != nil && m[2] != "" && has(blockLoop, key):
			if _, dup := out[key]; dup && key == "say" {
				p.err(l.no, key+" given twice")
			}
			out[key] = asciiTrim(m[3])
			if key == "say" {
				p.spans = append(p.spans, blockSpan{Kind: "say", Line: l.no})
			}
			last = ""
		case loop != nil && m != nil && key == "max" && m[2] != "":
			if _, dup := out[key]; dup {
				p.err(l.no, "max given twice")
			}
			out[key] = asciiTrim(m[3])
			last = ""
		case loop != nil && m != nil && key == "when" && m[2] != "":
			p.err(l.no, "when: is not allowed on a "+loop.t+" — put when: on the steps inside the loop")
			last = ""
		case loop != nil && m != nil && has(blockRefuse, key):
			p.err(l.no, key+": is not allowed on a "+loop.t+" — put it on the steps inside the loop")
			last = ""
		case loop != nil && m != nil && has(blockLoopSect, key):
			if _, dup := out[key]; dup {
				p.err(l.no, key+" given twice")
			}
			out[key] = asciiTrim(m[3])
			last = key
		case loop != nil:
			p.err(l.no, "unknown field: "+l.text)
			last = ""
		case has(blockOne, key) && m[2] != "":
			if _, dup := out[key]; dup && (key == "say" || key == "when") {
				p.err(l.no, key+" given twice")
			}
			if key == "when" && branches != nil {
				p.err(l.no, "when: is not allowed on an if — an if is decided by its actor; write when: on a step or recovery")
			} else {
				out[key] = asciiTrim(m[3])
				if key == "say" {
					p.spans = append(p.spans, blockSpan{Kind: "say", Line: l.no})
				}
			}
			last = ""
		case has(blockSect, key) && branches == nil:
			if _, dup := out[key]; dup {
				p.err(l.no, key+" given twice")
			}
			out[key] = asciiTrim(m[3])
			last = key
		case m != nil && key == "note":
			if _, dup := out[key]; dup {
				p.err(l.no, key+" given twice")
			}
			out[key] = asciiTrim(m[3])
			last = key
			p.spans = append(p.spans, blockSpan{Kind: "note", Line: l.no, Start: l.no, End: l.no})
		default:
			p.err(l.no, "unknown field: "+l.text)
		}
		p.i++
	}
	return out
}

func (p *blockParser) variantBlock(indent int, no int, own *node, name string) {
	if own.variants == nil {
		own.variants = map[string]map[string]string{}
	}
	_, dup := own.variants[name]
	if dup {
		p.err(no, "variant "+name+" given twice")
	}
	fields := map[string]string{}
	cur, vi := "", -1
	for p.i < len(p.L) {
		l := p.L[p.i]
		if l.indent <= indent {
			break
		}
		p.i++
		if vi < 0 {
			vi = l.indent
		}
		if l.indent < vi {
			p.err(l.no, "unexpected indent: "+l.text)
			continue
		}
		if l.indent > vi {
			if cur != "" {
				fields[cur] += "\n" + l.text
			} else {
				p.err(l.no, "unexpected indent: "+l.text)
			}
			continue
		}
		m := reField.FindStringSubmatch(l.text)
		if m != nil && (m[1] == "do" || m[1] == "ensure") {
			if _, has := fields[m[1]]; has {
				p.err(l.no, m[1]+" given twice in variant "+name)
			}
			fields[m[1]] = asciiTrim(m[3])
			cur = m[1]
		} else {
			p.err(l.no, "unknown field in variant "+name+": "+l.text)
			cur = ""
		}
	}
	if !dup {
		do, ens := fields["do"], fields["ensure"]
		own.variants[name] = map[string]string{"do": do, "ensure": ens}
		own.variantOrder = append(own.variantOrder, name)
	}
}

func elseOf(raw string) map[string]any {
	text := asciiTrim(raw)
	m := reElse.FindStringSubmatch(text)
	if m == nil {
		return map[string]any{"kind": "", "n": 0, "text": raw, "run": ""}
	}
	switch {
	case m[1] != "":
		n, _ := atoiASCII(m[1])
		return map[string]any{"kind": "fix", "n": n, "text": "", "run": ""}
	case m[3] != "":
		return map[string]any{"kind": "run", "n": 0, "text": "", "run": m[3]}
	case strings.HasPrefix(text, "rollback"):
		return map[string]any{"kind": "rollback", "n": 0, "text": asciiTrim(m[2]), "run": ""}
	}
	return map[string]any{"kind": "stop", "n": 0, "text": "", "run": ""}
}

func subst(value string, env map[string]string) string {
	return reLoopVar.ReplaceAllStringFunc(value, func(s string) string {
		if v, ok := env[reLoopVar.FindStringSubmatch(s)[1]]; ok {
			return v
		}
		return s
	})
}

type unrolled struct {
	steps    []Step
	noreturn [][2]string
	base     map[string][]string
	suffix   map[string]string
	errs     []string
}

func unroll(nodes []*node, suffix string, env map[string]string, branch []any, group string, loop string, out *unrolled) {
	for _, n := range nodes {
		switch n.t {
		case "noreturn":
			out.noreturn = append(out.noreturn, [2]string{n.id, suffix})
			continue
		case "for":
			for _, item := range n.items {
				e := map[string]string{}
				for k, v := range env {
					e[k] = v
				}
				e[n.v] = subst(item, env)
				grp := group
				if grp == "" && n.confirm {
					grp = fmt.Sprintf("for:%d", n.line)
				}
				unroll(n.body, suffix+"["+subst(item, env)+"]", e, branch, grp, loop, out)
			}
			continue
		}
		sid := n.id + suffix
		out.base[n.id] = append(out.base[n.id], sid)
		out.suffix[sid] = suffix
		var br any
		if branch != nil {
			br = branch
		}
		common := Step{"num": sid, "who": subst(n.f["who"], env), "_after": subst(n.f["after"], env), "within": subst(n.f["within"], env),
			"branch": br, "line": n.line, "group": group}
		if loop != "" {
			common["loop"] = loop
		}
		if say := subst(n.f["say"], env); say != "" { // the line for the person: only when the step has one
			common["say"] = say
		}
		if note, ok := n.f["note"]; ok { // explanation of a flexible playbook: no value substitution
			common["note"] = note
		}
		if len(n.variants) > 0 {
			vs := map[string]any{}
			for nm, v := range n.variants {
				vs[nm] = map[string]any{"do": subst(v["do"], env), "ensure": subst(v["ensure"], env)}
			}
			common["variants"] = vs
			common["_variants_order"] = append([]string(nil), n.variantOrder...)
		}
		if w, ok := n.f["when"]; ok { // the condition on the values of a case; evaluated when the case is expanded
			common["when"] = subst(w, env)
		}
		for _, key := range []string{"not-before", "not-after"} { // the window of a step: only when the step has one
			if v := subst(n.f[key], env); n.f[key] != "" {
				common[strings.ReplaceAll(key, "-", "_")] = v
			}
		}
		merge := func(extra Step) Step {
			s := Step{}
			for k, v := range common {
				s[k] = v
			}
			for k, v := range extra {
				s[k] = v
			}
			return s
		}
		if n.t == "if" {
			cond := subst(n.cond, env)
			out.steps = append(out.steps, merge(Step{"what": "if " + sid + ": " + cond, "done": cond, "kind": "if",
				"if_not": map[string]any{"kind": "stop", "n": 0, "text": "", "run": ""}, "confirm": "", "require": "", "do": "", "group": ""}))
			unroll(n.then, suffix, env, []any{sid, "then"}, group, loop, out)
			unroll(n.other, suffix, env, []any{sid, "otherwise"}, group, loop, out)
			continue
		}
		if n.t == "while" || n.t == "do" {
			maxText, hasMax := n.f["max"]
			maxN, badMax := 1, false
			if hasMax {
				if reDigits.MatchString(maxText) {
					if v, err := atoiASCII(maxText); err == nil && v >= 1 {
						maxN = v
					} else {
						badMax = true
					}
				} else {
					badMax = true
				}
				if badMax {
					out.errs = append(out.errs, fmt.Sprintf("line %d: %s %s: max %s is no number of passes — a %s takes max: <N> (a whole number, 1 or more)",
						n.line, n.t, sid, pyRepr(maxText), n.t))
					maxN = 1
				}
			} else {
				out.errs = append(out.errs, fmt.Sprintf("line %d: %s %s: a %s takes max: <N> (a whole number, 1 or more)", n.line, n.t, sid, n.t))
			}
			ifNot := map[string]any{"kind": "", "n": 0, "text": "", "run": ""}
			if raw, has := n.f["else"]; has {
				raw = subst(raw, env)
				ifNot = elseOf(raw)
				switch anyStr(ifNot["kind"]) {
				case "fix":
					out.errs = append(out.errs, fmt.Sprintf("line %d: %s %s: else fix is not allowed — a loop ends by its condition (else rollback (…), stop or run <recovery>)", n.line, n.t, sid))
					ifNot = map[string]any{"kind": "", "n": 0, "text": "", "run": ""}
				case "":
					out.errs = append(out.errs, fmt.Sprintf("line %d: %s %s: else %s — use rollback (…), stop or run <recovery>", n.line, n.t, sid, pyRepr(raw)))
					ifNot = map[string]any{"kind": "", "n": 0, "text": "", "run": ""}
				}
			}
			cond := subst(n.cond, env)
			cfg := map[string]any{"mode": n.t, "max": maxN, "body": []any{}}
			out.steps = append(out.steps, merge(Step{"what": n.t + " " + sid + ": " + cond, "done": cond, "kind": "while",
				"if_not": ifNot, "confirm": "", "require": "", "do": "", "group": "", "loop": cfg}))
			start := len(out.steps)
			unroll(n.body, suffix, env, branch, group, sid, out)
			body := []any{}
			for _, s := range out.steps[start:] {
				body = append(body, anyStr(s["num"]))
			}
			cfg["body"] = body
			continue
		}
		do := subst(n.f["do"], env)
		first := ""
		if do != "" {
			if ls := pySplitLines(do); len(ls) > 0 {
				first = ls[0]
			}
		}
		what := sid
		if first != "" {
			what += ": " + first
		}
		kind := "step"
		if n.t == "recovery" {
			kind = "recovery"
		}
		confirm := ""
		if n.confirm || group != "" {
			confirm = "yes"
		}
		out.steps = append(out.steps, merge(Step{"what": what, "done": subst(n.f["ensure"], env), "kind": kind,
			"if_not": elseOf(subst(n.f["else"], env)), "confirm": confirm, "require": subst(n.f["require"], env), "do": do}))
		if _, ok := n.f["else"]; n.t == "step" && !ok {
			out.errs = append(out.errs, fmt.Sprintf("step %s: no else (fix <N> | rollback (…) | stop | run <recovery>)", sid))
		}
		if _, ok := n.f["ensure"]; n.t == "step" && !ok && len(n.variants) == 0 {
			out.errs = append(out.errs, fmt.Sprintf("step %s: no ensure", sid))
		}
	}
}

func resolveAfter(out *unrolled) {
	for _, s := range out.steps {
		raw, _ := s["_after"].(string)
		delete(s, "_after")
		sfx := out.suffix[s["num"].(string)]
		after := []any{}
		for _, r := range strings.Split(raw, ",") {
			if r = asciiTrim(r); r == "" {
				continue
			}
			if _, ok := out.suffix[r+sfx]; ok && sfx != "" {
				after = append(after, r+sfx)
			} else if ids, ok := out.base[r]; ok {
				for _, id := range ids {
					after = append(after, id)
				}
			} else {
				after = append(after, r)
			}
		}
		if br, ok := s["branch"].([]any); ok && len(br) > 0 {
			found := false
			for _, a := range after {
				found = found || a == br[0]
			}
			if !found {
				after = append(after, br[0])
			}
		}
		s["after"] = after
	}
}

func parseBlockSteps(text string) ([]Step, []string, []string) {
	lines, errs := blockLines(text)
	p := &blockParser{L: lines}
	first := 0
	if len(lines) > 0 {
		first = lines[0].indent
	}
	nodes := p.body(first, false)
	if p.i < len(p.L) { // a line less indented than the first statement: what follows would be dropped without a word
		p.err(p.L[p.i].no, "less indented than the first statement: "+p.L[p.i].text)
	}
	errs = append(errs, p.errs...)
	out := &unrolled{base: map[string][]string{}, suffix: map[string]string{}}
	unroll(nodes, "", map[string]string{}, nil, "", "", out)
	resolveAfter(out)
	var noreturn []string
	for _, nr := range out.noreturn {
		if _, ok := out.suffix[nr[0]+nr[1]]; nr[1] != "" && ok {
			noreturn = append(noreturn, nr[0]+nr[1])
		} else if ids, ok := out.base[nr[0]]; ok {
			noreturn = append(noreturn, ids...)
		} else {
			noreturn = append(noreturn, nr[0])
		}
	}
	count := map[string]int{}
	for _, s := range out.steps {
		count[s["num"].(string)]++
	}
	var dups []string
	for id, c := range count {
		if c > 1 {
			dups = append(dups, id)
		}
	}
	sort.Strings(dups)
	for _, id := range dups {
		errs = append(errs, id+": the id repeats")
	}
	errs = append(errs, out.errs...)
	if len(out.steps) == 0 {
		errs = append(errs, "the ```playbook block has no steps")
	}
	if len(errs) > 0 {
		return nil, nil, errs
	}
	return out.steps, noreturn, nil
}

func proposalProblems(text string) []string {
	lines := pySplitLines(text)
	start := -1
	for i, l := range lines {
		if reProposal.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return []string{"no '## Proposal' section (Why, What changes, What does not change, Risks, Rollback)"}
	}
	var body []string
	for _, l := range lines[start+1:] {
		if reH2.MatchString(l) || reFence.MatchString(l) {
			break
		}
		body = append(body, l)
	}
	sec := strings.Join(body, "\n")
	out := []string{}
	for _, label := range proposal {
		if !regexp.MustCompile(`\*\*` + regexp.QuoteMeta(label) + `[.:]?\*\*[.:]?\s*\S`).MatchString(sec) {
			out = append(out, "proposal: no "+label)
		}
	}
	return out
}
