package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// What a request for a run reads of a version of a playbook (design.md, Decisions 18 to 21 and 30): its plan, its concept with the
// `autorun:` block, the digest of the concept alone (what a standing agreement is of) and whether the version has a current
// agreement. Everything here is computed by the plugin from its own stored copies; a request carries none of it.

var reHeaderLine = regexp.MustCompile(`^(?:Go|Lock|Night|Approvers):`)

// verInfo is a version as a request reads it.
type verInfo struct {
	v             Version
	digest        string // of the version's files: what the agreement of the version is of
	conceptDigest string // of the concept, its includes and its `concept-file:` entries: what a standing agreement is of
	concept       string // the stored concept ("" for a playbook that is only a plan)
	includes      map[string]string
	block         *Autorun // nil when the concept has no readable block
	blockErrs     []string // why a block that is there cannot be read
	hasBlock      bool
	start         *Start // nil when the concept has no readable start: block
	startErrs     []string
	hasStart      bool
	plan          *Plan
	hasValues     bool
	template      bool              // a concept with no values file: every run brings its own values (D80)
	firstValues   map[string]string // the values file of a version that has one: what the Start form is pre-filled with
}

// placeholders are the names the values of a run of this version have to give: the concept's text with its includes spliced in.
func (vi *verInfo) placeholders() []string {
	if vi.concept == "" {
		return nil
	}
	spliced, _, _ := splice(vi.concept, vi.includeAt, -1)
	return placeholderNames(spliced)
}

// includeAt is the text of the include a concept's line names: by its path from the repository root, cleaned as the share cleans it.
func (vi *verInfo) includeAt(rel string) (string, bool) {
	if strings.HasPrefix(rel, "/") {
		return "", false
	}
	b, ok := vi.includes[path.Clean(rel)]
	return b, ok
}

// isTemplateVersion says a stored version is a template: a concept with no values file.
func isTemplateVersion(v Version) bool {
	concept, values := false, false
	for _, f := range v.Files {
		concept = concept || f.Key == "concept"
		values = values || f.Key == "values"
	}
	return concept && !values
}

func (p *Plugin) verInfo(v Version) (*verInfo, error) {
	vi := &verInfo{v: v, includes: map[string]string{}}
	var err error
	if vi.digest, err = p.VersionDigest(v); err != nil {
		return nil, err
	}
	var kept []FileRef
	for _, f := range v.Files {
		switch {
		case f.Key == "concept":
			b, err := p.store.Blob(f.SHA256)
			if err != nil {
				return nil, err
			}
			vi.concept = string(b)
			kept = append(kept, f)
		case f.Key == "values":
			b, err := p.store.Blob(f.SHA256)
			if err != nil {
				return nil, err
			}
			vi.firstValues, _ = parseValues(string(b))
			vi.hasValues = true
		case strings.HasPrefix(f.Key, "include:"):
			b, err := p.store.Blob(f.SHA256)
			if err != nil {
				return nil, err
			}
			vi.includes[strings.TrimPrefix(f.Key, "include:")] = string(b)
			kept = append(kept, f)
		case strings.HasPrefix(f.Key, "concept-file:"):
			kept = append(kept, f)
		}
	}
	if vi.concept != "" {
		vi.conceptDigest = DigestOf(kept, vi.concept, vi.includes)
		if vi.hasBlock = HasAutorun(vi.concept); vi.hasBlock {
			vi.block, vi.blockErrs = ParseAutorun(vi.concept)
		}
		if vi.hasStart = HasStart(vi.concept); vi.hasStart {
			vi.start, vi.startErrs = ParseStart(vi.concept)
		}
	}
	vi.template = vi.concept != "" && !vi.hasValues && len(vi.placeholders()) > 0
	vi.plan, _ = ParsePlan(v.Text)
	if vi.plan != nil && vi.plan.Mode == "draft" && vi.digest != "" {
		// a draft's agreement, standing agreement, grant, marks and mandate are keyed on the frame digest, and the
		// frame includes its values, README and files: the version digest is that frame digest (D12)
		vi.conceptDigest = vi.digest
	}
	return vi, nil
}

// standingCurrent: a standing agreement of the concept's digest that is active at `now` (given and not withdrawn, and its term, if
// it has one, has not ended).
func standingCurrent(st []Standing, digest string, now int64) *Standing {
	for i := range st {
		if st[i].Digest == digest && standingState(st[i], now) == "active" {
			return &st[i]
		}
	}
	return nil
}

