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

// DigestOf is the v2 digest of a version's files; conceptText is the stored copy of the concept (it orders the includes).
func DigestOf(files []FileRef, conceptText string) string {
	var b strings.Builder
	b.WriteString(digestHead)
	for _, f := range orderKeys(files, conceptText) {
		sha := f.SHA256
		if sha == "" {
			sha = "-"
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

// VersionDigest is the digest of the copies the plugin stores for a version.
func (p *Plugin) VersionDigest(v Version) (string, error) {
	text := ""
	for _, f := range v.Files {
		if f.Key == "concept" {
			b, err := p.store.Blob(f.SHA256)
			if err != nil {
				return "", err
			}
			text = string(b)
		}
	}
	return DigestOf(v.Files, text), nil
}
