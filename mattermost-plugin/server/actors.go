package main

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// The actors of a step as a person reads them in a post of the plugin (Decisions 34, 39 and 103). A plan names an actor by the name of
// its session (`devops-2`); the chat knows the account of its bot (`<prefix>-devops-2`). The plan, its digest and the run's journal are
// not touched, and the shown login is the account that may mark the step: the display, the authority of a mark (`performersOf`) and the
// `by:` of an autorun resolve a name with the one `accounts`.
//
// A name is resolved against the accounts the server holds, never by its text alone, in this order (the order of `aipb`, which cannot
// know the person accounts of the server), among the bots of the OWNER of the playbook when there is one:
//  1. an active bot account of exactly that name (`@name` too): the plain login of the bot;
//  2. the single active bot whose login is `<prefix>-<name>`, the prefix holding no `-` (so `builder` never takes the bot of the role
//     `alice-builder`, nor `2` the bot of `devops-2`); with several such bots none is taken;
//  3. an active person account of exactly that name: `@name`, the account the server holds (a person is mentioned by her resolved account only);
//  4. otherwise `name (no bot)`, its markdown control characters and at-signs made harmless.
//
// A bot account is NEVER mentioned: its login is written as plain harmless text (Decision 103: a mention of a role's bot by a foreign
// bot makes ai-most's bridge route the turn as a peer and the session's harness guard marks that turn read-only, blocking the very session
// that must do the step). A name can only ever become the mention of a person account, and never of a bot it merely names.
const botPerPage = 200

// actorBook resolves the names of one notice (or one tick): the bots of the server are listed once, the accounts looked up once.
type actorBook struct {
	p     *Plugin
	owner string
	// strict: the book of an AUTHORITY check (a mark, the `by:` of an autorun): a role is resolved to a bot only inside the owner's bots;
	// with no person owner (a playbook of git, no owner context) no role is resolved at all, only the account of exactly that name
	strict bool
	bots   []*model.Bot // the active bots, as the server lists them
	listed bool
	failed bool
	seen   map[string]string  // name -> what is shown
	found  map[string]account // name -> the accounts it resolves to (one lookup per name)
	// scope: the person the owner stands for (principal), read once
	scoped    bool
	principal string
	// botStrict: a failed GetBot lookup is a busy answer (503), not "not a bot"; the roles check route sets it (D89)
	botStrict bool
	scopeBusy bool
}

// authorityBookOf is the book of an authority check: see `strict`.
func (p *Plugin) authorityBookOf(owner string) *actorBook {
	b := p.actorBookOf(owner)
	b.strict = true
	return b
}

func (p *Plugin) actorBook() *actorBook { return p.actorBookOf("") }

