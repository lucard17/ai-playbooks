package main

import (
	"regexp"
	"strconv"
)

// The headers `Go:` and `Lock:` and the step keys `not-before:` and `not-after:` as the plugin reads them (plan_format of the Python tool:
// time_of, window_empty, go_of, header_problems, window_problems); the two are kept equal by tests/vectors/plan-parse.json and
// tests/vectors/window.json. The clocks that use a window are the plugin's later slice: here a window is read, checked and carried.

var (
	reTime     = regexp.MustCompile(`^(?:([0-9]{4})-([0-9]{2})-([0-9]{2})[ ]+)?([0-9]{2}):([0-9]{2})(?:[ ]+(UTC|Z|[+-][0-9]{2}:[0-9]{2}|[A-Za-z_]+(?:/[A-Za-z0-9_+-]+)+))?$`)
	reLockName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// TimeOf is (date, "HH:MM", zone) of a time as a plan writes it; the date and the zone may be empty. ok is false when the text does
// not read as a time.
func TimeOf(text string) (date, clock, zone string, ok bool) {
	m := reTime.FindStringSubmatch(asciiTrim(text))
	if m == nil {
		return "", "", "", false
	}
	h, _ := strconv.Atoi(m[4])
	mi, _ := strconv.Atoi(m[5])
	if h > 23 || mi > 59 {
		return "", "", "", false
	}
	if m[1] != "" {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		if mo < 1 || mo > 12 || d < 1 || d > daysIn(y, mo) {
			return "", "", "", false
		}
		date = m[1] + "-" + m[2] + "-" + m[3]
	}
	return date, m[4] + ":" + m[5], m[6], true
}

func daysIn(y, m int) int {
	switch m {
	case 2:
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}

// WindowEmpty is true when the window is certainly empty: both read, are written in the same zone (or none) and both with a date or
// both without, and the end is not later than the start. Two times that cannot be put side by side here are not judged.
func WindowEmpty(notBefore, notAfter string) bool {
	ad, ac, az, aok := TimeOf(notBefore)
	bd, bc, bz, bok := TimeOf(notAfter)
	if !aok || !bok || az != bz || (ad != "") != (bd != "") {
		return false
	}
	return bd+" "+bc <= ad+" "+ac
}

// GoOf is the `Go:` of a plan: `approvers` unless the header says otherwise ("" is the default).
func (p *Plan) GoOf() string {
	if p.Go == "" {
		return "approvers"
	}
	return p.Go
}

// HeaderProblems are the problems of `Go:` and `Lock:` as `check` of the tool names them.
func (p *Plan) HeaderProblems() []string {
	var out []string
	if p.Go != "" && p.Go != "approvers" && p.Go != "none" {
		out = append(out, "Go: "+pyRepr(p.Go)+" — use approvers or none")
	}
	if p.Lock != "" && !reLockName.MatchString(p.Lock) {
		out = append(out, "Lock: "+pyRepr(p.Lock)+" — a name of a-z, 0-9 and dashes, at most 64 characters, not starting with a dash")
	}
	return out
}
