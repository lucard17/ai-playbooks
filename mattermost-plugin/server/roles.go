package main

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
)

// D89: a bot asks whether the authority check of a playbook would accept a list of role names. A machine's ai-most may not know a
// role whose bot is on the chat server; the plugin, which holds the server's accounts, answers from `authorityBookOf(owner)`.
// The route is a bot's read of a playbook: a caller who may not publish the playbook learns nothing (403); for a new playbook
// the owner is the calling bot's owner.

var roleCheckNameRe = regexp.MustCompile(`^@?[A-Za-z0-9][A-Za-z0-9._-]*$`)

const (
	roleUnknown   = "no such account"
	rolePerson    = "a person"
	roleOtherBot  = "a bot of another owner"
	maxRoleNames  = 50
	maxRoleNameLn = 64
)

// roleNamesParam reads the names of `?names=a,b,...`: 1 to 50 non-empty role names, trimmed.
func roleNamesParam(r *http.Request) ([]string, bool) {
	var raw []string
	for _, v := range r.URL.Query()["names"] {
		raw = append(raw, strings.Split(v, ",")...)
	}
	if len(raw) < 1 || len(raw) > maxRoleNames {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		n := strings.TrimSpace(x)
		if n == "" || len(n) > maxRoleNameLn || !roleCheckNameRe.MatchString(n) {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// botOwnerStrict is botOwner with the lookup's error kept: a server that could not answer is not "not a bot".
func (p *Plugin) botOwnerStrict(id string) (owner string, busy bool) {
	b, appErr := p.API.GetBot(id, false)
	if appErr != nil {
		if appErr.StatusCode == http.StatusNotFound {
			return "", false
		}
		return "", true
	}
	if b == nil {
		return "", false
	}
	return b.OwnerId, false
}

// principalStrict is principal with a failed bot lookup kept: base is the account id, or its bot owner's id.
func (p *Plugin) principalStrict(id string) (string, bool) {
	o, busy := p.botOwnerStrict(id)
	if busy {
		return "", true
	}
	if o != "" {
		return o, false
	}
	return id, false
}

// mayPublishStrict is mayPublish with the strict bot lookups of the roles route: ok and whether a lookup failed (503).
func (p *Plugin) mayPublishStrict(uid, owner string) (ok, busy bool) {
	u, failed := p.principalStrict(uid)
	if failed {
		return false, true
	}
	o, failed := p.principalStrict(owner)
	if failed {
		return false, true
	}
	return u == o, false
}

// roleKnown says whether the authority check (authorityBookOf(owner)) would accept the name as a role of the playbook, and when
// not, a short reason: no such account, a person, or a bot of another owner. A lookup that failed is busy (503), never a reason.
func (p *Plugin) roleKnown(book *actorBook, name string) (known bool, reason string, busy bool) {
	exact, role, busy := book.accounts(name)
	if busy || book.failed {
		return false, "", true
	}
	if role != nil {
		return true, "", false
	}
	if exact != nil {
		o, failed := p.botOwnerStrict(exact.Id)
		if failed {
			return false, "", true
		}
		if o != "" {
			return true, "", false
		}
	}
	raw, appErr := p.API.GetUserByUsername(strings.TrimPrefix(name, "@"))
	switch {
	case appErr != nil && appErr.StatusCode != http.StatusNotFound:
		return false, "", true
	case appErr == nil && raw != nil && raw.Username == strings.TrimPrefix(name, "@") && raw.DeleteAt == 0:
		o, failed := p.botOwnerStrict(raw.Id)
		if failed {
			return false, "", true
		}
		if o != "" {
			return false, roleOtherBot, false
		}
		return false, rolePerson, false
	}
	return false, roleUnknown, false
}

// roleCheck answers `GET /api/v1/playbooks/{name}/roles?names=a,b,...`: for each name whether the authority check of the
// playbook's owner would accept it (`known`) and, when not, why.
func (p *Plugin) roleCheck(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	uid := userID(r)
	callerOwner, callerBusy := "", false
	if p.API != nil {
		callerOwner, callerBusy = p.botOwnerStrict(uid)
	}
	if p.API == nil || (!callerBusy && callerOwner == "") {
		fail(w, http.StatusForbidden, "a role check comes only from a bot, through aimost api")
		return
	}
	if callerBusy {
		fail(w, http.StatusServiceUnavailable, "the server could not look up the account: try again")
		return
	}
	owner, err := p.store.Owner(name)
	switch {
	case errors.Is(err, ErrNotFound):
		owner = callerOwner // a new playbook: the calling bot's owner
	case err != nil:
		storeErr(w, err)
		return
	default:
		ok, busy := p.mayPublishStrict(uid, owner)
		if busy {
			fail(w, http.StatusServiceUnavailable, "the server could not look up the account: try again")
			return
		}
		if !ok {
			fail(w, http.StatusForbidden, notYours(name))
			return
		}
	}
	names, ok := roleNamesParam(r)
	if !ok {
		fail(w, http.StatusBadRequest, "names is a list of 1 to 50 role names, separated by commas")
		return
	}
	book := p.authorityBookOf(owner)
	book.botStrict = true
	out := make([]map[string]any, 0, len(names))
	for _, n := range names {
		known, reason, busy := p.roleKnown(book, n)
		if busy {
			fail(w, http.StatusServiceUnavailable, "the server could not look up "+n+": try again")
			return
		}
		out = append(out, map[string]any{"name": n, "known": known, "reason": reason})
	}
	writeJSON(w, http.StatusOK, map[string]any{"playbook": name, "roles": out})
}
