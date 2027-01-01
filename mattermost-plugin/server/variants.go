package main

import (
	"sort"
	"strings"
)

// The variants of a step of a flexible playbook and the round/attempt derivation of design.md, D7 (D99). The rule is the
// same as the tool's plan_store.round_attempt; tests/vectors/variants-rounds.json holds the cases both run.

// stepVariants is the `variants` map of a step: {name: {"do": ..., "ensure": ...}} (nil when the step has none).
func stepVariants(s Step) map[string]map[string]any {
	raw, ok := s["variants"].(map[string]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	out := make(map[string]map[string]any, len(raw))
	for name, v := range raw {
		if m, ok := v.(map[string]any); ok {
			out[name] = m
		} else {
			out[name] = map[string]any{}
		}
	}
	return out
}

// variantNames is the names a step declares in source order (the parser keeps it beside the map in `_variants_order`); a
// step built by hand falls back to the sorted map keys.
func variantNames(s Step) []string {
	vs := stepVariants(s)
	switch ord := s["_variants_order"].(type) {
	case []string:
		if len(ord) == len(vs) {
			return append([]string(nil), ord...)
		}
	case []any:
		if len(ord) == len(vs) {
			out := make([]string, 0, len(ord))
			for _, x := range ord {
				if name, ok := x.(string); ok {
					out = append(out, name)
				}
			}
			if len(out) == len(vs) {
				return out
			}
		}
	}
	out := make([]string, 0, len(vs))
	for n := range vs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func variantNamesText(s Step) string { return strings.Join(variantNames(s), ", ") }

func variantDeclared(s Step, name string) bool {
	_, ok := stepVariants(s)[name]
	return ok
}

// variantText is a variant's `do` or `ensure`.
func variantText(s Step, name, key string) string {
	if v, ok := stepVariants(s)[name]; ok {
		return asString(v[key])
	}
	return ""
}

// RoundState is the round and attempt of one step: the round number, the ordinal of the step's starts in the run, whether
// the attempt is open, its variant, a preliminary choice waiting for the next start in the same round and, after a failure
// into rollback, the attempt and variant that failed.
type RoundState struct {
	Round           int
	Attempt         int
	Open            bool
	Variant         string
	Choice          string
	RollbackAttempt int
	RollbackVariant string
}

// dropsBySHA is the steps whose marks of each earlier digest a re-agreement of a flexible or draft playbook drops (D6,
// D101): earlier digest -> step -> dropped. A digest with a nil set drops every step; a digest absent for a record of that
// digest fails closed as dropped.
type dropsBySHA map[string]map[string]bool

func (d dropsBySHA) dropped(sha, num string) bool {
	if d == nil {
		return false
	}
	set, ok := d[sha]
	if !ok || set == nil {
		return true
	}
	return set[num]
}

// recKept is the one rule the fold and the round/attempt derivation use for a record of step num: a record of the current
// digest stays; a record of another digest stays only when the step's fingerprint is unchanged and the D6 carry keeps it.
func recKept(r RunEvent, digest, fp string, dropped dropsBySHA, num string) bool {
	if r.SHA == digest {
		return true
	}
	if r.SFP != fp {
		return false
	}
	if dropped != nil {
		return !dropped.dropped(r.SHA, num)
	}
	return true
}

// roundAttemptOf is plan_store.round_attempt: the round and attempt of step num derived from the run's records. On the same
// plan and events the tool and the plugin give the same numbers. dropped is the D6 carry's dropped steps (nil: none).
func roundAttemptOf(steps []Step, recs []RunEvent, digest, num, mode string, dropped dropsBySHA) RoundState {
	s := stepByNum(steps, num)
	if s == nil {
		return RoundState{Round: 1}
	}
	fps := map[string]string{}
	for _, x := range steps {
		fps[StepNum(x)] = Fingerprint(x, mode)
	}
	var kept []RunEvent
	ordinals := map[int]int{}
	startOrdinal := 0
	for _, r := range recs {
		if r.Ev == "approve" {
			continue
		}
		if r.Ev == "start" && r.Step == num {
			startOrdinal++
			if !recKept(r, digest, fps[r.Step], dropped, r.Step) {
				continue
			}
			ordinals[len(kept)] = startOrdinal
		} else if !recKept(r, digest, fps[r.Step], dropped, r.Step) {
			continue
		}
		kept = append(kept, r)
	}
	out := RoundState{Round: 1, Attempt: startOrdinal}
	opened, held := false, false
	fallbackAtt := 0
	loopCond, loopMode := "", ""
	if cond, ok := s["loop"].(string); ok && cond != "" {
		loopCond = cond
		if cs := stepByNum(steps, cond); cs != nil {
			if cfg, ok := cs["loop"].(map[string]any); ok {
				loopMode = asString(cfg["mode"])
				if loopMode == "" {
					loopMode = "while"
				}
			}
		}
	}
	whileSeen, recoverySeen := false, false
	recovery := asString(s["kind"]) == "recovery"
	prevMark := "off"
	d := digest
	if d == "" {
		d = "x"
	}
	markAfter := func(upto int) string {
		sim := make([]RunEvent, 0, upto+1)
		sim = append(sim, RunEvent{Ev: "approve", SHA: d, TS: 0})
		sim = append(sim, kept[:upto]...)
		return FoldRunWith(steps, sim, d, nil, mode).Marks[num]
	}
	for i, r := range kept {
		ev, step, val := r.Ev, r.Step, r.Value
		if recovery {
			now := markAfter(i + 1)
			if prevMark == "off" && now != "off" {
				if recoverySeen {
					out.Round++
				} else {
					recoverySeen = true
				}
				opened, out.Choice, held = false, "", false
			} else if prevMark != "off" && now == "off" {
				opened, out.Choice, held = false, "", false
			}
			prevMark = now
		}
		if loopCond != "" && step == loopCond && ev == "decide" && val == "yes" {
			if loopMode == "do" {
				out.Round++
			} else if whileSeen {
				out.Round++
			} else {
				whileSeen = true
			}
			opened, out.Choice, held = false, "", false
		}
		if step != num {
			continue
		}
		switch ev {
		case "variant":
			if r.Round == 0 || r.Round == out.Round {
				out.Choice = val
			}
		case "start":
			if opened {
				continue
			}
			if n, ok := ordinals[i]; ok {
				fallbackAtt = n
			}
			out.Variant = val
			opened, out.Choice, held = true, "", true
			out.RollbackAttempt, out.RollbackVariant = 0, ""
		case "take":
			out.Choice = ""
		case "wait":
			opened, out.Choice, held, out.Variant = false, "", false, ""
			out.RollbackAttempt, out.RollbackVariant = 0, ""
		case "done", "skip", "stop", "rolled-back":
			opened, out.Choice, held, out.Variant = false, "", false, ""
			out.RollbackAttempt, out.RollbackVariant = 0, ""
		case "fail":
			ifn, _ := s["if_not"].(map[string]any)
			kind := asString(ifn["kind"])
			if held {
				if kind == "fix" || kind == "rollback" {
					out.Round++
				}
				if kind == "rollback" {
					out.RollbackAttempt, out.RollbackVariant = fallbackAtt, out.Variant
				}
			}
			opened, out.Choice, held, out.Variant = false, "", false, ""
		}
	}
	out.Open = opened
	if out.Round < 1 {
		out.Round = 1
	}
	return out
}
