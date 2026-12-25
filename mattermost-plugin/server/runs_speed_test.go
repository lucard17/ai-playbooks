package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// D72: the runs list and the pages read the same versions again and again. These tests count what a request reads of the store (versions,
// blobs, events) and how many times it parses a plan, on a store of the size l17 sees: 54 runs over 20 versions of 10 playbooks.

// readCounts counts the reads of the store that are costly: a version, a blob, the events of runs (bulk or single).
type readCounts struct {
	Store
	mu                                  sync.Mutex
	versions, blobs, eventIDs, eventSet int
}

func (c *readCounts) Version(playbook string, n int) (Version, error) {
	c.mu.Lock()
	c.versions++
	c.mu.Unlock()
	return c.Store.Version(playbook, n)
}
func (c *readCounts) Blob(sha string) ([]byte, error) {
	c.mu.Lock()
	c.blobs++
	c.mu.Unlock()
	return c.Store.Blob(sha)
}
func (c *readCounts) EventsOfRuns(ids []string) (map[string][]RunEvent, error) {
	c.mu.Lock()
	c.eventIDs += len(ids)
	c.eventSet++
	c.mu.Unlock()
	return c.Store.EventsOfRuns(ids)
}
func (c *readCounts) RunEvents(id string) ([]RunEvent, error) {
	c.mu.Lock()
	c.eventIDs++
	c.eventSet++
	c.mu.Unlock()
	return c.Store.RunEvents(id)
}

type reads struct{ versions, blobs, parses, events int }

func (r reads) String() string {
	return fmt.Sprintf("versions %d, blobs %d, plan parses %d, runs whose events were read %d", r.versions, r.blobs, r.parses, r.events)
}

// measure runs f and says what it read.
func (c *readCounts) measure(f func()) reads {
	c.mu.Lock()
	c.versions, c.blobs, c.eventIDs, c.eventSet = 0, 0, 0, 0
	c.mu.Unlock()
	p0 := planParses.Load()
	f()
	c.mu.Lock()
	defer c.mu.Unlock()
	return reads{c.versions, c.blobs, int(planParses.Load() - p0), c.eventIDs}
}

// bigStore seeds 10 playbooks of 2 versions each (20 versions) and 54 mirror runs over them, a third of them running and the rest finished.
func bigStore(t *testing.T) (*env, *readCounts) {
	t.Helper()
	e := newEnv(t)
	var shas [][2]string
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("pb-%02d", i)
		v1 := strings.Replace(runPlan, "build", fmt.Sprintf("first %d", i), 1) // every version has a text of its own
		if w := e.share(name, "alice", v1, file("plan", "plan.md", v1)); w.Code != http.StatusCreated {
			t.Fatalf("%d", w.Code)
		}
		e.agree(name, 1)
		v2 := strings.Replace(runPlan, "build", fmt.Sprintf("second %d", i), 1)
		if w := e.share(name, "alice", v2, file("plan", "plan.md", v2)); w.Code != http.StatusCreated {
			t.Fatalf("%d", w.Code)
		}
		e.agree(name, 2)
		shas = append(shas, [2]string{e.digest(name, 1), e.digest(name, 2)})
	}
	for i := 0; i < 54; i++ {
		pb, ver := i%10, 1+(i/10)%2
		sha := shas[pb][ver-1]
		id := fmt.Sprintf("run-big-%04d", i)
		lines := []map[string]any{ev(0, "start", "1", "sha", sha)}
		if i%3 != 0 {
			lines = append(lines, ev(1, "done", "1", "sha", sha, "proof", "ok"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "ok"))
		}
		if w := e.send(fmt.Sprintf("pb-%02d", pb), id, "alice", ver, lines...); w.Code != http.StatusOK {
			t.Fatalf("send: %d %s", w.Code, w.Body.String())
		}
		e.p.store.(*MemoryStore).runs[id].StartedAt = int64(1000 + i)
	}
	rc := &readCounts{Store: e.p.store}
	e.p.store = rc
	return e, rc
}

func TestTheRunsListDoesNotParseWhatItParsedBefore(t *testing.T) {
	e, rc := bigStore(t)
	get := func(q string) {
		t.Helper()
		if w := e.do("GET", "/api/v1/runs"+q, "bob", nil); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
	}
	first := rc.measure(func() { get("?limit=20&status=all&counts=1") })
	t.Logf("first list page (cold): %v", first)
	list := rc.measure(func() { get("?limit=20&status=all&counts=1") })
	t.Logf("list page again: %v", list)
	two := rc.measure(func() { get("?limit=1&status=active"); get("?limit=1&status=finished") })
	t.Logf("the two counter requests of the main page: %v", two)
	if list.parses != 0 || list.blobs != 0 || two.parses != 0 || two.blobs != 0 {
		t.Fatalf("a list that is asked again parses and reads blobs of versions it has read before: %v / %v", list, two)
	}
	if first.parses > 20 || first.blobs > 60 || first.versions > 20 {
		t.Fatalf("the first list parses each of the 20 versions once at most: %v", first)
	}
}

