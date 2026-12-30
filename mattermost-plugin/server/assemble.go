package main

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The plan text a version holds is built by the plugin from its own stored copies of the concept, the values and the includes
// (plan_source.assemble of the Python tool), and a share is taken only if the text it sends is that text. The digest covers the
// files, so this keeps the text the person reads inside what the person agrees to. The shared vectors
// (tests/vectors/assemble.json) keep the two implementations equal.

const (
	asciiWhite = " \t\n\v\f\r"
	litMark    = "\x00LIT\x00"
)

var (
	// White space here is ASCII only (re.ASCII of the tool): the same files must read the same in both languages. Go's `\s`
	// lacks the vertical tab and `\S` would take it, so the classes are written out.
	reIncludeLine = regexp.MustCompile(`(?m)^#[ \t\n\v\f\r]*include:[ \t\n\v\f\r]*([^ \t\n\v\f\r]+)[ \t\n\v\f\r]*$`)
	rePlaceholder = regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]*)\}`)
	reValueName   = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	reLineEnd     = regexp.MustCompile(`\r\n|\r|\n`)
)

func asciiTrim(s string) string { return strings.Trim(s, asciiWhite) }

// parseValues is plan_source.parse_values: NAME=value lines, `#` comments, one level of matching quotes; ok is false when any
// line is not a value or a name is given twice.
func parseValues(text string) (map[string]string, bool) {
	out, ok := map[string]string{}, true
	for _, line := range reLineEnd.Split(text, -1) {
		s := asciiTrim(line)
		if s == "" || s[0] == '#' {
			continue
		}
		k, v, eq := strings.Cut(s, "=")
		k, v = asciiTrim(k), asciiTrim(v)
		if !eq || !reValueName.MatchString(k) {
			ok = false
			continue
		}
		if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '\'' || v[0] == '"') {
			v = v[1 : len(v)-1]
		}
		for _, r := range v {
			if r != '\t' && (unicode.IsControl(r) || r == 0x2028 || r == 0x2029) {
				ok = false
				break
			}
		}
		if _, dup := out[k]; dup {
			ok = false
		}
		out[k] = v
	}
	return out, ok
}

// capped says whether a text of n bytes is over the cap `limit` (a negative cap is no cap).
func capped(n, limit int) bool { return limit >= 0 && n > limit }

// maxMatches is how many `${…}` and `# include:` occurrences a capped assembly walks. Matches that make no text (an empty value, an
// empty include) never reach the text cap, and the list of all the matches of a few megabytes is hundreds of megabytes: past this
// number the assembly stops as it does at the text cap (big).
const maxMatches = 100000

// matchesOf is how many matches to ask the regexp for: one more than maxMatches (so "too many" is seen), or all when uncapped.
func matchesOf(limit int) int {
	if limit < 0 {
		return -1
	}
	return maxMatches + 1
}

// spliceCapFactor: the text between the includes and the values may be longer than the plan that comes out (a placeholder is
// replaced by a shorter value), so it is allowed some room above the cap; the plan itself is held to the cap exactly.
const spliceCapFactor = 4

// splice is plan_source._splice: every `# include:` line replaced by that file's text without its own include lines; ok is false
// when an included file includes again (depth is 1). big is true when the result would be longer than `limit` bytes — the
// assembly stops there, so a line repeated a hundred thousand times does not build a hundred megabytes.
func splice(text string, fragment func(rel string) (string, bool), limit int) (out string, ok bool, big bool) {
	ok = true
	type piece struct {
		body  string // the text as it is put in place of the line
		again bool   // the included file has an include line of its own
	}
	seen := map[string]*piece{} // one answer per path: a path repeated 100k times is read once
	pieceOf := func(rel string) *piece {
		pc, done := seen[rel]
		if !done {
			if body, found := fragment(rel); found {
				pc = &piece{body: strings.TrimRight(reIncludeLine.ReplaceAllString(body, ""), "\n") + "\n", again: reIncludeLine.MatchString(body)}
			}
			seen[rel] = pc
		}
		return pc
	}
	var b strings.Builder
	last := 0
	found := reIncludeLine.FindAllStringSubmatchIndex(text, matchesOf(limit))
	if limit >= 0 && len(found) > maxMatches {
		return "", ok, true
	}
	for _, ix := range found {
		b.WriteString(text[last:ix[0]])
		if pc := pieceOf(text[ix[2]:ix[3]]); pc != nil {
			ok = ok && !pc.again
			if capped(b.Len()+len(pc.body), limit) {
				return "", ok, true
			}
			b.WriteString(pc.body)
		} else {
			b.WriteString(text[ix[0]:ix[1]])
		}
		if capped(b.Len(), limit) {
			return "", ok, true
		}
		last = ix[1]
	}
	if capped(b.Len()+len(text)-last, limit) {
		return "", ok, true
	}
	b.WriteString(text[last:])
	return b.String(), ok, false
}

