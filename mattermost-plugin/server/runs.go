package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A run is one execution of an agreed plan (design.md, Decision 14). In this slice the local journal of the tool stays the
// authority and the plugin holds a mirror of it: every line of the journal is an event with its place (seq) in that journal;
// the mirror is append-only, and a line that arrives again with the same place and the same content changes nothing.

// RunEvent is one line of a run's journal. The fields are those of the tool's journal (plan_store); a step is a string because
// a table step has a number and a block step a text id; Seq is the index of the line in the journal.
type RunEvent struct {
	Seq   int     `json:"seq"`
	T     string  `json:"t"`
	TS    float64 `json:"ts"`
	Ev    string  `json:"ev"`
	Step  string  `json:"step"`
	By    string  `json:"by"`
	SID   string  `json:"sid"`
	SHA   string  `json:"sha"`
	SFP   string  `json:"sfp"`
	Via   string  `json:"via"`
	As    string  `json:"as"`
	Value string  `json:"value"`
	Proof string  `json:"proof"`
	Why   string  `json:"why"`
	// Attempt and Round are the attempt a mark names and the round it was made in (a step with variants); 0 when absent.
	Attempt int `json:"attempt,omitempty"`
	Round   int `json:"round,omitempty"`
	// Rev and Fp are the revision a mark of a draft step was made under; Text is the step of a `revision` record (D13).
	Rev  int             `json:"rev,omitempty"`
	Fp   string          `json:"fp,omitempty"`
	Text json.RawMessage `json:"text,omitempty"`
	// Op is the Allow name of a `permit` record of a draft one-time operation (D14, D102).
	Op   string `json:"op,omitempty"`
	What string `json:"what"`
	How  string `json:"how"`
	// SentBy is the account that posted the line; the server sets it, a body never does, and it is not part of what makes two
	// lines the same.
	SentBy string `json:"sent_by"`
	// The next four are the server's facts about a line too (a body never sets them, no mirror line carries them): where it was
	// written (`aipb` for a mirrored line, `plugin` for one the plugin wrote), the time the sender's own clock gave and whether it
	// was reported late, and the id of the edge's press record a person's act rests on.
	Origin   string  `json:"origin"`
	ClientAt float64 `json:"client_at"`
	Late     bool    `json:"late"`
	Record   string  `json:"record"`
}

// The two authorities of a run (design.md, Decision 16): the plugin's journal decides the marks of a `plugin` run; for a `mirror`
// run the tool's local journal decides and the plugin only records it.
const (
	AuthorityPlugin = "plugin"
	AuthorityMirror = "mirror"
	OriginMirror    = "aipb"
	OriginPlugin    = "plugin"
)

// Run is the head of a run: where it runs and who started it. Version is the newest version of the playbook a batch of its
// events named; LastAt is when the server took the last event in.
type Run struct {
	ID        string `json:"id"`
	Playbook  string `json:"playbook"`
	Version   int    `json:"version"`
	StartedAt int64  `json:"started_at"`
	StartedBy string `json:"started_by"`
	LastAt    int64  `json:"last_at"`
	Events    int    `json:"events"`
	// Authority is `mirror` or `plugin`; Phase is the state a `plugin` run was last put in by a rule ("" for a mirror run, whose
	// state is only read from its marks).
	Authority string `json:"authority"`
	Phase     string `json:"phase,omitempty"`
	// What a request gives a run (design.md, Decisions 18 to 21): who asked and how, the values of its case, the digest of the version
	// it is pinned to (Version is that version), the lock its plan names, the go card and who pressed it, when it joined the queue,
	// and the thread of the chat where its cards and mentions go.
	Values      map[string]string `json:"values,omitempty"`
	Trigger     string            `json:"trigger,omitempty"`
	On          int               `json:"on,omitempty"`
	RequestedBy string            `json:"requested_by,omitempty"`
	Digest      string            `json:"digest,omitempty"`
	// Reagreed is the digest of the newer version the run was re-agreed to (D57); "" when it was never re-agreed.
	Reagreed string `json:"reagreed,omitempty"`
	// StandingID is the standing agreement the run was begun under (D63); 0 when none.
	StandingID int64 `json:"standing_id,omitempty"`
	// GrantID is the grant of a set of playbooks the run was begun under (D64); 0 when none.
	GrantID  int64  `json:"grant_id,omitempty"`
	Lock     string `json:"lock,omitempty"`
	GoCard   string `json:"go_card,omitempty"`
	GoBy     string `json:"go_by,omitempty"`
	GoAt     int64  `json:"go_at,omitempty"`
	QueuedAt int64  `json:"queued_at,omitempty"`
	Thread   string `json:"thread,omitempty"`
	Channel  string `json:"channel,omitempty"`
	// StoodAt is when the run began to stand (0: it does not), StoodTotal the seconds it has stood in all (design.md, Decision 25), and
	// StandCard the card that asks the people who decide what to do (Decision 24: run now, a new window or stop).
	StoodAt    int64  `json:"stood_at,omitempty"`
	StoodTotal int64  `json:"stood_total,omitempty"`
	StandCard  string `json:"stand_card,omitempty"`
}

// The states a rule puts a `plugin` run in (design.md, "The runs of a plan"); `finished` and `stopped` come from the fold.
const (
	PhaseRequested = "requested"
	PhaseQueued    = "queued"
	PhaseRunning   = "running"
	PhaseLapsed    = "lapsed"
	PhaseDeclined  = "declined"
	// PhaseCancelled is final: a person pressed the card that cancels the run as a whole (design.md, Decision 42).
	PhaseCancelled = "cancelled"
)