// actorBookOf is the book of one playbook: `owner` is the account that owns its name ("": no owner context).
func (p *Plugin) actorBookOf(owner string) *actorBook {
	return &actorBook{p: p, owner: owner, seen: map[string]string{}, found: map[string]account{}}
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

// accounts is the one resolution of a name a step lists to the accounts of the server (Decision 39), used by the display of an actor
// (`resolve`), by the authority of a mark (`performersOf`) and by the `by:` of an autorun (`names`) so that they cannot drift. One `@`
// is stripped first, as the display does; the match is byte-exact on both sides (logins are lowercase on the server, so a name written
// `Devops` matches no account and no bot).
//
// With an OWNER (the account that owns the name of the playbook; the rule is `mayPublish`: the owner and her bots) only her bots can be
// a role's bot: a bot of the same role that another owner holds is not counted, so it neither widens nor blocks. `exact` is the ACTIVE
// account whose login is exactly that name: a bot of another owner is none (it cannot capture a role), and a person other than the
// owner is none when the owner has a bot of that role (a person renamed to the role does not take its step); `role` is the single
// active bot of the owner whose login is `<prefix>-<name>` with no `-` in the prefix — nil when there is none, several, the bot list
// could not be read, or the name is itself an account of the owner (nothing more is asked then). With no owner every bot counts.
// `busy` is a failed lookup of the account (not "no such account"): the caller decides what that means.
func (b *actorBook) accounts(name string) (exact *model.User, role *model.Bot, busy bool) {
	name, _ = strings.CutPrefix(name, "@")
	if r, ok := b.found[name]; ok {
		return r.exact, r.role, r.busy
	}
	exact, role, busy = b.lookup(name)
	b.found[name] = account{exact, role, busy}
	return exact, role, busy
}

type account struct {
	exact *model.User
	role  *model.Bot
	busy  bool
}

// scope is the owner whose bots count ("" for none): the person the owner stands for, as `mayPublish` reads it.
func (b *actorBook) scope() string {
	if !b.scoped {
		b.scoped = true
		// A playbook read from git is owned by the plugin's own bot: it has no person whose bots could be told apart, so its names are
		// resolved among all bots, as a name with no owner is (Decision 39).
		if bot, _ := b.p.botUserID(); b.owner != "" && b.owner != bot {
			if b.botStrict {
				o, failed := b.p.botOwnerStrict(b.owner)
				if failed {
					b.scopeBusy = true
					return ""
				}
				if o != "" {
					b.principal = o
				} else {
					b.principal = b.owner
				}
			} else {
				b.principal = b.p.principal(b.owner)
			}
		}
	}
	return b.principal
}

func (b *actorBook) lookup(name string) (exact *model.User, role *model.Bot, busy bool) {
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
	scope := b.scope()
	if b.scopeBusy {
		return nil, nil, true
	}
	if exact != nil {
		if b.botStrict {
			o, failed := b.p.botOwnerStrict(exact.Id)
			if failed {
				b.failed = true
				return nil, nil, true
			}
			if o != "" {
				if scope == "" || o == scope {
					return exact, nil, busy
				}
				exact = nil // the bot of another owner is no performer of this owner's name
			}
		} else if o := b.p.botOwner(exact.Id); o != "" {
			if scope == "" || o == scope {
				return exact, nil, busy
			}
			exact = nil // the bot of another owner is no performer of this owner's name
		}
	}
	b.list()
	if b.failed {
		return exact, nil, busy
	}
	var found []*model.Bot
	for _, x := range b.bots {
		if pre, ok := strings.CutSuffix(x.Username, "-"+name); ok && pre != "" && !strings.Contains(pre, "-") && (scope == "" || x.OwnerId == scope) {
			found = append(found, x)
		}
	}
	if b.strict && scope == "" {
		found = nil // no owner whose bots could be told apart: a role is no bot's name for an authority check
	}
	if exact != nil && scope != "" && exact.Id != scope && len(found) > 0 {
		exact = nil // a person who is not the owner, named like the role of the owner's bot
	}
	if len(found) == 1 {
		role = found[0]
	}
	return exact, role, busy
}

// names says whether the account `uid` is the account of one of `list` (the names of a `by:` line, the performers of a step, ...),
// each resolved as `accounts` does: the active account of exactly that name, else the bot of that role. A lookup that failed is no
// match (it is logged): the name stays unresolved.
func (b *actorBook) names(list []string, uid string) bool {
	for _, n := range list {
		exact, role, busy := b.accounts(asciiTrim(n))
		if busy {
			b.p.logf("the account %q could not be looked up: the name stays unresolved", n)
			continue
		}
		if exact != nil && exact.Id == uid || role != nil && role.UserId == uid {
			return true
		}
	}
	return false
}

// isBotUser says whether an account is a bot (a bot account or the bot the server's GetBot knows).
func (p *Plugin) isBotUser(u *model.User) bool {
	return u != nil && (u.IsBot || p.botOwner(u.Id) != "")
}

// botShown is a bot as a post writes it (Decision 103): the plain login of the bot, no at-sign, markup harmless, no "(no bot)" note —
// the bot IS known, it is just never mentioned.
func botShown(login string) string { return harmless(login) }

func (b *actorBook) resolve(name string) string {
	if b.p.API == nil || name == "" {
		return name
	}
	login, at := strings.CutPrefix(name, "@") // `@login` of a bot is its login (as `aipb` reads it)
	account, role, _ := b.accounts(name)
	if account != nil && b.p.isBotUser(account) {
		return botShown(login)
	}
	if b.failed { // the list is not there: no guess, and no "(no bot)" either
		if account != nil && !at {
			return "@" + name
		}
		return harmless(name)
	}
	if role != nil {
		return botShown(role.Username)
	}
	if account != nil && !at {
		return "@" + name
	}
	return harmless(name) + b.p.tr("actors.no_bot")
}

// isChannelName says whether a name is one of the chat's broadcast mentions (`all`, `here`, `channel`, any case): such a name
// is never mentioned and stays plain harmless text.
func isChannelName(name string) bool {
	switch strings.ToLower(name) {
	case "all", "here", "channel":
		return true
	}
	return false
}

// loginMention is a name that is already a login (a requester, an approver, the account that pinged) as a post or a card writes it
// (Decision 103): `@login` for an ACTIVE person account, the plain login of a bot (never a mention), and the plain harmless name
// when the account is missing, deactivated or could not be looked up, or the name is a broadcast mention (`all`, `here`,
// `channel`). One rule for every place a login becomes text.
func (b *actorBook) loginMention(login string) string {
	name := strings.TrimPrefix(asciiTrim(login), "@")
	if name == "" {
		return ""
	}
	if isChannelName(name) || b.p.API == nil {
		return harmless(name)
	}
	u, appErr := b.p.API.GetUserByUsername(name)
	switch {
	case appErr == nil && u != nil && u.Username == name:
		if b.p.isBotUser(u) {
			return botShown(name)
		}
		if u.DeleteAt == 0 {
			return "@" + name
		}
	case appErr != nil && appErr.StatusCode != http.StatusNotFound:
		return harmless(name) // the server could not say: no mention is made
	}
	b.list() // no active user row: the bot list may still know a bot of that login
	for _, x := range b.bots {
		if x != nil && x.Username == name {
			return botShown(name)
		}
	}
	return harmless(name)
}

var mdMarks = regexp.MustCompile("([\\\\`*_<>\\[\\]|#~])")

// harmless is a name as a line of markdown that does what it says and nothing else: no mark alive, no mention.
func harmless(s string) string {
	return strings.ReplaceAll(mdMarks.ReplaceAllString(s, `\$1`), "@", "@​")
}

// The decision of a clock runs inside the step that holds the run's lock, so it asks the server nothing: the names it writes are marks
// (foldActors) that deliver turns into the shown names (unfoldActors) outside the lock, at the moment the notice is said. A lookup that fails
// then fails the delivery, which the next tick tries again, so a reminder with no mention in it is neither stored nor posted.
const (
	nameOpen  = "\x01"
	nameClose = "\x02"
)

var nameMark = regexp.MustCompile(nameOpen + "([^" + nameOpen + nameClose + "]*)" + nameClose)

// foldActors is the performers a step lists, as marks that stand for their shown names (see above).
func foldActors(who, sep string) string {
	var out []string
	for _, n := range performerNames(who) {
		n = strings.NewReplacer(nameOpen, "", nameClose, "").Replace(asciiTrim(n))
		out = append(out, nameOpen+n+nameClose)
	}
	return strings.Join(out, sep)
}

// unfoldActors turns the marks of a message into the shown names, with one book (of the playbook's owner) for the whole message; failed says the list of bots was
// asked for and was not there (the names are then shown without a guess).
func (p *Plugin) unfoldActors(owner, msg string) (out string, failed bool) {
	if !strings.Contains(msg, nameOpen) {
		return msg, false
	}
	book := p.actorBookOf(owner) // among the bots of the playbook's owner, as the decision's performers are
	out = nameMark.ReplaceAllStringFunc(msg, func(m string) string {
		return book.one(nameMark.FindStringSubmatch(m)[1])
	})
	return out, book.failed
}

// actors is the names of a notice: marks (foldActors) when the environment has a plugin to ask, and the plain mentions of the names as written
// when it has none.
func (e *clockEnv) actors(who, sep string) string {
	if e.shown != nil {
		return e.shown(who, sep)
	}
	return strings.Join(prefixAt(performerNames(who)), sep)
}