// noteLineIndexes are the 0-based line indexes of the `note` blocks of a block playbook text: a `note` is free text and no
// value is substituted in it.
func noteLineIndexes(text string) map[int]bool {
	out := map[int]bool{}
	if !strings.Contains(text, "```") || !hasBlock(text) {
		return out
	}
	spans, _ := sayNoteSpans(blankIncludes(text))
	for _, sp := range spans {
		if sp.Kind == "note" {
			for i := sp.Start - 1; i <= sp.End-1; i++ {
				out[i] = true
			}
		}
	}
	return out
}

// expand is plan_source.expand: one pass; `$${` is a literal `${`; ok is false for a name no value gives and for a value (other
// than the built-in PLAN) the concept does not use. A `when:` condition is not substituted (its value is named literally)
// and is evaluated here: a false step is removed from the text and a kept step carries no `when:` line. big is true when the
// text would be longer than `limit` bytes; it is counted as the text it makes, and the assembly stops at that point.
func expand(concept string, values map[string]string, limit int) (out string, ok bool, big bool) {
	ok = true
	hasBlock := hasBlock(concept)
	beforeWhen := map[int]string{}
	whenLines := map[int]bool{}
	if hasBlock {
		beforeWhen = whenConditionTexts(concept)
		for k := range beforeWhen {
			whenLines[k] = true
		}
	}
	used := map[string]bool{}
	noteLines := noteLineIndexes(concept)
	if len(whenLines) > 0 || len(noteLines) > 0 {
		count := 0
		for idx, lp := range splitWhenLines(concept) {
			if whenLines[idx] || noteLines[idx] {
				continue
			}
			found := rePlaceholder.FindAllStringSubmatchIndex(lp.body, matchesOf(limit))
			if limit >= 0 {
				count += len(found)
				if count > maxMatches {
					return "", ok, true
				}
			}
			for _, ix := range found {
				if ix[0] > 0 && lp.body[ix[0]-1] == '$' {
					continue // the Python pattern's `(?<!\$)`
				}
				used[lp.body[ix[2]:ix[3]]] = true
			}
		}
	} else {
		found := rePlaceholder.FindAllStringSubmatchIndex(concept, matchesOf(limit))
		if limit >= 0 && len(found) > maxMatches {
			return "", ok, true
		}
		for _, ix := range found {
			if ix[0] > 0 && concept[ix[0]-1] == '$' {
				continue // the Python pattern's `(?<!\$)`
			}
			used[concept[ix[2]:ix[3]]] = true
		}
	}
	if len(whenLines) > 0 {
		for n := range whenUsedNames(concept) {
			used[n] = true
		}
	}
	for n := range used {
		if _, have := values[n]; !have {
			ok = false
		}
	}
	for n := range values {
		if !used[n] && n != "PLAN" {
			ok = false
		}
	}
	marked := strings.ReplaceAll(concept, "$${", litMark)
	if len(noteLines) > 0 {
		var markedB strings.Builder
		for idx, lp := range splitWhenLines(concept) {
			body := lp.body
			if !noteLines[idx] {
				body = strings.ReplaceAll(body, "$${", litMark)
			}
			markedB.WriteString(body)
			markedB.WriteString(lp.end)
		}
		marked = markedB.String()
	}
	size := func(s string) int { return len(s) - (len(litMark)-len("${"))*strings.Count(s, litMark) } // what it is once the marks are `${`
	var b strings.Builder
	n, last := 0, 0
	if len(whenLines) > 0 || len(noteLines) > 0 {
		for idx, lp := range splitWhenLines(marked) {
			body := lp.body
			if !whenLines[idx] && !noteLines[idx] {
				last = 0
				for _, ix := range rePlaceholder.FindAllStringIndex(body, -1) {
					seg := body[last:ix[0]]
					piece := body[ix[0]:ix[1]]
					if v, have := values[piece[2:len(piece)-1]]; have {
						piece = v
					}
					if n += size(seg) + size(piece); capped(n, limit) {
						return "", ok, true
					}
					b.WriteString(seg)
					b.WriteString(piece)
					last = ix[1]
				}
				if n += size(body[last:]); capped(n, limit) {
					return "", ok, true
				}
				b.WriteString(body[last:])
			} else {
				if n += size(body); capped(n, limit) {
					return "", ok, true
				}
				b.WriteString(body)
			}
			if n += size(lp.end); capped(n, limit) {
				return "", ok, true
			}
			b.WriteString(lp.end)
		}
	} else {
		for _, ix := range rePlaceholder.FindAllStringIndex(marked, -1) { // no more than `found` above, which the cap bounded
			seg := marked[last:ix[0]]
			piece := marked[ix[0]:ix[1]]
			if v, have := values[piece[2:len(piece)-1]]; have {
				piece = v
			}
			if n += size(seg) + size(piece); capped(n, limit) {
				return "", ok, true
			}
			b.WriteString(seg)
			b.WriteString(piece)
			last = ix[1]
		}
		if n += size(marked[last:]); capped(n, limit) {
			return "", ok, true
		}
		b.WriteString(marked[last:])
	}
	text := strings.ReplaceAll(b.String(), litMark, "${")
	if hasBlock {
		for _, c := range whenConditions(text) {
			if t, seen := beforeWhen[c.index]; !seen || t != c.text {
				return text, false, false // a when: field appeared or changed after substitution: never evaluated
			}
		}
	}
	if len(whenLines) > 0 {
		var wok bool
		text, wok = filterWhenText(text, values, map[string]bool{"PLAN": true})
		if !wok {
			ok = false
		}
		if capped(len(text), limit) {
			return "", ok, true
		}
	}
	return text, ok, false
}

