package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// A tree at a commit becomes playbooks the way `aipb playbook share` makes them from a checkout (plan_source.py), so that the digest the
// plugin computes is the one the tool computes: the plugin reads the bytes of the files named here, builds the files of the version
// and hands them to the same checks and the same assembly as a share (buildFiles, textOfVersion).
//
// Two shapes of playbook live in the tree (design.md, Decision 27, sub-decision a):
//   - a playbook: a folder holding `playbook.md` (or the old `plan.md`) with no `${NAME}` in it; its one file is `plan`;
//   - a case: a folder holding `values.env` with a `# concept: <path from the repository root>` line, the concept it names, the
//     includes of the concept, the case's own files (`file:`) and the files beside a concept called playbook.md or plan.md (`concept-file:`).
// The name is the folder's name (a case's without its `YYYYMMDD-HHMM_` prefix); the category is the folder that holds that folder.

var (
	reConceptLine = regexp.MustCompile(`(?m)^#[ \t\n\v\f\r]*concept:[ \t\n\v\f\r]*([^ \t\n\v\f\r]+)[ \t\n\v\f\r]*$`)
	reCasePrefix  = regexp.MustCompile(`^\d{8}-\d{4}_`)
)

const (
	maxTreeFiles   = 20000         // entries of a tree that are looked at
	maxImportBytes = 64 << 20      // the bytes one commit may bring in, over all its playbooks
	conceptName    = "playbook.md" // the name of a concept file that owns its folder
	oldConceptName = "plan.md"     // the old name: still accepted, the same rule
	valuesName     = "values.env"
)

// gitBytes is plan_source.git_bytes: the bytes as git reads a text file (CRLF becomes LF; a file with a NUL near its start is left).
func gitBytes(b []byte) []byte {
	head := b
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return b
	}
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

// ignoredRel is plan_source._ignored: what no agreement covers.
func ignoredRel(rel string, base map[string]bool) bool {
	parts := strings.Split(rel, "/")
	last := parts[len(parts)-1]
	for _, d := range parts[:len(parts)-1] {
		if d == "__pycache__" || d == ".git" {
			return true
		}
	}
	for _, suf := range []string{".pyc", ".pyo", ".log", ".swp", "~"} {
		if strings.HasSuffix(last, suf) {
			return true
		}
	}
	return last == ".DS_Store" || (len(parts) == 1 && base[last])
}

type tree struct {
	files map[string]TreeEntry
	paths []string // sorted bytewise
}

// isConceptName is plan_source.is_concept_name: `playbook.md`, or `plan.md` as the old name.
func isConceptName(base string) bool { return base == conceptName || base == oldConceptName }

// isPlaybookText is plan_source.is_playbook_text: the text has a `# Playbook: <title>` line (or the old `# Plan:`) or a block. An ordinary document that
// is called `playbook.md` has neither and is not a playbook.
func isPlaybookText(b []byte) bool {
	text := string(b)
	for _, l := range pySplitLines(text) {
		if reTitle.MatchString(l) {
			return true
		}
	}
	return hasBlock(text)
}

// conceptEntry is one of the two concept names in a folder: whether the folder holds it and what it says. An entry whose text is not
// known (a symlink, a file too big to read) counts as a playbook.
type conceptEntry struct {
	present bool
	text    []byte
	unknown bool
}

func (e conceptEntry) counts() bool { return e.present && (e.unknown || isPlaybookText(e.text)) }

// pickConcept is plan_source.pick_concept: the concept file of a folder and whether the two names clash. Both being playbooks is a
// clash (none is taken); else a `playbook.md` that is a playbook; else `plan.md` (the old name takes any file, as before); else none.
func pickConcept(pb, old conceptEntry) (file string, clash bool) {
	switch {
	case pb.counts() && old.counts():
		return "", true
	case pb.counts():
		return conceptName, false
	case old.present:
		return oldConceptName, false
	}
	return "", false
}

