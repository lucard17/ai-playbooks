package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The `autorun:` block of a concept and the bounds of a request's values (plan_autorun of the Python tool: parse_block, _values,
// check_value; design.md, Decision 20). The two are kept equal by tests/vectors/autorun-bounds.json. One difference is by design: the
// plugin reads a `matches /regex/` as RE2 (Go), the tool as Python's re; a regex that RE2 does not take (a look-ahead, a back
// reference) makes the block unreadable here, so a request of that concept is refused naming it, never read another way.

// Bound is one value's bound: kind `in` (Items), `matches` (Arg, the regex) or `any`.
type Bound struct {
	Kind  string
	Items []string
	Arg   string
	re    *regexp.Regexp
}

// Autorun is a parsed block: who may start a run, the bound of each value, the limit of runs per period, `go: none` (runs a
// role starts under the standing agreement begin without a go card) and the term after which the standing agreement ends by itself.
type Autorun struct {
	By         []string
	Values     map[string]*Bound
	Limit      int
	LimitSecs  int
	LimitLabel string
	Go         string
	TermSecs   int64
	TermLabel  string
}

// TermOption is one option of the question card of a standing agreement: a label (a duration), its seconds and what it means.
type TermOption struct {
	Label   string `json:"label"`
	Secs    int64  `json:"secs"`
	Meaning string `json:"meaning"`
}

// The ladder of terms shorter than the concept's own term, then the whole term as written (D63, plan_autorun.term_options).
var termSteps = []struct {
	label string
	secs  int64
}{
	{"30m", 1800}, {"1h", 3600}, {"2h", 7200}, {"4h", 14400}, {"8h", 28800},
	{"12h", 43200}, {"1d", 86400}, {"2d", 172800}, {"3d", 259200}, {"7d", 604800},
}

// StandingTermOptions is plan_autorun.term_options: the options of the standing card's question for a term (English).
func StandingTermOptions(secs int64, label string) []TermOption {
	return standingTermOptionsIn("en", secs, label)
}

// standingTermOptionsIn is StandingTermOptions with the labels and meanings in `lang` (D66): the labels are durations in every language.
func standingTermOptionsIn(lang string, secs int64, label string) []TermOption {
	if secs <= 0 {
		return nil
	}
	var out []TermOption
	for _, s := range termSteps {
		if s.secs < secs {
			out = append(out, TermOption{Label: s.label, Secs: s.secs, Meaning: trIn(lang, "term.meaning_ends", s.label)})
		}
	}
	return append(out, TermOption{Label: label, Secs: secs, Meaning: trIn(lang, "term.meaning_whole")})
}

// TermText is a term in seconds as a label: days, hours or minutes, the largest that divides it; "" for none.
func TermText(secs int64) string {
	if secs <= 0 {
		return ""
	}
	switch {
	case secs%86400 == 0:
		return fmt.Sprintf("%dd", secs/86400)
	case secs%3600 == 0:
		return fmt.Sprintf("%dh", secs/3600)
	default:
		return fmt.Sprintf("%dm", secs/60)
	}
}

const (
	maxRegex = 200
	maxTerm  = 7 * 86400 // a card of ai-most lives a week at most
)

var (
	reAutorunHead = regexp.MustCompile(`^autorun:[ \t\n\v\f\r]*$`)
	reAutorunLine = regexp.MustCompile(`^[ \t\n\v\f\r]+(by|values|limit|go|term):[ \t\n\v\f\r]*(.*?)[ \t\n\v\f\r]*$`)
	reRole        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	reLimit       = regexp.MustCompile(`^([0-9]+)[ \t\n\v\f\r]+per[ \t\n\v\f\r]+([0-9]+)[ \t\n\v\f\r]*([mhd])$`)
	reTerm        = regexp.MustCompile(`^([0-9]+)([mhd])$`)
	reSafe        = regexp.MustCompile(`^[A-Za-z0-9._:/@,=+ -]*$`)
	reSafeNoSpace = regexp.MustCompile(`^[A-Za-z0-9._:/@,=+-]*$`)
	reItem        = regexp.MustCompile(`^[A-Za-z0-9._:/@=+ -]+$`)
	reSecret      = regexp.MustCompile(`(?i)^[A-Za-z0-9_]*(?:TOKEN|KEY|SECRET|PASS)[A-Za-z0-9_]*$`)
	reEntryName   = regexp.MustCompile(`^[ \t\n\v\f\r]*([A-Z][A-Z0-9_]*)[ \t\n\v\f\r]+`)
	reIn          = regexp.MustCompile(`^in[ \t\n\v\f\r]*\(([^)]*)\)`)
	reMatchesHead = regexp.MustCompile(`^matches[ \t\n\v\f\r]+/`)
	reEnd         = regexp.MustCompile(`^[ \t\n\v\f\r]*(?:;|$)`)
)

