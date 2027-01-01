package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Mode: draft (design.md D12–D17, docs/decisions.md D101). A draft block playbook agrees a frame; its steps exist for a run
// only as immutable revision records of the journal, checked against the frame on every revision (the Python tool's
// plan_draft.py carries the same rules and messages).

var (
	reDraftLoneInt    = regexp.MustCompile(`^[0-9]+$`)
	reDraftURL        = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://\S+$`)
	reDraftAuthor     = regexp.MustCompile(`^Author:(.*)$`)
	reDraftPerformers = regexp.MustCompile(`^Performers:(.*)$`)
	reDraftOrder      = regexp.MustCompile(`^Order:(.*)$`)
	reDraftOnce       = regexp.MustCompile(`^Once:(.*)$`)
	reDraftRequire    = regexp.MustCompile(`^Require:(.*)$`)
	reDraftMust       = regexp.MustCompile(`^Must:(.*)$`)
	reDraftAttempts   = regexp.MustCompile(`^Attempts:(.*)$`)
	reDraftAllow      = regexp.MustCompile(`^Allow[ \t]+([^ \t\n\v\f\r]+):(.*)$`)
	reDraftNameToken  = regexp.MustCompile(`^\S+$`)
	reDraftAllowName  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	reDraftProgram    = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
	reDraftBacktick   = regexp.MustCompile("`([^`]+)`")
	reDraftCheckable  = regexp.MustCompile("[0-9]|https?://|`[^`]+`")
	reDraftDigits     = regexp.MustCompile(`^[0-9]+$`)
	reDraftNotRun     = regexp.MustCompile(`(?i)\bnot run\b`)
)

// DraftFrame is the frame of a `Mode: draft` playbook: the headers present in the concept, as parsed.
type DraftFrame struct {
	Author       string
	AuthorSet    bool
	Performers   []string
	PerformerSet bool
	Allow        map[string][]string
	AllowOrder   []string
	Order        []string
	OrderSet     bool
	Once         []string
	OnceSet      bool
	Require      []string
	RequireSet   bool
	Must         []string
	MustSet      bool
	Attempts     any // int or string
	AttemptsSet  bool
}