const conceptClashText = " — keep one: " + conceptName + " is the name, " + oldConceptName + " the old one"

// conceptIn is plan_source.folder_entries + pick_concept over the tree: a name is compared exactly as written, a directory of that
// name is no entry (a tree holds files only), a symlink counts. `read` gives a file's bytes, or why it is too big to read.
func (t *tree) conceptIn(dir string, read func(string) ([]byte, string, error)) (string, string, error) {
	entry := func(name string) (conceptEntry, error) {
		p := path.Join(dir, name)
		e, ok := t.files[p]
		if !ok {
			return conceptEntry{}, nil
		}
		if e.Symlink {
			return conceptEntry{present: true, unknown: true}, nil
		}
		b, broken, err := read(p)
		if err != nil {
			return conceptEntry{}, err
		}
		return conceptEntry{present: true, text: b, unknown: broken != ""}, nil
	}
	pb, err := entry(conceptName)
	if err != nil {
		return "", "", err
	}
	old, err := entry(oldConceptName)
	if err != nil {
		return "", "", err
	}
	file, clash := pickConcept(pb, old)
	if clash {
		return "", dir + ": holds both " + conceptName + " and " + oldConceptName + conceptClashText, nil
	}
	return file, "", nil
}

func (t *tree) has(p string) bool {
	e, ok := t.files[p]
	return ok && !e.Symlink
}

// under lists the paths below a folder, relative to it, sorted bytewise.
func (t *tree) under(dir string) []string {
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	var out []string
	for _, p := range t.paths {
		if rel, ok := strings.CutPrefix(p, prefix); ok && rel != "" {
			out = append(out, rel)
		}
	}
	return out
}

// folderFiles is plan_source.folder_files over the tree: the files of a folder that no ignore list leaves out; `base` are the top-level
// files that have keys of their own, `skipTop` the top-level folders left out, `concept` the folder of a concept (its `.work` and `.hg`
// and a plain `.git` stay out too), `exclude` the paths already in the agreement.
func (t *tree) folderFiles(dir string, base map[string]bool, skipTop map[string]bool, concept bool, exclude map[string]bool) []string {
	var out []string
	for _, rel := range t.under(dir) {
		top, _, nested := strings.Cut(rel, "/")
		if nested && skipTop[top] {
			continue
		}
		if concept && nested && (top == ".work" || top == ".hg") {
			continue
		}
		if ignoredRel(rel, base) || (concept && rel == ".git") {
			continue
		}
		full := rel
		if dir != "" {
			full = dir + "/" + rel
		}
		if exclude[full] {
			continue
		}
		out = append(out, rel)
	}
	return out
}

// gitFound is a playbook the tree holds, built.
type gitFound struct {
	Name, Dir, Category string
	Version             Version
	Blobs               map[string][]byte
}

// fetcher reads files at a commit, once each, and counts the bytes brought in.
type fetcher struct {
	src      Source
	sha      string
	cache    map[string][]byte
	total    int
	deadline time.Time
}

var errOverBudget = errors.New("the commit brings in more bytes than one import takes")

// importBudget is how many bytes one commit may bring in over all its playbooks.
var importBudget = maxImportBytes

func (f *fetcher) get(p string) ([]byte, error) {
	if b, ok := f.cache[p]; ok {
		return b, nil
	}
	if !f.deadline.IsZero() && time.Now().After(f.deadline) {
		return nil, errors.New("the import took longer than it may")
	}
	b, err := f.src.Get(f.sha, p)
	if err != nil {
		return nil, err
	}
	if f.total+len(b) > importBudget { // a file that does not fit is not counted: a smaller one after it may
		return nil, errOverBudget
	}
	f.total += len(b)
	b = gitBytes(b)
	f.cache[p] = b
	return b, nil
}

