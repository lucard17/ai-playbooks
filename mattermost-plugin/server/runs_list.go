package main

import (
	"sort"
	"strconv"
	"strings"
)

// The list of runs with a filter or a sort by state or time (design.md, Decision 37): each run's fold is kept beside its row, so a list
// reads the events only of the runs that changed since it last looked.

// RunFold is what the list keeps of a run's fold: its state word, whether it waits for someone and who.
type RunFold struct {
	Key     string // good while it is the run's own foldKey
	State   string
	Waiting bool
	Awaits  string
}

// foldKey changes whenever a line is added to the run, its phase moves, its last line changes or the agreement it is read against changes
// (`agreed` is that digest: an agreement that comes after the marks, or a standing agreement that is withdrawn, moves it). The "f2" says what
// the fold holds: a fold kept before D72 lacks who a held step names, so its key never matches and it is made again.
func foldKey(r Run, agreed string) string {
	return "f2|" + strconv.Itoa(r.Events) + "|" + r.Phase + "|" + strconv.FormatInt(r.LastAt, 10) + "|" + agreed
}

// foldOf is what the list keeps of a derived run.
func foldOf(r Run, v RunView) RunFold {
	f := RunFold{Key: foldKey(r, ""), State: v.State}
	switch {
	case isIn(v.State, PhaseRequested, PhaseQueued, PhaseStood):
		f.Waiting = true
		if v.State != PhaseQueued {
			f.Awaits = "approver"
		}
	case v.State == "running" && v.CurrentBy == "" && v.CurrentWho != "":
		f.Waiting, f.Awaits = true, v.CurrentWho // who is awaited is only said of a run that waits; a step that is held awaits nobody
	}
	if !f.Waiting && v.Current != "" {
		f.Awaits = v.CurrentWho // a step that is held awaits nobody in a list, but its performers are still asked to say where it stands (waits.go)
	}
	return f
}

// mayWaitFor says a fold can belong to a run that waits for the login in the waits of the viewer (waits.go): a run that has not begun or that
// stands is asked of the approvers, a step in hand is asked of the performers the plan names; anything else waits for no one.
func mayWaitFor(f RunFold, login string) bool {
	if isIn(f.State, PhaseRequested, PhaseStood) {
		return true
	}
	for _, n := range strings.Split(f.Awaits, ",") {
		if strings.EqualFold(strings.TrimSpace(n), login) {
			return true
		}
	}
	return false
}

// awaits says the run waits for the one named: a step may name several performers ("alice, bob"), and any one of them is awaited.
func awaits(f RunFold, who string) bool {
	if !f.Waiting {
		return false
	}
	for _, n := range strings.Split(f.Awaits, ",") {
		if strings.TrimSpace(n) == who {
			return true
		}
	}
	return false
}

// statusRank orders runs by how much they need a person: what stands, what waits, what goes on, then what ended.
func statusRank(f RunFold) int {
	switch {
	case f.State == PhaseStood:
		return 0
	case f.State == PhaseRequested:
		return 1
	case f.State == PhaseQueued:
		return 2
	case f.Waiting:
		return 3
	case f.State == "running":
		return 4
	case f.State == "failed":
		return 5
	case f.State == "stopped":
		return 6
	case f.State == "done":
		return 7
	case f.State == PhaseDeclined || f.State == PhaseCancelled:
		return 8
	}
	return 9
}

// runEnd is when a run's life is over: its last line if it ended, else now.
func runEnd(r Run, f RunFold, now int64) int64 {
	if runFinished(f.State) {
		if r.LastAt > r.StartedAt {
			return r.LastAt
		}
		return r.StartedAt
	}
	return now
}

// runStale says a run that is not over has had no line for `after` seconds (D75): a view, not a state — nothing is written to the run and nothing ends
// it. `after` 0 means no run is stale. A run that was never given a line counts from its start.
func runStale(r Run, state string, now, after int64) bool {
	if after <= 0 || runFinished(state) {
		return false
	}
	last := max(r.LastAt, r.StartedAt)
	return now-last >= after
}

// selectRuns keeps the runs that pass the filters and puts them in the order asked: with no sort, the runs that stand first and then the newest.
// `by` is the account id the started_by filter asks for.
func selectRuns(runs []Run, folds map[string]RunFold, pg runPaging, by string, now int64) []Run {
	out := make([]Run, 0, len(runs))
	for _, r := range runs {
		f := folds[r.ID]
		stale := runStale(r, f.State, now, pg.staleAfter) // a stale run is counted in neither Active nor Waiting: it keeps showing in All and in Stale
		switch pg.status {
		case "active":
			if runFinished(f.State) || stale {
				continue
			}
		case "finished":
			if !runFinished(f.State) {
				continue
			}
		case "waiting":
			if !f.Waiting || stale {
				continue
			}
		case "stale":
			if !stale {
				continue
			}
		}
		if (by != "" && r.StartedBy != by) || (pg.awaited != "" && !awaits(f, pg.awaited)) || (pg.since > 0 && r.StartedAt < pg.since) || (pg.until > 0 && r.StartedAt > pg.until) {
			continue
		}
		out = append(out, r)
	}
	desc := pg.order != "asc"
	if (pg.sort == "playbook" || pg.sort == "status") && pg.order == "" { // names run a to z and what needs a person comes first
		desc = false
	}
	key := func(r Run) int64 {
		switch pg.sort {
		case "activity":
			if r.LastAt > 0 {
				return r.LastAt
			}
			return r.StartedAt
		case "status":
			return int64(statusRank(folds[r.ID]))
		case "duration":
			return runEnd(r, folds[r.ID], now) - r.StartedAt
		}
		return r.StartedAt
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if pg.sort == "" { // the default: what stands first, then the newest
			if sa, sb := folds[a.ID].State == PhaseStood, folds[b.ID].State == PhaseStood; sa != sb {
				return sa
			}
			if a.StartedAt != b.StartedAt {
				return a.StartedAt > b.StartedAt
			}
			return a.ID < b.ID
		}
		if pg.sort == "playbook" {
			if a.Playbook != b.Playbook {
				return (a.Playbook < b.Playbook) != desc
			}
			return a.StartedAt > b.StartedAt || (a.StartedAt == b.StartedAt && a.ID < b.ID)
		}
		if ka, kb := key(a), key(b); ka != kb {
			return (ka < kb) != desc
		}
		if a.StartedAt != b.StartedAt && pg.sort != "start" { // the newest of equals
			return a.StartedAt > b.StartedAt
		}
		return a.ID < b.ID
	})
	return out
}
