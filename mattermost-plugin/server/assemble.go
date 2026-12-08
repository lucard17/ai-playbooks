package main

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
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
		if _, dup := out[k]; dup {
			ok = false
		}
		out[k] = v
	}
	return out, ok
}

// splice is plan_source._splice: every `# include:` line replaced by that file's text without its own include lines; ok is false
// when an included file includes again (depth is 1).
func splice(text string, fragment func(rel string) (string, bool)) (string, bool) {
	ok := true
	for _, m := range reIncludeLine.FindAllStringSubmatch(text, -1) {
		if body, found := fragment(m[1]); found && reIncludeLine.MatchString(body) {
			ok = false
		}
	}
	var b strings.Builder
	last := 0
	for _, ix := range reIncludeLine.FindAllStringSubmatchIndex(text, -1) {
		b.WriteString(text[last:ix[0]])
		if body, found := fragment(text[ix[2]:ix[3]]); found {
			b.WriteString(strings.TrimRight(reIncludeLine.ReplaceAllString(body, ""), "\n") + "\n")
		} else {
			b.WriteString(text[ix[0]:ix[1]])
		}
		last = ix[1]
	}
	b.WriteString(text[last:])
	return b.String(), ok
}

// expand is plan_source.expand: one pass; `$${` is a literal `${`; ok is false for a name no value gives and for a value (other
// than the built-in PLAN) the concept does not use.
func expand(concept string, values map[string]string) (string, bool) {
	ok := true
	used := map[string]bool{}
	for _, ix := range rePlaceholder.FindAllStringSubmatchIndex(concept, -1) {
		if ix[0] > 0 && concept[ix[0]-1] == '$' {
			continue // the Python pattern's `(?<!\$)`
		}
		used[concept[ix[2]:ix[3]]] = true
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
	text := strings.ReplaceAll(concept, "$${", litMark)
	text = rePlaceholder.ReplaceAllStringFunc(text, func(m string) string {
		if v, have := values[m[2:len(m)-1]]; have {
			return v
		}
		return m
	})
	return strings.ReplaceAll(text, litMark, "${"), ok
}

// Assemble is plan_source.assemble: the expanded plan text from the concept, the values, the includes by their path from the
// repository root, and the playbook's name (`${PLAN}`). ok is false where the tool would refuse the share (a problem of the
// values, an include, a name).
func Assemble(concept, values string, includes map[string]string, name string) (string, bool) {
	text, ok1 := splice(concept, func(rel string) (string, bool) {
		b, found := includes[path.Clean(rel)]
		return b, found
	})
	vals, ok2 := parseValues(values)
	if _, set := vals["PLAN"]; set {
		ok2 = false // the name of the case is built in
	}
	vals["PLAN"] = name
	text, ok3 := expand(text, vals)
	return text, ok1 && ok2 && ok3
}

// textOfVersion is the plan text the files of a share make, or why they make none. The files are the plugin's own copies (the
// share's bytes, hashed here); the plan is the one file `plan`, or the concept with the values and the includes.
func textOfVersion(name string, files map[string][]byte) (string, error) {
	for k, b := range files {
		if (k == planKey || k == "concept" || k == "values" || strings.HasPrefix(k, "include:")) && !utf8.Valid(b) {
			return "", fmt.Errorf("the file %s is not UTF-8 text", k)
		}
	}
	if plan, has := files["plan"]; has {
		if _, c := files["concept"]; c {
			return "", fmt.Errorf("a share has a plan or a concept, not both")
		}
		if _, v := files["values"]; v {
			return "", fmt.Errorf("a share has a plan or a concept, not both")
		}
		return string(plan), nil
	}
	concept, c := files["concept"]
	values, v := files["values"]
	if !c || !v {
		return "", fmt.Errorf("a share holds the plan as the file `plan`, or as the files `concept` and `values`")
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
	text, ok := Assemble(string(concept), string(values), includes, name)
	if !ok {
		return "", fmt.Errorf("the files do not make a plan the tool would take (a value, an include or a name that does not fit)")
	}
	return text, nil
}