// readPlaybooks makes the playbooks of a tree. A playbook that cannot be taken is a line of `problems` and the rest go on; an error is
// the platform failing, which fails the commit (nothing of it is taken).
func readPlaybooks(src Source, sha, root string, entries []TreeEntry, deadline time.Time) (found []gitFound, present []string, problems []string, err error) {
	t := &tree{files: map[string]TreeEntry{}}
	unsafe := 0
	for _, e := range entries {
		if !safeTreePath(e.Path) {
			unsafe++
			continue
		}
		if root != "" && !strings.HasPrefix(e.Path, root+"/") {
			continue // never read outside the configured root
		}
		if len(t.files) >= maxTreeFiles {
			return nil, nil, nil, fmt.Errorf("the tree under the root holds more than %d files", maxTreeFiles)
		}
		t.files[e.Path] = e
		t.paths = append(t.paths, e.Path)
	}
	sort.Strings(t.paths)
	if unsafe > 0 {
		problems = append(problems, fmt.Sprintf("%d file(s) with a path that is not a clean path inside the repository were left out", unsafe))
	}
	f := &fetcher{src: src, sha: sha, cache: map[string][]byte{}, deadline: deadline}

	type candidate struct {
		dir, name string
		file      string // the concept file of a playbook that is only a plan
		isCase    bool
		concept   string
		broken    string // why its first file cannot be read: the folder is still there, so it is not gone
	}
	var cands []candidate
	isCase := map[string]bool{} // folders whose values.env names a concept
	read := func(p string) ([]byte, string, error) {
		b, gerr := f.get(p)
		switch {
		case errors.Is(gerr, errTooBig) || errors.Is(gerr, errOverBudget):
			return nil, gerr.Error(), nil
		case gerr != nil:
			return nil, "", gerr
		}
		return b, "", nil
	}
	for _, p := range t.paths { // the cases first: a folder with both files is a case
		dir, base := path.Split(p)
		dir = strings.TrimSuffix(dir, "/")
		if base != valuesName {
			continue
		}
		if !t.has(p) {
			problems = append(problems, dir+": "+valuesName+" is a symlink")
			continue
		}
		b, broken, rerr := read(p)
		if rerr != nil {
			return nil, nil, nil, rerr
		}
		if broken != "" { // its name is the folder's, a case's own is not known: the folder keeps its name and its versions
			cands = append(cands, candidate{dir: dir, name: reCasePrefix.ReplaceAllString(path.Base(dir), ""), isCase: true, broken: p + ": " + broken})
			isCase[dir] = true
			continue
		}
		if m := reConceptLine.FindSubmatch(b); m != nil {
			isCase[dir] = true
			cands = append(cands, candidate{dir: dir, name: reCasePrefix.ReplaceAllString(path.Base(dir), ""), isCase: true, concept: path.Clean(string(m[1]))})
		}
	}
	doneDir := map[string]bool{}
	for _, p := range t.paths {
		dir, base := path.Split(p)
		dir = strings.TrimSuffix(dir, "/")
		if !isConceptName(base) || isCase[dir] || doneDir[dir] {
			continue
		}
		doneDir[dir] = true
		file, why, cerr := t.conceptIn(dir, read)
		if cerr != nil {
			return nil, nil, nil, cerr
		}
		if why != "" {
			problems = append(problems, why)
			continue
		}
		if file == "" { // a `playbook.md` that is no playbook: an ordinary document, as any other
			continue
		}
		p = path.Join(dir, file)
		base = file
		if !t.has(p) {
			problems = append(problems, dir+": "+base+" is a symlink")
			continue
		}
		b, broken, rerr := read(p)
		if rerr != nil {
			return nil, nil, nil, rerr
		}
		if broken != "" {
			cands = append(cands, candidate{dir: dir, name: path.Base(dir), file: file, broken: p + ": " + broken})
			continue
		}
		if !rePlaceholder.Match(b) { // a plan with a `${NAME}` is a concept: its cases are the playbooks, not the concept itself
			cands = append(cands, candidate{dir: dir, name: path.Base(dir), file: file})
		}
	}

	count := map[string]int{}
	for _, c := range cands {
		count[c.name]++
	}
	made := map[string]bool{}
	for _, c := range cands {
		if dir := c.dir; dir == "" || dir == "." {
			problems = append(problems, "a playbook at the top of the tree has no folder to name it")
			continue
		}
		if !nameRe.MatchString(c.name) {
			problems = append(problems, fmt.Sprintf("%s: %q is not a playbook name (lowercase letters, digits and dashes)", c.dir, clip(c.name, 60)))
			continue
		}
		present = append(present, c.name)
		if c.broken != "" {
			problems = append(problems, c.broken+" (the playbook keeps its versions)")
			continue
		}
		if count[c.name] > 1 {
			if !made[c.name] {
				problems = append(problems, fmt.Sprintf("%s: more than one folder makes the playbook name %s, none is taken", c.name, c.name))
				made[c.name] = true
			}
			continue
		}
		var v Version
		var blobs map[string][]byte
		var why string
		if c.isCase {
			v, blobs, why, err = buildCase(t, f, c.name, c.dir, c.concept)
		} else {
			v, blobs, why, err = buildPlan(c.file, f, c.name, c.dir)
		}
		if err != nil {
			return nil, nil, nil, err
		}
		if why != "" {
			problems = append(problems, c.dir+": "+why)
			continue
		}
		found = append(found, gitFound{Name: c.name, Dir: c.dir, Category: categoryOf(c.dir, root), Version: v, Blobs: blobs})
	}
	sort.Strings(present)
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found, present, problems, nil
}

