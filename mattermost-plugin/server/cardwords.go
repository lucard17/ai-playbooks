package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A card's description never carries a command (design.md, D87). Its words are often a playbook author's (the start conditions, a goal, a
// step's `say:`) or a person's (a reason), and ai-most's edge refuses a whole card whose field reads as a command (ai-most confirm_spec,
// copied in tests/ai_most_confirm_rules.py; plan_cards of the tool clears its cards by the same rules). Commands stand only in the
// `commands` block, which nothing here touches.

const cardExe = `(?:glab|gh|git|ssh|scp|rsync|docker|podman|ansible-playbook|ansible|systemctl|journalctl|psql|mysql|curl|wget|bash|` +
	`sh|zsh|python3?|npm|npx|make|sudo|rm|mv|cp|cd|kill|pkill|terraform|tofu|kubectl|helm|jq|sed|awk|aimost|mmctl)`

var (
	cardCmd   = regexp.MustCompile(`(?:^|;\s*|&&\s*|\|\|?\s*|\$\(\s*)(?:` + cardExe + `|(?:[\w./~-]*/)?bin/[\w.-]+)[ \t]+\S`)
	cardLeads = regexp.MustCompile(`^(?:` + cardExe + `|(?:[\w./~-]*/)?bin/[\w.-]+)[ \t]+\S`)
	cardFlag  = regexp.MustCompile(`(--[a-z][\p{L}\p{N}_-]+|-[a-zA-Z])(?:[\s=]|$)`)
)

// plainFlags replaces the hyphens of every flag (`-a`, `--why`) with typographic ones (U+2010). A hyphen inside a word, a path or a link
// is no flag.
func plainFlags(s string) (string, bool) {
	found, from := false, 0
	for from < len(s) {
		loc := cardFlag.FindStringSubmatchIndex(s[from:])
		if loc == nil {
			break
		}
		start, end := from+loc[2], from+loc[3]
		before, _ := utf8.DecodeLastRuneInString(s[:start])
		if start > 0 && (unicode.IsLetter(before) || unicode.IsNumber(before) || strings.ContainsRune("_/.-", before)) {
			from = start + 1
			continue
		}
		dashes := 1
		if strings.HasPrefix(s[start:], "--") {
			dashes = 2
		}
		s = s[:start] + strings.Repeat("\u2010", dashes) + s[start+dashes:]
		found, from = true, end+dashes*(len("\u2010")-1)
	}
	return s, found
}

// cardBare is a text without back-ticks: what a card's words carry and what a check reads them back as.
func cardBare(s string) string { return strings.ReplaceAll(s, "`", "") }

// inContext says whether a card's context holds the line that names the act: the line as it is (a card of before D87) or without
// back-ticks (the words of a card ordered now).
func inContext(spec map[string]any, line string) bool {
	ctx := strProp(spec, "context")
	return strings.Contains(ctx, line) || strings.Contains(ctx, cardBare(line))
}

// cardWords is a text as a field of a card carries it: one line, no back-tick (the text inside stays), nothing that reads as a command, at
// most `limit` characters. A text with nothing of the kind is left as it is (but for its white space); cardWords of its own result is that
// result.
func cardWords(s string, limit int) string {
	s = strings.Join(strings.Fields(cardBare(s)), " ")
	if _, flag := plainFlags(s); flag || cardCmd.MatchString(s) || strings.Contains(s, "&&") {
		s = strings.NewReplacer("&&", "and then", ";", ",", "|", "/", "$(", "$ (").Replace(s)
		s, _ = plainFlags(s)
		if cardLeads.MatchString(s) { // "make the disk bigger" reads as a command at the start of a field
			s = "Task: " + s
		}
	}
	return cutWords(s, limit)
}

// cutWords cuts a text of more than `limit` characters at a word; a link that ends it (a card's `why`) stays whole.
func cutWords(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	tail := ""
	if i := strings.LastIndexByte(s, ' '); i >= 0 && (strings.HasPrefix(s[i+1:], "http://") || strings.HasPrefix(s[i+1:], "https://")) &&
		utf8.RuneCountInString(s[i:]) < limit/2 {
		s, tail = s[:i], s[i:]
	}
	head := string([]rune(s)[:limit-1-utf8.RuneCountInString(tail)])
	if i := strings.LastIndexByte(head, ' '); i > 0 {
		head = head[:i]
	}
	return strings.TrimRight(head, " ") + "…" + tail
}

// cardLimits are ai-most's limits of the fields of a confirmation.
var cardLimits = map[string]int{"do": maxConfirmDo, "why": maxConfirmWhy, "keeps": maxConfirmKeeps, "rollback": maxConfirmRollback}

const maxCardStep = 200

// cardSpec is the description of a card as it is ordered: a copy whose words carry no command. A confirmation's `do`, `why`, `keeps`,
// `rollback` and `steps` go through cardWords. An ask card loses the back-ticks of its context and of its parts' titles and texts only: its
// context names the line the press is read against, and its options and explanations are the plugin's own words, read back at the press.
func cardSpec(kind string, spec map[string]any) map[string]any {
	out := make(map[string]any, len(spec))
	for k, v := range spec {
		out[k] = v
	}
	noTicks := func(m map[string]any, k string) {
		if s, ok := m[k].(string); ok {
			m[k] = cardBare(s)
		}
	}
	if kind == "ask" {
		noTicks(out, "context")
		if parts, ok := spec["parts"].([]any); ok {
			made := make([]any, len(parts))
			for i, x := range parts {
				made[i] = x
				if part, ok := x.(map[string]any); ok {
					c := make(map[string]any, len(part))
					for k, v := range part {
						c[k] = v
					}
					noTicks(c, "title")
					noTicks(c, "text")
					made[i] = c
				}
			}
			out["parts"] = made
		}
		return out
	}
	for k, limit := range cardLimits {
		if s, ok := out[k].(string); ok {
			out[k] = cardWords(s, limit)
		}
	}
	if steps, ok := out["steps"].([]string); ok {
		made := make([]string, len(steps))
		for i, s := range steps {
			made[i] = cardWords(s, maxCardStep)
		}
		out["steps"] = made
	}
	return out
}
