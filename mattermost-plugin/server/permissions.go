package main

import (
	"errors"
	"net/http"
	"strconv"
)

// The page of one standing agreement (D63): who gave it, its term and state, and the runs begun under it.

type permissionView struct {
	ID           int64     `json:"id"`
	Playbook     string    `json:"playbook"`
	Digest       string    `json:"digest"`
	GivenBy      string    `json:"given_by"`
	GivenAt      int64     `json:"given_at"`
	TermSecs     int64     `json:"term_secs,omitempty"`
	Term         string    `json:"term,omitempty"`
	Until        int64     `json:"until,omitempty"`
	WithdrawCard string    `json:"withdraw_card,omitempty"`
	WithdrawnAt  int64     `json:"withdrawn_at,omitempty"`
	WithdrawnWhy string    `json:"withdrawn_why,omitempty"`
	State        string    `json:"state"` // active | expired | withdrawn
	Runs         []RunView `json:"runs"`
	PlaybookLink string    `json:"playbook_link,omitempty"`
	// MayWithdraw: the viewer is a person who may press the withdraw card, so the page offers to order it (D82); WithdrawOpenCard is the one
	// that can still be pressed.
	MayWithdraw      bool   `json:"may_withdraw,omitempty"`
	WithdrawOpenCard string `json:"withdraw_open_card,omitempty"`
}

func (p *Plugin) permission(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "bad permission id")
		return
	}
	st, err := p.store.StandingByID(id)
	if errors.Is(err, ErrNotFound) {
		fail(w, http.StatusNotFound, "not found")
		return
	} else if err != nil {
		storeErr(w, err)
		return
	}
	runs, err := p.store.RunsOfStanding(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	ids := make([]string, len(runs))
	for i, run := range runs {
		ids[i] = run.ID
	}
	evs, err := p.store.EventsOfRuns(ids)
	if err != nil {
		storeErr(w, err)
		return
	}
	rr := p.newRunReader()
	out := permissionView{ID: st.ID, Playbook: st.Playbook, Digest: st.Digest, GivenBy: st.GivenBy, GivenAt: st.GivenAt,
		TermSecs: st.TermSecs, Term: st.Term, Until: st.Until, WithdrawCard: st.WithdrawCard,
		WithdrawnAt: st.WithdrawnAt, WithdrawnWhy: st.WithdrawnWhy,
		State: standingState(st, p.now().Unix()), Runs: []RunView{}, PlaybookLink: p.playbookLink(st.Playbook)}
	if vs, err := p.store.Versions(st.Playbook); err == nil && len(vs) > 0 {
		if vi, err := p.verInfo(vs[len(vs)-1]); err == nil && vi.block != nil && vi.block.TermSecs == st.TermSecs && vi.block.TermLabel != "" {
			out.Term = vi.block.TermLabel
		}
	}
	if now := p.now().Unix(); out.State == "active" {
		out.WithdrawOpenCard = p.openStandingWithdrawCard(st, now)
		if p.API != nil {
			_, bad := p.mayAskStandingWithdraw(userID(r), st)
			out.MayWithdraw = bad == nil
		}
	}
	for _, run := range runs {

		v := rr.detail(run, evs[run.ID]).RunView
		p.withQueue(&v)
		out.Runs = append(out.Runs, v)
	}
	writeJSON(w, http.StatusOK, out)
}
