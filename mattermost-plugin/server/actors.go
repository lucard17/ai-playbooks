package main

import (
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
//  1. an active bot account of exactly that name: `@name`;
//  2. the single active bot whose login is `<prefix>-<name>`, the prefix holding no `-` (so `builder` never takes the bot of the role
//     `alice-builder`, nor `2` the bot of `devops-2`); with several such bots none is taken;
//  3. an active person account of exactly that name: `@name`, the account the server holds (a person is mentioned by her resolved account only);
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
	bots   []string
	listed bool
	failed bool
	seen   map[string]string // name -> what is shown
}

func (p *Plugin) actorBook() *actorBook { return &actorBook{p: p, seen: map[string]string{}} }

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
				b.bots = append(b.bots, x.Username)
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

func (b *actorBook) resolve(name string) string {
	if b.p.API == nil || name == "" {
		return name
	}
	var account *model.User
	if u, appErr := b.p.API.GetUserByUsername(name); appErr == nil && u != nil && u.Username == name && u.DeleteAt == 0 {
		account = u
	}
	if account != nil && b.p.botOwner(account.Id) != "" {
		return "@" + name
	}
	b.list()
	if b.failed { // the list is not there: no guess, and no "(no bot)" either
		if account != nil {
			return "@" + name
		}
		return harmless(name)
	}
	var found []string
	for _, l := range b.bots {
		if pre, ok := strings.CutSuffix(l, "-"+name); ok && pre != "" && !strings.Contains(pre, "-") {
			found = append(found, l)
		}
	}
	if len(found) == 1 {
		return "@" + found[0]
	}
	if account != nil {
		return "@" + name
	}
	return harmless(name) + noBotNote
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

// unfoldActors turns the marks of a message into the shown names, with one book for the whole message; failed says the list of bots was
// asked for and was not there (the names are then shown without a guess).
func (p *Plugin) unfoldActors(msg string) (out string, failed bool) {
	if !strings.Contains(msg, nameOpen) {
		return msg, false
	}
	book := p.actorBook()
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