func anySlice(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// Canon is the frame as the parsed vectors hold it: only the headers that are present.
func (f *DraftFrame) Canon() map[string]any {
	out := map[string]any{}
	if f == nil {
		return out
	}
	if f.AuthorSet {
		out["author"] = f.Author
	}
	if f.PerformerSet {
		out["performers"] = anySlice(f.Performers)
	}
	if len(f.Allow) > 0 {
		am := map[string]any{}
		for k, w := range f.Allow {
			am[k] = anySlice(w)
		}
		out["allow"] = am
	}
	if f.OrderSet {
		out["order"] = anySlice(f.Order)
	}
	if f.OnceSet {
		out["once"] = anySlice(f.Once)
	}
	if f.RequireSet {
		out["require"] = anySlice(f.Require)
	}
	if f.MustSet || len(f.Must) > 0 {
		out["must"] = anySlice(f.Must)
	}
	if f.AttemptsSet {
		out["attempts"] = f.Attempts
	}
	return out
}

// draftFrameParse reads the frame headers of a plan text: the frame, parse errors, and the first frame header label (for the
// refusal of a frame header outside a draft). It mirrors plan_draft.parse_frame.
func draftFrameParse(lines []string) (*DraftFrame, []string, string) {
	f := &DraftFrame{Allow: map[string][]string{}}
	var errs []string
	first := ""
	counts := map[string]int{}
	for _, raw := range lines {
		l := asciiTrimRightLine(raw)
		name, value := "", ""
		var m []string
		if m = reDraftAuthor.FindStringSubmatch(l); m != nil {
			name, value = "Author", asciiTrim(m[1])
		} else if m = reDraftPerformers.FindStringSubmatch(l); m != nil {
			name, value = "Performers", asciiTrim(m[1])
		} else if m = reDraftOrder.FindStringSubmatch(l); m != nil {
			name, value = "Order", asciiTrim(m[1])
		} else if m = reDraftOnce.FindStringSubmatch(l); m != nil {
			name, value = "Once", asciiTrim(m[1])
		} else if m = reDraftRequire.FindStringSubmatch(l); m != nil {
			name, value = "Require", asciiTrim(m[1])
		} else if m = reDraftMust.FindStringSubmatch(l); m != nil {
			name, value = "Must", asciiTrim(m[1])
		} else if m = reDraftAttempts.FindStringSubmatch(l); m != nil {
			name, value = "Attempts", asciiTrim(m[1])
		} else if m = reDraftAllow.FindStringSubmatch(l); m != nil {
			aname, rawpat := m[1], asciiTrim(m[2])
			if _, dup := f.Allow[aname]; dup {
				errs = append(errs, "Allow "+aname+": the name is given twice")
			} else {
				f.AllowOrder = append(f.AllowOrder, aname)
			}
			var words []string
			if rawpat != "" {
				words = strings.Split(rawpat, " ")
			}
			bad := false
			var good []string
			for _, w := range words {
				if !reDraftProgram.MatchString(w) && w != "*" {
					bad = true
				} else {
					good = append(good, w)
				}
			}
			if bad {
				errs = append(errs, fmt.Sprintf("Allow %s: a pattern is words separated by single spaces: %s", aname, pyRepr(rawpat)))
				words = good
			}
			f.Allow[aname] = words
			if first == "" {
				first = "Allow"
			}
			continue
		}
		if name == "" {
			continue
		}
		if first == "" {
			first = name
		}
		if name == "Must" {
			f.Must = append(f.Must, value)
			f.MustSet = true
			continue
		}
		if name == "Require" {
			f.Require = append(f.Require, value)
			f.RequireSet = true
			continue
		}
		counts[name]++
		if counts[name] > 1 {
			errs = append(errs, name+": given twice")
			continue
		}
		switch name {
		case "Author":
			f.Author, f.AuthorSet = value, true
		case "Performers":
			f.PerformerSet = true
			if value != "" {
				for _, x := range strings.Split(value, ",") {
					f.Performers = append(f.Performers, asciiTrim(x))
				}
			}
		case "Order", "Once":
			var out []string
			if value != "" {
				for _, x := range strings.Split(value, ",") {
					if x = asciiTrim(x); x != "" {
						out = append(out, x)
					}
				}
			}
			if name == "Order" {
				f.Order, f.OrderSet = out, true
			} else {
				f.Once, f.OnceSet = out, true
			}
		case "Attempts":
			f.AttemptsSet = true
			if value != "" && reDraftDigits.MatchString(value) {
				if n, err := atoiASCII(value); err == nil {
					f.Attempts = n
				} else {
					f.Attempts = value
				}
			} else {
				f.Attempts = value
			}
		}
	}
	return f, errs, first
}

func asciiTrimRightLine(s string) string {
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	return s
}

// draftCheckable is plan_format.checkable: a number, a link, a backticked command or a state word (no configured words here).
func draftCheckable(s string) bool { return reDraftCheckable.MatchString(s) }

// draftFrameProblems mirrors plan_draft.check_frame and returns the first problem.
func draftFrameProblems(plan *Plan) string {
	if plan == nil || plan.Mode != "draft" {
		return ""
	}
	f := plan.Frame
	if f == nil {
		f = &DraftFrame{}
	}
	if !f.AuthorSet || strings.TrimSpace(f.Author) == "" {
		return "draft frame: no Author: — the role or person who writes the step revisions"
	}
	if !reDraftNameToken.MatchString(f.Author) || strings.Contains(f.Author, ",") {
		return fmt.Sprintf("Author: %s is not one name", pyRepr(f.Author))
	}
	if !f.PerformerSet || len(f.Performers) == 0 {
		return "draft frame: no Performers: — who may execute the steps"
	}
	seen := map[string]bool{}
	for _, x := range f.Performers {
		if !reDraftNameToken.MatchString(x) || strings.Contains(x, ",") {
			return "Performers: one name per element, separated by commas: " + strings.Join(f.Performers, ", ")
		}
		if seen[x] {
			return "Performers: " + x + " given twice"
		}
		seen[x] = true
	}
	if len(f.Allow) == 0 {
		return "draft frame: no Allow: — one or more named operations"
	}
	allowNames := make([]string, 0, len(f.Allow))
	for name := range f.Allow {
		allowNames = append(allowNames, name)
	}
	sort.Strings(allowNames)
	for _, name := range allowNames {
		if !reDraftAllowName.MatchString(name) {
			return "Allow " + name + ": the name must be a-z, 0-9 and -, starting with a letter"
		}
		ws := f.Allow[name]
		if len(ws) == 0 {
			return "Allow " + name + ": the pattern is empty — write the operation words"
		}
		for i, w := range ws {
			if strings.Contains(w, "*") && w != "*" {
				return fmt.Sprintf("Allow %s: word %d %s — a * is a word of its own, not part of a word", name, i+1, pyRepr(w))
			}
			if w != "*" {
				continue
			}
			if i < 3 {
				what := []string{"program", "target", "subcommand"}[i]
				return fmt.Sprintf("Allow %s: word %d is literal (%s) — a * is only at word 4 or later, not at an option's value", name, i+1, what)
			}
			if strings.HasPrefix(ws[i-1], "-") {
				return fmt.Sprintf("Allow %s: word %d is the value of option %s — literal, not a *", name, i+1, ws[i-1])
			}
		}
	}
	checkList := func(head string, names []string, set bool) string {
		if !set {
			return ""
		}
		if len(names) == 0 {
			return head + ": names at least one Allow name"
		}
		seen := map[string]bool{}
		for _, x := range names {
			if seen[x] {
				return head + ": " + x + " given twice"
			}
			seen[x] = true
			if _, ok := f.Allow[x]; !ok {
				return head + ": " + x + " is not an Allow name of the frame"
			}
		}
		return ""
	}
	if p := checkList("Order", f.Order, f.OrderSet); p != "" {
		return p
	}
	if p := checkList("Once", f.Once, f.OnceSet); p != "" {
		return p
	}
	for _, req := range f.Require {
		if strings.TrimSpace(req) == "" {
			return "Require: is empty — give the condition or leave the line out"
		}
		for _, r := range req {
			if (r < 0x20 && r != '\t' && r != '\n') || r == 0x7f {
				return "Require: holds a control character — plain text only"
			}
		}
	}
	if !f.MustSet || len(f.Must) == 0 {
		return "draft frame: no Must: — one or more acceptance criteria"
	}
	for _, m := range f.Must {
		if !draftCheckable(m) {
			return fmt.Sprintf("Must: %s cannot be checked — give a number, a link, a command or a state", pyRepr(m))
		}
	}
	if !f.AttemptsSet {
		return "draft frame: no Attempts: — a whole number 1 to 99"
	}
	switch att := f.Attempts.(type) {
	case int:
		if att < 1 || att > 99 {
			return fmt.Sprintf("Attempts: %d — use a whole number 1 to 99", att)
		}
	default:
		return fmt.Sprintf("Attempts: %v — use a whole number 1 to 99", f.Attempts)
	}
	perfs := map[string]bool{}
	for _, x := range f.Performers {
		perfs[x] = true
	}
	for _, s := range plan.Steps {
		for _, w := range performerNames(asString(s["who"])) {
			if w != "" && !perfs[w] {
				return fmt.Sprintf("step %s: who %s is not one of the frame's Performers", StepNum(s), w)
			}
		}
	}
	return ""
}

// draftOpsOfText is plan_draft.ops_of_text: every backticked span except a lone URL or a lone integer is an operation,
// its whitespace-collapsed words the command (everything else fails closed against the Allow patterns).
func draftOpsOfText(t string) []string {
	var out []string
	for _, m := range reDraftBacktick.FindAllStringSubmatch(t, -1) {
		inner := asciiTrim(m[1])
		if inner == "" || reDraftLoneInt.MatchString(inner) || reDraftURL.MatchString(inner) {
			continue
		}
		words := strings.Fields(inner)
		if len(words) == 0 {
			continue
		}
		out = append(out, strings.Join(words, " "))
	}
	return out
}

// draftOps is plan_draft.operations: the backticked commands of do, require, ensure and else text.
func draftOps(step Step) []string {
	var texts []string
	for _, k := range []string{"do", "require", "done"} {
		texts = append(texts, asString(step[k]))
	}
	if ifn, ok := step["if_not"].(map[string]any); ok {
		for _, k := range []string{"text", "do", "require", "ensure"} {
			texts = append(texts, asString(ifn[k]))
		}
	}
	var out []string
	for _, t := range texts {
		out = append(out, draftOpsOfText(t)...)
	}
	return out
}

func draftValuesSet(values map[string]string) map[string]bool {
	out := map[string]bool{}
	for _, v := range values {
		out[v] = true
	}
	return out
}

// draftMatchAllow is plan_draft.match_allow: sorted names of Allow patterns the words match.
func draftMatchAllow(f *DraftFrame, opWords []string, values map[string]bool) []string {
	if f == nil {
		return nil
	}
	var hits []string
	for name, pwords := range f.Allow {
		if len(pwords) != len(opWords) {
			continue
		}
		lits := map[string]bool{}
		for _, w := range pwords {
			if w != "*" {
				lits[w] = true
			}
		}
		ok := true
		for i, pw := range pwords {
			cw := opWords[i]
			if pw == "*" {
				if !values[cw] && !lits[cw] {
					ok = false
					break
				}
			} else if pw != cw {
				ok = false
				break
			}
		}
		if ok {
			hits = append(hits, name)
		}
	}
	sort.Strings(hits)
	return hits
}

// draftOrderProblem is the Order bound of one operation against the live done steps' current `do` operations (D14, D102).
func draftOrderProblem(f *DraftFrame, op, name string, dvals map[string]bool, doneSteps []Step) string {
	if f == nil {
		return ""
	}
	order := f.Order
	idx := -1
	for i, o := range order {
		if o == name {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return ""
	}
	var doneOps [][]string
	for _, d := range doneSteps {
		doneOps = append(doneOps, draftOpsOfText(asString(d["do"])))
	}
	for _, earlier := range order[:idx] {
		proved := false
		for _, dops := range doneOps {
			for _, dop := range dops {
				for _, h := range draftMatchAllow(f, strings.Split(dop, " "), dvals) {
					if h == earlier {
						proved = true
					}
				}
			}
		}
		if !proved {
			return fmt.Sprintf("the operation «%s» comes after Allow %s in the frame's Order: %s — no completed step has proved %s done",
				op, name, strings.Join(order, ", "), earlier)
		}
	}
	return ""
}

// draftOnceRevisionProblem refuses a revision whose operations match two distinct Once names (D14, D102).
func draftOnceRevisionProblem(f *DraftFrame, step Step, dvals map[string]bool) string {
	if f == nil || len(f.Once) == 0 {
		return ""
	}
	once := map[string]bool{}
	for _, x := range f.Once {
		once[x] = true
	}
	hit := map[string]bool{}
	for _, op := range draftOps(step) {
		for _, h := range draftMatchAllow(f, strings.Split(op, " "), dvals) {
			if once[h] {
				hit[h] = true
			}
		}
	}
	if len(hit) < 2 {
		return ""
	}
	names := make([]string, 0, len(hit))
	for h := range hit {
		names = append(names, h)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = "Allow " + n
	}
	return fmt.Sprintf("the revision uses more than one one-time operation: %s — a revision uses at most one one-time operation", strings.Join(parts, ", "))
}

// draftRevisionProblems mirrors plan_draft.revision_problems: who within Performers, no variants, checkable ensure, every
// operation matching exactly one Allow pattern, Order from done steps' current do operations, one one-time operation per
// revision, Attempts.
func draftRevisionProblems(plan *Plan, step Step, values map[string]string, doneSteps []Step, starts int, checkAttempts bool) []string {
	var out []string
	f := plan.Frame
	if f == nil {
		f = &DraftFrame{}
	}
	num := StepNum(step)
	perfs := map[string]bool{}
	for _, x := range f.Performers {
		perfs[x] = true
	}
	who := asString(step["who"])
	if who == "" {
		out = append(out, "step "+num+": no who — a draft step names one of the frame's Performers")
	}
	perfsList := append([]string(nil), f.Performers...)
	sort.Strings(perfsList)
	for _, x := range performerNames(who) {
		if x != "" && !perfs[x] {
			out = append(out, fmt.Sprintf("step %s: who %s is not one of the frame's Performers: %s", num, x, strings.Join(perfsList, ", ")))
		}
	}
	if raw, exists := step["variants"]; exists && raw != nil {
		vs, ok := raw.(map[string]any)
		if !ok || len(vs) > 0 {
			out = append(out, "step "+num+": variant is not allowed in a draft playbook — write one step per variant")
		}
	}
	kind := asString(step["kind"])
	if kind == "" {
		kind = "step"
	}
	if kind != "step" {
		out = append(out, fmt.Sprintf("step %s: a draft revision is a step — kind %s is not allowed", num, pyRepr(kind)))
	} else if !draftCheckable(asString(step["done"])) {
		out = append(out, "step "+num+": 'ensure' cannot be checked — give a number, a link, a command or a state")
	}
	dvals := draftValuesSet(values)
	for _, op := range draftOps(step) {
		ow := strings.Split(op, " ")
		hits := draftMatchAllow(f, ow, dvals)
		if len(hits) == 0 {
			out = append(out, fmt.Sprintf("the operation «%s» is not an allowed operation of the frame", op))
			continue
		}
		if len(hits) > 1 {
			out = append(out, fmt.Sprintf("the operation «%s» is ambiguous: it matches Allow %s and Allow %s", op, hits[0], hits[1]))
			continue
		}
		if prob := draftOrderProblem(f, op, hits[0], dvals, doneSteps); prob != "" {
			out = append(out, prob)
		}
	}
	if prob := draftOnceRevisionProblem(f, step, dvals); prob != "" {
		out = append(out, prob)
	}
	if checkAttempts {
		if att, ok := f.Attempts.(int); ok && starts >= att {
			out = append(out, fmt.Sprintf("the draft has used all %d attempts (Attempts: %d) — a person agrees a new frame", att, att))
		}
	}
	return out
}

// The state of a one-time operation of a draft run, read from the journal's permit records and the step's outcome
// records (D14, D102).
const (
	draftPermitFree = iota
	draftPermitOpen
	draftPermitUnknown
	draftPermitDone
)

// draftPermitState is the state of op in the run's journal. The permit binds to op, step and revision; the step's latest
// outcome record after the permit settles it: any done closes it for good, a latest fail or wait whose reason says "not run"
// shows the operation did not take place (free again), any other latest outcome leaves the outcome unknown (blocked). With
// no outcome yet the permit stands open (blocked).
func draftPermitState(evs []RunEvent, op string) (int, RunEvent) {
	idx := -1
	for i, e := range evs {
		if e.Ev == "permit" && e.Op == op {
			idx = i
		}
	}
	if idx < 0 {
		return draftPermitFree, RunEvent{}
	}
	p := evs[idx]
	var last *RunEvent
	for i := idx + 1; i < len(evs); i++ {
		e := evs[i]
		if e.Step != p.Step {
			continue
		}
		if e.Ev == "done" {
			return draftPermitDone, p
		}
		if isIn(e.Ev, "fail", "wait", "stop", "skip", "rolled-back") {
			last = &evs[i]
		}
	}
	if last == nil {
		return draftPermitOpen, p
	}
	if isIn(last.Ev, "fail", "wait") && draftNotRunEvidence(*last) {
		return draftPermitFree, p
	}
	return draftPermitUnknown, p
}

// draftNotRunEvidence says a fail or wait outcome states that the command did not run (the evidence in its reason/proof).
// The phrase is bounded: "not running" and "not runnable" do not settle a permit.
func draftNotRunEvidence(e RunEvent) bool {
	return reDraftNotRun.MatchString(e.Why + " " + e.Proof)
}

// draftPermitWhy is the refusal of a one-time operation whose permit stands (D14, D102).
func draftPermitWhy(op string, state int, holder RunEvent) string {
	when := time.Unix(int64(holder.TS), 0).UTC().Format("2006-01-02 15:04 UTC")
	if state == draftPermitDone {
		return fmt.Sprintf("the operation «%s» is one-time: it is done (its permit was given to %s at %s)", op, holder.By, when)
	}
	return fmt.Sprintf("the operation «%s» is one-time: its permit was given to %s at %s", op, holder.By, when)
}

// draftDoneSteps are the steps of a draft fold whose current revision is done, in id order.
func draftDoneSteps(revs map[string]draftRev, f Fold) []Step {
	keys := make([]string, 0, len(revs))
	for k := range revs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []Step
	for _, k := range keys {
		if f.Marks[k] == "done" {
			out = append(out, revs[k].Text)
		}
	}
	return out
}

// ── revisions ─────────────────────────────────────────────────────────────────────────────────────────────────────────

type draftRev struct {
	Rev  int
	Text Step
	Fp   string
}

// normalizeAny turns JSON numbers into ints (the parsed plan of Python has ints); maps and lists are walked.
func normalizeAny(v any) any {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && !math.IsInf(x, 0) && x >= -9e15 && x <= 9e15 {
			return int(x)
		}
		return x
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = normalizeAny(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalizeAny(e)
		}
		return out
	default:
		return v
	}
}

func normalizeStepMap(m map[string]any) Step {
	out := Step{}
	for k, v := range m {
		out[k] = normalizeAny(v)
	}
	return out
}

func stepFromRaw(raw json.RawMessage) (map[string]any, bool) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// draftRevisions is plan_store.draft_revisions: the latest revision of every step from the journal's revision records.
func draftRevisions(evs []RunEvent) map[string]draftRev {
	out := map[string]draftRev{}
	for _, e := range evs {
		if e.Ev != "revision" || e.Rev < 1 || len(e.Text) == 0 {
			continue
		}
		m, ok := stepFromRaw(e.Text)
		if !ok {
			continue
		}
		st := normalizeStepMap(m)
		st["num"] = e.Step
		fp := e.Fp
		if fp == "" {
			fp = Fingerprint(st, "draft")
		}
		if prev, ok := out[e.Step]; ok && prev.Rev > e.Rev {
			continue
		}
		out[e.Step] = draftRev{Rev: e.Rev, Text: st, Fp: fp}
	}
	return out
}

func draftStepsOf(revs map[string]draftRev) []Step {
	keys := make([]string, 0, len(revs))
	for k := range revs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Step, 0, len(keys))
	for _, k := range keys {
		t := Step{}
		for kk, v := range revs[k].Text {
			t[kk] = v
		}
		t["num"] = k
		out = append(out, t)
	}
	return out
}

