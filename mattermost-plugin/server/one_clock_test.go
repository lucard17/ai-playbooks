package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// D76: the times the plugin writes follow p.now(), the one clock, not the wall.

func TestOneClockTheOldStandingRouteGivesAtTheMovedTime(t *testing.T) {
	e := newTrigEnv(t)
	at := time.Unix(1700000000, 0).UTC()
	e.p.clock = func() time.Time { return at }
	t.Cleanup(func() { e.p.clock = nil })
	e.shareConcept("", "")
	if w := e.standingRecord("alice", "on", "yes", e.conceptDigest(), "bot-alice"); w.Code != http.StatusCreated {
		t.Fatalf("give: %d %s", w.Code, w.Body.String())
	}
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].GivenAt != at.Unix() {
		t.Fatalf("given_at must be the plugin's time %d: %+v", at.Unix(), st)
	}
}

func TestOneClockAnAgreementIsAtTheMovedTime(t *testing.T) {
	a := newAgreeEnv(t)
	at := time.Unix(1700000500, 0).UTC()
	a.p.clock = func() time.Time { return at }
	t.Cleanup(func() { a.p.clock = nil })
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	m := decode(t, a.agree("bot-alice", rec.Id, 1))
	if m["agreed_at"] != float64(at.Unix()) {
		t.Fatalf("agreed_at must be the plugin's time %d: %v", at.Unix(), m)
	}
}

// Nothing else reads the wall: a time.Now( in a file of the server is on the list below (a deadline of a network read, the
// migration's own stamp) or it is a defect — the plugin's time is p.now().
func TestOneClockNoWallReadOutsideTheClockFile(t *testing.T) {
	allowed := map[string]bool{"clock.go": true, "gitimport.go": true, "gitplaybooks.go": true, "migrations.go": true, "sqlstore.go": true}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || allowed[f] {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "time.Now(") {
			t.Errorf("%s reads time.Now(): use p.now(), or pass the time in", f)
		}
	}
}
