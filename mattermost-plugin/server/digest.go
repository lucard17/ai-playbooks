package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strings"
)

// The agreement digest, version 2 (plan_source.digest_of_entries of the Python tool): sha256 of "digest v2\n" and one line per
// file of the version, in the order of the tool's keys. The plugin computes it from its own stored copies, so a request never
// carries it. The shared vectors (tests/vectors/digest-v2.json) keep the two equal.

const digestHead = "digest v2\n"

// planKey is the key of a playbook that is only a plan.md: the plan's own bytes, its line has no path (like a byte key's).
const planKey = "plan"

func isByteKey(key string) bool {
	return key == planKey || strings.HasPrefix(key, "file:") || strings.HasPrefix(key, "concept-file:")
}

// orderKeys is plan_source.keys: concept, values, readme, then the includes in the order of the concept's `# include:` lines
// (an include no line names follows them by key), then `file:` and `concept-file:` entries, each group sorted bytewise.
func orderKeys(files []FileRef, conceptText string) []FileRef {
	byKey := map[string]FileRef{}
	for _, f := range files {
		byKey[f.Key] = f
	}
	var out []FileRef
	take := func(k string) {
		if f, ok := byKey[k]; ok {
			out = append(out, f)
			delete(byKey, k)
		}
	}
	for _, k := range []string{planKey, "concept", "values", "readme"} {
		take(k)
	}
	for _, m := range reIncludeLine.FindAllStringSubmatch(conceptText, -1) {
		take("include:" + path.Clean(m[1]))
	}
	group := func(prefix string) []string {
		var ks []string
		for k := range byKey {
			if strings.HasPrefix(k, prefix) {
				ks = append(ks, k)
			}
		}
		sort.Strings(ks) // bytewise: Go compares strings by bytes
		return ks
	}
	for _, prefix := range []string{"include:", "file:", "concept-file:"} {
		for _, k := range group(prefix) {
			take(k)
		}
	}
	rest := group("")
	for _, k := range rest { // a key of no kind the tool knows: after the others, so that the digest still covers it
		take(k)
	}
	return out
}

// contractHead is the head of the contract sha of a flexible playbook (plan_source.CONTRACT_HEAD, D2).
const contractHead = "flexible v1\n"

// draftHead is the head of the frame sha of a draft playbook (plan_source.DRAFT_HEAD, D12).
const draftHead = "draft v1\n"

type linePart struct{ body, end string }

// splitLineParts splits as Python's str.splitlines(keepends=True), with the line endings kept apart.
func splitLineParts(s string) []linePart {
	rs := []rune(s)
	var out []linePart
	start := 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		lineEnd := i + 1
		switch r {
		case '\r':
			if i+1 < len(rs) && rs[i+1] == '\n' {
				lineEnd = i + 2
			}
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
		default:
			continue
		}
		out = append(out, linePart{string(rs[start:i]), string(rs[i:lineEnd])})
		i = lineEnd - 1
		start = lineEnd
	}
	if start < len(rs) {
		out = append(out, linePart{string(rs[start:]), ""})
	}
	return out
}

// blankIncludes is plan_source._blank_includes: the concept text with its `# include:` lines emptied, line numbers kept.
func blankIncludes(text string) string {
	var b strings.Builder
	for _, p := range splitLineParts(text) {
		body := p.body
		if reIncludeLine.MatchString(body) {
			body = ""
		}
		b.WriteString(body)
		b.WriteString(p.end)
	}
	return b.String()
}

type lineOrigin struct {
	key  string // "" for the concept/plan; the cleaned include path for an include
	line int    // 0-based line in that file
}

func endsWithLineEnd(s string) bool {
	if s == "" {
		return false
	}
	parts := splitLineParts(s)
	return len(parts) > 0 && parts[len(parts)-1].end != ""
}

func extendLineEnd(s string, pos int) int {
	if pos >= len(s) {
		return pos
	}
	for _, e := range []string{"\r\n", "\n", "\r", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", "\u2028", "\u2029"} {
		if strings.HasPrefix(s[pos:], e) {
			return pos + len(e)
		}
	}
	return pos
}