// Assemble is plan_source.assemble: the expanded plan text from the concept, the values, the includes by their path from the
// repository root, and the playbook's name (`${PLAN}`). ok is false where the tool would refuse the share (a problem of the
// values, an include, a name). The text has no size cap here; the share's path uses AssembleMax.
func Assemble(concept, values string, includes map[string]string, name string) (string, bool) {
	text, ok, _ := AssembleMax(concept, values, includes, name, -1)
	return text, ok
}

// AssembleMax is Assemble that gives up when the text it makes is longer than `limit` bytes (big, the text is then empty): a few
// hundred kilobytes of files must not be able to make a hundred megabytes of text before anyone compares it with the text sent.
func AssembleMax(concept, values string, includes map[string]string, name string, limit int) (text string, ok, big bool) {
	room := limit
	if limit >= 0 {
		room = spliceCapFactor * limit
	}
	text, ok1, big := splice(concept, func(rel string) (string, bool) {
		if strings.HasPrefix(rel, "/") { // not a path from the repository root: the tool's posixpath keeps `//a`, Go's path makes it `/a`
			return "", false
		}
		b, found := includes[path.Clean(rel)]
		return b, found
	}, room)
	if big {
		return "", false, true
	}
	vals, ok2 := parseValues(values)
	if _, set := vals["PLAN"]; set {
		ok2 = false // the name of the case is built in
	}
	vals["PLAN"] = name
	text, ok3, big := expand(text, vals, limit)
	if big {
		return "", false, true
	}
	return text, ok1 && ok2 && ok3, false
}

var errTooLong = fmt.Errorf("the playbook text the files make is too long")