// draftFilterRecs is plan_store.draft_filter: revision records are dropped; a mark counts only under its step's current
// revision and after the last revision change that drops its step (its own new revision or an ancestor's through after).
func draftFilterRecs(recs []RunEvent) []RunEvent {
	type fin struct {
		rev int
		fp  string
	}
	finals := map[string]fin{}
	live := map[string]Step{}
	cuts := map[string]int{}
	for i, r := range recs {
		if r.Ev != "revision" || len(r.Text) == 0 || r.Rev < 1 {
			continue
		}
		m, ok := stepFromRaw(r.Text)
		if !ok {
			continue
		}
		st := normalizeStepMap(m)
		st["num"] = r.Step
		live[r.Step] = st
		fp := r.Fp
		if fp == "" {
			fp = Fingerprint(st, "draft")
		}
		finals[r.Step] = fin{r.Rev, fp}
		changed := map[string]bool{r.Step: true}
		frontier := []string{r.Step}
		for len(frontier) > 0 {
			x := frontier[len(frontier)-1]
			frontier = frontier[:len(frontier)-1]
			for sid, ts := range live {
				if changed[sid] {
					continue
				}
				if after, ok := ts["after"].([]any); ok {
					for _, a := range after {
						if anyStr(a) == x {
							changed[sid] = true
							frontier = append(frontier, sid)
							break
						}
					}
				}
			}
		}
		for d := range changed {
			if c, ok := cuts[d]; !ok || i > c {
				cuts[d] = i
			}
		}
	}
	out := make([]RunEvent, 0, len(recs))
	for i, r := range recs {
		if r.Ev == "revision" {
			continue
		}
		if isIn(r.Ev, markEvs...) {
			f, ok := finals[r.Step]
			if !ok {
				continue
			}
			if c, has := cuts[r.Step]; has && i <= c {
				continue
			}
			if r.Rev != f.rev || r.Fp != f.fp {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// draftCanonJSON is the step's canonical text without its line number: what "the text differs" compares.
func draftCanonJSON(step Step) string {
	own := Step{}
	for k, v := range step {
		if k == "line" {
			continue
		}
		own[k] = v
	}
	return pyJSON(own)
}

// draftStartCount counts start records (all steps, all digests: D14 Attempts is the object's).
func draftStartCount(evs []RunEvent, step string) int {
	n := 0
	for _, e := range evs {
		if e.Ev == "start" && (step == "" || e.Step == step) {
			n++
		}
	}
	return n
}

// draftAuthorOK says whether the account uid is the frame's Author: its account or (for a person) the owner of the bot of
// that name.
func (p *Plugin) draftAuthorOK(uid, owner string, f *DraftFrame) bool {
	if f == nil || f.Author == "" {
		return false
	}
	perfs, why := p.performersOf(p.authorityBookOf(owner), f.Author)
	if why != nil {
		return false
	}
	senderIsBot := p.botOwner(uid) != ""
	for _, pf := range perfs {
		if pf.id != "" && pf.id == uid {
			return true
		}
		if pf.bot && pf.owner == uid && !senderIsBot {
			return true
		}
	}
	return false
}

// draftActorOK says whether uid is a session of the frame's Author: or of one of its Performers: (D16, D102): the
// account of that name, or (for a person) the owner of the bot of that name.
func (p *Plugin) draftActorOK(uid, owner string, f *DraftFrame) bool {
	if f == nil {
		return false
	}
	if p.draftAuthorOK(uid, owner, f) {
		return true
	}
	book := p.authorityBookOf(owner)
	senderIsBot := p.botOwner(uid) != ""
	for _, name := range f.Performers {
		perfs, why := p.performersOf(book, name)
		if why != nil {
			continue
		}
		for _, pf := range perfs {
			if pf.id != "" && pf.id == uid {
				return true
			}
			if pf.bot && pf.owner == uid && !senderIsBot {
				return true
			}
		}
	}
	return false
}

// draftValues gives the declared values of a draft run: the version's values file overridden by the run's own values.
func (p *Plugin) draftValues(run Run) map[string]string {
	out := map[string]string{}
	v, err := p.store.Version(run.Playbook, run.Version)
	if err == nil {
		if vi, verr := p.verInfo(v); verr == nil {
			for k, x := range vi.firstValues {
				out[k] = x
			}
		}
	}
	for k, x := range run.Values {
		out[k] = x
	}
	return out
}

// draftValuesOf is draftValues over the version's first values already read (vi) and the run's own values (D102): the
// judgement of a mandate uses it inside the run's lock, where the store cannot be read.
func draftValuesOf(vi *verInfo, run Run) map[string]bool {
	vals := map[string]string{}
	if vi != nil {
		for k, x := range vi.firstValues {
			vals[k] = x
		}
	}
	for k, x := range run.Values {
		vals[k] = x
	}
	return draftValuesSet(vals)
}

// draftAgreedOf is runReader.agreedFor over agreements, standings and grants already read (D102): the reserve inside the
// run's lock needs the same digest for a draft run without touching the store.
func draftAgreedOf(ags []Agreement, rp *readPlan, run Run, st []Standing, gs []Grant, now int64) string {
	if run.Authority == AuthorityPlugin && run.Reagreed != "" && run.Reagreed == rp.digest {
		return rp.digest
	}
	agreed := ""
	for _, a := range ags {
		if rp.digest != "" && a.Digest == rp.digest && a.EndedAt == 0 {
			agreed = a.Digest
			break
		}
	}
	if agreed == "" {
		for _, a := range ags {
			if rp.digest != "" && a.Digest == rp.digest {
				agreed = a.Digest
				break
			}
		}
	}
	if agreed == "" {
		for _, a := range ags {
			if a.Version == run.Version {
				agreed = a.Digest
				break
			}
		}
	}
	if rp.byStanding && run.Authority == AuthorityPlugin {
		agreed = "standing-withdrawn"
		if standingCurrent(st, rp.conceptDigest, now) != nil {
			agreed = rp.digest
		} else if run.Trigger == "autorun" && grantCurrent(gs, run.RequestedBy, run.Playbook, rp.conceptDigest, now) != nil {
			agreed = rp.digest
		}
	}
	return agreed
}

// draftFrameText is the one-line frame summary used by cards of a grant and kindred places (a short human view).
func draftFrameText(f *DraftFrame) string {
	if f == nil {
		return ""
	}
	parts := []string{}
	if f.AuthorSet {
		parts = append(parts, "author "+f.Author)
	}
	if len(f.Performers) > 0 {
		parts = append(parts, "performers "+strings.Join(f.Performers, ", "))
	}
	if len(f.Allow) > 0 {
		var names []string
		for _, n := range f.AllowOrder {
			names = append(names, n+"="+strings.Join(f.Allow[n], " "))
		}
		parts = append(parts, "allow "+strings.Join(names, "; "))
	}
	if len(f.Once) > 0 {
		parts = append(parts, "once "+strings.Join(f.Once, ", "))
	}
	if len(f.Require) > 0 {
		parts = append(parts, "require "+strings.Join(f.Require, "; "))
	}
	if len(f.Must) > 0 {
		parts = append(parts, "must "+strings.Join(f.Must, "; "))
	}
	if len(f.Order) > 0 {
		parts = append(parts, "order "+strings.Join(f.Order, ", "))
	}
	if f.AttemptsSet {
		parts = append(parts, fmt.Sprintf("attempts %v", f.Attempts))
	}
	return strings.Join(parts, "; ")
}

var (
	draftStepIDPattern = "[0-9]{4}(?:\\.[0-9]{4})*-[a-z][a-z0-9-]*(?:\\[[^\\]\\s`]*\\])?"
	draftIDCode        = regexp.MustCompile("`(" + draftStepIDPattern + ")`")
	draftIDPlace       = regexp.MustCompile("\x00([0-9]+)\x00")
	draftURLRe         = regexp.MustCompile(`https?://\S+`)
)

// draftCardSafe makes a value of the frame safe for a card line as plan_draft.card_safe / plan_cards.say/_clear/_cut does
// in the tool: one line, no command-like mark (the card's rules), a step's code name keeps its back-ticks, an option keeps
// its look with a non-breaking hyphen (U+2011), a field that starts like a command is prefixed, cut to 200 characters at a
// word and never inside a link or a pair of back-ticks.
func draftCardSafe(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	ids := []string{}
	s = draftIDCode.ReplaceAllStringFunc(s, func(m string) string {
		ids = append(ids, draftIDCode.FindStringSubmatch(m)[1])
		return "\x00" + strconv.Itoa(len(ids)-1) + "\x00"
	})
	s = strings.NewReplacer("&&", "and then", "`", "'", ";", ",", "|", "/", "$(", "$ (").Replace(s)
	s = draftFlags(s)
	if cardLeads.MatchString(s) {
		s = "Task: " + s
	}
	s = draftIDPlace.ReplaceAllStringFunc(s, func(m string) string {
		i, _ := strconv.Atoi(draftIDPlace.FindStringSubmatch(m)[1])
		if i < len(ids) {
			return "`" + ids[i] + "`"
		}
		return m
	})
	s = draftCut(s, maxCardStep)
	s = strings.ReplaceAll(s, "\u2010", "\u2011")
	fields := strings.Split(s, " ")
	for i, w := range fields {
		if n := len(w) - len(strings.TrimLeft(w, "-")); n > 0 {
			fields[i] = strings.Repeat("\u2011", n) + w[n:]
		}
	}
	return strings.Join(fields, " ")
}

// draftFlagBefore is plan_cards._FLAG's lookbehind: a hyphen after a word character, a slash, a dot or a hyphen is no flag.
func draftFlagBefore(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '/' || r == '.' || r == '-'
}

func draftFlagWord(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-'
}

func draftFlagDelim(r rune) bool {
	return unicode.IsSpace(r) || r == '`' || r == '='
}

// draftFlags is plan_cards._FLAG: a flag word (`-a`, `--why`, not `-5`, not part of a word or path) has its dashes
// replaced with U+2010.
func draftFlags(s string) string {
	rs := []rune(s)
	out := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); {
		if rs[i] == '-' && (i == 0 || !draftFlagBefore(rs[i-1])) {
			if i+1 < len(rs) && rs[i+1] == '-' {
				if i+2 < len(rs) && rs[i+2] >= 'a' && rs[i+2] <= 'z' {
					j := i + 3
					for j < len(rs) && draftFlagWord(rs[j]) {
						j++
					}
					if j > i+3 && (j == len(rs) || draftFlagDelim(rs[j])) {
						out = append(out, '\u2010', '\u2010')
						i += 2
						continue
					}
				}
			} else if i+1 < len(rs) && ((rs[i+1] >= 'a' && rs[i+1] <= 'z') || (rs[i+1] >= 'A' && rs[i+1] <= 'Z')) {
				if i+2 == len(rs) || draftFlagDelim(rs[i+2]) {
					out = append(out, '\u2010')
					i++
					continue
				}
			}
		}
		out = append(out, rs[i])
		i++
	}
	return string(out)
}

// draftCut is plan_cards._cut: a text longer than limit cut at a word, never inside a link (a half link does not open) and
// never inside a pair of back-ticks (an odd one is an unclosed code span).
func draftCut(t string, limit int) string {
	rs := []rune(t)
	if len(rs) <= limit {
		return t
	}
	end := limit - 1
	for _, loc := range draftURLRe.FindAllStringIndex(t, -1) {
		start := utf8.RuneCountInString(t[:loc[0]])
		last := start + utf8.RuneCountInString(t[loc[0]:loc[1]])
		if start < end && end < last {
			if start > 0 {
				end = start
			}
			break
		}
	}
	ticks := 0
	opening := -1
	for i := 0; i < end && i < len(rs); i++ {
		if rs[i] == '`' {
			ticks++
			opening = i
		}
	}
	if ticks%2 == 1 && opening > 0 {
		end = opening
	}
	if end > len(rs) {
		end = len(rs)
	}
	return strings.TrimRightFunc(string(rs[:end]), unicode.IsSpace) + "…"
}

// draftCardLines are the card's lines of a draft frame, in both languages (D15), packed into at most 4 lines of at most 200
// characters (the card holds seven steps with the three instruction lines); what does not fit ends with an ellipsis.
func draftCardLines(lang string, plan *Plan) []string {
	if plan == nil || plan.Mode != "draft" || plan.Frame == nil {
		return nil
	}
	f := plan.Frame
	var items []string
	items = append(items, trIn(lang, "draft.card_intro"))
	if f.AuthorSet || len(f.Performers) > 0 {
		perfs := strings.Join(f.Performers, ", ")
		if perfs == "" {
			perfs = "-"
		}
		author := f.Author
		if author == "" {
			author = "-"
		}
		items = append(items, trIn(lang, "draft.card_frame", draftCardSafe(author), draftCardSafe(perfs)))
	}
	if len(f.Allow) > 0 {
		var parts []string
		for _, n := range f.AllowOrder {
			parts = append(parts, n+": "+strings.Join(f.Allow[n], " "))
		}
		items = append(items, trIn(lang, "draft.card_allow", draftCardSafe(strings.Join(parts, "; "))))
	}
	if len(f.Once) > 0 {
		items = append(items, trIn(lang, "draft.card_once", draftCardSafe(strings.Join(f.Once, ", "))))
		items = append(items, trIn(lang, "draft.card_once_rule"))
	}
	if len(f.Require) > 0 {
		items = append(items, trIn(lang, "draft.card_require", draftCardSafe(strings.Join(f.Require, "; "))))
	}
	if len(f.Must) > 0 {
		items = append(items, trIn(lang, "draft.card_must", draftCardSafe(strings.Join(f.Must, "; "))))
	}
	if len(f.Order) > 0 {
		items = append(items, trIn(lang, "draft.card_order", draftCardSafe(strings.Join(f.Order, ", "))))
	}
	if f.AttemptsSet {
		items = append(items, trIn(lang, "draft.card_attempts", fmt.Sprintf("%v", f.Attempts)))
	}
	var lines []string
	for _, item := range items {
		last := len(lines) - 1
		if last >= 0 && utf8.RuneCountInString(lines[last])+2+utf8.RuneCountInString(item) <= 200 {
			lines[last] += "; " + item
		} else {
			lines = append(lines, item)
		}
	}
	if len(lines) > 4 {
		rest := strings.Join(lines[4:], "; ")
		lines = lines[:4]
		last := lines[3]
		room := 199 - utf8.RuneCountInString(last) - 2
		if room < 0 {
			room = 0
		}
		rr := []rune(rest)
		if len(rr) > room {
			rr = rr[:room]
		}
		lines[3] = strings.TrimRight(last+"; "+string(rr), " ") + "…"
	}
	for i, l := range lines {
		rr := []rune(l)
		if len(rr) > 200 {
			rr = rr[:199]
			lines[i] = strings.TrimRight(string(rr), " ") + "…"
		}
	}
	return lines
}

// hasControlText says a text holds a control character other than tab/line feed (as badEvent does for short fields).
func hasControlText(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return true
		}
	}
	return false
}

// draftTextProblem validates a step text a client sends: a map of the parsed step shape, strings without control
// characters, numbers, booleans and lists; no value is dropped silently.
func draftTextProblem(v any, depth int) string {
	if depth > 8 {
		return "the step text is nested too deeply"
	}
	switch x := v.(type) {
	case nil, bool, int, float64:
		return ""
	case string:
		if hasControl(x) {
			return "the step text holds a control character"
		}
		if len(x) > maxRunLong {
			return "a field of the step text is too long"
		}
		return ""
	case map[string]any:
		if depth == 0 {
			if p := draftStepShapeProblem(x); p != "" {
				return p
			}
		}
		for k, e := range x {
			if k == "" || len(k) > maxRunField || hasControl(k) {
				return "the step text holds a bad field name"
			}
			if p := draftTextProblem(e, depth+1); p != "" {
				return p
			}
		}
		return ""
	case []any:
		for _, e := range x {
			if p := draftTextProblem(e, depth+1); p != "" {
				return p
			}
		}
		return ""
	default:
		return "the step text holds a value that is not text, a number or a list"
	}
}

// draftStepShapeProblem checks the shapes of the known step fields a client sends: the parsers' shape, never a list where
// text belongs and never text where a list belongs (a malformed field is refused, not dropped silently).
func draftStepShapeProblem(m map[string]any) string {
	for _, k := range []string{"num", "who", "do", "ensure", "done", "require", "group", "not_before", "not_after", "within", "say", "note"} {
		if v, present := m[k]; present {
			if _, ok := v.(string); !ok {
				return fmt.Sprintf("the step field %s is not text", k)
			}
		}
	}
	if v, present := m["after"]; present {
		xs, ok := v.([]any)
		if !ok {
			return "the step field after is not a list of strings"
		}
		for _, x := range xs {
			if _, ok := x.(string); !ok {
				return "the step field after is not a list of strings"
			}
		}
	}
	if v, present := m["confirm"]; present {
		s, ok := v.(string)
		if !ok || (s != "" && s != "yes" && s != "no") {
			return "the step field confirm is yes or no"
		}
	}
	if v, present := m["kind"]; present {
		s, ok := v.(string)
		if !ok || (s != "" && s != "step") {
			return "the step field kind is step"
		}
	}
	if v, present := m["if_not"]; present {
		ifn, ok := v.(map[string]any)
		if !ok {
			return "the step field if_not is not an object"
		}
		for _, k := range []string{"kind", "text", "run", "do", "require", "ensure"} {
			if x, present := ifn[k]; present {
				if _, ok := x.(string); !ok {
					return fmt.Sprintf("the step field if_not %s is not text", k)
				}
			}
		}
		if x, present := ifn["n"]; present {
			switch n := x.(type) {
			case int:
			case float64:
				if math.Trunc(n) != n || math.IsInf(n, 0) || math.IsNaN(n) {
					return "the step field if_not n is not a number"
				}
			default:
				return "the step field if_not n is not a number"
			}
		}
	}
	return ""
}

// draftSimBounds checks a candidate revision against the frame: who, Allow, Order over the done steps AFTER the
// candidate revision replaces its step's stale marks, and Attempts over the whole run (D14). It returns the problems and
// the revision map with the candidate revision applied.
func draftSimBounds(planFrame *Plan, candidate Step, values map[string]string, evs []RunEvent, changed bool, stepID string,
	newRev int, newFp string, digest string, dropped dropsBySHA) ([]string, map[string]draftRev, Fold) {
	revs := draftRevisions(evs)
	simEvs := evs
	if changed {
		raw, _ := json.Marshal(map[string]any(candidate))
		rec := RunEvent{Ev: "revision", Step: stepID, Rev: newRev, Fp: newFp, Text: raw, SHA: digest, TS: 0, Via: "api", Origin: OriginPlugin}
		simEvs = append(append([]RunEvent(nil), evs...), rec)
		revs = draftRevisions(simEvs)
	}
	steps := draftStepsOf(revs)
	f := FoldRunWith(steps, foldRecords(simEvs, digest), digest, dropped, "draft")
	var done []Step
	keys := make([]string, 0, len(revs))
	for k := range revs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if f.Marks[k] == "done" {
			done = append(done, revs[k].Text)
		}
	}
	probs := draftRevisionProblems(planFrame, candidate, values, done, draftStartCount(evs, ""), true)
	return probs, revs, f
}

