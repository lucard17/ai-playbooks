package main

import (
	"strings"
)

// D82: a standing agreement or a grant that is given or withdrawn is told to the roles it is for. A mention of a role's bot in a thread is
// what wakes the role, so the post of the thread names each role by its bot's @login, once. A role is resolved as the authority check of a
// request resolves it (`authorityBookOf`): only a bot that check would accept is mentioned, and a role with no such bot — a person, a bot of
// another owner, no account — is named in plain words. Nothing here ever calls everyone.

// mentionOf is the way a role is named in a notice: the `@login` of its bot, else its plain name (never `all`, `channel` or `here` as a mention).
func (b *actorBook) mentionOf(name string) string {
	name = strings.TrimPrefix(asciiTrim(name), "@")
	if b.p.API == nil || name == "" {
		return harmless(name)
	}
	account, role, busy := b.accounts(name)
	login := ""
	switch {
	case busy:
	case account != nil && b.p.botOwner(account.Id) != "":
		login = account.Username
	case role != nil:
		login = role.Username
	}
	switch strings.ToLower(login) {
	case "", "all", "channel", "here":
		return harmless(name)
	}
	return "@" + login
}

// roleList is the roles named for a notice, each once, in order: "@ops-deploy", "ghost-role". `owner` is the account that owns the playbook
// ("" for none: only the account of exactly that name counts).
func (p *Plugin) roleList(owner string, roles []string) []string {
	book := p.authorityBookOf(owner)
	var out []string
	seen := map[string]bool{}
	for _, r := range roles {
		if asciiTrim(r) == "" {
			continue
		}
		if m := book.mentionOf(r); !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// standingMayLine is the first line of a post about a standing agreement (id `standing.may_now` or `standing.may_not`): who may ask for
// runs of the playbook now. "" when the agreement lists no role; the line ends with a newline, ready to be followed by the note.
func (p *Plugin) standingMayLine(id, owner string, vi *verInfo, name string) string {
	if vi == nil || vi.block == nil {
		return ""
	}
	return p.mayLine(id, p.roleList(owner, vi.block.By), name)
}

// mayLine is "<roles> may ask …" with the id of the phrase for one role, or `<id>_many` for several (the Russian verb differs).
func (p *Plugin) mayLine(id string, who []string, args ...any) string {
	switch len(who) {
	case 0:
		return ""
	case 1:
	default:
		id += "_many"
	}
	return p.tr(id, append([]any{strings.Join(who, ", ")}, args...)...) + "\n"
}