// current says whether the version has a current agreement at `now` (design.md, Decision 30): for a concept with an `autorun:` block, a
// standing agreement of its digest that is active; for any other plan, the agreement of the version, when it is the latest one.
func (vi *verInfo) current(latest int, ags []Agreement, st []Standing, now int64) bool {
	if vi.hasBlock {
		return vi.block != nil && standingCurrent(st, vi.conceptDigest, now) != nil
	}
	if agreementOf(ags, vi.v.N, vi.digest) != nil {
		return false
	}
	return vi.v.N == latest || nonStrict(planMode(vi.plan))
}

// versionCurrent says whether version vi of a playbook is the version in force against the latest version number and its
// digest: the same number, or for a flexible or draft playbook a pinned earlier version of the same digest (D5). Strict
// keeps the same-number rule as today.
func versionCurrent(vi *verInfo, latest int, latestDigest string) bool {
	if vi == nil {
		return false
	}
	if vi.v.N == latest {
		return true
	}
	return latestDigest != "" && vi.digest == latestDigest && nonStrict(planMode(vi.plan))
}

// runCurrent says whether version `latest` of the run's playbook is current for the run at now: a current standing agreement
// of the concept's digest, or for an autorun run a current grant of its role covering the playbook's digest (D64). With
// latestDigest passed, a non-block version is current when versionCurrent says so (an allowed edit of a flexible or draft playbook).
func runCurrent(vi *verInfo, latest int, r Run, ags []Agreement, st []Standing, gs []Grant, now int64, latestDigest ...string) bool {
	if vi == nil {
		return false
	}
	if vi.hasBlock {
		if vi.block == nil {
			return false
		}
		if standingCurrent(st, vi.conceptDigest, now) != nil {
			return true
		}
		return r.Trigger == "autorun" && grantCurrent(gs, r.RequestedBy, r.Playbook, vi.conceptDigest, now) != nil
	}
	if len(latestDigest) > 0 && !versionCurrent(vi, latest, latestDigest[0]) {
		return false
	}
	if agreementOf(ags, vi.v.N, vi.digest) != nil {
		return false
	}
	return len(latestDigest) > 0 || vi.v.N == latest || nonStrict(planMode(vi.plan))
}

// waitsFor names the card that has to be pressed before a run of this version can ask for its go.
func (vi *verInfo) waitsFor(name string) string {
	if vi.hasBlock {
		return "the standing agreement of " + name + ": " + standingLine(name, "on", vi.conceptDigest)
	}
	return "the agreement of " + name + ", version " + fmt.Sprint(vi.v.N) + ": " + agreementLine(name, vi.v.N, vi.digest)
}

// valuesEnv is the values of a request as the `values` file the assembly reads: NAME=value lines in the order of the names.
func valuesEnv(values map[string]string) string {
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, k := range names {
		b.WriteString(k + "=" + values[k] + "\n")
	}
	return b.String()
}

// valuesHash is what a go card names of the values: the first 16 hexadecimal digits of the sha256 of valuesEnv.
func valuesHash(values map[string]string) string {
	sum := sha256.Sum256([]byte(valuesEnv(values)))
	return hex.EncodeToString(sum[:])[:16]
}

// assemble is the plan text of a run of this version with the values of its request.
func (vi *verInfo) assemble(name string, values map[string]string) (string, error) {
	if vi.concept == "" {
		return "", fmt.Errorf("this playbook has no concept: it takes no values")
	}
	text, ok := Assemble(vi.concept, valuesEnv(values), vi.includes, name)
	if !ok {
		return "", fmt.Errorf("the values do not make a playbook: a value the concept uses is missing, or one it does not use is given")
	}
	return text, nil
}

// skeleton is what a value must never change: the headers Go, Lock, Night, Go within, Agree within and Approvers, the steps' ids, kinds, who, after, within, confirm, else, branch and group, the curator
// and the actors' modes (plan_autorun.skeleton). The window of a step is a parameter, not structure: a value may stand in it.
func skeleton(p *Plan) string {
	steps := make([]any, len(p.Steps))
	for i, s := range p.Steps {
		row := make([]any, 0, 9)
		for _, k := range []string{"num", "kind", "who", "after", "within", "confirm", "if_not", "branch", "group", "loop"} {
			row = append(row, s[k])
		}
		steps[i] = row
	}
	modes := map[string]any{}
	for k, v := range p.Modes {
		modes[k] = v
	}
	approvers := make([]any, len(p.Approvers))
	for i, a := range p.Approvers {
		approvers[i] = a
	}
	return pyJSON([]any{[]any{p.Go, p.Lock, approvers, p.Night, p.GoWithin, p.AgreeWithin}, steps, p.Curator, modes})
}

