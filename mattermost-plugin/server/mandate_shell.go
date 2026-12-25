package main

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

// The mandate covers only the step's own command (Decision 69): a command that holds ansible-playbook is read as a shell
// structure — an optional ssh wrapper, segments split on `&&` and `;`, one ansible segment with a closed set of flags —
// and every other piece of the line is refused unless it is one of the few harmless ones named here.

var (
	mandateSSHSingle    = regexp.MustCompile(`^ssh\s+([A-Za-z0-9_][A-Za-z0-9_.@-]*)\s+'([^']*)'$`)
	mandateSSHDouble    = regexp.MustCompile(`^ssh\s+([A-Za-z0-9_][A-Za-z0-9_.@-]*)\s+"([^"]*)"$`)
	mandateRedirect     = regexp.MustCompile(`^([^>]*?)\s*>\s*([A-Za-z0-9_./-]+\.log)\s+2>&1$`)
	mandateVerbose      = regexp.MustCompile(`^-v+$`)
	mandateGrepAttached = regexp.MustCompile(`^-[ABC][0-9]{1,4}$`)
	mandateNumber       = regexp.MustCompile(`^[0-9]{1,6}$`)
	mandatePlainWord    = regexp.MustCompile(`^[A-Za-z0-9_.:=/@+,][A-Za-z0-9_.:=/@+,-]*$`)
	mandatePathWord     = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
	mandateTagValue     = regexp.MustCompile(`^[A-Za-z0-9_.-]+(,[A-Za-z0-9_.-]+)*$`)
)

// mandateSplit splits the inner command of a line into segments on `&&` and `;` outside quotes, and refuses a pipe, a
// lone `&`, an input redirect, a backtick, a command substitution, a backslash and a newline anywhere.
func mandateSplit(s string) ([]string, bool) {
	if strings.ContainsAny(s, "\n\r`\\") || strings.Contains(s, "$(") {
		return nil, false
	}
	var segs []string
	var cur strings.Builder
	var q rune
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		if q != 0 {
			cur.WriteRune(c)
			if c == q {
				q = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			q = c
			cur.WriteRune(c)
		case ';':
			segs = append(segs, cur.String())
			cur.Reset()
		case '&':
			if i+1 < len(rs) && rs[i+1] == '&' {
				segs = append(segs, cur.String())
				cur.Reset()
				i++
			} else if strings.HasSuffix(cur.String(), ">") {
				cur.WriteRune(c)
			} else {
				return nil, false
			}
		case '|', '<':
			return nil, false
		default:
			cur.WriteRune(c)
		}
	}
	if q != 0 {
		return nil, false
	}
	segs = append(segs, cur.String())
	for i := range segs {
		segs[i] = strings.TrimSpace(segs[i])
		if segs[i] == "" {
			return nil, false
		}
	}
	return segs, true
}