func TestTheWaitsOfTheViewerReadTheEventsOfTheRunsThatMayWaitOnly(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	for i := 0; i < 3; i++ { // runs that wait for the approvers: asked, never pressed
		c.asked()
		c.advance(time.Minute)
	}
	for i := 0; i < 9; i++ { // runs that run and wait for a step of bot-alice
		c.running()
	}
	rc := &readCounts{Store: c.p.store}
	c.p.store = rc
	// before any fold is kept every run has its events read: the same answer, the old cost
	cold := rc.measure(func() { c.waits("mallory") })
	t.Logf("waits=me, no fold kept yet: %v", cold)
	// the folds are kept now (by the waits themselves, or by the list): a second look reads the runs that may wait only
	warm := rc.measure(func() {
		if n := len(c.waits("mallory")); n != 0 {
			t.Fatalf("%d waits for mallory", n)
		}
	})
	t.Logf("waits=me of an account nothing waits for, folds kept: %v", warm)
	if cold.events != 12 || warm.events != 3 {
		t.Fatalf("first all 12 runs, then only the 3 that have not begun (their go card may be addressed to anyone): %v / %v", cold, warm)
	}
	if got := len(c.waits("bot-alice")); got != 9 {
		t.Fatalf("the actor of the step still waits in 9 runs: %d", got)
	}
	if got := len(c.waits("alice")); got != 3 {
		t.Fatalf("the approver still waits in 3 runs: %d", got)
	}
	// a run that moves after its fold was kept has its events read again, and the answer follows it
	id := c.running()
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if got := len(c.waits("bot-alice")); got != 10 {
		t.Fatalf("a new run: %d", got)
	}
	// the step is in hand now, and its performer is still asked to say where it stands: the fold that was kept says so
	for i := 0; i < 2; i++ {
		if got := len(c.waits("bot-alice")); got != 10 {
			t.Fatalf("look %d: a step in hand is still asked of its performer: %d", i, got)
		}
	}
}

func TestTheWaitsFollowARunThatMovedAfterItsFoldWasKept(t *testing.T) {
	c := newClkEnv(t)
	text := fmt.Sprintf(rollTwo, "", "", "")
	at2 := strings.LastIndex(text, "who:     alice-builder")
	c.shareTwoOf(text[:at2] + "who:     bob-builder" + text[at2+len("who:     alice-builder"):])
	id := c.running()
	if got := len(c.waits("bot-alice")); got != 1 || len(c.waits("bot-alice")) != 1 || len(c.waits("bot-bob")) != 0 {
		t.Fatalf("step 1 is asked of bot-alice: %d", got)
	}
	for _, m := range []map[string]any{{"ev": "start", "step": "0100-pre", "sid": "s1"}, {"ev": "done", "step": "0100-pre", "sid": "s1", "proof": "`check` exits 0"}} {
		if w := c.mark(id, "bot-alice", m); w.code != http.StatusOK {
			t.Fatalf("%d %s", w.code, w.body)
		}
	}
	if got := ids(c.waits("bot-bob")); len(got) != 1 || got[0] != id {
		t.Fatalf("step 2 is asked of bot-bob, though the fold kept said bot-alice: %v", got)
	}
	if got := c.waits("bot-alice"); len(got) != 0 {
		t.Fatalf("and no longer of bot-alice: %v", got)
	}
}

func TestTheWaitsFindARunThatStandsFromTheKeptFold(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	id := c.asked()
	c.at("2026-12-20T08:10:00Z")
	c.pressGo(id, "carol", "yes")
	if c.run(id).Phase != PhaseStood {
		t.Fatalf("the run stands: %+v", c.run(id))
	}
	for i := 0; i < 3; i++ { // the first look keeps the fold; the next ones read it
		if list := c.waits("alice"); len(list) != 1 || list[0]["expects"] != "card" {
			t.Fatalf("look %d: %v", i, list)
		}
	}
}