// skeletonHead is skeleton without the steps: the headers, the curator and the actors' modes.
func skeletonHead(p *Plan) string {
	modes := map[string]any{}
	for k, v := range p.Modes {
		modes[k] = v
	}
	approvers := make([]any, len(p.Approvers))
	for i, a := range p.Approvers {
		approvers[i] = a
	}
	return pyJSON([]any{[]any{p.Go, p.Lock, approvers, p.Night, p.GoWithin, p.AgreeWithin}, p.Curator, modes})
}

func skeletonStep(s Step, gone map[string][]any, allowed map[string]bool) []any {
	after := []any{}
	if a, ok := s["after"].([]any); ok {
		if gone == nil {
			after = append(after, a...)
		} else {
			after = resolveSkeletonAfter(a, gone)
		}
	}
	loop := s["loop"]
	if lp, ok := loop.(map[string]any); ok && allowed != nil {
		body := []any{}
		if b, ok := lp["body"].([]any); ok {
			for _, x := range b {
				if !allowed[anyStr(x)] {
					body = append(body, x)
				}
			}
		}
		cp := map[string]any{}
		for k, v := range lp {
			cp[k] = v
		}
		cp["body"] = body
		loop = cp
	}
	return []any{s["num"], s["kind"], s["who"], after, s["within"], s["confirm"], s["if_not"], s["branch"], s["group"], loop}
}

