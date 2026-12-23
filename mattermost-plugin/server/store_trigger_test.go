package main

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"
)

// The store of a request, a run's state and a standing agreement (design.md, Decisions 18, 21 and 30), the same contract for the memory
// store and the SQL one.

func requestRow(id, lock string, at int64) Run {
	return Run{ID: id, Playbook: "pb", Version: 1, StartedAt: at, StartedBy: "u1", Phase: PhaseRequested, Trigger: "autorun", RequestedBy: "builder",
		Digest: "d1", Lock: lock, Thread: "root-" + id, Channel: "chan", Values: map[string]string{"HOST": "host-a"}}
}

func triggerContract(t *testing.T, s Store) {
	t.Helper()
	first := RunEvent{T: "t", TS: 1, Ev: "run-requested", By: "builder", Origin: OriginPlugin, SentBy: "u1"}
	if err := s.CreateRequest(requestRow("run-req-1", "prod", 100), first, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateRequest(requestRow("run-req-1", "prod", 100), first, RequestLimit{}); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("an id that is taken: %v", err)
	}
	r, err := s.Run("run-req-1")
	if err != nil || r.Authority != AuthorityPlugin || r.Phase != PhaseRequested || r.Trigger != "autorun" || r.RequestedBy != "builder" || r.Digest != "d1" ||
		r.Lock != "prod" || r.Thread != "root-run-req-1" || r.Channel != "chan" || r.Values["HOST"] != "host-a" || r.Events != 1 || r.StartedAt != 100 {
		t.Fatalf("the request is kept as it was made: %+v %v", r, err)
	}
	empty := requestRow("run-req-e", "", 101)
	empty.Values = map[string]string{}
	if err := s.CreateRequest(empty, first, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
	none := requestRow("run-req-n", "", 102)
	none.Values = nil
	if err := s.CreateRequest(none, first, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Run("run-req-e"); r.Values == nil || len(r.Values) != 0 {
		t.Fatalf("a request that carried no value is a run assembled from none: %#v", r.Values)
	}
	if r, _ = s.Run("run-req-n"); r.Values != nil {
		t.Fatalf("a run of a plan with no block has no values: %#v", r.Values)
	}
	evs, _ := s.RunEvents("run-req-1")
	if len(evs) != 1 || evs[0].Seq != 0 || evs[0].Ev != "run-requested" || evs[0].Origin != OriginPlugin || evs[0].SentBy != "u1" {
		t.Fatalf("the first line: %+v", evs)
	}
	// a transition: lines are stored with their places, the run is what Next says, and the others of the lock are in view
	got, wrote, err := s.Transit("run-req-1", "prod", 200, func(ctx TransitCtx) (Transition, error) {
		if ctx.Run.ID != "run-req-1" || len(ctx.Events) != 1 || len(ctx.Holders) != 0 || len(ctx.Queue) != 0 {
			t.Errorf("the context: %+v", ctx)
		}
		next := ctx.Run
		next.Phase, next.GoCard, next.GoBy, next.GoAt = PhaseRunning, "card-1", "alice", 200
		return Transition{Events: []RunEvent{{T: "t", TS: 2, Ev: "go-pressed", Record: "rec-1"}, {T: "t", TS: 3, Ev: "run-started"}}, Next: &next}, nil
	})
	if err != nil || len(wrote) != 2 || wrote[0].Seq != 1 || wrote[1].Seq != 2 || got.Phase != PhaseRunning || got.Events != 3 || got.LastAt != 200 {
		t.Fatalf("%+v %+v %v", got, wrote, err)
	}
	if r, _ = s.Run("run-req-1"); r.Phase != PhaseRunning || r.GoCard != "card-1" || r.GoBy != "alice" || r.GoAt != 200 {
		t.Fatalf("%+v", r)
	}
	if g, err := s.RunOfGoCard("card-1"); err != nil || g.ID != "run-req-1" {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := s.RunOfGoCard("card-none"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.RunOfGoCard(""); !errors.Is(err, ErrNotFound) {
		t.Fatal("an empty card is no card")
	}
	// the other runs of a lock: the holder, and the queue in the order of the presses (then of the ids)
	for i, id := range []string{"run-req-q3", "run-req-q1", "run-req-q2"} {
		if err := s.CreateRequest(requestRow(id, "prod", int64(300+i)), first, RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	queuedBefore := 0
	for id, at := range map[string]int64{"run-req-q1": 5000, "run-req-q2": 5000, "run-req-q3": 4000} {
		if _, _, err := s.Transit(id, "prod", at, func(ctx TransitCtx) (Transition, error) {
			if len(ctx.Queue) != queuedBefore { // a run that only asked is not in the queue
				t.Errorf("the queue holds %d, %d are queued: %+v", len(ctx.Queue), queuedBefore, ctx.Queue)
			}
			queuedBefore++
			next := ctx.Run
			next.Phase, next.QueuedAt = PhaseQueued, at
			return Transition{Next: &next}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err = s.Transit("run-req-q1", "prod", 400, func(ctx TransitCtx) (Transition, error) {
		if len(ctx.Holders) != 1 || ctx.Holders[0].ID != "run-req-1" {
			t.Errorf("holders: %+v", ctx.Holders)
		}
		if len(ctx.Queue) != 2 || ctx.Queue[0].ID != "run-req-q3" || ctx.Queue[1].ID != "run-req-q2" {
			t.Errorf("the queue is in the order of the presses, then of the ids: %+v", ctx.Queue)
		}
		return Transition{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// a lock that is not named is not looked at, and a run of another lock is no holder
	_, _, _ = s.Transit("run-req-e", "", 400, func(ctx TransitCtx) (Transition, error) {
		if len(ctx.Holders)+len(ctx.Queue) != 0 {
			t.Errorf("no lock, no holders: %+v", ctx)
		}
		return Transition{}, nil
	})
	if lr, err := s.LockRuns("prod"); err != nil || len(lr) != 4 || lr[0].ID != "run-req-1" || lr[1].ID != "run-req-q3" || lr[3].ID != "run-req-q2" {
		t.Fatalf("holders first, then the queue: %+v %v", lr, err)
	}
	// a refusal stores its line and changes nothing else
	no := errors.New("no")
	_, wrote, err = s.Transit("run-req-q1", "prod", 500, func(ctx TransitCtx) (Transition, error) {
		next := ctx.Run
		next.Phase = PhaseRunning
		return Transition{Events: []RunEvent{{T: "t", TS: 4, Ev: "go-refused"}}, Next: &next}, no
	})
	if err != no || len(wrote) != 1 {
		t.Fatalf("%v %v", err, wrote)
	}
	if r, _ = s.Run("run-req-q1"); r.Phase != PhaseQueued || r.Events != 2 {
		t.Fatalf("a refusal moves no state: %+v", r)
	}
	if _, _, err = s.Transit("run-none-1", "", 1, func(TransitCtx) (Transition, error) { return Transition{}, nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	// a run that is final, or that has no lock, is not in the lock's list
	_, _, _ = s.Transit("run-req-1", "prod", 600, func(ctx TransitCtx) (Transition, error) {
		next := ctx.Run
		next.Phase = "finished"
		return Transition{Next: &next}, nil
	})
	if lr, _ := s.LockRuns("prod"); len(lr) != 3 || lr[0].Phase != PhaseQueued {
		t.Fatalf("%+v", lr)
	}
	// the mirror's runs hold no lock: a mirror run with the same lock name is not seen
	if _, err := s.AddRunEvents("pb", "run-mirror-1", 1, "u1", 700, []RunEvent{{Seq: 0, T: "t", TS: 7, Ev: "notified"}}); err != nil {
		t.Fatal(err)
	}
	if lr, _ := s.LockRuns("prod"); len(lr) != 3 {
		t.Fatalf("%+v", lr)
	}
}

func standingContract(t *testing.T, s Store) {
	t.Helper()
	a := &Standing{Playbook: "pb", Digest: "c1", GivenBy: "alice", GivenAt: 10, Record: "rec-s1", Card: "card-s1"}
	if err := s.AddStanding(a); err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 {
		t.Fatalf("a standing agreement has an id: %+v", a)
	}
	if err := s.AddStanding(&Standing{Playbook: "pb", Digest: "c1", GivenBy: "carol", GivenAt: 11, Record: "rec-s2"}); !errors.Is(err, ErrStandingGiven) {
		t.Fatalf("the same digest twice: %v", err)
	}
	if err := s.AddStanding(&Standing{Playbook: "other", Digest: "c9", GivenBy: "carol", GivenAt: 11, Record: "rec-s1"}); !errors.Is(err, ErrRecordUsed) {
		t.Fatalf("one record, one act: %v", err)
	}
	if err := s.AddStanding(&Standing{Playbook: "pb", Digest: "c2", GivenBy: "carol", GivenAt: 12, Record: "rec-s3"}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.WithdrawStandings("pb", "c2", 20, "version 2 changed the concept"); err != nil || n != 1 {
		t.Fatalf("withdrawn %d %v", n, err)
	}
	st, _ := s.Standings("pb")
	if len(st) != 2 || st[0].WithdrawnAt != 20 || st[0].WithdrawnWhy != "version 2 changed the concept" || st[1].WithdrawnAt != 0 || st[0].Card != "card-s1" || st[0].GivenBy != "alice" {
		t.Fatalf("%+v", st)
	}
	if err := s.AddStanding(&Standing{Playbook: "pb", Digest: "c1", GivenBy: "alice", GivenAt: 30, Record: "rec-s4"}); err != nil {
		t.Fatalf("given again after it was withdrawn: %v", err)
	}
	if n, _ := s.WithdrawStandings("pb", "", 40, "off"); n != 2 {
		t.Fatalf("off withdraws every active one: %d", n)
	}
	if n, _ := s.WithdrawStandings("pb", "", 41, "off"); n != 0 {
		t.Fatalf("%d", n)
	}
	// a term: the agreement expires by itself, and the next one of the same digest closes the expired row first (D63)
	tr := &Standing{Playbook: "tp", Digest: "d1", GivenBy: "alice", GivenAt: 100, Record: "rec-t1", Card: "c1", TermSecs: 60}
	if err := s.AddStanding(tr); err != nil {
		t.Fatal(err)
	}
	if tr.ID == 0 || tr.Term != "1m" || tr.Until != 160 {
		t.Fatalf("the term: %+v", tr)
	}
	if got, err := s.StandingByID(tr.ID); err != nil || got.Digest != "d1" || got.TermSecs != 60 || got.Term != "1m" {
		t.Fatalf("by id: %+v %v", got, err)
	}
	if err := s.SetStandingWithdrawCard(tr.ID, "wc1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.StandingByID(tr.ID); got.WithdrawCard != "wc1" {
		t.Fatalf("withdraw card: %+v", got)
	}
	if _, err := s.StandingByID(999999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if err := s.AddStanding(&Standing{Playbook: "tp", Digest: "d1", GivenBy: "bob", GivenAt: 120, Record: "rec-t2"}); !errors.Is(err, ErrStandingGiven) {
		t.Fatalf("still inside its term: %v", err)
	}
	again := &Standing{Playbook: "tp", Digest: "d1", GivenBy: "bob", GivenAt: 200, Record: "rec-t3", Card: "c3"}
	if err := s.AddStanding(again); err != nil {
		t.Fatalf("given again after the term: %v", err)
	}
	all, _ := s.Standings("tp")
	if len(all) != 2 || all[0].WithdrawnAt != 200 || all[0].WithdrawnWhy != "term ended" || all[1].ID != again.ID || again.ID == tr.ID {
		t.Fatalf("the expired row is closed by the next: %+v", all)
	}
	if err := s.AddStandingCard(StandingCard{Card: "sc1", Playbook: "tp", Digest: "d1", State: "on", Thread: "th", Channel: "ch", At: 5}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.StandingCardByKey("sc1"); err != nil || got.Playbook != "tp" || got.State != "on" || got.Thread != "th" || got.At != 5 {
		t.Fatalf("card: %+v %v", got, err)
	}
	if list, err := s.StandingCards("tp"); err != nil || len(list) != 1 {
		t.Fatalf("cards: %+v %v", list, err)
	}
	if err := s.DeleteStandingCard("sc1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StandingCardByKey("sc1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted card: %v", err)
	}
}

func grantContract(t *testing.T, s Store) {
	t.Helper()
	items := []GrantItem{{Playbook: "roll", Digest: "d1", Title: "roll a release"}, {Playbook: "deploy", Digest: "d2", Title: "deploy"}}
	g := &Grant{Role: "alice-builder", Kind: "tag", Value: "incident", GivenBy: "alice", GivenAt: 10, Record: "rec-g1", Card: "card-g1", TermSecs: 3600, Items: items}
	if err := s.AddGrant(g); err != nil {
		t.Fatal(err)
	}
	if g.ID == 0 || g.Term != "1h" || g.Until != 3610 || len(g.Items) != 2 {
		t.Fatalf("grant: %+v", g)
	}
	if err := s.AddGrant(&Grant{Role: "alice-builder", Kind: "tag", Value: "incident", GivenBy: "carol", GivenAt: 11, Record: "rec-g2", TermSecs: 3600}); !errors.Is(err, ErrGrantGiven) {
		t.Fatalf("the same selector twice: %v", err)
	}
	if err := s.AddGrant(&Grant{Role: "bob-builder", Kind: "names", Value: "x", GivenBy: "carol", GivenAt: 11, Record: "rec-g1", TermSecs: 3600}); !errors.Is(err, ErrRecordUsed) {
		t.Fatalf("one record, one grant: %v", err)
	}
	if err := s.AddGrant(&Grant{Role: "alice-builder", Kind: "folder", Value: "playbooks/*", GivenBy: "carol", GivenAt: 12, Record: "rec-g3", TermSecs: 3600, Items: []GrantItem{{Playbook: "a", Digest: "d3"}}}); err != nil {
		t.Fatal(err)
	}
	all, err := s.Grants("")
	if err != nil || len(all) != 2 || all[0].ID != g.ID || len(all[0].Items) != 2 || all[0].Items[0].Playbook != "deploy" || all[0].Items[1].Playbook != "roll" {
		t.Fatalf("all grants: %+v %v", all, err)
	}
	one, err := s.Grants("alice-builder")
	if err != nil || len(one) != 2 {
		t.Fatalf("grants of a role: %+v %v", one, err)
	}
	got, err := s.GrantByID(g.ID)
	if err != nil || got.Role != "alice-builder" || got.Kind != "tag" || got.Value != "incident" || got.Term != "1h" || len(got.Items) != 2 {
		t.Fatalf("by id: %+v %v", got, err)
	}
	if _, err := s.GrantByID(999999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if err := s.SetGrantWithdrawCard(g.ID, "wc1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GrantByID(g.ID); got.WithdrawCard != "wc1" {
		t.Fatalf("withdraw card: %+v", got)
	}
	if n, err := s.WithdrawGrant(g.ID, 20, "withdrawn on the card of carol"); err != nil || n != 1 {
		t.Fatalf("withdraw: %d %v", n, err)
	}
	if n, _ := s.WithdrawGrant(g.ID, 21, "again"); n != 0 {
		t.Fatalf("withdrawn twice: %d", n)
	}
	if got, _ := s.GrantByID(g.ID); got.WithdrawnAt != 20 || got.WithdrawnWhy != "withdrawn on the card of carol" {
		t.Fatalf("after withdraw: %+v", got)
	}
	// a term: the grant expires by itself and the same selector can be given again (the expired row is closed first)
	tr := &Grant{Role: "bob-builder", Kind: "tag", Value: "ops", GivenBy: "alice", GivenAt: 100, Record: "rec-t1", TermSecs: 60, Items: []GrantItem{{Playbook: "roll", Digest: "d1"}}}
	if err := s.AddGrant(tr); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GrantByID(tr.ID); got.Term != "1m" || got.Until != 160 {
		t.Fatalf("the term: %+v", got)
	}
	if err := s.AddGrant(&Grant{Role: "bob-builder", Kind: "tag", Value: "ops", GivenBy: "alice", GivenAt: 120, Record: "rec-t2", TermSecs: 60}); !errors.Is(err, ErrGrantGiven) {
		t.Fatalf("still inside its term: %v", err)
	}
	again := &Grant{Role: "bob-builder", Kind: "tag", Value: "ops", GivenBy: "alice", GivenAt: 200, Record: "rec-t3", TermSecs: 60, Items: []GrantItem{{Playbook: "roll", Digest: "d2"}}}
	if err := s.AddGrant(again); err != nil {
		t.Fatalf("given again after the term: %v", err)
	}
	if bgs, _ := s.Grants("bob-builder"); len(bgs) != 2 || bgs[0].WithdrawnAt != 200 || bgs[0].WithdrawnWhy != "term ended" || bgs[1].ID != again.ID || again.ID == tr.ID {
		t.Fatalf("the expired grant is closed by the next: %+v", bgs)
	}
	// a run begun under a grant
	r := Run{ID: "run-grant00000001", Playbook: "roll", Version: 1, StartedAt: 300, StartedBy: "bot-alice", Phase: PhaseRunning, Trigger: "autorun",
		RequestedBy: "alice-builder", GrantID: again.ID}
	if err := s.CreateRequest(r, RunEvent{T: "t", TS: 300, Ev: "run-requested", Origin: OriginPlugin}, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
	if runs, err := s.RunsOfGrant(again.ID); err != nil || len(runs) != 1 || runs[0].ID != r.ID || runs[0].GrantID != again.ID {
		t.Fatalf("runs of a grant: %+v %v", runs, err)
	}
	if runs, err := s.RunsOfGrant(tr.ID); err != nil || len(runs) != 0 {
		t.Fatalf("runs of the old grant: %+v %v", runs, err)
	}
	// the cards of a grant
	if err := s.AddGrantCard(GrantCard{Card: "gc1", Role: "alice-builder", Kind: "tag", Value: "incident", State: "on", SetDigest: "s1", TermSecs: 3600, Term: "1h", Thread: "th", Channel: "ch", At: 5}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGrantCard(GrantCard{Card: "gc2", GrantID: again.ID, Role: "bob-builder", Kind: "tag", Value: "ops", State: "off", Thread: "th", Channel: "ch", At: 6}); err != nil {
		t.Fatal(err)
	}
	if c, err := s.GrantCardByKey("gc1"); err != nil || c.Role != "alice-builder" || c.State != "on" || c.SetDigest != "s1" || c.TermSecs != 3600 || c.Term != "1h" {
		t.Fatalf("card: %+v %v", c, err)
	}
	if list, err := s.GrantCards("alice-builder", "tag", "incident"); err != nil || len(list) != 1 || list[0].Card != "gc1" {
		t.Fatalf("cards of a selector: %+v %v", list, err)
	}
	if list, err := s.GrantCards("", "", ""); err != nil || len(list) != 2 {
		t.Fatalf("all cards: %+v %v", list, err)
	}
	if err := s.DeleteGrantCard("gc1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GrantCardByKey("gc1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted card: %v", err)
	}
}

// one lock, many runs deciding at once: exactly one finds it free.
func lockRaceContract(t *testing.T, s Store) {
	t.Helper()
	const n = 8
	for i := 0; i < n; i++ {
		id := "run-race-" + strconv.Itoa(i)
		r := requestRow(id, "race", int64(1000+i))
		r.Playbook = "pbrace"
		if err := s.CreateRequest(r, RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}, RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	started := 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, _, err := s.Transit(id, "race", 2000, func(ctx TransitCtx) (Transition, error) {
				time.Sleep(20 * time.Millisecond) // the window in which two runs that read an empty lock would both start
				next := ctx.Run
				if len(ctx.Holders) == 0 {
					next.Phase = PhaseRunning
					mu.Lock()
					started++
					mu.Unlock()
				} else {
					next.Phase, next.QueuedAt = PhaseQueued, 1
				}
				return Transition{Next: &next}, nil
			})
			if err != nil {
				t.Error(err)
			}
		}("run-race-" + strconv.Itoa(i))
	}
	wg.Wait()
	if lr, _ := s.LockRuns("race"); started != 1 || len(lr) != n || lr[0].Phase != PhaseRunning {
		t.Fatalf("started %d of %d, runs %+v", started, n, lr)
	}
}

// the limit of autorun is counted where the run is made: parallel requests under `limit: 1` end with one run.
// The limit counts the runs that took place (their go given: GoAt in the window), not the requests that never began.
func limitContract(t *testing.T, s Store) {
	t.Helper()
	asked := RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}
	ask := func(id, playbook string, at int64, trigger string) error {
		r := requestRow(id, "", at)
		r.Playbook, r.Trigger = playbook, trigger
		return s.CreateRequest(r, asked, RequestLimit{Max: 1, Since: 5000})
	}
	transit := func(id string, at int64, phase string, goAt int64) {
		t.Helper()
		if _, _, err := s.Transit(id, "", at, func(ctx TransitCtx) (Transition, error) {
			next := ctx.Run
			next.Phase, next.GoBy, next.GoAt = phase, "alice", goAt
			return Transition{Next: &next}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	// (a) parallel requests that never began (GoAt == 0) are all created: they do not count in the limit
	var wg sync.WaitGroup
	var mu sync.Mutex
	made := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			err := ask(id, "pblimita", 4900, "autorun")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				made++
			default:
				t.Error(err)
			}
		}("run-lim-a" + strconv.Itoa(i))
	}
	wg.Wait()
	if made != 6 {
		t.Fatalf("requests that did not begin are all created: made %d", made)
	}
	// a person's Start is not an autorun and is not counted, even once it began in the window
	if err := ask("run-lim-person", "pblimita", 4900, "button"); err != nil {
		t.Fatal(err)
	}
	transit("run-lim-person", 5100, PhaseRunning, 5100)
	if err := ask("run-lim-a-person", "pblimita", 5200, "autorun"); err != nil {
		t.Fatalf("a started person's Start does not count: %v", err)
	}

	// (b) a run that began inside the window (GoAt > Since) counts: the next request is refused
	if err := ask("run-lim-b1", "pblimitb", 4900, "autorun"); err != nil {
		t.Fatal(err)
	}
	if err := ask("run-lim-b2", "pblimitb", 4901, "autorun"); err != nil {
		t.Fatalf("a second request while the first waits for its go: %v", err)
	}
	transit("run-lim-b1", 5001, PhaseRunning, 5001)
	var le LimitError
	if err := ask("run-lim-b3", "pblimitb", 5002, "autorun"); !errors.As(err, &le) || le.N != 1 {
		t.Fatalf("a run that began in the window counts: %v %+v", err, le)
	}

	// (c) a declined run with GoAt in the window does not count
	if err := ask("run-lim-c1", "pblimitc", 4900, "autorun"); err != nil {
		t.Fatal(err)
	}
	transit("run-lim-c1", 5001, PhaseDeclined, 5001)
	if err := ask("run-lim-c2", "pblimitc", 5002, "autorun"); err != nil {
		t.Fatalf("a declined run does not count: %v", err)
	}

	// (d) the window is the moment the run began (GoAt), not the time of the request: the request was asked inside the window and
	// began before it, so it does not count
	if err := ask("run-lim-d1", "pblimitd", 5001, "autorun"); err != nil {
		t.Fatal(err)
	}
	transit("run-lim-d1", 5003, PhaseRunning, 4000)
	if err := ask("run-lim-d2", "pblimitd", 5002, "autorun"); err != nil {
		t.Fatalf("a run that began before the window does not count: %v", err)
	}
}

func repeatContract(t *testing.T, s Store) {
	t.Helper()
	ev := RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}
	first := requestRow("run-rep-1", "", 1000)
	first.Playbook = "pbrepeat"
	if err := s.CreateRequest(first, ev, RequestLimit{Repeat: 3600}); err != nil {
		t.Fatal(err)
	}
	second := requestRow("run-rep-2", "", 2000)
	second.Playbook = "pbrepeat"
	var rep RepeatError
	if err := s.CreateRequest(second, ev, RequestLimit{Repeat: 3600}); !errors.As(err, &rep) || rep.Run != "run-rep-1" || rep.At != 1000 {
		t.Fatalf("another start on its own inside repeat: %v %+v", err, rep)
	}
	person := requestRow("run-rep-3", "", 2000)
	person.Playbook, person.Trigger = "pbrepeat", "button"
	if err := s.CreateRequest(person, ev, RequestLimit{Repeat: 3600}); err != nil {
		t.Fatalf("a person's Start is not held by repeat: %v", err)
	}
	late := requestRow("run-rep-4", "", 4600)
	late.Playbook = "pbrepeat"
	if err := s.CreateRequest(late, ev, RequestLimit{Repeat: 3600}); err != nil {
		t.Fatalf("after the repeat window: %v", err)
	}
}

func TestMemoryStoreTheRequestsAndTheStanding(t *testing.T) {
	triggerContract(t, NewMemoryStore())
	standingContract(t, NewMemoryStore())
	grantContract(t, NewMemoryStore())
	lockRaceContract(t, NewMemoryStore())
	limitContract(t, NewMemoryStore())
	repeatContract(t, NewMemoryStore())
}

func TestSQLStoreTheRequestsAndTheStanding(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	triggerContract(t, NewSQLStore(db))
	standingContract(t, NewSQLStore(db))
	grantContract(t, NewSQLStore(db))
	lockRaceContract(t, NewSQLStore(db))
	limitContract(t, NewSQLStore(db))
	repeatContract(t, NewSQLStore(db))
}

// A run and a line stored before migration 7 read as they were: no request, no lock, no standing agreement.
func TestSQLStoreEveryOlderRunReadsAsNotRequested(t *testing.T) {
	db := openPG(t)
	for _, m := range Migrations[:6] {
		if _, err := db.Exec(m.SQL); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("CREATE TABLE aipb_migration (version INTEGER PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, m := range Migrations[:6] {
		_, _ = db.Exec("INSERT INTO aipb_migration VALUES ($1, 1)", m.Version)
	}
	if _, err := db.Exec("INSERT INTO aipb_run (id, playbook, version, started_at, started_by, last_at) VALUES ('run-old-1', 'pb', 1, 1, 'u', 1)"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	r, err := NewSQLStore(db).Run("run-old-1")
	if err != nil || r.Authority != AuthorityMirror || r.Trigger != "" || r.Lock != "" || r.GoCard != "" || r.Values != nil || r.Thread != "" || r.QueuedAt != 0 || r.On != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

// The page of run rows both stores give: the run that stands first even when it is not the newest, then the newest, runs that began in the same
// second by id; the same literal lists from the memory store and from the SQL one.
func runPageContract(t *testing.T, s Store) {
	t.Helper()
	first := RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}
	add := func(id, playbook string, at int64, phase string) {
		t.Helper()
		r := requestRow(id, "", at)
		r.Playbook, r.Phase = playbook, phase
		if err := s.CreateRequest(r, first, RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 10; i++ {
		phase := PhaseRunning
		if i == 5 {
			phase = PhaseStood // the 6th of ten by start time: neither the newest nor the oldest
		}
		add(fmt.Sprintf("run-pg-%02d", i), "pg1", int64(100+i), phase)
	}
	add("run-tie-b", "pg1", 200, PhaseRunning) // two that began in the same second: the id settles
	add("run-tie-a", "pg1", 200, PhaseRunning)
	add("run-oth-0", "pg2", 150, PhaseRunning)
	order := []string{"run-pg-05", "run-tie-a", "run-tie-b", "run-oth-0", "run-pg-09", "run-pg-08", "run-pg-07", "run-pg-06", "run-pg-04", "run-pg-03", "run-pg-02", "run-pg-01", "run-pg-00"}
	ids := func(playbook string, offset, limit int) ([]string, int) {
		t.Helper()
		rs, total, err := s.RunsPage(playbook, offset, limit)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out, total
	}
	check := func(got []string, total int, want []string, wantTotal int, what string) {
		t.Helper()
		if !reflect.DeepEqual(got, want) || total != wantTotal {
			t.Fatalf("%s: %v of %d, want %v of %d", what, got, total, want, wantTotal)
		}
	}
	got, total := ids("", 0, 5)
	check(got, total, order[:5], 13, "page 1: the run that stands is first")
	got, total = ids("", 5, 5)
	check(got, total, order[5:10], 13, "page 2")
	got, total = ids("", 10, 5)
	check(got, total, order[10:], 13, "page 3")
	got, total = ids("", 0, 0)
	check(got, total, order, 13, "no limit: all")
	got, total = ids("", 13, 5)
	check(got, total, []string{}, 13, "past the end")
	got, total = ids("pg1", 0, 3)
	check(got, total, []string{"run-pg-05", "run-tie-a", "run-tie-b"}, 12, "one playbook: its own count and its own page")
	got, total = ids("pg2", 0, 5)
	check(got, total, []string{"run-oth-0"}, 1, "the other playbook")
	got, total = ids("nobody", 0, 5)
	check(got, total, []string{}, 0, "a playbook with no run")
	counts, err := s.RunCounts()
	if err != nil || !reflect.DeepEqual(counts, map[string]int{"pg1": 12, "pg2": 1}) {
		t.Fatalf("counts %v %v", counts, err)
	}
}

func TestStoreRunPages(t *testing.T) { runPageContract(t, NewMemoryStore()) }