// outsideFence is the lines of the text that stand outside a ```playbook fence (the block is the concept's own text, not a step's).
func outsideFence(text string) (lines []string, nos []int) {
	fenced := false
	for i, l := range pySplitLines(text) {
		if !fenced && reFence.MatchString(l) {
			fenced = true
			continue
		}
		if fenced {
			if strings.HasPrefix(asciiTrim(l), "```") {
				fenced = false
			}
			continue
		}
		lines, nos = append(lines, l), append(nos, i+1)
	}
	return lines, nos
}

// HasAutorun says whether the text holds an `autorun:` line outside the fence.
func HasAutorun(text string) bool {
	lines, _ := outsideFence(text)
	for _, l := range lines {
		if reAutorunHead.MatchString(l) {
			return true
		}
	}
	return false
}

// ParseAutorun is plan_autorun.parse_block: (nil, nil) — the text has no block; (nil, errors) — it has one that cannot be read.
func ParseAutorun(text string) (*Autorun, []string) {
	lines, nos := outsideFence(text)
	var heads []int
	for i, l := range lines {
		if reAutorunHead.MatchString(l) {
			heads = append(heads, i)
		}
	}
	if len(heads) == 0 {
		return nil, nil
	}
	var errs []string
	if len(heads) > 1 {
		errs = append(errs, "autorun: more than one autorun: block")
	}
	got := map[string]string{}
	i := heads[0] + 1
	for i < len(lines) && asciiTrim(lines[i]) != "" && strings.ContainsRune(" \t", rune(lines[i][0])) {
		m := reAutorunLine.FindStringSubmatch(lines[i])
		switch {
		case m == nil:
			errs = append(errs, fmt.Sprintf("autorun: line %d is not by:, values:, limit:, go: or term: — %s", nos[i], asciiTrim(lines[i])))
		default:
			if _, dup := got[m[1]]; dup {
				errs = append(errs, "autorun: "+m[1]+": given twice")
			} else {
				got[m[1]] = m[2]
			}
		}
		i++
	}
	b := &Autorun{Values: map[string]*Bound{}}
	if got["by"] == "" {
		errs = append(errs, "autorun: by: is required — the roles that may start a run")
	} else {
		for _, r := range strings.Split(got["by"], ",") {
			if r = asciiTrim(r); !reRole.MatchString(r) {
				errs = append(errs, "autorun by: "+pyRepr(r)+" is not a role name")
			} else {
				b.By = append(b.By, r)
			}
		}
	}
	errs = append(errs, parseBounds(got["values"], b.Values)...)
	if got["limit"] == "none" {
		b.Limit, b.LimitSecs, b.LimitLabel = 0, 0, "none"
	} else {
		m := reLimit.FindStringSubmatch(got["limit"])
		n, per := 0, 0
		if m != nil {
			n, _ = strconv.Atoi(m[1])
			per, _ = strconv.Atoi(m[2])
		}
		if m == nil || n < 1 || per < 1 {
			errs = append(errs, "autorun limit: is required, as '<N> per <period>' — 3 per 1d, 5 per 1h (m, h, d); got "+pyRepr(got["limit"]))
		} else {
			unit := map[string]int{"m": 60, "h": 3600, "d": 86400}[m[3]]
			b.Limit, b.LimitSecs, b.LimitLabel = n, per*unit, m[1]+" per "+m[2]+m[3]
		}
	}
	if v, ok := got["go"]; ok {
		if v == "none" {
			b.Go = "none"
		} else {
			errs = append(errs, "autorun go: must be none — leave the line out for the go card")
		}
	}
	if v, ok := got["term"]; ok {
		m := reTerm.FindStringSubmatch(v)
		n, perr := 0, error(nil)
		if m != nil {
			n, perr = strconv.Atoi(m[1])
		}
		switch {
		case m == nil || (perr == nil && n < 1):
			errs = append(errs, "autorun term: a duration like 12h, 2d (m, h, d); got "+pyRepr(v))
		case perr != nil:
			errs = append(errs, "autorun term: at most 7d — a card lives a week at most")
		default:
			secs := int64(n) * int64(map[string]int{"m": 60, "h": 3600, "d": 86400}[m[2]])
			if secs > maxTerm {
				errs = append(errs, "autorun term: at most 7d — a card lives a week at most")
			} else {
				b.TermSecs, b.TermLabel = secs, v
			}
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return b, nil
}

// entryEnd reads the end of an entry — white space, then `;` or the end of the text — and returns the rest, or ok false.
func entryEnd(s string) (string, bool) {
	loc := reEnd.FindStringIndex(s)
	if loc == nil {
		return "", false
	}
	return s[loc[1]:], true
}

// parseBounds is plan_autorun._values: NAME in (a, b) | NAME matches /regex/ | NAME any, separated by `;`.
func parseBounds(text string, out map[string]*Bound) []string {
	var errs []string
	text = asciiTrim(text)
	for len(text) > 0 {
		head := reEntryName.FindStringSubmatch(text)
		var rest, inner string
		var bound *Bound
		ok := false
		if head != nil {
			body := text[len(head[0]):]
			switch {
			case reIn.MatchString(body):
				m := reIn.FindStringSubmatch(body)
				if r, good := entryEnd(body[len(m[0]):]); good {
					var items []string
					for _, x := range strings.Split(m[1], ",") {
						items = append(items, asciiTrim(x))
					}
					bound, rest, inner, ok = &Bound{Kind: "in", Items: items}, r, m[1], true
				}
			case reMatchesHead.MatchString(body):
				// the lazy `.*?` of the tool: the first `/` after which only white space and then `;` or the end follow
				from := len(reMatchesHead.FindString(body))
				for j := from; j < len(body); j++ {
					if body[j] != '/' {
						continue
					}
					if r, good := entryEnd(body[j+1:]); good {
						bound, rest, ok = &Bound{Kind: "matches", Arg: body[from:j]}, r, true
						break
					}
				}
			case strings.HasPrefix(body, "any"):
				if r, good := entryEnd(body[3:]); good {
					bound, rest, ok = &Bound{Kind: "any"}, r, true
				}
			}
		}
		if !ok {
			cut := text
			if len(cut) > 40 {
				cut = cut[:40]
			}
			errs = append(errs, "autorun values: cannot read "+pyRepr(cut)+" — NAME in (a, b) | NAME matches /regex/ | NAME any, separated by ;")
			break
		}
		name := head[1]
		if _, dup := out[name]; dup {
			errs = append(errs, "autorun values: "+name+" is bounded twice")
		}
		switch bound.Kind {
		case "matches":
			if len(bound.Arg) > maxRegex {
				errs = append(errs, fmt.Sprintf("autorun values: the regex of %s is longer than %d characters", name, maxRegex))
			}
			if odd := divergent(bound.Arg); odd != "" {
				errs = append(errs, "autorun values: the regex of "+name+" uses "+odd+", which Python's re and the plugin's RE2 read differently — write it another way")
				break
			}
			re, err := regexp.Compile("^(?:" + bound.Arg + ")$")
			if err != nil {
				errs = append(errs, "autorun values: the regex of "+name+" does not compile: "+err.Error())
			}
			bound.re = re
		case "in":
			bad := false
			for _, x := range bound.Items {
				bad = bad || x == "" || !reItem.MatchString(x)
			}
			if bad {
				errs = append(errs, "autorun values: the items of "+name+" must be non-empty, of [A-Za-z0-9._:/@=+-] and spaces: "+pyRepr(inner))
			}
		}
		out[name] = bound
		text = rest
	}
	return errs
}

// divergentForms are the forms that Python's re and RE2 read differently (`[[:digit:]]`, `{,3}`, `\pL`, `\z`…): a bound written with one
// is refused on both sides, never read two ways.
var divergentForms = []string{"[[:", "{,", `\p`, `\P`, `\z`, `\Z`, `\A`, `\Q`, `\E`, `\C`}

func divergent(re string) string {
	for _, f := range divergentForms {
		if strings.Contains(re, f) {
			return f
		}
	}
	return ""
}

// IsSecret says a name holds a secret: its value is told as changed, never shown.
func IsSecret(name string) bool { return reSecret.MatchString(name) }

// CheckValue is plan_autorun.check_value: "" when the value is within the bound, else the reason (a secret's value is never in it).
func CheckValue(name, value string, b *Bound) string {
	why := checkValue(name, value, b)
	if why != "" && IsSecret(name) {
		return "out of bounds: " + name + " is outside its bound (the value is not shown)"
	}
	return why
}

func checkValue(name, value string, b *Bound) string {
	safe := reSafeNoSpace
	if b.Kind == "in" {
		safe = reSafe
	}
	if !safe.MatchString(value) {
		tail := " (a space only in an explicit in (…) list)"
		if b.Kind == "in" {
			tail = " and spaces"
		}
		return "out of bounds: " + name + " has characters outside the safe alphabet [A-Za-z0-9._:/@,=+-]" + tail
	}
	if b.Kind == "in" && !has(b.Items, value) {
		return "out of bounds: " + name + "=" + value + " is not in (" + strings.Join(b.Items, ", ") + ")"
	}
	if b.Kind == "matches" && (b.re == nil || !b.re.MatchString(value)) {
		return "out of bounds: " + name + "=" + value + " does not match /" + b.Arg + "/"
	}
	return ""
}