// spliceWithOrigins splices the includes as `splice` does and keeps, for every line of the result, the file and line it came
// from: ("", concept line) or ("include:<cleaned path>", include line).
func spliceWithOrigins(concept string, includes map[string]string) (string, []lineOrigin) {
	inc := map[string]string{}
	for k, t := range includes {
		inc[path.Clean(k)] = t
	}
	lines := splitWhenLines(concept)
	var starts []int
	off := 0
	for _, lp := range lines {
		starts = append(starts, off)
		off += len(lp.body) + len(lp.end)
	}
	lineOf := func(pos int) int {
		if len(lines) == 0 {
			return 0
		}
		i := sort.Search(len(starts), func(i int) bool { return starts[i] > pos }) - 1
		if i < 0 {
			i = 0
		}
		if i >= len(lines) {
			i = len(lines) - 1
		}
		return i
	}
	var b strings.Builder
	var origins []lineOrigin
	addConcept := func(seg string, base int) {
		for i, lp := range splitWhenLines(seg) {
			b.WriteString(lp.body)
			b.WriteString(lp.end)
			i2 := base + i
			if len(lines) > 0 && i2 >= len(lines) {
				i2 = len(lines) - 1
			}
			origins = append(origins, lineOrigin{"", i2})
		}
	}
	last := 0
	for _, ix := range reIncludeLine.FindAllStringSubmatchIndex(concept, -1) {
		if ix[0] > last {
			addConcept(concept[last:ix[0]], lineOf(last))
		}
		rel := concept[ix[2]:ix[3]]
		clean := path.Clean(rel)
		frag, has := inc[clean]
		if strings.HasPrefix(rel, "/") {
			has = false
		}
		if !has {
			// keep the directive and its line ending in one span: a line ending after the match would become a phantom line
			// and shift every later line's origin
			end := ix[1]
			seg := concept[ix[0]:end]
			if strings.HasSuffix(seg, "\r") && end < len(concept) && concept[end] == '\n' {
				end++
			} else if !endsWithLineEnd(seg) {
				end = extendLineEnd(concept, end)
			}
			addConcept(concept[ix[0]:end], lineOf(ix[0]))
			last = end
			continue
		} else {
			sub := reIncludeLine.ReplaceAllString(frag, "")
			repl := strings.TrimRight(sub, "\n") + "\n"
			fp := splitWhenLines(frag)
			for i, rp := range splitWhenLines(repl) {
				b.WriteString(rp.body)
				b.WriteString(rp.end)
				idx := i
				if idx >= len(fp) {
					if len(fp) == 0 {
						idx = 0
					} else {
						idx = len(fp) - 1
					}
				}
				origins = append(origins, lineOrigin{clean, idx})
			}
		}
		last = ix[1]
	}
	if last < len(concept) {
		addConcept(concept[last:], lineOf(last))
	}
	return b.String(), origins
}

// maskLines cuts the lines in cuts right after `say:` and drops the lines in drops with their line breaks.
func maskLines(text string, cuts, drops map[int]bool) string {
	var b strings.Builder
	for i, p := range splitLineParts(text) {
		if drops[i] {
			continue
		}
		if cuts[i] {
			lead := p.body[:len(p.body)-len(strings.TrimLeft(p.body, " \t"))]
			b.WriteString(lead + "say:" + p.end)
		} else {
			b.WriteString(p.body + p.end)
		}
	}
	return b.String()
}

