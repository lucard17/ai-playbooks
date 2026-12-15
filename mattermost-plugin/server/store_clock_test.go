package main

import (
	"strconv"
	"sync"
	"testing"
)

// The clocks of the store (design.md, Decision 22), the same contract for the memory store and the SQL one: a row is keyed, a row that is due
// fires once with its run's decision, a row another node holds is skipped, and what a firing must say stays with the row until it is delivered.

func clockRun(t *testing.T, s Store, id string) {
	t.Helper()
	if err := s.CreateRequest(requestRow(id, "", 100), RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
}

func clockKinds(cs []Clock) string {
	out := ""
	for _, c := range cs {
		out += c.Kind + "/" + c.Step + "/" + strconv.Itoa(c.N) + " "
	}
	return out
}

func clockContract(t *testing.T, s Store) {
	t.Helper()
	clockRun(t, s, "run-clk-1")
	add := func(tr Transition) {
		t.Helper()
		if _, _, err := s.Transit("run-clk-1", "", 150, func(TransitCtx) (Transition, error) { return tr, nil }); err != nil {
			t.Fatal(err)
		}
	}
	add(Transition{Clocks: []Clock{{Kind: ClockGoRemind, Performer: "card-1", DueAt: 1000, N: 1}, {Kind: ClockGoLapse, DueAt: 5000}}})
	add(Transition{Clocks: []Clock{{Kind: ClockGoRemind, Performer: "card-1", DueAt: 9999, N: 1}}}) // the key exists: nothing changes
	rows, _ := s.Clocks("run-clk-1")
	if len(rows) != 2 || rows[0].DueAt != 1000 || rows[0].Run != "run-clk-1" || rows[0].ID == 0 || rows[0].ID == rows[1].ID {
		t.Fatalf("two rows, the first kept as it was: %+v", rows)
	}
	if due, _ := s.DueClocks(999, 10); len(due) != 0 {
		t.Fatalf("nothing is due before its time: %+v", due)
	}
	if due, _ := s.DueClocks(1000, 10); len(due) != 1 || due[0].Kind != ClockGoRemind {
		t.Fatalf("the reminder is due at its time: %+v", due)
	}
	if due, _ := s.DueClocks(6000, 10); len(due) != 2 || due[0].Kind != ClockGoRemind || due[1].Kind != ClockGoLapse {
		t.Fatalf("oldest due first: %+v", due)
	}
	if due, _ := s.DueClocks(6000, 1); len(due) != 1 {
		t.Fatalf("a limit: %+v", due)
	}
	remind, lapse := rows[0], rows[1]

	// a row that is not due is not fired; a Hold moves it and fires nothing
	called := 0
	if ok, _, err := s.FireClock(remind.ID, 999, func(ClockCtx) (ClockFiring, error) { called++; return ClockFiring{}, nil }); ok || err != nil || called != 0 {
		t.Fatalf("a row not yet due is not decided on: %v %v %d", ok, err, called)
	}
	ok, f, err := s.FireClock(remind.ID, 1000, func(ctx ClockCtx) (ClockFiring, error) {
		if ctx.Clock.ID != remind.ID || ctx.Run.ID != "run-clk-1" || len(ctx.Others) != 1 || ctx.Others[0].Kind != ClockGoLapse {
			t.Errorf("the context of a firing: %+v", ctx)
		}
		return ClockFiring{Hold: 1500}, nil
	})
	if ok || err != nil || f.Hold != 1500 {
		t.Fatalf("a hold: %v %v %+v", ok, err, f)
	}
	if rows, _ = s.Clocks("run-clk-1"); rows[0].DueAt != 1500 || rows[0].FiredAt != 0 {
		t.Fatalf("held until 1500: %+v", rows[0])
	}

	// it fires: the lines, the run's next state and the next row of the chain are written with the row, which keeps what it must say
	ok, _, err = s.FireClock(remind.ID, 1500, func(ctx ClockCtx) (ClockFiring, error) {
		next := ctx.Run
		next.StoodAt, next.StandCard = 1500, "stand-1"
		return ClockFiring{Transition: Transition{Events: []RunEvent{{T: "t", TS: 2, Ev: "go-reminded", Value: "1"}}, Next: &next,
			Clocks: []Clock{{Kind: ClockGoRemind, Performer: "card-1", DueAt: 4000, N: 2}}}, Notice: &Notice{Way: "say", Msg: "remind"}}, nil
	})
	if !ok || err != nil {
		t.Fatalf("fire: %v %v", ok, err)
	}
	r, _ := s.Run("run-clk-1")
	evs, _ := s.RunEvents("run-clk-1")
	if r.StoodAt != 1500 || r.StandCard != "stand-1" || len(evs) != 2 || evs[1].Ev != "go-reminded" || evs[1].Seq != 1 {
		t.Fatalf("the run: %+v %+v", r, evs)
	}
	if by, err := s.RunOfStandCard("stand-1"); err != nil || by.ID != "run-clk-1" {
		t.Fatalf("the run of a stand card: %+v %v", by, err)
	}
	rows, _ = s.Clocks("run-clk-1")
	if len(rows) != 3 || rows[0].FiredAt != 1500 || rows[0].PostedAt != 0 || noticeOf(rows[0]) == nil || noticeOf(rows[0]).Msg != "remind" || rows[2].N != 2 || rows[2].DueAt != 4000 {
		t.Fatalf("the rows: %+v", rows)
	}
	if ok, _, _ := s.FireClock(remind.ID, 1600, func(ClockCtx) (ClockFiring, error) { t.Error("a row fires once"); return ClockFiring{}, nil }); ok {
		t.Fatal("a fired row fires again")
	}
	// what a firing did not deliver is listed again, after the rows that are due; a delivered one is not
	due, _ := s.DueClocks(1600, 10)
	if len(due) != 1 || due[0].ID != remind.ID || due[0].FiredAt == 0 {
		t.Fatalf("the undelivered notice comes back: %+v", due)
	}
	if err := s.ClockPosted(remind.ID, 1601); err != nil {
		t.Fatal(err)
	}
	if due, _ = s.DueClocks(1600, 10); len(due) != 0 {
		t.Fatalf("delivered: %+v", due)
	}

	// a firing with no notice has nothing to deliver; cancelling takes the rows that have not fired, and those that fired only on request
	if ok, _, err = s.FireClock(lapse.ID, 6000, func(ClockCtx) (ClockFiring, error) { return ClockFiring{}, nil }); !ok || err != nil {
		t.Fatalf("a firing that says nothing: %v %v", ok, err)
	}
	if due, _ = s.DueClocks(6000, 10); len(due) != 1 || due[0].FiredAt != 0 || due[0].N != 2 {
		t.Fatalf("nothing fired is left to deliver, only the next reminder is due: %+v", due)
	}
	add(Transition{Cancel: []ClockCancel{{Kind: ClockGoRemind}}})
	rows, _ = s.Clocks("run-clk-1")
	if clockKinds(rows) != "go-remind//1 go-lapse//0 " {
		t.Fatalf("the unfired reminder n=2 is gone, the fired rows stay: %s", clockKinds(rows))
	}
	add(Transition{Cancel: []ClockCancel{{Kind: ClockGoRemind, Fired: true}, {Kind: ClockGoLapse, Fired: true}}})
	if rows, _ = s.Clocks("run-clk-1"); len(rows) != 0 {
		t.Fatalf("with Fired the rows that fired and were delivered go too: %+v", rows)
	}
	add(Transition{Clocks: []Clock{{Kind: ClockWithin, Step: "1", Performer: "100", DueAt: 7000}, {Kind: ClockWithin, Step: "1", Performer: "200", DueAt: 7000}, {Kind: ClockWindow, Step: "2", DueAt: 7000}}})
	add(Transition{Cancel: []ClockCancel{{Kind: ClockWithin, Step: "1", Keep: "200"}}})
	if rows, _ = s.Clocks("run-clk-1"); len(rows) != 2 || rows[0].Performer != "200" || rows[1].Kind != ClockWindow {
		t.Fatalf("the within of an earlier start goes, the one kept stays, another kind stays: %+v", rows)
	}
	add(Transition{Cancel: []ClockCancel{{}}})
	if rows, _ = s.Clocks("run-clk-1"); len(rows) != 0 {
		t.Fatalf("an empty cancel is every unfired row of the run: %+v", rows)
	}

	// the tick, and the locks that runs wait for
	if at, _ := s.LastTick(); at != 0 {
		t.Fatalf("no tick yet: %d", at)
	}
	_ = s.NoteTick(111)
	_ = s.NoteTick(222)
	if at, _ := s.LastTick(); at != 222 {
		t.Fatalf("the last tick: %d", at)
	}
	q := requestRow("run-clk-q", "prod", 300)
	q.Phase, q.QueuedAt = PhaseQueued, 5
	if err := s.CreateRequest(q, RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
	if locks, _ := s.QueuedLocks(); len(locks) != 1 || locks[0] != "prod" {
		t.Fatalf("queued locks: %v", locks)
	}
}

// a stood run still holds its lock
func standHoldsLockContract(t *testing.T, s Store) {
	t.Helper()
	for i, phase := range []string{PhaseStood, PhaseQueued} {
		r := requestRow("run-stood-"+strconv.Itoa(i), "stoodlock", int64(100+i))
		r.Phase, r.QueuedAt = phase, int64(i)
		if err := s.CreateRequest(r, RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}, RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	lr, _ := s.LockRuns("stoodlock")
	if len(lr) != 2 || lr[0].Phase != PhaseStood || lr[1].Phase != PhaseQueued {
		t.Fatalf("the run that stands holds the lock before the queue: %+v", lr)
	}
	_, _, err := s.Transit("run-stood-1", "stoodlock", 200, func(ctx TransitCtx) (Transition, error) {
		if len(ctx.Holders) != 1 || ctx.Holders[0].ID != "run-stood-0" {
			t.Errorf("the one that stands is a holder: %+v", ctx.Holders)
		}
		return Transition{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// many nodes tick: a row that is due is fired by exactly one
func clockRaceContract(t *testing.T, s Store) {
	t.Helper()
	clockRun(t, s, "run-clk-race")
	if _, _, err := s.Transit("run-clk-race", "", 150, func(TransitCtx) (Transition, error) {
		return Transition{Clocks: []Clock{{Kind: ClockGoLapse, DueAt: 10}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.Clocks("run-clk-race")
	var wg sync.WaitGroup
	var mu sync.Mutex
	fired := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, _, err := s.FireClock(rows[0].ID, 20, func(ClockCtx) (ClockFiring, error) {
				return ClockFiring{Transition: Transition{Events: []RunEvent{{T: "t", TS: 2, Ev: "go-lapsed"}}}}, nil
			})
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				fired++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	evs, _ := s.RunEvents("run-clk-race")
	if fired != 1 || len(evs) != 2 {
		t.Fatalf("fired %d times, %d lines: a row fires once", fired, len(evs))
	}
}

func TestStoreTheClocks(t *testing.T) {
	clockContract(t, NewMemoryStore())
	standHoldsLockContract(t, NewMemoryStore())
	clockRaceContract(t, NewMemoryStore())
}

func TestSQLStoreTheClocks(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	clockContract(t, NewSQLStore(db))
	standHoldsLockContract(t, NewSQLStore(db))
	clockRaceContract(t, NewSQLStore(db))
}