// textOfVersion is the plan text the files of a share make, or why they make none. The files are the plugin's own copies (the
// share's bytes, hashed here); the plan is the one file `plan`, or the concept with the values and the includes.
func textOfVersion(name string, files map[string][]byte, limit int) (string, error) {
	for k, b := range files {
		if (k == planKey || k == "concept" || k == "values" || strings.HasPrefix(k, "include:")) && !utf8.Valid(b) {
			return "", fmt.Errorf("the file %s is not UTF-8 text", k)
		}
	}
	if plan, has := files["plan"]; has {
		if _, c := files["concept"]; c {
			return "", fmt.Errorf("a share has a playbook or a concept, not both")
		}
		if _, v := files["values"]; v {
			return "", fmt.Errorf("a share has a playbook or a concept, not both")
		}
		for k := range files {
			if strings.HasPrefix(k, "include:") {
				return "", fmt.Errorf("a share has a playbook and an include file")
			}
		}
		text := string(plan)
		p, errs := ParsePlan(text)
		if p == nil {
			return "", fmt.Errorf("the server cannot parse the playbook: %s", strings.Join(errs, "; "))
		}
		if bad := whenLeftover(p); bad != "" {
			return "", fmt.Errorf("%s", bad)
		}
		return text, nil
	}
	concept, c := files["concept"]
	values, v := files["values"]
	if !c {
		return "", fmt.Errorf("a share holds the playbook as the file `plan`, or as the file `concept` (a template) or the files `concept` and `values`")
	}
	includes := map[string]string{}
	var keys []string
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if rest, is := strings.CutPrefix(k, "include:"); is {
			includes[rest] = string(files[k])
		}
	}
	if !v { // a template: the concept as written, its placeholders left for the values of each run
		text, ok, big := TemplateTextMax(string(concept), includes, limit)
		if big {
			return "", errTooLong
		}
		if !ok {
			return "", fmt.Errorf("the files do not make a playbook the tool would take (an include or a name that does not fit)")
		}
		if p, errs := ParsePlan(text); p == nil {
			return "", fmt.Errorf("the server cannot parse the template: %s", strings.Join(errs, "; "))
		}
		return text, nil
	}
	text, ok, big := AssembleMax(string(concept), string(values), includes, name, limit)
	if big {
		return "", errTooLong
	}
	if !ok {
		return "", fmt.Errorf("the files do not make a playbook the tool would take (a value, an include or a name that does not fit)")
	}
	p, errs := ParsePlan(text)
	if p == nil {
		return "", fmt.Errorf("the server cannot parse the playbook: %s", strings.Join(errs, "; "))
	}
	if bad := whenLeftover(p); bad != "" {
		return "", fmt.Errorf("%s", bad)
	}
	return text, nil
}

// TemplateText is the text of a template: the concept with its includes spliced in and its placeholders left as written. ok is
// false where the tool would refuse the share (an include that does not fit).
func TemplateText(concept string, includes map[string]string) (string, bool) {
	text, ok, _ := TemplateTextMax(concept, includes, -1)
	return text, ok
}

// TemplateTextMax is TemplateText that gives up (big) when the text it makes is longer than `limit` bytes.
func TemplateTextMax(concept string, includes map[string]string, limit int) (text string, ok, big bool) {
	room := limit
	if limit >= 0 {
		room = spliceCapFactor * limit
	}
	text, ok, big = splice(concept, func(rel string) (string, bool) {
		if strings.HasPrefix(rel, "/") {
			return "", false
		}
		b, found := includes[path.Clean(rel)]
		return b, found
	}, room)
	if big || capped(len(text), limit) {
		return "", false, true
	}
	return text, ok, false
}

// placeholderNames are the names a concept's text asks the values of a run for, sorted (the built-in PLAN is the run's own).
func placeholderNames(text string) []string {
	seen := map[string]bool{}
	for _, ix := range rePlaceholder.FindAllStringSubmatchIndex(text, -1) {
		if ix[0] > 0 && text[ix[0]-1] == '$' {
			continue // `$${NAME}` is a literal
		}
		if n := text[ix[2]:ix[3]]; n != "PLAN" {
			seen[n] = true
		}
	}
	if hasBlock(text) {
		for n := range whenUsedNames(text) {
			if n != "PLAN" {
				seen[n] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
