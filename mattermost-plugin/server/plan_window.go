package main

import (
	"regexp"
	"strconv"
	"time"
	_ "time/tzdata" // a server with no zone database still reads `Europe/Moscow`
)

// The headers `Go:` and `Lock:` and the step keys `not-before:` and `not-after:` as the plugin reads them (plan_format of the Python tool:
// time_of, window_empty, go_of, header_problems, window_problems); the two are kept equal by tests/vectors/plan-parse.json and
// tests/vectors/window.json. WindowState is the rule both sides judge (tests/vectors/window.json "states"); the clocks of a window are clock.go's.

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

// NightGo says the plan allows a night go (`Night: go`).
func (p *Plan) NightGo() bool { return p.Night == "go" }

// cardLife is a life a plan names for a card, in the form of a `within:` (30m, 2h, 1d), from a minute to a week; 0 — none, or one `check` refuses.
func cardLife(text string) time.Duration {
	n := durationSecs(text)
	if n < 60 || n > maxCardTTL {
		return 0
	}
	return time.Duration(n) * time.Second
}

// GoLife is how long the plan lets the go card of a run be pressed (`Go within:`); 0 — it says none.
func (p *Plan) GoLife() time.Duration { return cardLife(p.GoWithin) }

// AgreeLife is how long the plan lets the agreement card of a version be pressed (`Agree within:`); 0 — it says none.
func (p *Plan) AgreeLife() time.Duration { return cardLife(p.AgreeWithin) }

// HeaderProblems are the problems of `Go:`, `Night:` and `Lock:` as `check` of the tool names them.
func (p *Plan) HeaderProblems() []string {
	var out []string
	if p.Go != "" && p.Go != "approvers" && p.Go != "none" {
		out = append(out, "Go: "+pyRepr(p.Go)+" — use approvers or none")
	}
	if p.Night != "" && p.Night != "go" {
		out = append(out, "Night: "+pyRepr(p.Night)+" — use go")
	}
	for _, h := range []struct{ name, v string }{{"Go within", p.GoWithin}, {"Agree within", p.AgreeWithin}} {
		if h.v != "" && cardLife(h.v) == 0 {
			out = append(out, h.name+": "+pyRepr(h.v)+" — use 30m, 2h or 1d, from 1m to 7d")
		}
	}
	if p.Lock != "" && !reLockName.MatchString(p.Lock) {
		out = append(out, "Lock: "+pyRepr(p.Lock)+" — a name of a-z, 0-9 and dashes, at most 64 characters, not starting with a dash")
	}
	return out
}

// zoneOf is the location of a zone as a plan writes it (`UTC`, `Z`, an offset or a name); none is UTC. nil: a zone nobody knows.
func zoneOf(zone string) *time.Location {
	switch {
	case zone == "" || zone == "UTC" || zone == "Z":
		return time.UTC
	case zone[0] == '+' || zone[0] == '-':
		h, _ := strconv.Atoi(zone[1:3])
		m, _ := strconv.Atoi(zone[4:6])
		secs := h*3600 + m*60
		if zone[0] == '-' {
			secs = -secs
		}
		return time.FixedZone(zone, secs)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil
	}
	return loc
}

// instantOf is the moment a time of a plan is: with a date, that moment; without, that clock time on the day of ref in the time's own
// zone. ok is false when the text is not a time or its zone is unknown (plan_format._instant).
func instantOf(text string, ref int64) (at int64, ok bool) {
	date, clock, zone, ok := TimeOf(text)
	if !ok {
		return 0, false
	}
	loc := zoneOf(zone)
	if loc == nil {
		return 0, false
	}
	y, mo, d := time.Unix(ref, 0).In(loc).Date()
	if date != "" {
		y, _ = strconv.Atoi(date[0:4])
		m, _ := strconv.Atoi(date[5:7])
		mo = time.Month(m)
		d, _ = strconv.Atoi(date[8:10])
	}
	h, _ := strconv.Atoi(clock[0:2])
	mi, _ := strconv.Atoi(clock[3:5])
	return localInstant(y, mo, d, h, mi, loc), true
}

// localInstant is a wall-clock time in a zone as a moment, the way the tool reads it (Python's fold=0): a time that happens twice (the clocks go
// back) is its earlier moment, a time that is skipped (the clocks go forward) is read at the offset in force before the change.
func localInstant(y int, mo time.Month, d, h, mi int, loc *time.Location) int64 {
	wall := time.Date(y, mo, d, h, mi, 0, 0, time.UTC).Unix()
	_, before := time.Unix(wall-86400, 0).In(loc).Zone()
	_, after := time.Unix(wall+86400, 0).In(loc).Zone()
	best, found := int64(0), false
	for _, off := range []int{before, after} {
		u := wall - int64(off)
		if _, got := time.Unix(u, 0).In(loc).Zone(); got == off && (!found || u < best) {
			best, found = u, true
		}
	}
	if !found {
		return wall - int64(before)
	}
	return best
}

// WindowInstants are the moments of the not-before and the not-after of a step on the day of ref (0: none, or a bound that is not judged).
func WindowInstants(notBefore, notAfter string, ref int64) (lo, hi int64) {
	if notBefore != "" {
		if at, ok := instantOf(notBefore, ref); ok {
			lo = at
		}
	}
	if notAfter != "" {
		if at, ok := instantOf(notAfter, ref); ok {
			hi = at
		}
	}
	return lo, hi
}

// WindowState is where now is against the window of a step: `before` (not yet the not-before), `after` (the not-after is not later than
// now: the step is not started any more) or `open`. A time with no date is on the day of ref (now when ref is 0), in the time's own zone.
func WindowState(notBefore, notAfter string, now, ref int64) string {
	if ref == 0 {
		ref = now
	}
	lo, hi := WindowInstants(notBefore, notAfter, ref)
	switch {
	case lo != 0 && now < lo:
		return "before"
	case hi != 0 && now >= hi:
		return "after"
	}
	return "open"
}

// Quiet is the quiet hours of the plugin's settings: a reminder to a person that falls inside is held until they end.
type Quiet struct{ From, To, Zone string }

// At says whether the moment is inside the quiet hours and, if so, when they end. A setting that does not read, two equal times and a
// zone nobody knows mean no quiet hours (a typo must not hold every reminder for ever).
func (q Quiet) At(now int64) (inside bool, end int64) {
	_, from, _, ok1 := TimeOf(q.From)
	_, to, _, ok2 := TimeOf(q.To)
	loc := zoneOf(q.Zone)
	if !ok1 || !ok2 || from == to || loc == nil {
		return false, 0
	}
	at := time.Unix(now, 0).In(loc)
	clock := at.Format("15:04")
	var in bool
	if from < to {
		in = clock >= from && clock < to
	} else {
		in = clock >= from || clock < to
	}
	if !in {
		return false, 0
	}
	h, _ := strconv.Atoi(to[0:2])
	m, _ := strconv.Atoi(to[3:5])
	y, mo, d := at.Date()
	endAt := time.Date(y, mo, d, h, m, 0, 0, loc)
	if !endAt.After(at) {
		endAt = time.Date(y, mo, d+1, h, m, 0, 0, loc)
	}
	return true, endAt.Unix()
}
