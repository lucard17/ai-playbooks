package main

import (
	"strings"
)

// D82: a standing agreement or a grant that is given or withdrawn is told to the roles it is for. A mention of a role's bot in a thread is
// what wakes the role, so the post of the thread names each role by its bot's @login, once; a role with no bot the server knows is named
// in plain words, and nothing here ever calls everyone.

// mentionOf is the way a role is named in a notice: the `@login` of its bot (or account) as the actors of a step are shown, the plain
// name for a role with no bot, and the plain name for a word that would call everyone (`all`, `channel`, `here`).
func (b *actorBook) mentionOf(name string) string {
	s := strings.TrimSuffix(b.resolve(name), b.p.tr("actors.no_bot"))
	switch strings.ToLower(strings.TrimPrefix(s, "@")) {
	case "all", "channel", "here":
		return harmless(strings.TrimPrefix(s, "@"))
	}
	return s
}

// roleMentions is the roles named for a notice, each once, in order, separated by a space: "@l17-builder ghost-role". `owner` is the
// account that owns the playbook ("" for none: every bot counts).
func (p *Plugin) roleMentions(owner string, roles []string) string {
	book := p.actorBookOf(owner)
	var out []string
	seen := map[string]bool{}
	for _, r := range roles {
		if r = asciiTrim(r); r == "" {
			continue
		}
		m := book.mentionOf(r)
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return strings.Join(out, " ")
}

// standingMayLine is the first line of a post about a standing agreement (id `standing.may_now` or `standing.may_not`): who may ask for
// runs of the playbook now. "" when the agreement lists no role; the line ends with a space, ready to be followed by the note.
func (p *Plugin) standingMayLine(id, owner string, vi *verInfo, name string) string {
	if vi == nil || vi.block == nil {
		return ""
	}
	return p.mayLine(id, p.roleMentions(owner, vi.block.By), name)
}

func (p *Plugin) mayLine(id, who string, args ...any) string {
	if who == "" {
		return ""
	}
	return p.tr(id, append([]any{who}, args...)...) + "\n"
}
