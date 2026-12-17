package main

import (
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// The actors of a step as a person reads them in a post of the plugin (Decision 34). A plan names an actor by the name of its session
// (`devops-2`); the chat knows the account of its bot (`<prefix>-devops-2`). For the DISPLAY the name becomes `@login`, so a person can
// see who does the step and mention them; the plan, its digest and the run's journal keep the names as written.
//
// A name is resolved against the accounts the server holds, never by its text alone:
//   - an account of exactly that name (a person's, or a bot's): `@name`;
//   - else the bots whose login is `<something>-<name>`: when exactly one, `@that login`; none or several: `name (no bot)`.
//
// So a name can only ever become the mention of a bot that exists, and never of a person it merely contains: a name like `x @y` or `a, b`
// is a name no bot ends with, and shows as written, with the note, its at-sign defused.
const (
	botPages    = 10
	botPerPage  = 200
	noBotNote   = " (no bot)"
	zeroWidthAt = "@​"
)

// actorLogin says what a step names: the login to show (with ok true) or, ok false, the name as written.
func (p *Plugin) actorLogin(name string) (login string, ok bool) {
	if p.API == nil || name == "" {
		return name, false
	}
	if u, appErr := p.API.GetUserByUsername(name); appErr == nil && u != nil && strings.EqualFold(u.Username, name) {
		return u.Username, true
	}
	var found []string
	for page := 0; page < botPages; page++ {
		bots, appErr := p.API.GetBots(&model.BotGetOptions{Page: page, PerPage: botPerPage})
		if appErr != nil {
			return name, false
		}
		for _, b := range bots {
			if b != nil && b.DeleteAt == 0 && len(b.Username) > len(name)+1 && strings.EqualFold(b.Username[len(b.Username)-len(name)-1:], "-"+name) {
				found = append(found, b.Username)
			}
		}
		if len(bots) < botPerPage {
			break
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return name, false
}

// shownActors is the performers a step lists as a person reads them: `@login` for each that has an account, `name (no bot)` for one that
// has none (its at-sign, if any, defused so that a name cannot mention anyone else). The names are joined by sep.
func (p *Plugin) shownActors(who, sep string) string {
	var out []string
	for _, n := range performerNames(who) {
		if login, ok := p.actorLogin(n); ok {
			out = append(out, "@"+login)
		} else {
			out = append(out, strings.ReplaceAll(n, "@", zeroWidthAt)+noBotNote)
		}
	}
	return strings.Join(out, sep)
}

// actors is shownActors when the environment has a plugin to ask, and the plain mentions of the names as written when it has none.
func (e *clockEnv) actors(who, sep string) string {
	if e.shown != nil {
		return e.shown(who, sep)
	}
	return strings.Join(prefixAt(performerNames(who)), sep)
}