// sayNoteSpans returns the line spans of the `say:` lines and `note` blocks of a block plan text.
func sayNoteSpans(text string) ([]blockSpan, bool) {
	lines, errs := blockLines(text)
	if len(errs) != 0 {
		return nil, false
	}
	if len(lines) == 0 {
		return nil, true
	}
	p := &blockParser{L: lines}
	p.body(lines[0].indent, false)
	if p.i < len(p.L) || len(p.errs) != 0 {
		return nil, false
	}
	return p.spans, true
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// contractSHA is the contract sha of a masked text (plan_source.contract_shas, D2).
func contractSHA(masked string) string {
	return sha256hex(contractHead + masked)
}

// draftSHA is the frame sha of a masked draft text (plan_source.contract_shas, D12).
func draftSHA(masked string) string {
	return sha256hex(draftHead + masked)
}

// blockBodyLines is plan_blocks.block_body_lines: the 0-based line indexes inside the ```playbook fence (blank lines and
// statements alike); ok is false when a block is opened and never closed.
func blockBodyLines(text string) ([]int, bool) {
	var out []int
	inside, opened := false, false
	for i, lp := range splitWhenLines(text) {
		if !inside {
			if reFence.MatchString(lp.body) {
				inside, opened = true, true
			}
			continue
		}
		if strings.HasPrefix(asciiTrim(lp.body), "```") {
			return out, true
		}
		out = append(out, i)
	}
	if opened {
		return nil, false
	}
	return out, true
}

// contractShas is plan_source.contract_shas: the masked text and the contract sha of the plan-carrying file and of each
// include, from the parse of the spliced plan mapped back to the files; a strict playbook keeps its text and the sha256 of
// its bytes. ok is false when the text does not parse or cannot be masked (no contract sha).
func contractShas(conceptText string, includes map[string]string, planKey string) (masked, shas map[string]string, flexible, ok bool) {
	masked, shas = map[string]string{}, map[string]string{}
	if planKey == "plan" {
		includes = nil // a plan.md is one file: no include: entry belongs to it or changes how it reads
	}
	spliced, origins := spliceWithOrigins(conceptText, includes)
	flex, draft, badMode := false, false, false
	for _, l := range pySplitLines(spliced) {
		if m := reMode.FindStringSubmatch(l); m != nil {
			switch asciiTrim(m[1]) {
			case "flexible":
				flex = true
			case "draft":
				draft = true
			case "strict":
			default:
				badMode = true
			}
		}
	}
	if badMode {
		return nil, nil, true, false
	}
	if !flex && !draft {
		masked[planKey], shas[planKey] = conceptText, sha256hex(conceptText)
		for k, t := range includes {
			masked["include:"+k], shas["include:"+k] = t, sha256hex(t)
		}
		return masked, shas, false, true
	}
	plan, errs := ParsePlan(spliced)
	if plan == nil || len(errs) > 0 || (flex && plan.Mode != "flexible") || (draft && plan.Mode != "draft") {
		return nil, nil, true, false
	}
	if draft {
		body, ok := blockBodyLines(spliced)
		if !ok {
			return nil, nil, true, false
		}
		total := map[string]map[int]int{}
		hit := map[string]map[int]int{}
		count := func(m map[string]map[int]int, key string, line int) {
			if m[key] == nil {
				m[key] = map[int]int{}
			}
			m[key][line]++
		}
		for _, o := range origins {
			key := planKey
			if o.key != "" {
				key = "include:" + o.key
			}
			count(total, key, o.line)
		}
		for _, idx := range body {
			if idx < 0 || idx >= len(origins) {
				return nil, nil, true, false
			}
			o := origins[idx]
			key := planKey
			if o.key != "" {
				key = "include:" + o.key
			}
			count(hit, key, o.line)
		}
		drops := map[string]map[int]bool{}
		for key, lines := range total {
			drops[key] = map[int]bool{}
			for line, n := range lines {
				if hit[key][line] >= n {
					drops[key][line] = true
				}
			}
		}
		m := maskLines(conceptText, nil, drops[planKey])
		masked[planKey], shas[planKey] = m, draftSHA(m)
		for k, t := range includes {
			clean := path.Clean(k)
			key := "include:" + clean
			mt := maskLines(t, nil, drops[key])
			masked["include:"+k], shas["include:"+k] = mt, draftSHA(mt)
		}
		return masked, shas, true, true
	}
	spans, spok := sayNoteSpans(spliced)
	if !spok {
		return nil, nil, true, false
	}
	cuts, drops := map[string]map[int]bool{}, map[string]map[int]bool{}
	put := func(m map[string]map[int]bool, key string, line int) {
		if m[key] == nil {
			m[key] = map[int]bool{}
		}
		m[key][line] = true
	}
	for _, sp := range spans {
		if sp.Kind == "say" {
			idx := sp.Line - 1
			if idx < 0 || idx >= len(origins) {
				return nil, nil, true, false
			}
			o := origins[idx]
			key := planKey
			if o.key != "" {
				key = "include:" + o.key
			}
			put(cuts, key, o.line)
		} else {
			for idx := sp.Start - 1; idx <= sp.End-1; idx++ {
				if idx < 0 || idx >= len(origins) {
					return nil, nil, true, false
				}
				o := origins[idx]
				key := planKey
				if o.key != "" {
					key = "include:" + o.key
				}
				put(drops, key, o.line)
			}
		}
	}
	m := maskLines(conceptText, cuts[planKey], drops[planKey])
	masked[planKey], shas[planKey] = m, contractSHA(m)
	for k, t := range includes {
		clean := path.Clean(k)
		key := "include:" + clean
		mt := maskLines(t, cuts[key], drops[key])
		masked["include:"+k], shas["include:"+k] = mt, contractSHA(mt)
	}
	return masked, shas, true, true
}

// digestOf is the v2 digest of files and the flexible flag of their plan text; ok is false when a flexible plan cannot be
// masked (no contract sha).
func digestOf(files []FileRef, conceptText string, inc map[string]string) (string, bool, bool) {
	planKeyName := "concept"
	for _, f := range files {
		if f.Key == planKey {
			planKeyName = planKey
		}
	}
	_, shas, flexible, ok := contractShas(conceptText, inc, planKeyName)
	if flexible && !ok {
		return "", true, false
	}
	var b strings.Builder
	b.WriteString(digestHead)
	for _, f := range orderKeys(files, conceptText) {
		sha := f.SHA256
		if sha == "" {
			sha = "-"
		}
		if flexible && ok {
			switch {
			case f.Key == "concept" && planKeyName == "concept", f.Key == planKey && planKeyName == planKey:
				sha = shas[planKeyName]
			case strings.HasPrefix(f.Key, "include:"):
				if c, have := shas[f.Key]; have {
					sha = c
				} else if c, have := shas["include:"+path.Clean(strings.TrimPrefix(f.Key, "include:"))]; have {
					sha = c
				}
			}
		}
		if isByteKey(f.Key) {
			b.WriteString(f.Key + "\t" + sha)
			if f.Exec && sha != "-" && f.Key != planKey { // the plan's line carries no exec bit, as the tool writes it
				b.WriteString("\tx")
			}
			b.WriteString("\n")
		} else {
			b.WriteString(f.Key + "\t" + f.Path + "\t" + sha + "\n")
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), flexible, true
}

// DigestOf is the v2 digest of a version's files; conceptText is the stored copy of the concept (or the plan text) and
// the optional includes map path -> text is needed for a flexible playbook, whose plan-carrying files take their contract
// sha (D2).
func DigestOf(files []FileRef, conceptText string, includes ...map[string]string) string {
	inc := map[string]string{}
	if len(includes) > 0 && includes[0] != nil {
		inc = includes[0]
	}
	d, _, _ := digestOf(files, conceptText, inc)
	return d
}

// digestAndFlexibleOfVersion is the digest of the copies stored for a version, read through `blob`, and whether the version
// is a flexible playbook.
func digestAndFlexibleOfVersion(v Version, blob func(sha string) ([]byte, error)) (string, bool, error) {
	text := ""
	planOnly := false
	for _, f := range v.Files {
		if f.Key == planKey {
			planOnly = true
		}
		if f.Key == "concept" || f.Key == planKey {
			b, err := blob(f.SHA256)
			if err != nil {
				return "", false, err
			}
			text = string(b)
		}
	}
	includes := map[string]string{}
	if !planOnly {
		for _, f := range v.Files {
			if strings.HasPrefix(f.Key, "include:") {
				b, err := blob(f.SHA256)
				if err != nil {
					return "", false, err
				}
				includes[strings.TrimPrefix(f.Key, "include:")] = string(b)
			}
		}
	}
	d, flexible, ok := digestOf(v.Files, text, includes)
	if flexible && !ok {
		return "", true, fmt.Errorf("the playbook cannot be masked: no contract sha")
	}
	return d, flexible, nil
}

// VersionDigest is the digest of the copies the plugin stores for a version.
func (p *Plugin) VersionDigest(v Version) (string, error) {
	d, _, err := digestAndFlexibleOfVersion(v, p.store.Blob)
	return d, err
}
