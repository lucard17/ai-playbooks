package main

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// The actors of a step as a person reads them in a post of the plugin (Decision 34). A plan names an actor by the name of its session
// (`devops-2`); the chat knows the account of its bot (`<prefix>-devops-2`). For the DISPLAY the name becomes `@login`, so a person can
// see who does the step and mention them; the plan, its digest, the run's journal and the authority of a mark (`performersOf`) are not
// touched: the shown login is not the account that marks.
//
// A name is resolved against the accounts the server holds, never by its text alone, in this order (the order of `aipb`, which cannot
// know the person accounts of the server):
//  1. an active bot account of exactly that name (`@name` too): `@name`;
//  2. the single active bot whose login is `<prefix>-<name>`, the prefix holding no `-` (so `builder` never takes the bot of the role
//     `alice-builder`, nor `2` the bot of `devops-2`); with several such bots none is taken;
//  3. an active person account of exactly that name: the name as written, no mention, no note;
//  4. otherwise `name (no bot)`, its markdown control characters and at-signs made harmless.
//
// A name can only ever become the mention of a bot that exists, and never of a person it merely contains.
const (
	botPerPage = 200
	noBotNote  = " (no bot)"
)

// actorBook resolves the names of one notice (or one tick): the bots of the server are listed once, the accounts looked up once.
type actorBook struct {
	p      *Plugin
	owner  string
	bots   []*model.Bot // the active bots, as the server lists them
	listed bool
	failed bool
	seen   map[string]string // name -> what is shown
}

func (p *Plugin) actorBook() *actorBook { return p.actorBookOf("") }

// actorBookOf is the book of one playbook: `owner` is the account that owns its name ("": no owner context).
func (p *Plugin) actorBookOf(owner string) *actorBook {
	return &actorBook{p: p, owner: owner, seen: map[string]string{}}
}

// shownActorsOf is shownActors among the bots of the owner of a playbook.
func (p *Plugin) shownActorsOf(owner, who, sep string) string {
	return p.actorBookOf(owner).shown(who, sep)
}

// shownActors is the performers a step lists as a person reads them, joined by sep (one book for one call).
func (p *Plugin) shownActors(who, sep string) string { return p.actorBook().shown(who, sep) }

func (b *actorBook) list() {
	if b.listed {
		return
	}
	b.listed = true
	for page := 0; ; page++ { // every page: none is dropped
		bots, appErr := b.p.API.GetBots(&model.BotGetOptions{Page: page, PerPage: botPerPage})
		if appErr != nil {
			b.failed = true
			return
		}
		for _, x := range bots {
			if x != nil && x.DeleteAt == 0 {
				b.bots = append(b.bots, x)
			}
		}
		if len(bots) < botPerPage {
			return
		}
	}
}

func (b *actorBook) shown(who, sep string) string {
	var out []string
	for _, n := range performerNames(who) {
		out = append(out, b.one(asciiTrim(n)))
	}
	return strings.Join(out, sep)
}

func (b *actorBook) one(name string) string {
	if s, ok := b.seen[name]; ok {
		return s
	}
	s := b.resolve(name)
	b.seen[name] = s
	return s
}

// accounts is the one resolution of a name a step lists to the accounts of the server (Decision 37), used by the display of an actor
// (`resolve`) and by the authority of a mark (`performersOf`) so that they cannot drift: `exact` is the ACTIVE account whose login is
// exactly that name (case-sensitive), and `role` the single active bot (its login and owner as the server lists them) whose login is `<prefix>-<name>` with no `-` in the
// prefix — nil when there is none, several, the bot list could not be read, or the name is itself a bot's account (nothing more is asked
// then). `busy` is a failed lookup of the account (not "no such account"): the caller decides what that means.
func (b *actorBook) accounts(name string) (exact *model.User, role *model.Bot, busy bool) {
	if b.p.API == nil || name == "" {
		return nil, nil, false
	}
	u, appErr := b.p.API.GetUserByUsername(name)
	switch {
	case appErr != nil && appErr.StatusCode != http.StatusNotFound:
		busy = true
	case appErr == nil && u != nil && u.Username == name && u.DeleteAt == 0:
		exact = u
	}
	if exact != nil && b.p.botOwner(exact.Id) != "" {
		return exact, nil, busy
	}
	b.list()
	if b.failed {
		return exact, nil, busy
	}
	var found []*model.Bot
	for _, x := range b.bots {
		if pre, ok := strings.CutSuffix(x.Username, "-"+name); ok && pre != "" && !strings.Contains(pre, "-") {
			found = append(found, x)
		}
	}
	if len(found) == 1 {
		role = found[0]
	}
	return exact, role, busy
}

// names says whether the account `uid` is the account of one of `list` (the names of a `by:` line, the performers of a step, ...),
// each resolved as `accounts` does: the active account of exactly that name, else the bot of that role.
func (b *actorBook) names(list []string, uid string) bool {
	for _, n := range list {
		exact, role, _ := b.accounts(asciiTrim(n))
		if exact != nil && exact.Id == uid || role != nil && role.UserId == uid {
			return true
		}
	}
	return false
}

func (b *actorBook) resolve(name string) string {
	if b.p.API == nil || name == "" {
		return name
	}
	if login, ok := strings.CutPrefix(name, "@"); ok && login != "" { // `@login` of a bot is its login (as `aipb` reads it)
		if x, _, _ := b.accounts(login); x != nil && b.p.botOwner(x.Id) != "" {
			return "@" + login
		}
	}
	account, role, _ := b.accounts(name)
	if account != nil && b.p.botOwner(account.Id) != "" {
		return "@" + name
	}
	if b.failed { // the list is not there: no guess, and no "(no bot)" either
		if account != nil {
			return name
		}
		return harmless(name)
	}
	if role != nil {
		return "@" + role.Username
	}
	if account != nil {
		return name
	}
	return harmless(name) + noBotNote
}

var mdMarks = regexp.MustCompile("([\\\\`*_<>\\[\\]|#~])")

// harmless is a name as a line of markdown that does what it says and nothing else: no mark alive, no mention.
func harmless(s string) string {
	return strings.ReplaceAll(mdMarks.ReplaceAllString(s, `\$1`), "@", "@​")
}

// actors is the shown names when the environment has a plugin to ask, and the plain mentions of the names as written when it has none.
func (e *clockEnv) actors(who, sep string) string {
	if e.shown != nil {
		return e.shown(who, sep)
	}
	return strings.Join(prefixAt(performerNames(who)), sep)
}