// notStarted says the run has not begun: no mark moves a step of it.
func notStarted(phase string) bool {
	return isIn(phase, PhaseRequested, PhaseQueued, PhaseLapsed, PhaseDeclined)
}

// What AddRunEvents refuses: a run of another playbook, a run at its limit, a place that is taken with other content
// (RunConflict) and a batch that starts after the next place the run expects (RunGap).
var (
	ErrRunConflict = errors.New("an event with this seq is stored with other content")
	ErrRunOther    = errors.New("the run belongs to another playbook")
	ErrRunFull     = errors.New("the run holds as many events as it may")
	// ErrRunPlugin is what the mirror route is refused with for a `plugin` run: two sources of the marks never exist.
	ErrRunPlugin = errors.New("this run is the plugin's: its marks go to the marks route, not to the mirror")
	// ErrTooManyRuns is what a new run is refused with when its playbook holds as many runs as it may.
	ErrTooManyRuns = errors.New("the playbook holds as many runs as it may")
)

// RunGap carries the next seq the run expects.
type RunGap struct{ Next int }

func (g RunGap) Error() string { return "the next seq expected is " + strconv.Itoa(g.Next) }

// RunConflict names the seq of the stored event that differs, and the next seq the run expects.
type RunConflict struct{ Seq, Next int }

func (c RunConflict) Error() string {
	return ErrRunConflict.Error() + " (seq " + strconv.Itoa(c.Seq) + ")"
}
func (c RunConflict) Unwrap() error { return ErrRunConflict }

const (
	maxRunEvents   = 5000 // events one run holds
	maxRunsOf      = 200  // runs one playbook name holds
	maxBatch       = 500  // events one request carries
	maxRunField    = 200  // length of the short fields
	maxRunLong     = 4000 // length of a proof or a reason
	maxRunBody     = 2 << 20
	maxRunIDLength = 64
)

// evShape is what a journal line's ev looks like. The plugin does not list the ev values of the tool: a line it does not know is
// kept as it is and the fold passes it by, so a newer tool never stalls the mirror.
var evShape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// validRunID: a lower-case id the tool makes once per execution.
func validRunID(id string) bool {
	if len(id) < 8 || len(id) > maxRunIDLength {
		return false
	}
	for i, c := range id {
		ok := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' && i > 0
		if !ok {
			return false
		}
	}
	return true
}

// badEvent says what is wrong with one event; "" when it is fine. Lengths count characters, as the tool's cut does; a control
// character other than a line feed or a tab is refused (PostgreSQL refuses a NUL in text, and the rest is noise).
func badEvent(e RunEvent) string {
	if !evShape.MatchString(e.Ev) {
		return "the ev is not a word: " + strconv.Quote(clip(e.Ev, 40))
	}
	if e.Seq < 0 {
		return "negative seq"
	}
	if !(e.TS >= 0 && e.TS < 1e11) { // also false for NaN
		return "bad ts"
	}
	for name, v := range map[string]string{"t": e.T, "step": e.Step, "by": e.By, "sid": e.SID, "sha": e.SHA, "sfp": e.SFP, "via": e.Via,
		"as": e.As, "value": e.Value, "what": e.What, "how": e.How, "op": e.Op} {
		if utf8.RuneCountInString(v) > maxRunField {
			return name + " is too long"
		}
		if hasControl(v) {
			return name + " has a control character"
		}
	}
	if utf8.RuneCountInString(e.Proof) > maxRunLong || utf8.RuneCountInString(e.Why) > maxRunLong {
		return "proof or why is too long"
	}
	if hasControl(e.Proof) || hasControl(e.Why) {
		return "proof or why has a control character"
	}
	return ""
}

func hasControl(s string) bool {
	for _, r := range s {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f {
			return true
		}
	}
	return false
}

// clip cuts s to at most n bytes, never inside a character (a text cut inside one is not text PostgreSQL stores).
func clip(s string, n int) string {
	if n < 0 {
		n = 0
	}
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// ── the fold: plan_store.fold of the tool, ported (the two are kept equal by tests/vectors/run-fold.json) ──────────────────

// Holder is who started or took a step that several performers share.
type Holder struct {
	By string `json:"by"`
	As string `json:"as"`
}

// LoopState is one loop of a run: the pass it is in and its phase (check, body, ended, fused).
type LoopState struct {
	Iter  int    `json:"iter"`
	Phase string `json:"phase"`
}

// Fold is the state of a run's steps. Steps are keyed by their number as text.
type Fold struct {
	AgreedSHA string               `json:"agreed_sha"` // "" when no approve was given
	Agreed    bool                 `json:"agreed"`
	Current   bool                 `json:"current"`
	Marks     map[string]string    `json:"marks"`
	Rounds    map[string]int       `json:"rounds"`
	Why       map[string]string    `json:"why"`
	Started   map[string]float64   `json:"started"`
	Status    string               `json:"status"`
	Decided   map[string]string    `json:"decided"`
	Holder    map[string]Holder    `json:"holder"`
	Loops     map[string]LoopState `json:"loops,omitempty"`
	// Attempts, Variants and AttemptOpen hold the attempt state of a plan that has variant steps; nil when it has none.
	Attempts    map[string]int    `json:"attempts,omitempty"`
	Variants    map[string]string `json:"variant,omitempty"`
	AttemptOpen map[string]bool   `json:"attempt_open,omitempty"`
	// Finished says a draft run has its completion record under the current frame digest (D16).
	Finished bool `json:"finished,omitempty"`
	// Marked is who made, and when, the line that set each step's mark as the fold counted it; a line the fold passed by is not
	// here. It is a reading of this port only (the tool's fold keeps no such thing), so the vectors do not hold it.
	Marked map[string]Mark `json:"-"`
}

// Mark is the line that set a step's mark.
type Mark struct {
	By string
	TS float64
	Ev string
}

func anyStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	}
	return ""
}