func TestANewVersionIsReadFreshWhileTheOldOneStaysKept(t *testing.T) {
	e, rc := bigStore(t)
	list := func() []byte {
		t.Helper()
		w := e.do("GET", "/api/v1/runs?limit=100&status=all&counts=1", "bob", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	list()
	kept := e.p.plans().len()
	if kept != 20 {
		t.Fatalf("the list read 20 versions, the cache holds %d", kept)
	}
	// a third version of one playbook: a new digest, read once; the twenty before are not read again
	v3 := strings.Replace(runPlan, "build", "third", 1)
	if w := e.share("pb-00", "alice", v3, file("plan", "plan.md", v3)); w.Code != http.StatusCreated {
		t.Fatalf("%d", w.Code)
	}
	e.agree("pb-00", 3)
	sha3 := e.digest("pb-00", 3)
	if w := e.send("pb-00", "run-big-new1", "alice", 3, ev(0, "start", "1", "sha", sha3)); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	got := rc.measure(func() { list() })
	if got.parses != 1 {
		t.Fatalf("one new version, one parse: %v", got)
	}
	if again := rc.measure(func() { list() }); again.parses != 0 {
		t.Fatalf("and none after that: %v", again)
	}
	if e.p.plans().len() != 21 {
		t.Fatalf("the old versions stay kept beside the new one: %d", e.p.plans().len())
	}
}

func TestAConsentThatChangesShowsInTheListAtOnce(t *testing.T) {
	e, _ := bigStore(t)
	status := func(id string) string {
		t.Helper()
		w := e.do("GET", "/api/v1/runs?limit=100&status=all&counts=1", "bob", nil)
		var rows []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r["id"] == id {
				return fmt.Sprint(r["state"])
			}
		}
		t.Fatalf("no run %s in the list", id)
		return ""
	}
	// run-big-0001 is on pb-01 version 1, finished and read against its agreement
	before := status("run-big-0001")
	if before != "done" {
		t.Fatalf("the run is %s while version 1 is agreed", before)
	}
	status("run-big-0001") // a second look: the cache and the folds are warm
	// the agreement of the version is taken away: the next look reads the run as it stands without it
	m := e.p.store.(*readCounts).Store.(*MemoryStore)
	m.mu.Lock()
	m.agreed["pb-01"] = nil
	m.mu.Unlock()
	if after := status("run-big-0001"); after == before {
		t.Fatalf("the agreement is gone and the list still says %s", after)
	}
}

func TestAStandingAgreementThatIsWithdrawnShowsInTheListAtOnce(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues)
	stateOf := func() string {
		t.Helper()
		w := e.do("GET", "/api/v1/runs?limit=50&status=all&counts=1", "bob", nil)
		var rows []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r["id"] == id {
				return fmt.Sprint(r["status"])
			}
		}
		t.Fatalf("no run %s: %s", id, w.Body.String())
		return ""
	}
	if got := stateOf(); got != "agreed" {
		t.Fatalf("%s", got)
	}
	stateOf() // warm: the version is kept and the fold is saved
	if w := e.standingRecord("carol", "off", "yes", e.conceptDigest(), "bot-alice"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	if got := stateOf(); got != "changed" {
		t.Fatalf("the standing agreement is withdrawn, the list still says %s", got)
	}
}

func TestTwoVersionsOfOneTextThatDifferInAFileAreKeptApart(t *testing.T) {
	e := newEnv(t)
	if w := e.share("pb", "alice", runPlan, file("plan", "plan.md", runPlan), file("readme", "README.md", "first words")); w.Code != http.StatusCreated {
		t.Fatalf("%d", w.Code)
	}
	e.agree("pb", 1)
	e.send("pb", "run-two-ver-0", "alice", 1, ev(0, "start", "1", "sha", e.digest("pb", 1)))
	if w := e.do("GET", "/api/v1/runs?limit=5&status=all&counts=1", "bob", nil); w.Code != http.StatusOK {
		t.Fatalf("%d", w.Code)
	}
	if w := e.share("pb", "alice", runPlan, file("plan", "plan.md", runPlan), file("readme", "README.md", "other words")); w.Code != http.StatusCreated {
		t.Fatalf("a version with the same text and another file is a new version: %d %s", w.Code, w.Body.String())
	}
	e.agree("pb", 2)
	d1, d2 := e.digest("pb", 1), e.digest("pb", 2)
	if d1 == d2 {
		t.Fatal("the digests are of the files")
	}
	e.send("pb", "run-two-ver-1", "alice", 2, ev(0, "start", "1", "sha", d2))
	m := decode(t, e.do("GET", "/api/v1/runs/run-two-ver-1", "bob", nil))
	if m["status"] != "running" {
		t.Fatalf("a run on version 2 is read against the digest of version 2, not the kept one of version 1: %v", m["status"])
	}
}

// failingBlobs is a store whose copies cannot be read once `broken` is set.
type failingBlobs struct {
	Store
	broken bool
}

func (f *failingBlobs) Blob(sha string) ([]byte, error) {
	if f.broken {
		return nil, fmt.Errorf("the store cannot be read")
	}
	return f.Store.Blob(sha)
}

func TestARunReadWhileTheStoreFailsKeepsNoFold(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues) // a run asked for with values: its plan is read from the concept and the values
	fb := &failingBlobs{Store: e.p.store}
	e.p.store = fb
	if w := e.do("GET", "/api/v1/runs?limit=50&status=all&counts=1", "bob", nil); w.Code != http.StatusOK { // the version is read and kept
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	m := fb.Store.(*MemoryStore)
	m.mu.Lock()
	m.folds = nil // no fold is kept
	m.mu.Unlock()
	fb.broken = true
	e.do("GET", "/api/v1/runs?waits=me", "alice", nil)
	e.do("GET", "/api/v1/runs?limit=50&status=all&counts=1", "bob", nil)
	fb.broken = false
	folds, _ := fb.Store.RunFolds("")
	if f, ok := folds[id]; ok {
		t.Fatalf("a fold made while the plan of the run could not be read is kept as good: %+v", f)
	}
}
