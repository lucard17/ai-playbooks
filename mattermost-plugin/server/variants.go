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

// variantNames is the names a step declares, sorted (the parsed map has no source order).
func variantNames(s Step) []string {
	vs := stepVariants(s)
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

// RoundState is the round and attempt of one step: the round number, the ordinal of the last start, whether that attempt is
// open, its variant and a preliminary choice waiting for the next start in the same round.
type RoundState struct {
	Round   int
	Attempt int
	Open    bool
	Variant string
	Choice  string
}

func recCountsForDigest(r RunEvent, digest string) bool {
	return digest == "" || r.SHA == "" || r.SHA == digest
}

// roundAttemptOf is plan_store.round_attempt: the round and attempt of step num derived from the run's records. On the same
// plan and events the tool and the plugin give the same numbers.
func roundAttemptOf(steps []Step, recs []RunEvent, digest, num, mode string) RoundState {
	s := stepByNum(steps, num)
	if s == nil {
		return RoundState{Round: 1}
	}
	var kept []RunEvent
	for _, r := range recs {
		if r.Ev == "approve" {
			continue
		}
		if !recCountsForDigest(r, digest) {
			continue
		}
		kept = append(kept, r)
	}
	out := RoundState{Round: 1}
	opened, held := false, false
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
	whilePasses := 0
	recovery := asString(s["kind"]) == "recovery"
	prevMark := "off"
	openedRounds := 0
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
				openedRounds++
				out.Round = openedRounds
				opened, out.Choice, held = false, "", false
			} else if prevMark != "off" && now == "off" {
				opened, out.Choice, held = false, "", false
			}
			prevMark = now
		}
		if loopCond != "" && step == loopCond && ev == "decide" && val == "yes" {
			if loopMode == "do" {
				out.Round++
			} else {
				whilePasses++
				if whilePasses > out.Round {
					out.Round = whilePasses
				}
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
			out.Attempt++
			out.Variant = val
			opened, out.Choice, held = true, "", true
		case "take":
			out.Choice = ""
		case "wait":
			opened, out.Choice, held = false, "", false
		case "done", "skip", "stop", "rolled-back":
			opened, out.Choice, held = false, "", false
		case "fail":
			if held {
				ifn, _ := s["if_not"].(map[string]any)
				if k := asString(ifn["kind"]); k == "fix" || k == "rollback" {
					out.Round++
				}
			}
			opened, out.Choice, held = false, "", false
		}
	}
	out.Open = opened
	if out.Round < 1 {
		out.Round = 1
	}
	return out
}