func stepMap(s Step, key string) map[string]any {
	m, _ := s[key].(map[string]any)
	return m
}

// performerCount is len(plan_format.performers(who)): a name with a comma lists several performers.
func performerCount(who string) int {
	if strings.Contains(who, ",") {
		return strings.Count(who, ",") + 1
	}
	return 1
}

func isIn(v string, list ...string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

func loopStepsOf(steps []Step, c string) []string {
	for _, s := range steps {
		if StepNum(s) == c {
			if cfg, ok := s["loop"].(map[string]any); ok {
				if body, ok := cfg["body"].([]any); ok {
					out := make([]string, 0, len(body))
					for _, x := range body {
						out = append(out, anyStr(x))
					}
					return out
				}
			}
			return nil
		}
	}
	return nil
}

// FoldRun turns a run's events into the state of its steps, as plan_store.fold does for the journal. currentSHA is the digest
// of the content the run is read against.
func FoldRun(steps []Step, recs []RunEvent, currentSHA string, mode ...string) Fold {
	return FoldRunWith(steps, recs, currentSHA, nil, mode...)
}

// FoldRunWith is FoldRun with the steps whose marks of an earlier digest a re-agreement of a flexible or draft playbook dropped
// (design.md, D6): a record of another digest is not kept for such a step. dropped nil — none (strict, or never re-agreed).
// In mode draft the records are first filtered by the step revisions (D13, D14): a mark counts only under its step's
// current revision and after a revision change that dropped the step.
func FoldRunWith(steps []Step, recs []RunEvent, currentSHA string, keepDropped dropsBySHA, mode ...string) Fold {
	if len(mode) > 0 && mode[0] == "draft" {
		recs = draftFilterRecs(recs)
	}
	byNum := map[string]Step{}
	fps := map[string]string{}
	varSteps := map[string]bool{}
	f := Fold{Marks: map[string]string{}, Rounds: map[string]int{}, Why: map[string]string{}, Started: map[string]float64{},
		Decided: map[string]string{}, Holder: map[string]Holder{}, Marked: map[string]Mark{}}
	hasLoops := false
	for _, s := range steps {
		n := StepNum(s)
		byNum[n] = s
		fps[n] = Fingerprint(s, mode...)
		if len(stepVariants(s)) > 0 {
			varSteps[n] = true
		}
		if s["kind"] == "recovery" { // a recovery step is off until a failure sends there
			f.Marks[n] = "off"
		} else {
			f.Marks[n] = "wait"
		}
		f.Rounds[n], f.Why[n], f.Started[n] = 0, "", 0
		if asString(s["kind"]) == "while" {
			if cfg, ok := s["loop"].(map[string]any); ok {
				hasLoops = true
				if f.Loops == nil {
					f.Loops = map[string]LoopState{}
				}
				if anyStr(cfg["mode"]) == "do" {
					f.Loops[n] = LoopState{Iter: 1, Phase: "body"}
				} else {
					f.Loops[n] = LoopState{Iter: 0, Phase: "check"}
				}
			}
		}
	}
	allStarts := map[string]int{}
	rollbackAttempt := map[string]int{}
	rollbackVariant := map[string]string{}
	if len(varSteps) > 0 {
		f.Attempts, f.Variants, f.AttemptOpen = map[string]int{}, map[string]string{}, map[string]bool{}
		for n := range varSteps {
			f.Attempts[n], f.Variants[n], f.AttemptOpen[n] = 0, "", false
		}
	}
	applyBranches := func() {
		for _, s := range steps { // the branch not taken (an outer one skipped — this one too; ifs precede their bodies)
			n := StepNum(s)
			b, _ := s["branch"].([]any)
			if len(b) == 2 && f.Marks[n] == "wait" {
				ifid, side := anyStr(b[0]), anyStr(b[1])
				want := "no"
				if side == "then" {
					want = "yes"
				}
				if d, taken := f.Decided[ifid]; f.Marks[ifid] == "skip" || (taken && d != want) {
					f.Marks[n] = "skip"
				}
			}
		}
	}
	resetPass := func(c string) {
		for _, b := range loopStepsOf(steps, c) {
			if asString(byNum[b]["kind"]) == "recovery" {
				f.Marks[b] = "off"
			} else {
				f.Marks[b] = "wait"
			}
			f.Why[b], f.Started[b], f.Rounds[b] = "", 0, 0
			delete(f.Holder, b)
			delete(f.Decided, b)
			delete(f.Marked, b)
			if varSteps[b] {
				f.AttemptOpen[b] = false
				rollbackAttempt[b], rollbackVariant[b] = 0, ""
			}
		}
		f.Marks[c], f.Why[c], f.Started[c], f.Rounds[c] = "wait", "", 0, 0
		delete(f.Holder, c)
		delete(f.Decided, c)
		delete(f.Marked, c)
	}
	fuse := func(c string) {
		s := byNum[c]
		st := f.Loops[c]
		st.Phase = "fused"
		f.Loops[c] = st
		ifNot := stepMap(s, "if_not")
		kind := anyStr(ifNot["kind"])
		maxN, _ := s["loop"].(map[string]any)["max"].(int)
		tail := ""
		if t := anyStr(ifNot["text"]); t != "" {
			tail = ": " + t
		}
		switch kind {
		case "rollback":
			f.Marks[c], f.Why[c] = "rollback", fmt.Sprintf("max %d passes reached%s", maxN, tail)
		case "run":
			target := anyStr(ifNot["run"])
			f.Marks[c], f.Why[c] = "stop", fmt.Sprintf("max %d passes reached → recovery %s", maxN, target)
			if f.Marks[target] == "off" {
				f.Marks[target] = "wait"
			}
		case "stop":
			f.Marks[c], f.Why[c] = "stop", fmt.Sprintf("max %d passes reached%s", maxN, tail)
		default:
			f.Marks[c], f.Why[c] = "stop", fmt.Sprintf("max %d passes reached: a person decides", maxN)
		}
		delete(f.Holder, c)
	}
	settleLoops := func() {
		for _, s := range steps {
			c := StepNum(s)
			info, ok := f.Loops[c]
			if !ok {
				continue
			}
			if f.Marks[c] == "skip" {
				info.Phase = "ended"
				f.Loops[c] = info
				continue
			}
			if info.Phase != "body" {
				continue
			}
			body := loopStepsOf(steps, c)
			allDone := len(body) > 0
			for _, b := range body {
				if !isIn(f.Marks[b], "done", "skip") {
					allDone = false
					break
				}
			}
			if !allDone {
				continue
			}
			maxN, _ := s["loop"].(map[string]any)["max"].(int)
			if info.Iter < maxN {
				resetPass(c)
				info.Phase = "check"
				f.Loops[c] = info
			} else {
				fuse(c)
			}
		}
	}
	progressed := false          // a loop event moved its own step: a pass ran while the marks may be back to wait
	dropped := map[string]bool{} // a loop whose body completion belongs to an edited step (dropped by its fingerprint)
	var agreed *RunEvent
	finished := false
	for i := range recs {
		if recs[i].Ev == "approve" {
			agreed = &recs[i]
		}
		if recs[i].Ev == "finish" && recs[i].SHA == currentSHA {
			finished = true
		}
	}
	if agreed != nil {
		f.Agreed, f.AgreedSHA = true, agreed.SHA
		f.Current = agreed.SHA == currentSHA
		f.Finished = finished
		for _, r := range recs {
			n, ev := r.Step, r.Ev
			s, ok := byNum[n]
			if !ok {
				continue
			}
			if varSteps[n] && ev == "start" {
				allStarts[n]++
			}
			if !recKept(r, agreed.SHA, fps[n], keepDropped, n) {
				if varSteps[n] && ev == "start" && !f.AttemptOpen[n] {
					f.Attempts[n] = allStarts[n]
				}
				if isIn(ev, "done", "skip") {
					if cond, ok := s["loop"].(string); ok {
						if info, has := f.Loops[cond]; has && info.Phase == "body" {
							dropped[cond] = true
						}
					}
				}
				continue // edited and re-agreed: only a step of the same text keeps its marks
			}
			who, _ := s["who"].(string)
			listed := performerCount(who) > 1
			h, held := f.Holder[n]
			if listed && isIn(ev, "done", "fail", "stop", "rolled-back", "wait", "skip") && held && isIn(f.Marks[n], "run", "rollback") && r.As != h.As {
				continue // a step with several performers: only its holder marks it
			}
			if ev == "start" && f.Marks[n] == "run" {
				continue // the first start holds the step
			}
			if ev == "take" {
				if listed && isIn(f.Marks[n], "run", "rollback") {
					f.Holder[n] = Holder{By: r.By, As: r.As}
					f.Started[n] = r.TS
					f.Marked[n] = Mark{By: r.By, TS: r.TS, Ev: ev}
				}
				continue
			}
			if varSteps[n] {
				if ev == "variant" {
					continue // a preliminary choice: no step mark changes
				}
				if isIn(ev, "done", "fail", "wait", "rolled-back") {
					ok := false
					if ev == "rolled-back" {
						ok = f.Marks[n] == "rollback" && r.Attempt == rollbackAttempt[n] && r.Value == rollbackVariant[n]
					} else {
						ok = f.AttemptOpen[n] && r.Attempt == f.Attempts[n] && r.Value == f.Variants[n]
					}
					if !ok {
						continue // a mark of another attempt or variant, or a rollback of another attempt, is refused
					}
				}
			}
			if _, done := f.Decided[n]; ev == "decide" && done {
				if asString(s["kind"]) != "while" || !dropped[n] {
					continue // the first decision of a condition stands
				}
			}
			if ev == "stand-wait" {
				if info, ok := f.Loops[n]; ok && asString(s["kind"]) == "while" && info.Phase == "fused" {
					resetPass(n)
					info.Iter, info.Phase = 0, "check"
					f.Loops[n] = info
					progressed = true
				}
				if hasLoops {
					applyBranches()
					settleLoops()
				}
				continue
			}
			switch ev {
			case "start":
				if f.Marks[n] == "wait" {
					f.Why[n] = ""
				}
				f.Marks[n], f.Started[n], f.Holder[n] = "run", r.TS, Holder{By: r.By, As: r.As}
				if varSteps[n] {
					f.Attempts[n] = allStarts[n]
					f.Variants[n] = r.Value
					f.AttemptOpen[n] = true
					rollbackAttempt[n], rollbackVariant[n] = 0, ""
				}
			case "wait":
				f.Marks[n], f.Why[n], f.Started[n] = "wait", r.Why, 0
				delete(f.Holder, n)
				if varSteps[n] {
					f.AttemptOpen[n] = false
					rollbackAttempt[n], rollbackVariant[n] = 0, ""
				}
			case "skip":
				f.Marks[n], f.Why[n] = "skip", r.Why
				delete(f.Holder, n)
				if varSteps[n] {
					f.AttemptOpen[n] = false
				}
			case "done":
				f.Marks[n], f.Why[n] = "done", r.Proof
				if varSteps[n] {
					f.AttemptOpen[n] = false
				}
			case "stop":
				f.Marks[n], f.Why[n] = "stop", r.Why
				if varSteps[n] {
					f.AttemptOpen[n] = false
				}
			case "rolled-back":
				why := r.Why
				if why == "" {
					why = f.Why[n]
				}
				f.Marks[n], f.Why[n] = "stop", "rolled back: "+why
				if varSteps[n] {
					f.AttemptOpen[n] = false
					rollbackAttempt[n], rollbackVariant[n] = 0, ""
				}
			case "decide":
				if asString(s["kind"]) == "while" {
					info, ok := f.Loops[n]
					if !ok || info.Phase != "check" {
						// after a re-agreement an edited body step may have lost the done marks of its pass; a kept decision
						// of the condition that follows then starts the next pass
						allWait := ok && info.Phase == "body" && f.Marks[n] == "done" && f.Decided[n] == "yes" && dropped[n]
						if allWait {
							for _, b := range loopStepsOf(steps, n) {
								if !isIn(f.Marks[b], "wait", "off") {
									allWait = false
									break
								}
							}
						}
						if allWait {
							resetPass(n)
							info.Iter++
							info.Phase = "body"
							f.Loops[n] = info
							f.Marks[n], f.Why[n] = "done", "yes: "+r.Proof
							f.Decided[n] = "yes"
							delete(dropped, n)
						} else {
							if hasLoops {
								applyBranches()
								settleLoops()
							}
							continue
						}
					} else if r.Value == "yes" {
						info.Iter++
						info.Phase = "body"
						f.Loops[n] = info
						f.Marks[n], f.Why[n] = "done", "yes: "+r.Proof
						f.Decided[n] = "yes"
					} else {
						info.Phase = "ended"
						f.Loops[n] = info
						f.Marks[n], f.Why[n] = "done", "no: "+r.Proof
						f.Decided[n] = "no"
						for _, b := range loopStepsOf(steps, n) {
							if f.Marks[b] == "wait" {
								f.Marks[b], f.Why[b] = "skip", "the loop ended"
							}
						}
					}
				} else {
					f.Marks[n], f.Why[n] = "done", r.Value+": "+r.Proof
					f.Decided[n] = r.Value
				}
			case "fail":
				ifNot := stepMap(s, "if_not")
				kind := anyStr(ifNot["kind"])
				limit, _ := ifNot["n"].(int)
				f.Why[n] = r.Why
				if varSteps[n] {
					if kind == "rollback" {
						rollbackAttempt[n], rollbackVariant[n] = f.Attempts[n], f.Variants[n]
					}
					f.AttemptOpen[n] = false
				}
				switch kind {
				case "run":
					target := anyStr(ifNot["run"])
					f.Marks[n], f.Why[n] = "stop", "failed → recovery "+target+": "+f.Why[n]
					if f.Marks[target] == "off" {
						f.Marks[target] = "wait"
					}
				case "fix":
					f.Rounds[n]++
					if f.Rounds[n] > limit {
						f.Marks[n], f.Why[n] = "stop", fmt.Sprintf("%d rounds, limit %d: %s", f.Rounds[n], limit, f.Why[n])
					} else {
						f.Marks[n] = "wait"
					}
				case "rollback":
					f.Marks[n] = "rollback"
				default:
					f.Marks[n] = "stop"
				}
			}
			if isIn(ev, "start", "done", "stop", "rolled-back", "decide", "fail", "wait", "skip") {
				f.Marked[n] = Mark{By: r.By, TS: r.TS, Ev: ev}
			}
			if hasLoops {
				if _, body := s["loop"].(string); asString(s["kind"]) == "while" || body {
					progressed = true
				}
				applyBranches()
				settleLoops()
			}
		}
	}
	applyBranches()
	anyMark := func(in ...string) bool {
		for _, m := range f.Marks {
			if isIn(m, in...) {
				return true
			}
		}
		return false
	}
	allDone := len(f.Marks) > 0
	for _, m := range f.Marks {
		if !isIn(m, "done", "skip", "off") {
			allDone = false
		}
	}
	switch {
	case !f.Agreed:
		f.Status = "draft"
	case anyMark("stop"):
		f.Status = "stopped"
	case !f.Current:
		f.Status = "changed"
	case f.Finished:
		f.Status = "done"
	case allDone:
		f.Status = "done"
	case progressed || anyMark("run", "done", "rollback", "skip"):
		f.Status = "running"
	default:
		f.Status = "agreed"
	}
	return f
}

// ── what a page reads of a run ───────────────────────────────────────────────────────────────────────────────────

// StepState is one step of a run as the page shows it.
type StepState struct {
	Num     string         `json:"num"`
	What    string         `json:"what"`
	Who     string         `json:"who"`
	Mark    string         `json:"mark"`
	By      string         `json:"by,omitempty"`      // who marked it last (or holds it)
	At      float64        `json:"at,omitempty"`      // when, by the tool's clock
	Why     string         `json:"why,omitempty"`     // the proof or the reason
	Round   int            `json:"round,omitempty"`   // failed fix rounds
	Require string         `json:"require,omitempty"` // the step's require text, as the playbook writes it
	Confirm string         `json:"confirm,omitempty"` // "yes" for a Confirm step
	Group   string         `json:"group,omitempty"`   // the loop group of a Confirm step (`for ... confirm:`)
	Say     string         `json:"say,omitempty"`     // the step's say text, when the plan gives one
	Do      string         `json:"do,omitempty"`      // the step's do text (a Confirm step only)
	Ensure  string         `json:"ensure,omitempty"`  // the step's ensure text (a Confirm step only)
	Else    map[string]any `json:"else,omitempty"`    // the step's else as the parser gives it (a Confirm step only): kind, n, text, run
	Iter    int            `json:"iter,omitempty"`    // the pass of a step in a loop (1-based; absent before the first pass)
	// Variants are the names a step with variants declares (sorted); Attempt and Variant are its current attempt and its
	// chosen variant (design.md, D7).
	Variants []string `json:"variants,omitempty"`
	Attempt  int      `json:"attempt,omitempty"`
	Variant  string   `json:"variant,omitempty"`
	Choice   string   `json:"choice,omitempty"`
}

// stepCalled is a step as people read it: its number and, when the plan gives one, its `say:` line — `0100-roll — Roll the
// release` (a step without a say is its number alone; D61 of docs/decisions.md).
func stepCalled(s Step) string {
	if say := strings.TrimSpace(asString(s["say"])); say != "" {
		return StepNum(s) + " — " + say
	}
	return StepNum(s)
}

// stepCalledIn is stepCalled for the step `num` of a plan; a step not found is its number alone.
func stepCalledIn(steps []Step, num string) string {
	if s := stepByNum(steps, num); s != nil {
		return stepCalled(s)
	}
	return num
}

// loopCfg is the loop configuration of a condition step.
func loopCfg(s Step) (map[string]any, bool) {
	m, ok := s["loop"].(map[string]any)
	return m, ok
}

// loopWaitText says why the phase of a loop keeps the step from being marked now ("" when it does not), as plan_store.loop_wait.
func loopWaitText(steps []Step, f Fold, s Step) string {
	num := StepNum(s)
	loops := f.Loops
	lp := s["loop"]
	if asString(s["kind"]) == "while" {
		if _, ok := lp.(map[string]any); !ok {
			return ""
		}
		info, has := loops[num]
		phase := ""
		if has {
			phase = info.Phase
		}
		switch phase {
		case "check":
			return ""
		case "body":
			return fmt.Sprintf("%s is a condition: the body of the loop goes first", num)
		default:
			return fmt.Sprintf("%s is a condition: it is decided between passes", num)
		}
	}
	loop, ok := lp.(string)
	if !ok {
		if after, ok := s["after"].([]any); ok {
			for _, a := range after {
				cond := stepByNum(steps, anyStr(a))
				if cond != nil && asString(cond["kind"]) == "while" && f.Marks[anyStr(a)] == "done" {
					info, has := loops[anyStr(a)]
					if !has || info.Phase != "ended" {
						return fmt.Sprintf("step %s waits for the loop %s: the loop is still going", num, anyStr(a))
					}
				}
			}
		}
		return ""
	}
	info, has := loops[loop]
	phase := ""
	if has {
		phase = info.Phase
	}
	switch phase {
	case "body":
		if cond := stepByNum(steps, loop); cond != nil {
			if cfg, ok := loopCfg(cond); ok && anyStr(cfg["mode"]) == "do" {
				if after, ok := cond["after"].([]any); ok {
					for _, a := range after {
						if !isIn(f.Marks[anyStr(a)], "done", "skip") {
							return fmt.Sprintf("step %s waits for the loop %s: its condition waits for step %s", num, loop, anyStr(a))
						}
					}
				}
			}
		}
		return ""
	case "check":
		return fmt.Sprintf("step %s waits for the loop %s: between passes — the loop decides first", num, loop)
	case "fused":
		return fmt.Sprintf("step %s waits for the loop %s: the loop reached its max and a person decides", num, loop)
	default:
		return fmt.Sprintf("step %s waits for the loop %s: the loop ended", num, loop)
	}
}

// stepWaitsFor says whether a step waits now: its after not done or skipped, or the phase of its loop.
func stepWaitsFor(steps []Step, f Fold, s Step) bool {
	if after, ok := s["after"].([]any); ok {
		for _, a := range after {
			if !isIn(f.Marks[anyStr(a)], "done", "skip") {
				return true
			}
		}
	}
	return loopWaitText(steps, f, s) != ""
}

// stepReady is plan_store.step_ready: waiting and all it waits for is met.
func stepReady(steps []Step, f Fold, s Step) bool {
	return f.Marks[StepNum(s)] == "wait" && !stepWaitsFor(steps, f, s)
}

// fusedLoopNoElse is the condition of a fused loop with no else whose max is reached ("" when there is none), and its max.
func fusedLoopNoElse(steps []Step, f Fold) (string, int) {
	for _, s := range steps {
		if asString(s["kind"]) != "while" {
			continue
		}
		n := StepNum(s)
		info, ok := f.Loops[n]
		if !ok || info.Phase != "fused" || f.Marks[n] != "stop" {
			continue
		}
		if m := stepMap(s, "if_not"); m != nil && anyStr(m["kind"]) != "" {
			continue
		}
		cfg, _ := loopCfg(s)
		maxN, _ := cfg["max"].(int)
		return n, maxN
	}
	return "", 0
}

// RunView is a run with what is derived from its events: the state (running, done, stopped, failed), the step in hand and who
// has it, and since when.
type RunView struct {
	Run
	State        string  `json:"state"`
	Status       string  `json:"status"` // the fold's own word: draft, changed, agreed, running, stopped, done
	Current      string  `json:"current_step,omitempty"`
	CurrentWhat  string  `json:"current_what,omitempty"`
	CurrentWho   string  `json:"current_who,omitempty"` // who the plan names for the step
	CurrentBy    string  `json:"current_by,omitempty"`  // who holds it when it runs
	WaitingSince float64 `json:"waiting_since,omitempty"`
	// MayCancel says the viewer may ask for the card that cancels this run (D74); the page shows "Request cancel…" only then.
	MayCancel bool `json:"may_cancel"`
	// Stale says the run is not over and has had no line for the StaleAfter setting (D75): a view for the lists, the run's state is unchanged.
	Stale bool `json:"stale,omitempty"`
	// Abandoned says a stale run is only mirrored: the machine that kept it has not sent a line for the StaleAfter setting, the plugin cannot end it and no card
	// is asked about it (D83). A view like Stale, written nowhere.
	Abandoned bool `json:"abandoned,omitempty"`
	// QueuePosition and QueueLength say "position 2 of 3 for <lock>" of a run that waits for its lock (design.md, Decision 21).
	QueuePosition int `json:"queue_position,omitempty"`
	QueueLength   int `json:"queue_length,omitempty"`
	// Strip is one small segment for each step, in the plan's order: what the list draws as the run's mini strip. Only the step's id and
	// state go into it (no text, no proof), so the list stays small.
	Strip []StripStep `json:"strip,omitempty"`
}

// StripStep is one segment of a run's strip: the step's id as the run page names it, and its state: done, running (it runs or is held),
// waiting (it is the step in hand and is not taken), pending (it comes later), failed or stopped, skipped, off (a recovery step nothing
// has sent to).
type StripStep struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// stripState is the state word of a step with the mark it has; current says it is the step in hand; ev is the line that put a stop mark.
func stripState(mark string, current bool, ev string) string {
	switch mark {
	case "done":
		return "done"
	case "run", "rollback":
		return "running"
	case "stop":
		if ev == "fail" {
			return "failed"
		}
		return "stopped"
	case "skip":
		return "skipped"
	case "off":
		return "off"
	}
	if current {
		return "waiting"
	}
	return "pending"
}

// RunDetail is the page of a run: the head, the steps and the events.
type RunDetail struct {
	RunView
	Steps  []StepState `json:"steps"`
	Events []RunEvent  `json:"events"`
	// CurrentSay is the say of the step in hand, when the plan gives it one (D91); the lists read current_what instead.
	CurrentSay string `json:"current_say,omitempty"`
	// CurrentWhoKind is "person" when the step in hand's who resolves to a person account (not a bot), and "" for a role or an
	// unknown actor (D91); the page writes `<name> (person)` versus `<name> (role)`.
	CurrentWhoKind string `json:"current_who_kind,omitempty"`
	// Timeline merges the marks with the plugin's own events, oldest first (design.md, Decision 28); MayPing says the viewer may press Ping now.
	Timeline []TimelineEntry `json:"timeline"`
	MayPing  bool            `json:"may_ping"`
	// CancelCard is the card a person asked the plugin for to cancel the run, while it can still be pressed (Decision 46); "" when there is none.
	CancelCard string `json:"cancel_card,omitempty"`
	// ReagreeCard is the open card that asks to re-agree the run to a newer version of its playbook (D57); "" when there is none.
	ReagreeCard string `json:"reagree_card,omitempty"`
	// PrevRun and NextRun are the runs of the same playbook that began just before and just after this one ("" when there is none).
	PrevRun string `json:"prev_run,omitempty"`
	NextRun string `json:"next_run,omitempty"`
	// ExplanationsVersion names a newer version with the same contract and other explanations (D5), 0 when there is none.
	ExplanationsVersion int    `json:"explanations_version,omitempty"`
	PlaybookLink        string `json:"playbook_link,omitempty"`
	// Mode is the agreement mode of the run's version ("flexible" or ""); CurrentVariant and CurrentAttempt are the chosen
	// variant and the attempt of the step in hand (design.md, D7, D9).
	Mode           string `json:"mode,omitempty"`
	CurrentVariant string `json:"current_variant,omitempty"`
	CurrentAttempt int    `json:"current_attempt,omitempty"`
	CurrentChoice  string `json:"current_choice,omitempty"`
	// Frame is the frame of a Mode: draft playbook (D12), as the version carries it.
	Frame map[string]any `json:"frame,omitempty"`
}

// foldRecords are the lines a fold reads: the server's agreement stands in for the local approve records, which are left out.
func foldRecords(evs []RunEvent, agreement string) []RunEvent {
	recs := make([]RunEvent, 0, len(evs)+1)
	if agreement != "" {
		recs = append(recs, RunEvent{Ev: "approve", SHA: agreement, Via: "edge-card"})
	}
	for _, e := range evs {
		if e.Ev != "approve" { // the agreement of a shared playbook is the server's
			recs = append(recs, e)
		}
	}
	return recs
}

// derive reads a run. steps is the plan of the version it runs on (nil when the plan cannot be read); digest is that version's
// digest and agreement the digest the server holds an agreement of ("" when none): it stands in for the local approve
// records, exactly as the tool's `overlay` does for a shared playbook.
func derive(r Run, steps []Step, evs []RunEvent, digest, agreement string, mode ...string) RunDetail {
	return deriveWith(r, steps, evs, digest, agreement, nil, mode...)
}

// deriveWith is derive with the steps a re-agreement dropped the marks of (design.md, D6).
func deriveWith(r Run, steps []Step, evs []RunEvent, digest, agreement string, dropped dropsBySHA, mode ...string) RunDetail {
	recs := foldRecords(evs, agreement)
	f := FoldRunWith(steps, recs, digest, dropped, mode...)
	md := ""
	if len(mode) > 0 {
		md = mode[0]
	}
	d := RunDetail{RunView: RunView{Run: r, Status: f.Status}, Steps: []StepState{}, Events: evs, Mode: md}
	for _, s := range steps {
		n := StepNum(s)
		what, _ := s["what"].(string)
		who, _ := s["who"].(string)
		st := StepState{Num: n, What: what, Who: who, Mark: f.Marks[n], Why: f.Why[n], Round: f.Rounds[n], Require: asString(s["require"])}
		if names := variantNames(s); len(names) > 0 {
			st.Variants = names
			ra := roundAttemptOf(steps, recs, digest, n, md, dropped)
			if ra.Open {
				st.Attempt = ra.Attempt
				st.Variant = ra.Variant
			} else {
				st.Choice = ra.Choice
			}
		}
		if lp, ok := s["loop"].(string); ok {
			st.Iter = f.Loops[lp].Iter
		} else if asString(s["kind"]) == "while" {
			st.Iter = f.Loops[n].Iter
		}
		if m, ok := f.Marked[n]; ok && f.Marks[n] != "off" && (f.Marks[n] != "wait" || m.Ev == "wait") {
			st.By, st.At = m.By, m.TS
		}
		if h, ok := f.Holder[n]; ok && f.Marks[n] == "run" && h.By != "" {
			st.By = h.By
		}
		d.Steps = append(d.Steps, st)
	}
	d.State = "running"
	if r.Phase == PhaseStood { // a mark returns it to running (design.md, Decision 25)
		d.State = PhaseStood
	}
	if notStarted(r.Phase) { // a run that has not begun is what its rule put it in: the fold of its marks says nothing yet
		d.State = r.Phase
	}
	switch f.Status {
	case "done":
		d.State = "done"
	case "stopped":
		d.State = "stopped"
		for n, m := range f.Marks {
			if m == "stop" && f.Marked[n].Ev == "fail" {
				d.State = "failed"
			}
		}
		if r.Phase == PhaseStood {
			if c, _ := fusedLoopNoElse(steps, f); c != "" {
				d.State = PhaseStood
			}
		}
	}
	if r.Phase == PhaseCancelled { // a person ended the run as a whole: whatever its marks say, it is cancelled
		d.State = PhaseCancelled
	}
	// the step in hand: the one that runs, else the first that waits and has its predecessors done
	ready := func(s Step) bool {
		return stepReady(steps, f, s)
	}
	var cur Step
	for _, s := range steps {
		if r.Phase != PhaseCancelled && isIn(f.Marks[StepNum(s)], "run", "rollback") {
			cur = s
			break
		}
	}
	if cur == nil && (d.State == "running" || d.State == PhaseStood) && !notStarted(r.Phase) {
		for _, s := range steps {
			if ready(s) {
				cur = s
				break
			}
		}
	}
	// a recovery step a failure sent the run to is in hand though the failed step stopped the run
	if cur == nil && d.State != PhaseCancelled && !notStarted(r.Phase) {
		for _, s := range steps {
			if asString(s["kind"]) == "recovery" && f.Marks[StepNum(s)] == "wait" && ready(s) {
				cur = s
				break
			}
		}
	}
	if cur != nil {
		n := StepNum(cur)
		d.Current = n
		d.CurrentWhat, _ = cur["what"].(string)
		d.CurrentSay = asString(cur["say"])
		d.CurrentWho, _ = cur["who"].(string)
		if i := slices.IndexFunc(d.Steps, func(x StepState) bool { return x.Num == n }); i >= 0 {
			d.CurrentVariant = d.Steps[i].Variant
			d.CurrentAttempt = d.Steps[i].Attempt
			d.CurrentChoice = d.Steps[i].Choice
		}
		if isIn(f.Marks[n], "run", "rollback") {
			d.CurrentBy = f.Holder[n].By
			d.WaitingSince = f.Started[n]
		} else { // it waits since its last wait mark, else its predecessors were done, or since the run began
			since := float64(r.StartedAt)
			after, _ := cur["after"].([]any)
			for _, a := range after {
				if m, ok := f.Marked[anyStr(a)]; ok && m.TS > since && isIn(m.Ev, "done", "decide") {
					since = m.TS
				}
			}
			if m, ok := f.Marked[n]; ok && m.Ev == "wait" {
				since = m.TS
			}
			d.WaitingSince = since
		}
	}
	for _, s := range steps {
		n := StepNum(s)
		st := stripState(f.Marks[n], d.Current == n, f.Marked[n].Ev)
		if r.Phase == PhaseCancelled && st == "running" { // a person ended the run: nothing in it goes on
			st = "stopped"
		}
		d.Strip = append(d.Strip, StripStep{ID: n, State: st})
	}
	return d
}
