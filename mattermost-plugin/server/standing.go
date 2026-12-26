package main

import (
	"fmt"
	"net/http"
	"strings"
)

// The standing agreement of a concept (design.md, Decision 30; playbook-mattermost stage 2, task 2.6): a person's press on an edge card
// whose command block names the playbook, `on` or `off` and the digest of the concept, its includes and its files. The plugin holds the
// row; a role's request for a run of the concept needs a row that is not withdrawn. A version that changes the concept withdraws it.

func standingLine(name, state, digest string) string {
	return fmt.Sprintf("standing playbook %s %s digest %s", name, state, digest)
}

func standingDo(name, state string) string {
	return standingDoLang("en", name, state)
}

func standingDoLang(lang, name, state string) string {
	if state == "off" {
		return trIn(lang, "standing.do_off", name)
	}
	return trIn(lang, "standing.do_on", name)
}

func standingTitled(rest, name, state string) bool {
	return confirmTitled(rest, standingDoLang("en", name, state), standingDoLang("ru", name, state))
}

// mayGive says whether the person who pressed may give an act of the playbook's approvers: she is on its `Approvers:` and on the
// server's Confirmers (the first narrows nothing the second allows, and the other way round).
func (p *Plugin) mayGive(approvers map[string]bool, pid, login string) *markRefusal {
	if !approvers[strings.ToLower(login)] {
		return refuseMark(http.StatusForbidden, "record", "", "%s is not among the approvers of this playbook", login)
	}
	return p.confirmed(pid, login)
}

// standingView is what the page and `aipb playbook concepts` read: the status of the standing agreement of the latest version.
type standingView struct {
	Playbook string     `json:"playbook"`
	HasBlock bool       `json:"has_block"`
	Digest   string     `json:"digest"`
	Line     string     `json:"line"`
	Status   string     `json:"status"` // active | expired | withdrawn | none
	Standing *Standing  `json:"standing,omitempty"`
	TermSecs int64      `json:"term_secs,omitempty"`
	Term     string     `json:"term,omitempty"`
	Until    int64      `json:"until,omitempty"`
	History  []Standing `json:"history,omitempty"` // newest first, with state and term filled at the moment of the answer
	By       []string   `json:"by,omitempty"`
	Go       string     `json:"go,omitempty"`
	Limit    string     `json:"limit,omitempty"`
	On       []string   `json:"on,omitempty"`
	For      string     `json:"for,omitempty"`
	Within   string     `json:"within,omitempty"`
	Repeat   string     `json:"repeat,omitempty"`
	// the Start form of a person: a concept takes the values of a run (a template takes them all, D80); its placeholders and the
	// values the version holds (a secret's value never) are what the form is made of
	HasConcept bool              `json:"has_concept"`
	Template   bool              `json:"template,omitempty"`
	Names      []string          `json:"names,omitempty"`
	Values     map[string]string `json:"values,omitempty"`
}

func (p *Plugin) standingState(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	vs, err := p.store.Versions(name)
	if err != nil || len(vs) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	vi, err := p.verInfo(vs[len(vs)-1])
	if err != nil {
		storeErr(w, err)
		return
	}
	out := standingView{Playbook: name, HasBlock: vi.hasBlock, Digest: vi.conceptDigest, Line: standingLine(name, "on", vi.conceptDigest), Status: "none"}
	if vi.concept != "" {
		out.HasConcept, out.Template, out.Names = true, vi.template, vi.placeholders()
		if len(vi.firstValues) > 0 {
			out.Values = map[string]string{}
			for k, v := range vi.firstValues {
				if !IsSecret(k) {
					out.Values[k] = v
				}
			}
		}
	}
	if vi.block != nil {
		out.By, out.Go, out.Limit = vi.block.By, vi.block.Go, vi.block.LimitLabel
	}
	if vi.start != nil {
		out.On, out.For, out.Within, out.Repeat = vi.start.On, vi.start.ForLabel, vi.start.WithinLabel, vi.start.RepeatLabel
	}
	now := p.now().Unix()
	st, _ := p.store.Standings(name)
	for i := len(st) - 1; i >= 0; i-- {
		x := st[i]
		fillStanding(&x)
		x.State = standingState(x, now)
		out.History = append(out.History, x)
	}
	if x := standingCurrent(st, vi.conceptDigest, now); x != nil {
		out.Status, out.Standing = "active", x
	} else if len(st) > 0 {
		last := st[len(st)-1]
		out.Status, out.Standing = standingState(last, now), &last
	}
	if out.Standing != nil {
		out.TermSecs, out.Term, out.Until = out.Standing.TermSecs, out.Standing.Term, out.Standing.Until
	}
	if vi.block != nil && vi.block.TermSecs > 0 {
		out.TermSecs, out.Term = vi.block.TermSecs, vi.block.TermLabel
	}
	writeJSON(w, http.StatusOK, out)
}
