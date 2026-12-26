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
	mandateSSHSingle     = regexp.MustCompile(`^ssh\s+([A-Za-z0-9_][A-Za-z0-9_.@-]*)\s+'([^']*)'$`)
	mandateSSHDouble     = regexp.MustCompile(`^ssh\s+([A-Za-z0-9_][A-Za-z0-9_.@-]*)\s+"([^"]*)"$`)
	mandateRedirect      = regexp.MustCompile(`^([^>]*?)\s*>\s*([A-Za-z0-9_./-]+\.log)\s+2>&1$`)
	mandateVerbose       = regexp.MustCompile(`^-v+$`)
	mandateGrepAttached  = regexp.MustCompile(`^-[ABC][0-9]{1,4}$`)
	mandateNumber        = regexp.MustCompile(`^[0-9]{1,6}$`)
	mandatePlainWord     = regexp.MustCompile(`^[A-Za-z0-9_.:=/@+,][A-Za-z0-9_.:=/@+,-]*$`)
	mandateQuotedPattern = regexp.MustCompile(`^[A-Za-z0-9 _.:=-]+$`)
	mandatePathWord      = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
	mandateTagValue      = regexp.MustCompile(`^[A-Za-z0-9_.-]+(,[A-Za-z0-9_.-]+)*$`)
)

// mandateSplit splits the inner command of a line into segments on `&&` and `;` outside quotes, and refuses a pipe, a
// lone `&`, an input redirect, a backtick, a command substitution, a backslash and a newline anywhere. A refusal for a
// backslash, a newline, a backtick or `$(` carries its reason (mandateEscapeWhy); any other refusal carries "".
func mandateSplit(s string) ([]string, string, bool) {
	for _, bad := range []struct{ has, name string }{{"\\", "a backslash"}, {"\n", "a newline"}, {"\r", "a newline"}, {"`", "a backtick"}, {"$(", "a command substitution $("}} {
		if strings.Contains(s, bad.has) {
			return nil, mandateEscapeWhy(bad.name), false
		}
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
				return nil, "", false
			}
		case '|', '<':
			return nil, "", false
		default:
			cur.WriteRune(c)
		}
	}
	if q != 0 {
		return nil, "", false
	}
	segs = append(segs, cur.String())
	for i := range segs {
		segs[i] = strings.TrimSpace(segs[i])
		if segs[i] == "" {
			return nil, "", false
		}
	}
	return segs, "", true
}

// mandateEscapeWhy is the reason of a refusal for a character the mandate does not read, with the way out.
func mandateEscapeWhy(what string) string {
	return "the command holds " + what + "; escapes are not read — put the remote part in single quotes, unescaped (ssh host 'cd …; ansible-playbook …; echo rc=$?')"
}

