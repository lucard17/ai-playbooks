package main

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The rules ai-most's edge applies to a confirmation's description, as tests/ai_most_confirm_rules.py copies them (ai-most
// confirm_spec.py), so the fake cards of the tests refuse what the real edge refuses. A back-tick is refused as well: no card of the
// plugin carries one (design: a card's description never carries a command).
const edgeExe = `(?:glab|gh|git|ssh|scp|rsync|docker|podman|ansible-playbook|ansible|systemctl|journalctl|psql|mysql|curl|wget|bash|` +
	`sh|zsh|python3?|npm|npx|make|sudo|rm|mv|cp|cd|kill|pkill|terraform|tofu|kubectl|helm|jq|sed|awk|aimost|mmctl)`

var (
	edgeCmd   = regexp.MustCompile("(?:^|[;`]\\s*|&&\\s*|\\|\\|?\\s*|\\$\\(\\s*)(?:" + edgeExe + "|(?:[\\w./~-]*/)?bin/[\\w.-]+)[ \\t]+[^\\s`]")
	edgeFlag  = regexp.MustCompile("(?:^|[^\\p{L}\\p{N}_/.-])(?:--[a-z][\\w-]+|-[a-zA-Z])(?:[\\s`=]|$)")
	edgeChain = regexp.MustCompile(`&&`)
)

func edgeRefuses(spec map[string]any) error {
	check := func(field, v string, limit int) error {
		v = strings.Join(strings.Fields(v), " ")
		if utf8.RuneCountInString(v) > limit {
			return fmt.Errorf("the description does not pass: %s: %d characters", field, utf8.RuneCountInString(v))
		}
		if strings.Contains(v, "`") || edgeCmd.MatchString(v) || edgeFlag.MatchString(v) || edgeChain.MatchString(v) {
			return fmt.Errorf("the description does not pass: %s: a command %q", field, v)
		}
		return nil
	}
	for field, limit := range map[string]int{"do": 160, "why": 300, "keeps": 300, "rollback": 300} {
		v, _ := spec[field].(string)
		if err := check(field, v, limit); err != nil {
			return err
		}
	}
	steps, _ := spec["steps"].([]string)
	for i, s := range steps {
		if err := check(fmt.Sprintf("steps[%d]", i+1), s, 200); err != nil {
			return err
		}
	}
	return nil
}
