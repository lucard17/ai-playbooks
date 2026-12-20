package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The `start:` block of a concept (playbook spec: "A playbook that starts itself names the conditions of its start"; decision D54):
// the conditions a run may start on its own, how long a condition must hold, how old an observation may be and how long the playbook
// starts no other run on its own after one. It is plan_start of the Python tool: the two are kept equal by tests/vectors/start-conditions.json.

// Start is a parsed block: the conditions a run may start on, the durations in seconds and their labels as written.
type Start struct {
	On          []string
	ForSecs     int64
	WithinSecs  int64
	RepeatSecs  int64
	ForLabel    string
	WithinLabel string
	RepeatLabel string
}

var (
	reStartHead = regexp.MustCompile(`^start:[ \t\n\v\f\r]*$`)
	reStartLine = regexp.MustCompile(`^[ \t\n\v\f\r]+(on|for|within|repeat):[ \t\n\v\f\r]*(.*?)[ \t\n\v\f\r]*$`)
	reDuration  = regexp.MustCompile(`^([0-9]+)([mhd])$`)
)

const (
	maxStartOn = 200
	minStart   = 60
	maxStart   = 7 * 24 * 3600
)

// HasStart says whether the text holds a `start:` line outside the fence.
func HasStart(text string) bool {
	lines, _ := outsideFence(text)
	for _, l := range lines {
		if reStartHead.MatchString(l) {
			return true
		}
	}
	return false
}

func startControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func parseStartDuration(raw string) (int64, bool) {
	m := reDuration.FindStringSubmatch(raw)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, false
	}
	unit := map[string]int64{"m": 60, "h": 3600, "d": 86400}[m[2]]
	if n > (1<<62)/unit {
		return 0, false
	}
	return n * unit, true
}

// ParseStart is plan_start.parse_block: (nil, nil) — the text has no block; (nil, errors) — it has one that cannot be read.
func ParseStart(text string) (*Start, []string) {
	lines, nos := outsideFence(text)
	var heads []int
	for i, l := range lines {
		if reStartHead.MatchString(l) {
			heads = append(heads, i)
		}
	}
	if len(heads) == 0 {
		return nil, nil
	}
	var errs []string
	if len(heads) > 1 {
		errs = append(errs, "start: more than one start: block")
	}
	got := map[string]string{}
	var ons []string
	sawOn := false
	i := heads[0] + 1
	for i < len(lines) && asciiTrim(lines[i]) != "" && strings.ContainsRune(" \t", rune(lines[i][0])) {
		m := reStartLine.FindStringSubmatch(lines[i])
		switch {
		case m == nil:
			errs = append(errs, fmt.Sprintf("start: line %d is not on:, for:, within: or repeat: — %s", nos[i], asciiTrim(lines[i])))
		case m[1] == "on":
			sawOn = true
			v := m[2]
			switch {
			case v == "":
				errs = append(errs, fmt.Sprintf("start: line %d: on: is empty — one line: a check or an event", nos[i]))
			case utf8.RuneCountInString(v) > maxStartOn:
				errs = append(errs, fmt.Sprintf("start: line %d: on: is longer than 200 characters", nos[i]))
			case startControl(v):
				errs = append(errs, fmt.Sprintf("start: line %d: on: has a control character", nos[i]))
			default:
				ons = append(ons, v)
			}
		default:
			if _, dup := got[m[1]]; dup {
				errs = append(errs, "start: "+m[1]+": given twice")
			} else {
				got[m[1]] = m[2]
			}
		}
		i++
	}
	b := &Start{On: ons}
	if !sawOn {
		errs = append(errs, "start: on: is required — the conditions a run may start on (one line each: a check or an event)")
	}
	required := map[string]string{
		"for":    "start: for: is required — how long a condition must hold before a run starts (like 5m)",
		"within": "start: within: is required — how old an observation of a condition may be when a run is asked (like 10m)",
		"repeat": "start: repeat: is required — how long the playbook starts no run on its own after one (like 2h)",
	}
	for _, key := range []string{"for", "within", "repeat"} {
		if got[key] == "" {
			errs = append(errs, required[key])
		}
	}
	for _, key := range []string{"for", "within", "repeat"} {
		raw := got[key]
		if raw == "" {
			continue
		}
		secs, ok := parseStartDuration(raw)
		if !ok || secs < minStart || secs > maxStart {
			errs = append(errs, fmt.Sprintf("start: %s: must be a duration from 1m to 7d, like 5m or 2h; got %s", key, pyRepr(raw)))
			continue
		}
		switch key {
		case "for":
			b.ForSecs, b.ForLabel = secs, raw
		case "within":
			b.WithinSecs, b.WithinLabel = secs, raw
		case "repeat":
			b.RepeatSecs, b.RepeatLabel = secs, raw
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return b, nil
}

// durText is a duration of seconds as the messages and the timeline write it: exact days, hours or minutes, else seconds.
func durText(secs int64) string {
	switch {
	case secs == 0:
		return "0s"
	case secs%86400 == 0:
		return fmt.Sprintf("%dd", secs/86400)
	case secs%3600 == 0:
		return fmt.Sprintf("%dh", secs/3600)
	case secs%60 == 0:
		return fmt.Sprintf("%dm", secs/60)
	default:
		return fmt.Sprintf("%ds", secs)
	}
}
