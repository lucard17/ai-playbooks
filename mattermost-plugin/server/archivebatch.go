package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// A list of playbooks is archived, or brought back, on ONE card (design.md, D87): its command block has the line of archiveLine for every
// name, one press is one act for all of them, and they change in one step of the store or not at all. As for a single name, the plugin
// takes it only from a bot, with the id of the edge's press record; no page has a button for it.

const maxArchiveBatch = 30

// archiveBatchDigest binds the title of the card to exactly these lines: the sha256 of the lines, 12 hex digits.
func archiveBatchDigest(lines []string) string {
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])[:12]
}

func archiveBatchDoLang(lang, state string, lines []string) string {
	side := "on"
	if state == "off" {
		side = "off"
	}
	if len(lines) == 1 {
		return trIn(lang, "order.archive_batch_do_one_"+side, archiveBatchDigest(lines))
	}
	return trIn(lang, "order.archive_batch_do_"+side, len(lines), archiveBatchDigest(lines))
}

type archiveBatchRequest struct {
	Record string   `json:"record"`
	State  string   `json:"state"` // "on" archives, "off" brings the playbooks back
	Names  []string `json:"names"` // in the order of the lines of the card
}

type batchName struct {
	name, owner, person string
	approvers           map[string]bool
}

func (n batchName) may(login string) bool {
	return n.approvers[strings.ToLower(login)] || (n.person != "" && strings.EqualFold(login, n.person))
}

// archiveBatch checks a press on the card of a list: the requester's bot may send every name, the presser is an approver (or the name's
// person) of every name, and the command block of the record is exactly the lines of these names at their latest versions.
func (p *Plugin) archiveBatch(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var req archiveBatchRequest
	if err := decodeBody(w, r, &req); err != nil || req.Record == "" || len(req.Record) > 64 || (req.State != "on" && req.State != "off") {
		fail(w, http.StatusBadRequest, "archiving a list names `on` or `off`, the names and the id of the edge's press record")
		return
	}
	if len(req.Names) < 1 || len(req.Names) > maxArchiveBatch {
		fail(w, http.StatusBadRequest, fmt.Sprintf("a list is 1 to %d playbooks", maxArchiveBatch))
		return
	}
	seen := map[string]bool{}
	for _, name := range req.Names {
		if !nameRe.MatchString(name) {
			fail(w, http.StatusBadRequest, "bad playbook name")
			return
		}
		if seen[name] {
			fail(w, http.StatusBadRequest, "a playbook is named twice: "+name)
			return
		}
		seen[name] = true
	}
	if p.API == nil || (p.botOwner(uid) == "" && !p.ownBot(uid)) {
		fail(w, http.StatusForbidden, "archiving comes only from a bot, through aimost api; the page has no button that decides")
		return
	}
	list := make([]batchName, 0, len(req.Names))
	lines := make([]string, 0, len(req.Names))
	for _, name := range req.Names {
		owner, err := p.store.Owner(name)
		if err != nil {
			fail(w, http.StatusNotFound, name+": not found")
			return
		}
		if !p.maySend(uid, owner) {
			fail(w, http.StatusForbidden, notYours(name))
			return
		}
		vs, err := p.store.Versions(name)
		if err != nil || len(vs) == 0 {
			fail(w, http.StatusNotFound, name+": not found")
			return
		}
		latest := vs[len(vs)-1]
		digest, err := p.VersionDigest(latest)
		if err != nil {
			storeErr(w, err)
			return
		}
		list = append(list, batchName{name: name, owner: owner, person: p.ownerLogin(owner), approvers: p.approvers(latest, owner)})
		lines = append(lines, archiveLine(name, req.State, digest))
	}
	// refused is the first name of the list this login may not archive, "" when there is none
	refused := func(login string) string {
		for _, n := range list {
			if !n.may(login) {
				return n.name
			}
		}
		return ""
	}
	eligible := func(_, login string) bool { return refused(login) == "" }
	var press edgePress
	pid, login, _, why := p.checkEdgeRecord(edgeCheck{record: req.Record, lines: lines, answer: "yes",
		titled: func(rest string) bool {
			return confirmTitled(rest, archiveBatchDoLang("en", req.State, lines), archiveBatchDoLang("ru", req.State, lines))
		},
		titleHint: fmt.Sprintf("%q", "🛡 **Confirm: "+archiveBatchDoLang("en", req.State, lines)+"**"),
		requesterOK: func(id string) bool {
			for _, n := range list {
				if !p.maySend(id, n.owner) {
					return false
				}
			}
			return true
		},
		requesterWhy: func(id string) string {
			for _, n := range list {
				if !p.maySend(id, n.owner) {
					return "the card was not asked for by a bot that may send " + n.name
				}
			}
			return ""
		},
		eligible: eligible, denied: "the archiving", got: &press})
	if why == nil && !eligible(pid, login) {
		why = refuseMark(http.StatusForbidden, "record", "", "%s is not among the approvers of %s, nor is the person it belongs to: nothing is changed", login, refused(login))
	}
	if why == nil {
		why = p.confirmed(pid, login)
	}
	if why != nil {
		why.write(w)
		return
	}
	done, skipped, err := p.store.SetArchivedBatch(ArchiveAct{On: req.State == "on", At: p.now().UnixMilli(), By: login, Record: req.Record, Card: press.card, PressAt: press.at}, req.Names)
	switch {
	case errors.Is(err, ErrRecordUsed):
		fail(w, http.StatusConflict, "this press, or another press of the same card, gave an act already; one press is one act, and a card gives one")
	case errors.Is(err, ErrArchiveState):
		fail(w, http.StatusConflict, "every one of them is "+map[bool]string{true: "archived", false: "not archived"}[req.State == "on"]+" already")
	case errors.Is(err, ErrArchiveStale):
		fail(w, http.StatusConflict, "nothing is changed: "+err.Error()+"; ask for a new card")
	case err != nil:
		storeErr(w, err)
	default:
		if req.State == "off" {
			for _, name := range done {
				p.resumeWaiting(name)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"archived": req.State == "on", "by": login, "done": done, "skipped": skipped})
	}
}