func resolveSkeletonAfter(refs []any, gone map[string][]any) []any {
	var out []any
	seen := map[any]bool{}
	var add func(ref any, active map[string]bool)
	add = func(ref any, active map[string]bool) {
		if id, isStr := ref.(string); isStr {
			if deps, isGone := gone[id]; isGone {
				if active[id] {
					return
				}
				active[id] = true
				for _, x := range deps {
					add(x, active)
				}
				delete(active, id)
				return
			}
		}
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	for _, r := range refs {
		add(r, map[string]bool{})
	}
	return out
}

// skeletonProblems is plan_autorun.skeleton_problems: the run against the concept parsed with its placeholders unexpanded.
// A step of the concept with `when:` may be absent from the run whole; an `if` whose branches are all such steps may be
// absent with them; any other step must be there, in order, with the same skeleton. An `after:` reference to an absent
// step must equal the absent step's own `after:` list, transitively, as the assembly rewrites it.
func skeletonProblems(base, plan *Plan) string {
	const msg = "out of bounds: the run's structure (steps, who, after, within, confirm, else) differs from the concept's"
	if skeletonHead(base) != skeletonHead(plan) {
		return msg
	}
	runNums := map[string]bool{}
	for _, s := range plan.Steps {
		runNums[StepNum(s)] = true
	}
	allowed := map[string]bool{}
	for _, s := range base.Steps {
		if _, has := s["when"]; has && !runNums[StepNum(s)] {
			allowed[StepNum(s)] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, s := range base.Steps {
			id := StepNum(s)
			if allowed[id] || runNums[id] {
				continue
			}
			kind, _ := s["kind"].(string)
			var children []string
			switch kind {
			case "if":
				for _, b := range base.Steps {
					if br, ok := b["branch"].([]any); ok && len(br) > 0 {
						if parent, ok := br[0].(string); ok && parent == id {
							children = append(children, StepNum(b))
						}
					}
				}
			case "while":
				if lp, ok := s["loop"].(map[string]any); ok {
					if body, ok := lp["body"].([]any); ok {
						for _, x := range body {
							children = append(children, anyStr(x))
						}
					}
				}
			default:
				continue
			}
			if len(children) == 0 {
				continue
			}
			all := true
			for _, c := range children {
				if !allowed[c] {
					all = false
					break
				}
			}
			if all {
				allowed[id] = true
				changed = true
			}
		}
	}
	gone := map[string][]any{}
	for _, s := range base.Steps {
		if allowed[StepNum(s)] {
			if a, ok := s["after"].([]any); ok {
				gone[StepNum(s)] = a
			} else {
				gone[StepNum(s)] = []any{}
			}
		}
	}
	j := 0
	for _, rs := range plan.Steps {
		for j < len(base.Steps) && StepNum(base.Steps[j]) != StepNum(rs) {
			if !allowed[StepNum(base.Steps[j])] {
				return msg
			}
			j++
		}
		if j >= len(base.Steps) {
			return msg
		}
		if pyJSON(skeletonStep(base.Steps[j], gone, allowed)) != pyJSON(skeletonStep(rs, nil, nil)) {
			return msg
		}
		j++
	}
	for ; j < len(base.Steps); j++ {
		if !allowed[StepNum(base.Steps[j])] {
			return msg
		}
	}
	return ""
}

// valuesPlan reads a run's plan from the values of its request: the text the concept makes with them, parsed, with the bounds and the
// structure checked (design.md, Decision 20). It returns the plan and its text, or the reason a request with these values is refused.
func (vi *verInfo) valuesPlan(name string, trigger string, values map[string]string) (*Plan, string, string) {
	if vi.hasBlock && vi.block == nil {
		return nil, "", "the concept's autorun block cannot be read here: " + strings.Join(vi.blockErrs, "; ")
	}
	if vi.block == nil {
		if vi.concept != "" && (vi.template || len(values) > 0) && trigger == "button" {
			return vi.personValuesPlan(name, values)
		}
		if len(values) > 0 {
			return nil, "", "this playbook takes no values from a request (it has no autorun block): Start runs the playbook as agreed"
		}
		if vi.plan == nil {
			return nil, "", "the plugin cannot read the playbook of version " + fmt.Sprint(vi.v.N)
		}
		return vi.plan, vi.v.Text, ""
	}
	if len(values) > 64 {
		return nil, "", "too many values"
	}
	lines, _ := outsideFence(vi.concept)
	for _, l := range lines { // who may press, how many runs at once and whether a go is asked are never a value's to say
		if reHeaderLine.MatchString(l) && strings.Contains(l, "${") {
			return nil, "", "a value may not stand in a header (" + asciiTrim(l) + "): Go, Lock and Approvers are the concept's own"
		}
	}
	for _, k := range sortedKeys(values) {
		if !reValueName.MatchString(k) {
			return nil, "", "out of bounds: " + pyRepr(k) + " is not a value name"
		}
		b := vi.block.Values[k]
		if b == nil {
			return nil, "", "out of bounds: " + k + " is not bounded by the concept's autorun values"
		}
		if why := CheckValue(k, values[k], b); why != "" {
			return nil, "", why
		}
	}
	return vi.planOfValues(name, values)
}

// planOfValues is the plan the concept makes with the values, parsed, with its structure held to the concept's own: the tail of the
// two ways a run takes values (a role's inside its autorun bounds, a person's Start).
func (vi *verInfo) planOfValues(name string, values map[string]string) (*Plan, string, string) {
	text, err := vi.assemble(name, values)
	if err != nil {
		return nil, "", err.Error()
	}
	plan, perrs := ParsePlan(text)
	if plan == nil {
		return nil, "", "the run does not parse: " + strings.Join(perrs, "; ")
	}
	spliced, _, _ := splice(vi.concept, vi.includeAt, -1)
	base, perrs := ParsePlan(spliced)
	if base == nil {
		return nil, "", "the concept does not parse with its placeholders in place: " + strings.Join(perrs, "; ")
	}
	if msg := skeletonProblems(base, plan); msg != "" {
		return nil, "", msg
	}
	return plan, text, ""
}

// planProblems are what keeps a plan of a run from being asked for: its headers and the windows of its steps (a window that does not
// read as a time, or that is empty once the values are put in — `check` cannot compare two values before a case exists).
// noteProblems mirrors the tool's `check` rule for `note`: only in a flexible playbook, and no invisible or control
// character in it beyond a line feed between its continuation lines.
func noteProblems(plan *Plan) string {
	if plan == nil {
		return ""
	}
	flexible := plan.Mode == "flexible" || plan.Mode == "draft"
	for _, s := range plan.Steps {
		raw, has := s["note"]
		if !has {
			continue
		}
		line := ""
		if l, ok := s["line"].(int); ok && l > 0 {
			line = fmt.Sprintf("line %d: ", l)
		}
		if !flexible {
			return fmt.Sprintf("%sstep %s: note is only for a flexible playbook — add Mode: flexible to the playbook", line, StepNum(s))
		}
		note, _ := raw.(string)
		for _, r := range note {
			if r == '\n' {
				continue
			}
			bad := unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cs, r) || unicode.Is(unicode.Co, r) ||
				unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || (unicode.Is(unicode.Zs, r) && r != ' ')
			if bad {
				return fmt.Sprintf("%sstep %s: note holds an invisible or control character (U+%04X) — plain words only", line, StepNum(s), r)
			}
		}
	}
	return ""
}

// variantProblems mirrors the tool's `check` rule for `variant`: only in a flexible playbook, on a step or recovery, two or
// more, each with do and ensure, a name [a-z][a-z0-9_-]* at most 24 characters, and no step-level do/ensure beside them.
func variantProblems(plan *Plan) string {
	if plan == nil {
		return ""
	}
	flexible := plan.Mode == "flexible"
	for _, s := range plan.Steps {
		raw, has := s["variants"]
		if !has {
			continue
		}
		vs, ok := raw.(map[string]any)
		if !ok || len(vs) == 0 {
			continue
		}
		line := ""
		if l, ok := s["line"].(int); ok && l > 0 {
			line = fmt.Sprintf("line %d: ", l)
		}
		if kind := asString(s["kind"]); kind == "if" || kind == "while" {
			return fmt.Sprintf("%s%s: variant is only for a step or a recovery — a condition takes no variant", line, StepNum(s))
		}
		if plan.Mode == "draft" {
			return fmt.Sprintf("%sstep %s: variant is not allowed in a draft playbook — write one step per variant", line, StepNum(s))
		}
		if !flexible {
			return fmt.Sprintf("%sstep %s: variant is only for a flexible playbook — add Mode: flexible to the playbook", line, StepNum(s))
		}
		if asString(s["do"]) != "" || asString(s["done"]) != "" {
			return fmt.Sprintf("%sstep %s: a step with variants takes no do or ensure of its own", line, StepNum(s))
		}
		names := variantNames(s)
		for _, n := range names {
			if !reVariantName.MatchString(n) {
				return fmt.Sprintf("%sstep %s: variant %s — a name is a-z, 0-9, _ and -, starting with a letter, at most 24 characters",
					line, StepNum(s), pyRepr(n))
			}
		}
		if len(names) < 2 {
			return fmt.Sprintf("%sstep %s: a step with variants names two or more (has %s)", line, StepNum(s), strings.Join(names, ", "))
		}
		for _, n := range names {
			v, _ := vs[n].(map[string]any)
			if asString(v["do"]) == "" {
				return fmt.Sprintf("%sstep %s: variant %s has no do", line, StepNum(s), n)
			}
			if asString(v["ensure"]) == "" {
				return fmt.Sprintf("%sstep %s: variant %s has no ensure", line, StepNum(s), n)
			}
		}
		for _, who := range performerNames(asString(s["who"])) {
			if strings.Contains(who, "${") {
				return fmt.Sprintf("%sstep %s: a variant step's who: names a role or bot, not a value (%s)", line, StepNum(s), who)
			}
		}
	}
	return ""
}

// variantPersonProblem refuses a variant step whose who: resolves to a person account: a variant step is done by a role or
// bot (the tool's check refuses it the same way).
func (p *Plugin) variantPersonProblem(plan *Plan, owner string) (string, *markRefusal) {
	if plan == nil {
		return "", nil
	}
	book := p.authorityBookOf(owner)
	for _, s := range plan.Steps {
		if len(stepVariants(s)) == 0 {
			continue
		}
		who, _ := s["who"].(string)
		perfs, why := p.performersOf(book, who)
		if why != nil {
			return "", why
		}
		for _, pf := range perfs {
			if pf.id != "" && !pf.bot {
				return fmt.Sprintf("step %s: a variant step is done by a role or bot, not by a person (%s)", StepNum(s), pf.name), nil
			}
		}
	}
	return "", nil
}

// playbookProblems is what the server refuses a version for on publish and agreement: a `note` outside its rules, a
// `variant` outside its rules and a draft frame outside its rules.
func playbookProblems(plan *Plan) string {
	if bad := noteProblems(plan); bad != "" {
		return bad
	}
	if bad := variantProblems(plan); bad != "" {
		return bad
	}
	return draftFrameProblems(plan)
}

func planProblems(plan *Plan) string {
	if bad := whenLeftover(plan); bad != "" {
		return bad
	}
	if bad := noteProblems(plan); bad != "" {
		return bad
	}
	if bad := variantProblems(plan); bad != "" {
		return bad
	}
	if bad := draftFrameProblems(plan); bad != "" {
		return bad
	}
	if hp := plan.HeaderProblems(); len(hp) > 0 {
		return hp[0]
	}
	for _, s := range plan.Steps {
		nb, _ := s["not_before"].(string)
		na, _ := s["not_after"].(string)
		for _, w := range []struct{ key, v string }{{"not-before", nb}, {"not-after", na}} {
			if w.v == "" {
				continue
			}
			if _, _, _, ok := TimeOf(w.v); !ok {
				return fmt.Sprintf("step %s: %s %s does not read as a time", StepNum(s), w.key, pyRepr(w.v))
			}
		}
		if nb != "" && na != "" && WindowEmpty(nb, na) {
			return fmt.Sprintf("empty window: step %s has not-after %s that is not later than its not-before %s", StepNum(s), pyRepr(na), pyRepr(nb))
		}
	}
	return ""
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// refusal409 is a request that is itself invalid: nothing is created.
func refusal409(format string, a ...any) *refusal { return refuse(http.StatusConflict, format, a...) }

// maxStartValue is how long a value of a person's Start may be: it stands in the go card, which the approver reads whole.
const maxStartValue = 500

// maxStartValues is how long the values of a Start may be together: they all stand on the go card.
const maxStartValues = 4000

// personValuesPlan reads the plan of a person's Start that brings values for a concept that has no autorun block (D80): a template
// takes all its values, a concept with values takes the whole set or none. No bound limits them, so each is one plain line, and
// a name that looks like a secret is refused (the go card shows every value, a secret's would be masked there).
func (vi *verInfo) personValuesPlan(name string, values map[string]string) (*Plan, string, string) {
	names := vi.placeholders()
	var missing []string
	for _, n := range names {
		if _, have := values[n]; !have {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		if vi.template {
			return nil, "", "the template " + name + " needs values: " + strings.Join(missing, ", ")
		}
		verb := " is missing"
		if len(missing) > 1 {
			verb = " are missing"
		}
		return nil, "", "the playbook " + name + " takes the whole set of values or none: " + strings.Join(missing, ", ") + verb
	}
	if len(values) > 64 {
		return nil, "", "too many values"
	}
	lines, _ := outsideFence(vi.concept)
	for _, l := range lines { // who may press, how many runs at once and whether a go is asked are never a value's to say
		if reHeaderLine.MatchString(l) && strings.Contains(l, "${") {
			return nil, "", "a value may not stand in a header (" + asciiTrim(l) + "): Go, Lock and Approvers are the concept's own"
		}
	}
	for _, k := range sortedKeys(values) {
		if !reValueName.MatchString(k) {
			return nil, "", "out of bounds: " + pyRepr(k) + " is not a value name"
		}
		if !isIn(k, names...) {
			return nil, "", "out of bounds: " + k + " is not a placeholder of the concept (it has: " + strings.Join(names, ", ") + ")"
		}
		if IsSecret(k) {
			return nil, "", "out of bounds: " + k + " looks like a secret: a Start takes no secret (the go card names every value)"
		}
		v := values[k]
		if v == "" {
			return nil, "", "out of bounds: " + k + " is empty: give it a value"
		}
		if v != asciiTrim(v) || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 }) {
			return nil, "", "out of bounds: " + k + " must be one line with no space around it and no control character"
		}
		for _, r := range v {
			if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x3164 || r == 0xFFA0 || r == 0x2800 {
				return nil, "", fmt.Sprintf("out of bounds: %s has an invisible or combining character (U+%04X): it can hide what a value says", k, r)
			}
			if unicode.Is(unicode.Cf, r) {
				return nil, "", fmt.Sprintf("out of bounds: %s has a format character (U+%04X): it can hide what a value says", k, r)
			}
		}
		if len(v) > maxStartValue {
			return nil, "", "out of bounds: " + k + " is longer than " + fmt.Sprint(maxStartValue) + " bytes"
		}
		if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '\'' || v[0] == '"') {
			return nil, "", "out of bounds: " + k + " is wrapped in quotes: the quotes would be dropped, give it without"
		}
	}
	total := 0
	for k, v := range values {
		total += len(k) + len(strconv.Quote(v)) + 2
	}
	if total > maxStartValues {
		return nil, "", fmt.Sprintf("out of bounds: the values are longer than %d characters together", maxStartValues)
	}
	return vi.planOfValues(name, values)
}