// mandateCut shortens a piece of the role's own command text for a reason: a control character becomes a space, a format
// character (a right-to-left override, a zero-width space) is dropped, at most n runes.
func mandateCut(s string, n int) string {
	var b strings.Builder
	for _, c := range s {
		if unicode.Is(unicode.Cf, c) {
			continue
		}
		if unicode.IsControl(c) {
			c = ' '
		}
		b.WriteRune(c)
	}
	r := []rune(strings.TrimSpace(b.String()))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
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

// mandateAnsibleSegment judges one ansible-playbook segment (the redirect to a log already cut off) against the `do`. A
// refusal carries its reason: only names and pieces of the role's own words, never a value of the step's `do`.
func mandateAnsibleSegment(words []string, do string) (bool, string) {
	doTokens := mandateTokens(do)
	if words[0] != "ansible-playbook" && !inList(doTokens, words[0]) {
		return false, "the program " + mandateCut(words[0], 40) + " is not the step's"
	}
	pairs, doLimit := mandateDoPairs(do)
	var files []string
	limit := false
	why := ""
	value := func(flag, val string) bool {
		if val == "" || strings.HasPrefix(val, "-") {
			why = "the flag " + mandateCut(flag, 40) + " has no value"
			return false
		}
		switch flag {
		case "-t", "--tags", "--skip-tags":
			if !mandateTagValue.MatchString(val) || inList(strings.Split(val, ","), "never") {
				why = "the value of " + flag + " is not allowed"
				return false
			}
			return true
		}
		b := mandateBinding(flag)
		if b == "" {
			why = "the flag " + mandateCut(flag, 40) + " is not allowed"
			return false
		}
		if !pairs[b+"\x00"+val] {
			if b == "extra" {
				why = "the value of " + flag + " is not the step's"
			} else {
				why = "the value " + mandateCut(val, 40) + " of " + flag + " is not the step's"
			}
			return false
		}
		limit = limit || b == "limit"
		return true
	}
	for i := 1; i < len(words); i++ {
		t := words[i]
		if !strings.HasPrefix(t, "-") {
			if !mandateFileToken.MatchString(t) {
				return false, "the word " + mandateCut(t, 40) + " is not a playbook file"
			}
			files = append(files, t)
			continue
		}
		if k, v, ok := strings.Cut(t, "="); ok && strings.HasPrefix(k, "--") {
			if !value(k, v) {
				return false, why
			}
			continue
		}
		switch t {
		case "--check", "-C", "--syntax-check", "--list-hosts", "--list-tasks", "--list-tags":
			continue
		case "--diff", "-D":
			if !inList(doTokens, t) {
				return false, "the flag " + t + " is not in the step's command"
			}
			continue
		}
		if mandateVerbose.MatchString(t) {
			if len(t) > 3 && !inList(doTokens, t) {
				return false, "the flag " + t + " is not in the step's command"
			}
			continue
		}
		if i+1 >= len(words) {
			return false, "the flag " + mandateCut(t, 40) + " has no value"
		}
		if !value(t, words[i+1]) {
			return false, why
		}
		i++
	}
	if mandateFileInDo.MatchString(do) {
		if len(files) == 0 {
			return false, "the command names no playbook file; the step's does"
		}
		for _, f := range files {
			if !wordIn(do, f) {
				return false, "the playbook file " + mandateCut(f, 60) + " is not the step's"
			}
		}
	} else if !wordIn(do, "ansible-playbook") {
		return false, ""
	}
	if !limit && doLimit {
		return false, "the step's command limits the hosts with --limit; the command does not"
	}
	return true, ""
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

// mandateGrepWords splits a grep segment on spaces and tabs; a word is either plain or one single-quoted span of the
// plain pattern characters. Any other quote, a quote inside a word, an empty or an unclosed span refuses the segment.
func mandateGrepWords(s string) (words []string, quoted []bool, ok bool) {
	rs := []rune(s)
	for i := 0; i < len(rs); {
		if rs[i] == ' ' || rs[i] == '\t' {
			i++
			continue
		}
		j := i
		if rs[i] == '\'' {
			j = i + 1
			for j < len(rs) && rs[j] != '\'' {
				j++
			}
			if j >= len(rs) || (j+1 < len(rs) && rs[j+1] != ' ' && rs[j+1] != '\t') {
				return nil, nil, false
			}
			words = append(words, string(rs[i+1:j]))
			quoted = append(quoted, true)
			i = j + 1
			continue
		}
		for j < len(rs) && rs[j] != ' ' && rs[j] != '\t' {
			if rs[j] == '\'' || rs[j] == '"' {
				return nil, nil, false
			}
			j++
		}
		words = append(words, string(rs[i:j]))
		quoted = append(quoted, false)
		i = j
	}
	return words, quoted, true
}

// mandateGrepOK allows `grep [-A N|-B N|-C N]... <pattern> [<the playbook's own log>]`: the pattern is one plain word or
// one single-quoted string of plain characters, the file, when given, is exactly the log of the segment's own redirect.
func mandateGrepOK(seg, log string) bool {
	w, quoted, ok := mandateGrepWords(seg)
	if !ok || len(w) == 0 || w[0] != "grep" || quoted[0] {
		return false
	}
	var pos []string
	for i := 1; i < len(w); i++ {
		switch {
		case quoted[i]:
			if !mandateQuotedPattern.MatchString(w[i]) || strings.HasPrefix(w[i], "-") {
				return false
			}
			pos = append(pos, w[i])
		case w[i] == "-A" || w[i] == "-B" || w[i] == "-C":
			if i+1 >= len(w) || quoted[i+1] || !mandateNumber.MatchString(w[i+1]) {
				return false
			}
			i++
		case mandateGrepAttached.MatchString(w[i]):
		case mandatePlainWord.MatchString(w[i]):
			pos = append(pos, w[i])
		default:
			return false
		}
	}
	switch len(pos) {
	case 1:
		return true
	case 2:
		return log != "" && !quoted[len(w)-1] && pos[1] == log
	}
	return false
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
// leading `cd <path>`, and after the playbook `echo rc=$?`, a `grep` with context options, a pattern and maybe its own log, or a `tail` of its own log.
func mandateAnsibleCovers(raw, do string) (bool, string) {
	for _, c := range raw {
		if unicode.IsControl(c) && c != '\t' && c != '\n' || unicode.IsSpace(c) && c != ' ' && c != '\t' && c != '\n' {
			return false, ""
		}
	}
	s := strings.TrimSpace(raw)
	inner := s
	for _, re := range []*regexp.Regexp{mandateSSHSingle, mandateSSHDouble} {
		if m := re.FindStringSubmatch(s); m != nil {
			inner = m[2]
			if !inList(mandateTokens(do), m[1]) {
				return false, "the ssh host " + mandateCut(m[1], 60) + " is not one the step's command names"
			}
			break
		}
	}
	segs, why, ok := mandateSplit(inner)
	if !ok {
		return false, why
	}
	at, log := -1, ""
	for i, sg := range segs {
		if f := strings.Fields(sg); len(f) > 0 && strings.ToLower(path.Base(f[0])) == "ansible-playbook" {
			if at >= 0 {
				return false, ""
			}
			at = i
		}
	}
	if at < 0 {
		return false, ""
	}
	for i, sg := range segs {
		w := strings.Fields(sg)
		switch {
		case i == at:
			head := sg
			if m := mandateRedirect.FindStringSubmatch(sg); m != nil && !strings.Contains(m[2], "..") {
				if !mandateLogDirOK(m[2], do) {
					return false, ""
				}
				head, log = m[1], m[2]
			}
			if strings.ContainsAny(head, "<>$") {
				return false, ""
			}
			words, ok := mandateWords(head)
			if !ok {
				return false, ""
			}
			if ok, why := mandateAnsibleSegment(words, do); !ok {
				return false, why
			}
		case i < at:
			if i != 0 || len(w) != 2 || w[0] != "cd" || !mandatePathWord.MatchString(w[1]) || !inList(mandateTokens(do), w[1]) {
				return false, ""
			}
		case strings.Join(w, " ") == "echo rc=$?":
		case w[0] == "grep":
			if !mandateGrepOK(sg, log) {
				return false, ""
			}
		case w[0] == "tail":
			if !mandateTailOK(w, log) {
				return false, ""
			}
		default:
			return false, ""
		}
	}
	return true, ""
}