// categoryOf is the folder that holds a playbook's folder, below the root: `ops/rollout/backend` under the root `ops` is `rollout`.
func categoryOf(dir, root string) string {
	rel := dir
	if root != "" {
		rel = strings.TrimPrefix(dir, root+"/")
	}
	c := path.Dir(rel)
	if c == "." {
		return ""
	}
	return c
}

func fileOf(key, p string, exec bool, data []byte) publishFile {
	sum := sha256.Sum256(data)
	return publishFile{Key: key, Path: p, Exec: exec, SHA256: hex.EncodeToString(sum[:]), Data: base64.StdEncoding.EncodeToString(data)}
}

func buildPlan(file string, f *fetcher, name, dir string) (Version, map[string][]byte, string, error) {
	b, err := f.get(path.Join(dir, file))
	if err != nil {
		return refused(err)
	}
	return finishVersion(name, []publishFile{fileOf(planKey, file, false, b)})
}

// refused turns what a read gave into the line of a playbook that is not taken, or the failure of the commit.
func refused(err error) (Version, map[string][]byte, string, error) {
	if errors.Is(err, errTooBig) || errors.Is(err, errOverBudget) {
		return Version{}, nil, err.Error(), nil
	}
	return Version{}, nil, "", err
}

func buildCase(t *tree, f *fetcher, name, dir, conceptPath string) (Version, map[string][]byte, string, error) {
	if !t.has(conceptPath) {
		return Version{}, nil, fmt.Sprintf("the concept %s is not a file of the tree under the root", clip(conceptPath, 120)), nil
	}
	valuesPath := path.Join(dir, valuesName)
	conceptBytes, err := f.get(conceptPath)
	if err != nil {
		return refused(err)
	}
	valuesBytes, err := f.get(valuesPath)
	if err != nil {
		return refused(err)
	}
	var files []publishFile
	taken := map[string]bool{conceptPath: true, valuesPath: true}
	files = append(files, fileOf("concept", conceptPath, t.files[conceptPath].Exec, conceptBytes), fileOf("values", valuesPath, t.files[valuesPath].Exec, valuesBytes))
	if readme := path.Join(dir, "README.md"); t.has(readme) {
		b, err := f.get(readme)
		if err != nil {
			return refused(err)
		}
		files = append(files, fileOf("readme", readme, t.files[readme].Exec, b))
		taken[readme] = true
	}
	seen := map[string]bool{}
	for _, m := range reIncludeLine.FindAllStringSubmatch(string(conceptBytes), -1) {
		inc := path.Clean(m[1])
		if seen[inc] {
			continue
		}
		seen[inc] = true
		if !t.has(inc) {
			return Version{}, nil, fmt.Sprintf("the include %s is not a file of the tree under the root", clip(inc, 120)), nil
		}
		b, err := f.get(inc)
		if err != nil {
			return refused(err)
		}
		files = append(files, fileOf("include:"+inc, inc, t.files[inc].Exec, b))
		taken[inc] = true
	}
	caseBase := map[string]bool{valuesName: true, "README.md": true, "result.md": true}
	for _, rel := range t.folderFiles(dir, caseBase, nil, false, taken) {
		files = append(files, publishFile{Key: "file:" + rel, Path: rel})
		taken[path.Join(dir, rel)] = true
	}
	if isConceptName(path.Base(conceptPath)) {
		cdir := path.Dir(conceptPath)
		if _, why, cerr := t.conceptIn(cdir, func(p string) ([]byte, string, error) {
			b, gerr := f.get(p)
			if errors.Is(gerr, errTooBig) || errors.Is(gerr, errOverBudget) {
				return nil, gerr.Error(), nil
			}
			return b, "", gerr
		}); cerr != nil {
			return refused(cerr)
		} else if why != "" {
			return Version{}, nil, why, nil
		}
		for _, rel := range t.folderFiles(cdir, map[string]bool{path.Base(conceptPath): true, "result.md": true}, map[string]bool{"runs": true}, true, taken) {
			files = append(files, publishFile{Key: "concept-file:" + rel, Path: rel})
		}
	}
	if len(files) > maxFiles {
		return Version{}, nil, fmt.Sprintf("it has %d files, at most %d can be taken", len(files), maxFiles), nil
	}
	for i, pf := range files { // the folders' files are read only now that their number is known to be allowed
		if pf.Data != "" {
			continue
		}
		full := pf.Path
		if strings.HasPrefix(pf.Key, "file:") {
			full = path.Join(dir, pf.Path)
		} else {
			full = path.Join(path.Dir(conceptPath), pf.Path)
		}
		if t.files[full].Symlink {
			return Version{}, nil, fmt.Sprintf("%s is a symlink: a file is read as itself, never through a link", clip(full, 120)), nil
		}
		b, err := f.get(full)
		if err != nil {
			return refused(err)
		}
		files[i] = fileOf(pf.Key, pf.Path, t.files[full].Exec, b)
	}
	return finishVersion(name, files)
}

// finishVersion is a share's checks and assembly over the files read from the tree.
func finishVersion(name string, files []publishFile) (Version, map[string][]byte, string, error) {
	if len(files) > maxFiles {
		return Version{}, nil, fmt.Sprintf("it has %d files, at most %d can be taken", len(files), maxFiles), nil
	}
	refs, blobs, byKey, code, msg := buildFiles(files)
	if code != 0 {
		return Version{}, nil, msg, nil
	}
	text, err := textOfVersion(name, byKey, maxTextSize)
	if err != nil {
		return Version{}, nil, err.Error(), nil
	}
	plan, perrs := ParsePlan(text)
	if plan == nil {
		return Version{}, nil, "the server cannot parse the playbook: " + strings.Join(perrs, "; "), nil
	}
	if bad := playbookProblems(plan); bad != "" {
		return Version{}, nil, "the server refuses the playbook: " + bad, nil
	}
	tsha := sha256.Sum256([]byte(text))
	return Version{Playbook: name, Text: text, TextSHA: hex.EncodeToString(tsha[:]), Structure: "{}", Files: refs}, blobs, "", nil
}