// draftPrepare resolves the step of a draft mark inside the run's lock, checks the revision bounds and prepares the
// revision record written in the same transition as the author's start (D13, D14). Every start — the author's with
// unchanged or changed text, and a fixed revision — passes the same full set of bounds.
func (p *Plugin) draftPrepare(c *markCtx, run Run, evs []RunEvent) *markRefusal {
	revs := draftRevisions(evs)
	stepsCur := draftStepsOf(revs)
	fCur := FoldRunWith(stepsCur, foldRecords(evs, c.digest), c.digest, c.dropped, "draft")
	planFrame := &Plan{Mode: "draft", Frame: c.frame}
	var step Step
	var rev int
	var fp string
	c.extra = nil
	if c.req.Ev == "start" {
		if len(c.req.Text) > 0 {
			if c.req.Rev != 0 {
				return refuseMark(http.StatusConflict, "revision", c.req.Step, "a start of the fixed revision carries no text")
			}
			if !p.draftAuthorOK(c.uid, c.owner, c.frame) {
				return refuseMark(http.StatusForbidden, "not-actor", c.req.Step, "the author of the draft is %s", c.frame.Author)
			}
			if msg := draftTextProblem(c.req.Text, 0); msg != "" {
				return refuseMark(http.StatusBadRequest, "revision", c.req.Step, "%s", msg)
			}
			step = normalizeStepMap(c.req.Text)
			if n := StepNum(step); n != "" && n != c.req.Step {
				return refuseMark(http.StatusBadRequest, "revision", c.req.Step, "the step text is of step %s, not %s", n, c.req.Step)
			}
			step["num"] = c.req.Step
			cur, hasCur := revs[c.req.Step]
			changed := !hasCur || draftCanonJSON(cur.Text) != draftCanonJSON(step)
			if hasCur && isIn(fCur.Marks[c.req.Step], "run", "rollback") {
				return refuseMark(http.StatusConflict, "state", c.req.Step, "the step is in its attempt %d; close it with fail or wait", draftStartCount(evs, c.req.Step))
			}
			newRev := 1
			if hasCur {
				newRev = cur.Rev + 1
			}
			newFp := cur.Fp
			if changed {
				newFp = Fingerprint(step, "draft")
			} else {
				newRev = cur.Rev
				newFp = cur.Fp
			}
			probs, revsSim, _ := draftSimBounds(planFrame, step, c.values, evs, changed, c.req.Step, newRev, newFp, c.digest, c.dropped)
			if len(probs) > 0 {
				reason := "revision"
				if changed && len(probs) == 1 && strings.Contains(probs[0], "attempts") {
					reason = "attempts"
				}
				return refuseMark(http.StatusConflict, reason, c.req.Step, "%s", probs[0])
			}
			rev, fp = newRev, newFp
			if changed {
				raw, _ := json.Marshal(map[string]any(step))
				by := c.by
				if by == "" {
					by = c.sentBy
				}
				c.extra = []RunEvent{{Ev: "revision", Step: c.req.Step, Rev: newRev, Fp: fp, Text: raw, SHA: c.digest, By: by, SID: c.req.SID,
					TS: c.now, T: time.Unix(int64(c.now), 0).Format("2006-01-02T15:04:05-0700"), Via: "api", SentBy: c.sentBy, Origin: OriginPlugin}}
				c.steps = draftStepsOf(revsSim)
			} else {
				c.steps = stepsCur
			}
			c.step = step
		} else {
			cur, ok := revs[c.req.Step]
			if !ok {
				return refuseMark(http.StatusConflict, "no-revision", c.req.Step, "the step %s has no revision — the author records one first", c.req.Step)
			}
			if c.req.Rev != 0 && c.req.Rev != cur.Rev {
				return refuseMark(http.StatusConflict, "stale-revision", c.req.Step, "the step is at revision %d; rev %d is not current", cur.Rev, c.req.Rev)
			}
			if isIn(fCur.Marks[c.req.Step], "run", "rollback") {
				return refuseMark(http.StatusConflict, "state", c.req.Step, "the step is in its attempt %d; close it with fail or wait", draftStartCount(evs, c.req.Step))
			}
			probs, _, _ := draftSimBounds(planFrame, cur.Text, c.values, evs, false, c.req.Step, cur.Rev, cur.Fp, c.digest, c.dropped)
			if len(probs) > 0 {
				return refuseMark(http.StatusConflict, "state", c.req.Step, "%s", probs[0])
			}
			step, rev, fp = cur.Text, cur.Rev, cur.Fp
			c.step = step
			c.steps = stepsCur
		}
	} else {
		cur, ok := revs[c.req.Step]
		if !ok {
			return refuseMark(http.StatusNotFound, "no-step", c.req.Step, "no step %s in the draft playbook %s", c.req.Step, run.Playbook)
		}
		step, rev, fp = cur.Text, cur.Rev, cur.Fp
		c.step = step
		c.steps = stepsCur
	}
	c.revision, c.fp = rev, fp
	return nil
}

