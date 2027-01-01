package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// pyJSON writes a value as Python's json.dumps(v, sort_keys=True, ensure_ascii=False) does (separators ", " and ": "), so that
// the fingerprint of a step is the same in Go and in Python. Values: nil, bool, int, string, []any, map[string]any, Step.
func pyJSON(v any) string {
	var b strings.Builder
	writePyJSON(&b, v)
	return b.String()
}

func writePyJSON(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case string:
		b.WriteByte('"')
		for _, r := range x {
			switch r {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			default:
				if r < 0x20 {
					fmt.Fprintf(b, `\u%04x`, r)
				} else {
					b.WriteRune(r)
				}
			}
		}
		b.WriteByte('"')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			writePyJSON(b, e)
		}
		b.WriteByte(']')
	case Step:
		writePyJSON(b, map[string]any(x))
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteString(", ")
			}
			writePyJSON(b, k)
			b.WriteString(": ")
			writePyJSON(b, x[k])
		}
		b.WriteByte('}')
	default:
		panic(fmt.Sprintf("pyJSON: unsupported %T", v))
	}
}

// StepNum is the step's number as a string key: a table step has an integer, a block step a text id.
func StepNum(s Step) string {
	switch n := s["num"].(type) {
	case int:
		return strconv.Itoa(n)
	case string:
		return n
	}
	return ""
}

// planMode is the mode of a parsed plan: "flexible", "draft" or "" (strict).
func planMode(p *Plan) string {
	if p == nil {
		return ""
	}
	if p.Mode == "flexible" || p.Mode == "draft" {
		return p.Mode
	}
	return ""
}

// nonStrict says the mode is flexible or draft: the modes whose contract is a digest of a masked text and whose
// fingerprint ignores say, note and the step's line.
func nonStrict(mode string) bool { return mode == "flexible" || mode == "draft" }

// Fingerprint is plan_store.step_fp: the sha256 of the step's content, what a mark carries across an edit of the rest of the
// plan. The server computes it; a request never carries one. In a flexible or draft playbook the `note` and the line number are left out
// too (D4); strict keeps today's fingerprint.
func Fingerprint(s Step, mode ...string) string {
	// the line `say` is for the person: fixing a typo in it must not reset the marks of a step
	flexible := len(mode) > 0 && nonStrict(mode[0])
	own := Step{}
	for k, v := range s {
		if k == "say" || k == "_variants_order" || (flexible && (k == "note" || k == "line")) {
			continue
		}
		own[k] = v
	}
	sum := sha256.Sum256([]byte(pyJSON(own)))
	return hex.EncodeToString(sum[:])
}

// Fingerprints maps each step number to its fingerprint.
func Fingerprints(steps []Step, mode ...string) map[string]string {
	out := make(map[string]string, len(steps))
	for _, s := range steps {
		out[StepNum(s)] = Fingerprint(s, mode...)
	}
	return out
}
