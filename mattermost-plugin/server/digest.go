package main

import (
	"crypto/sha256"
	"encoding/hex"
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

// isFlexibleText says a playbook text carries the header `Mode: flexible`.
func isFlexibleText(text string) bool {
	for _, l := range pySplitLines(text) {
		if m := reMode.FindStringSubmatch(l); m != nil && asciiTrim(m[1]) == "flexible" {
			return true
		}
	}
	return false
}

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

// maskText is plan_source._mask_text: each `say:` line cut right after the keyword, each `note` block removed with its line breaks.
func maskText(text string, spans []blockSpan, offset int) string {
	parts := splitLineParts(text)
	drop, cuts := map[int]bool{}, map[int]bool{}
	for _, sp := range spans {
		if sp.Kind == "say" {
			cuts[sp.Line-1-offset] = true
		} else {
			for i := sp.Start - 1 - offset; i <= sp.End-1-offset; i++ {
				drop[i] = true
			}
		}
	}
	var b strings.Builder
	for i, p := range parts {
		if drop[i] {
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

// includeSpans returns the spans of an include fragment, wrapped in a fence and parsed as a block.
func includeSpans(text string) []blockSpan {
	wrapped := "```playbook\n" + text
	if !strings.HasSuffix(text, "\n") && !strings.HasSuffix(text, "\r") {
		wrapped += "\n"
	}
	wrapped += "```\n"
	spans, ok := sayNoteSpans(wrapped)
	if !ok {
		return nil
	}
	for i := range spans {
		spans[i].Line--
		spans[i].Start--
		spans[i].End--
	}
	return spans
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// contractSHA is the contract sha of a masked text (plan_source.contract_shas, D2).
func contractSHA(masked string) string {
	return sha256hex(contractHead + masked)
}

// contractShas is plan_source.contract_shas: the masked text and the contract sha of the plan-carrying file and of each
// include; a strict playbook keeps its text and the sha256 of its bytes.
func contractShas(conceptText string, includes map[string]string, planKey string) (masked, shas map[string]string) {
	masked, shas = map[string]string{}, map[string]string{}
	if !isFlexibleText(conceptText) {
		masked[planKey], shas[planKey] = conceptText, sha256hex(conceptText)
		for k, t := range includes {
			masked["include:"+k], shas["include:"+k] = t, sha256hex(t)
		}
		return masked, shas
	}
	spans, _ := sayNoteSpans(blankIncludes(conceptText))
	m := maskText(conceptText, spans, 0)
	masked[planKey], shas[planKey] = m, contractSHA(m)
	for k, t := range includes {
		mt := maskText(t, includeSpans(t), 0)
		masked["include:"+k], shas["include:"+k] = mt, contractSHA(mt)
	}
	return masked, shas
}

// DigestOf is the v2 digest of a version's files; conceptText is the stored copy of the concept (or the plan text) and
// the optional includes map path -> text is needed for a flexible playbook, whose plan-carrying files take their contract
// sha (D2).
func DigestOf(files []FileRef, conceptText string, includes ...map[string]string) string {
	inc := map[string]string{}
	if len(includes) > 0 && includes[0] != nil {
		inc = includes[0]
	}
	flexible := isFlexibleText(conceptText)
	planKeyName := "concept"
	for _, f := range files {
		if f.Key == planKey {
			planKeyName = planKey
		}
	}
	var shas map[string]string
	if flexible {
		_, shas = contractShas(conceptText, inc, planKeyName)
	}
	var b strings.Builder
	b.WriteString(digestHead)
	for _, f := range orderKeys(files, conceptText) {
		sha := f.SHA256
		if sha == "" {
			sha = "-"
		}
		if flexible {
			switch {
			case f.Key == "concept" && planKeyName == "concept", f.Key == planKey && planKeyName == planKey:
				sha = shas[planKeyName]
			case strings.HasPrefix(f.Key, "include:"):
				if c, ok := shas[f.Key]; ok {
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
	return hex.EncodeToString(sum[:])
}

// digestAndFlexibleOfVersion is the digest of the copies stored for a version, read through `blob`, and whether the version
// is a flexible playbook.
func digestAndFlexibleOfVersion(v Version, blob func(sha string) ([]byte, error)) (string, bool, error) {
	text := ""
	for _, f := range v.Files {
		if f.Key == "concept" || f.Key == planKey {
			b, err := blob(f.SHA256)
			if err != nil {
				return "", false, err
			}
			text = string(b)
		}
	}
	flexible := isFlexibleText(text)
	includes := map[string]string{}
	if flexible {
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
	return DigestOf(v.Files, text, includes), flexible, nil
}

// VersionDigest is the digest of the copies the plugin stores for a version.
func (p *Plugin) VersionDigest(v Version) (string, error) {
	d, _, err := digestAndFlexibleOfVersion(v, p.store.Blob)
	return d, err
}