// mandateWords splits a segment into words on unquoted whitespace; a quoted span joins the word it is in.
func mandateWords(s string) ([]string, bool) {
	var out []string
	var cur strings.Builder
	var q rune
	has := false
	for _, c := range s {
		switch {
		case q != 0:
			if c == q {
				q = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			q = c
			has = true
		case c == ' ' || c == '\t':
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		case strings.ContainsRune("{}*?[]~", c):
			return nil, false
		default:
			cur.WriteRune(c)
			has = true
		}
	}
	if q != 0 {
		return nil, false
	}
	if has {
		out = append(out, cur.String())
	}
	return out, true
}

// mandateBinding names the flags whose value must be the step's own: the inventory, the limit and the extra vars.
func mandateBinding(flag string) string {
	switch flag {
	case "-i", "--inventory":
		return "inventory"
	case "-l", "--limit":
		return "limit"
	case "-e", "--extra-vars":
		return "extra"
	}
	return ""
}

// mandateDoPairs reads the (binding flag, value) pairs the step's `do` holds, in both `-l v` and `--limit=v` forms.
func mandateDoPairs(do string) (map[string]bool, bool) {
	pairs := map[string]bool{}
	hasLimit := false
	toks := mandateTokens(do)
	for i, t := range toks {
		if k, v, ok := strings.Cut(t, "="); ok && strings.HasPrefix(k, "--") {
			if b := mandateBinding(k); b != "" {
				pairs[b+"\x00"+v] = true
				hasLimit = hasLimit || b == "limit"
			}
			continue
		}
		if b := mandateBinding(t); b != "" {
			hasLimit = hasLimit || b == "limit"
			if i+1 < len(toks) {
				pairs[b+"\x00"+toks[i+1]] = true
			}
		}
	}
	return pairs, hasLimit
}

// mandateAnsibleSegment judges one ansible-playbook segment (the redirect to a log already cut off) against the `do`.
func mandateAnsibleSegment(words []string, do string) bool {
	doTokens := mandateTokens(do)
	if words[0] != "ansible-playbook" && !inList(doTokens, words[0]) {
		return false
	}
	pairs, doLimit := mandateDoPairs(do)
	var files []string
	limit := false
	value := func(flag, val string) bool {
		if val == "" || strings.HasPrefix(val, "-") {
			return false
		}
		switch flag {
		case "-t", "--tags", "--skip-tags":
			return mandateTagValue.MatchString(val) && !inList(strings.Split(val, ","), "never")
		}
		b := mandateBinding(flag)
		if b == "" || !pairs[b+"\x00"+val] {
			return false
		}
		limit = limit || b == "limit"
		return true
	}
	for i := 1; i < len(words); i++ {
		t := words[i]
		if !strings.HasPrefix(t, "-") {
			if !mandateFileToken.MatchString(t) {
				return false
			}
			files = append(files, t)
			continue
		}
		if k, v, ok := strings.Cut(t, "="); ok && strings.HasPrefix(k, "--") {
			if !value(k, v) {
				return false
			}
			continue
		}
		switch t {
		case "--check", "-C", "--syntax-check", "--list-hosts", "--list-tasks", "--list-tags":
			continue
		case "--diff", "-D":
			if !inList(doTokens, t) {
				return false
			}
			continue
		}
		if mandateVerbose.MatchString(t) {
			if len(t) > 3 && !inList(doTokens, t) {
				return false
			}
			continue
		}
		if i+1 >= len(words) || !value(t, words[i+1]) {
			return false
		}
		i++
	}
	if mandateFileInDo.MatchString(do) {
		if len(files) == 0 || !mandateTokensIn(do, files) {
			return false
		}
	} else if !wordIn(do, "ansible-playbook") {
		return false
	}
	return limit || !doLimit
}

func inList(list []string, s string) bool {
	for _, t := range list {
		if t == s {
			return true
		}
	}
	return false
}

// mandateLogDirOK says whether the log's directory is /tmp or one the step's text names (a word that is the directory
// or a prefix of it).
func mandateLogDirOK(logPath, do string) bool {
	dir := path.Dir(logPath)
	if dir == "/tmp" || strings.HasPrefix(dir, "/tmp/") {
		return true
	}
	for _, t := range mandateTokens(do) {
		t = strings.TrimRight(t, "/")
		if strings.HasPrefix(t, "/") && (dir == t || strings.HasPrefix(dir, t+"/")) {
			return true
		}
	}
	return false
}

func mandateGrepOK(w []string) bool {
	pattern := 0
	for i := 1; i < len(w); i++ {
		switch {
		case w[i] == "-A" || w[i] == "-B" || w[i] == "-C":
			if i+1 >= len(w) || !mandateNumber.MatchString(w[i+1]) {
				return false
			}
			i++
		case mandateGrepAttached.MatchString(w[i]):
		case mandatePlainWord.MatchString(w[i]):
			pattern++
		default:
			return false
		}
	}
	return pattern == 1
}

func mandateTailOK(w []string, log string) bool {
	if log == "" {
		return false
	}
	rest := w[1:]
	if len(rest) == 3 && rest[0] == "-n" && mandateNumber.MatchString(rest[1]) {
		rest = rest[2:]
	}
	return len(rest) == 1 && rest[0] == log
}

// mandateAnsibleCovers says whether the whole line is the step's ansible command and nothing besides it: at most a
// leading `cd <path>`, and after the playbook `echo rc=$?`, a `grep` with context options or a `tail` of its own log.
func mandateAnsibleCovers(raw, do string) bool {
	for _, c := range raw {
		if unicode.IsControl(c) && c != '\t' && c != '\n' || unicode.IsSpace(c) && c != ' ' && c != '\t' && c != '\n' {
			return false
		}
	}
	s := strings.TrimSpace(raw)
	inner := s
	for _, re := range []*regexp.Regexp{mandateSSHSingle, mandateSSHDouble} {
		if m := re.FindStringSubmatch(s); m != nil {
			inner = m[2]
			if !inList(mandateTokens(do), m[1]) {
				return false
			}
			break
		}
	}
	segs, ok := mandateSplit(inner)
	if !ok {
		return false
	}
	at, log := -1, ""
	for i, sg := range segs {
		if f := strings.Fields(sg); len(f) > 0 && strings.ToLower(path.Base(f[0])) == "ansible-playbook" {
			if at >= 0 {
				return false
			}
			at = i
		}
	}
	if at < 0 {
		return false
	}
	for i, sg := range segs {
		w := strings.Fields(sg)
		switch {
		case i == at:
			head := sg
			if m := mandateRedirect.FindStringSubmatch(sg); m != nil && !strings.Contains(m[2], "..") {
				if !mandateLogDirOK(m[2], do) {
					return false
				}
				head, log = m[1], m[2]
			}
			if strings.ContainsAny(head, "<>$") {
				return false
			}
			words, ok := mandateWords(head)
			if !ok || !mandateAnsibleSegment(words, do) {
				return false
			}
		case i < at:
			if i != 0 || len(w) != 2 || w[0] != "cd" || !mandatePathWord.MatchString(w[1]) || !inList(mandateTokens(do), w[1]) {
				return false
			}
		case strings.Join(w, " ") == "echo rc=$?":
		case w[0] == "grep":
			if !mandateGrepOK(w) {
				return false
			}
		case w[0] == "tail":
			if !mandateTailOK(w, log) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