type draftRevisionRequest struct {
	Step string         `json:"step"`
	Text map[string]any `json:"text"`
	SID  string         `json:"sid"`
}

// runRevision is `POST /api/v1/runs/{run}/revision`: the author registers or changes a step revision of a draft run
// without starting it (D13, D14); nothing else is written. The revision is checked against the frame with the same
// bounds as a start, against the done steps as they stand after the candidate revision replaces stale marks.
func (p *Plugin) runRevision(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	id := r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req draftRevisionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMarkBody)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	req.Step = strings.TrimSpace(req.Step)
	if req.Step == "" || len(req.Step) > maxRunField || hasControl(req.Step) {
		fail(w, http.StatusBadRequest, "a revision names its step")
		return
	}
	if req.Text == nil {
		fail(w, http.StatusBadRequest, "a revision carries its step text")
		return
	}
	if msg := draftTextProblem(req.Text, 0); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	if hasControl(req.SID) || len(req.SID) > maxRunField {
		fail(w, http.StatusBadRequest, "bad sid")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "this run is the mirror's: its revisions are not written here", "reason": "mirror"})
		return
	}
	planObj, digest, err := p.runPlanOf(run)
	if err != nil {
		planErr(w, err)
		return
	}
	if planObj.Mode != "draft" {
		fail(w, http.StatusConflict, "the run is not of a draft playbook: a step revision is for Mode: draft")
		return
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !p.draftAuthorOK(uid, owner, planObj.Frame) {
		refuseMark(http.StatusForbidden, "not-actor", req.Step, "the author of the draft is %s", planObj.Frame.Author).write(w)
		return
	}
	vi, _ := p.versionInfoOf(run.Playbook, run.Version)
	values := p.draftValues(run)
	dropped := p.reagreeDropped(run)
	by := uid
	if u, e := p.API.GetUser(uid); e == nil && u != nil {
		by = u.Username
	}
	now := p.now().Unix()
	resultRev, resultFp, recorded := 0, "", false
	_, _, err = p.transit(id, "", now, func(tc TransitCtx) (Transition, error) {
		if tc.Run.Authority != AuthorityPlugin {
			return Transition{}, MarkDup{}
		}
		if vi != nil && vi.hasBlock {
			if ok, why := authorityEnded(vi, tc.Run, tc.Run.Version, tc.Standings, tc.Grants, now); !ok {
				return Transition{}, refuseMark(http.StatusConflict, "agreement-ended", "", "%s", why)
			}
		} else if why := agreementOf(tc.Agreements, tc.Run.Version, digest); why != nil {
			return Transition{}, why
		}
		evs := tc.Events
		revs := draftRevisions(evs)
		steps := draftStepsOf(revs)
		step := normalizeStepMap(req.Text)
		if n := StepNum(step); n != "" && n != req.Step {
			return Transition{}, refuseMark(http.StatusBadRequest, "revision", req.Step, "the step text is of step %s, not %s", n, req.Step)
		}
		step["num"] = req.Step
		cur, hasCur := revs[req.Step]
		f := FoldRunWith(steps, foldRecords(evs, digest), digest, dropped, "draft")
		if hasCur && isIn(f.Marks[req.Step], "run", "rollback") {
			return Transition{}, refuseMark(http.StatusConflict, "state", req.Step, "the step is in its attempt %d; close it with fail or wait", draftStartCount(evs, req.Step))
		}
		changed := !hasCur || draftCanonJSON(cur.Text) != draftCanonJSON(step)
		newRev := 1
		if hasCur {
			newRev = cur.Rev + 1
		}
		fp := cur.Fp
		if changed {
			fp = Fingerprint(step, "draft")
		} else {
			newRev, fp = cur.Rev, cur.Fp
		}
		probs, _, _ := draftSimBounds(planObj, step, values, evs, changed, req.Step, newRev, fp, digest, dropped)
		if len(probs) > 0 {
			return Transition{}, refuseMark(http.StatusConflict, "revision", req.Step, "%s", probs[0])
		}
		if !changed {
			resultRev, resultFp, recorded = cur.Rev, cur.Fp, false
			return Transition{}, nil
		}
		resultRev, resultFp, recorded = newRev, fp, true
		raw, _ := json.Marshal(map[string]any(step))
		ev := RunEvent{Ev: "revision", Step: req.Step, Rev: newRev, Fp: fp, Text: raw, SHA: digest, By: by, SID: req.SID,
			TS: float64(now), T: time.Unix(now, 0).Format("2006-01-02T15:04:05-0700"), Via: "api", SentBy: uid, Origin: OriginPlugin}
		return Transition{Events: []RunEvent{ev}}, nil
	})
	if err != nil {
		var ref *markRefusal
		if errors.As(err, &ref) {
			ref.write(w)
			return
		}
		p.writeMarkErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": id, "step": req.Step, "rev": resultRev, "fp": resultFp, "recorded": recorded, "page": runPage(id)})
}

type draftFinishEvidence struct {
	Must     string `json:"must"`
	Evidence string `json:"evidence"`
}

type draftFinishRequest struct {
	Evidence []draftFinishEvidence `json:"evidence"`
	SID      string                `json:"sid"`
}

// maxFinishCriterion is the longest Must: criterion a finish accepts: the proof adds ": " and at least one rune of
// evidence, so a criterion over this bound could never fit the proof's maxRunLong.
const maxFinishCriterion = maxRunLong - 3

// runFinish is `POST /api/v1/runs/{run}/finish`: the draft's completion record with one evidence per Must: criterion (D16,
// D102). One transition: the evidence is checked, no step may be in an open attempt, the record is written and the run is
// finished. No card and no press; nothing else is written.
func (p *Plugin) runFinish(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	id := r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req draftFinishRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMarkBody)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	if req.SID == "" {
		fail(w, http.StatusBadRequest, "a finish names its session (sid)")
		return
	}
	if hasControl(req.SID) || len(req.SID) > maxRunField {
		fail(w, http.StatusBadRequest, "bad sid")
		return
	}
	evByMust := map[string]string{}
	for _, e := range req.Evidence {
		m, v := strings.TrimSpace(e.Must), strings.TrimSpace(e.Evidence)
		if m == "" {
			fail(w, http.StatusBadRequest, "a finish names the Must: criterion of every evidence")
			return
		}
		if hasControl(m) {
			fail(w, http.StatusBadRequest, "the Must: criterion of an evidence has a control character")
			return
		}
		if utf8.RuneCountInString(m) > maxFinishCriterion {
			fail(w, http.StatusBadRequest, "the Must: criterion of an evidence is too long")
			return
		}
		if hasControl(v) {
			fail(w, http.StatusBadRequest, "the evidence of "+m+" has a control character")
			return
		}
		if utf8.RuneCountInString(v) > maxRunLong {
			fail(w, http.StatusBadRequest, "the evidence of "+m+" is too long")
			return
		}
		if _, dup := evByMust[m]; dup {
			fail(w, http.StatusBadRequest, "the evidence of the criterion «"+m+"» is given twice")
			return
		}
		evByMust[m] = v
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "this run is the mirror's: its completion record is not written here", "reason": "mirror"})
		return
	}
	planObj, digest, err := p.runPlanOf(run)
	if err != nil {
		planErr(w, err)
		return
	}
	if planObj.Mode != "draft" || planObj.Frame == nil {
		fail(w, http.StatusConflict, "the run is not of a draft playbook: a draft finish is for Mode: draft")
		return
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		storeErr(w, err)
		return
	}
	frame := planObj.Frame
	vi, _ := p.versionInfoOf(run.Playbook, run.Version)
	dropped := p.reagreeDropped(run)
	by := uid
	if u, e := p.API.GetUser(uid); e == nil && u != nil {
		by = u.Username
	}
	now := p.now().Unix()
	var got RunEvent
	dup := false
	_, _, terr := p.transit(id, "", now, func(tc TransitCtx) (Transition, error) {
		if vi != nil && vi.hasBlock {
			if ok, why := authorityEnded(vi, tc.Run, tc.Run.Version, tc.Standings, tc.Grants, now); !ok {
				return Transition{}, refuseMark(http.StatusConflict, "agreement-ended", "", "%s", why)
			}
		} else if why := agreementOf(tc.Agreements, tc.Run.Version, digest); why != nil {
			return Transition{}, why
		}
		if !p.draftActorOK(uid, owner, frame) {
			return Transition{}, refuseMark(http.StatusForbidden, "not-actor", "", "only a session of the author or a performer may finish the draft")
		}
		if tc.Run.Phase == PhaseCancelled {
			return Transition{}, refuseMark(http.StatusConflict, "final", "", "the run was cancelled: it takes no more marks")
		}
		if notStarted(tc.Run.Phase) {
			return Transition{}, refuseMark(http.StatusConflict, "not-started", "", "the run has not started (it is %s): no step is marked before its go", tc.Run.Phase)
		}
		for _, e := range tc.Events {
			if e.Ev == "finish" && e.SID == req.SID {
				got, dup = e, true
				return Transition{}, MarkDup{Event: e}
			}
		}
		revs := draftRevisions(tc.Events)
		steps := draftStepsOf(revs)
		f := FoldRunWith(steps, foldRecords(tc.Events, digest), digest, dropped, "draft")
		if f.Finished {
			return Transition{}, refuseMark(http.StatusConflict, "state", "", "the draft run is already finished")
		}
		// status done without Finished is every step done: that is exactly when a completion record is written. A stopped
		// run is final, as at the mark path.
		if f.Status == "stopped" {
			return Transition{}, refuseMark(http.StatusConflict, "final", "", "the run is final (%s): it takes no more marks", f.Status)
		}
		for _, st := range steps {
			n := StepNum(st)
			if isIn(f.Marks[n], "run", "rollback") {
				return Transition{}, refuseMark(http.StatusConflict, "state", n, "step %s is in its attempt %d; close it with fail or wait before finishing the draft", n, draftStartCount(tc.Events, n))
			}
		}
		want := map[string]bool{}
		for _, c := range frame.Must {
			want[c] = true
		}
		for m := range evByMust {
			if !want[m] {
				return Transition{}, refuseMark(http.StatusConflict, "evidence", "", "the criterion «%s» is not a Must: criterion of the frame", m)
			}
		}
		var parts []string
		for _, c := range frame.Must {
			v := evByMust[c]
			if v == "" {
				return Transition{}, refuseMark(http.StatusConflict, "evidence", "", "the criterion «%s» has no evidence: a draft finish names one evidence for every Must: criterion", c)
			}
			parts = append(parts, c+": "+v)
		}
		proof := strings.Join(parts, "; ")
		if utf8.RuneCountInString(proof) > maxRunLong {
			return Transition{}, refuseMark(http.StatusBadRequest, "evidence", "", "the finish proof is too long: the «criterion: evidence» parts joined by «; » must fit %d characters", maxRunLong)
		}
		ev := RunEvent{Ev: "finish", By: by, SID: req.SID, SHA: digest, TS: float64(now),
			T: time.Unix(now, 0).Format("2006-01-02T15:04:05-0700"), Via: "api", Proof: proof, SentBy: uid, Origin: OriginPlugin}
		got = ev
		next := tc.Run
		next.Phase = "finished"
		return Transition{Events: []RunEvent{ev}, Next: &next}, nil
	})
	if terr != nil {
		var md MarkDup
		if errors.As(terr, &md) {
			writeJSON(w, http.StatusOK, map[string]any{"run": id, "finished": true, "event": got, "dup": true, "page": runPage(id)})
			return
		}
		var ref *markRefusal
		if errors.As(terr, &ref) {
			ref.write(w)
			return
		}
		p.writeMarkErr(w, terr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": id, "finished": true, "event": got, "dup": dup, "page": runPage(id)})
}
