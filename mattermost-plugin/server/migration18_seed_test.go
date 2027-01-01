package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// consent-unify, group 1.3: a database with standing agreements, grants, open cards and runs under them, and the answers of the API
// over it. `seedLatest` seeds it through the plugin's own routes and store on the latest schema, and `consentAnswers` reads it back
// through the routes. `migrateTo` applies the migrations up to a version only, for the migration test below.
// The consent test pins today's answers in testdata/consent-answers.json — on the memory store always, and on PostgreSQL under
// AIPB_TEST_PG, where the answers must be the same bytes. AIPB_WRITE_ORACLE=1 writes the file (from the memory store).

const consentAnswersFile = "testdata/consent-answers.json"

// migrateTo applies the migrations up to `version` and no further, as Migrate applies all of them.
func migrateTo(db *sql.DB, version int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('aipb_migration'))"); err != nil {
		return err
	}
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS aipb_migration (version INTEGER PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		return err
	}
	for _, m := range Migrations {
		if m.Version > version {
			continue
		}
		var one int
		switch err := tx.QueryRow("SELECT 1 FROM aipb_migration WHERE version = $1", m.Version).Scan(&one); err {
		case nil:
			continue
		case sql.ErrNoRows:
		default:
			return err
		}
		if _, err := tx.Exec(m.SQL); err != nil {
			return fmt.Errorf("migration %d: %w", m.Version, err)
		}
		if _, err := tx.Exec("INSERT INTO aipb_migration (version, applied_at) VALUES ($1, $2)", m.Version, time.Now().Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// newConsentEnv is a plugin over `store` (nil — the memory store) in the fixture of the clock tests: the same accounts, the same fake
// chat server and edge, a clock of its own.
func newConsentEnv(t *testing.T, store Store) *clkEnv {
	t.Helper()
	p := newPlugin("postgres")
	if store != nil {
		p.openStore = func() (Store, error) { return store, nil }
	}
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	srv := p.API.(fakeAPI).srv
	srv.users = map[string]string{"edge": "edge-bot", "alice": "alice", "carol": "carol", "bot-alice": "alice-builder", "bot-alice2": "alice-ops", "bot-bob": "bob-builder", "mallory": "mallory", "pbot": "ai-playbooks"}
	srv.settings["EdgeAccount"] = "edge-bot"
	srv.settings["RunChannel"] = "ops/runs"
	srv.settings["Confirmers"] = "alice,carol"
	srv.posts[starterThread] = &model.Post{Id: starterThread, UserId: "alice", ChannelId: starterChannel, Message: "the window thread"}
	srv.members[starterChannel] = map[string]bool{"pbot": true}
	a := &agreeEnv{env: &env{t, p}, srv: srv, name: "roll", bodies: map[string]string{}}
	e := &trigEnv{agreeEnv: a, cards: &fakeCards{a: a, orders: map[string]CardOrder{}}}
	p.cards = e.cards
	c := &clkEnv{trigEnv: e, now: at(t, "2026-12-20T10:00:00Z")}
	p.clock = func() time.Time { return c.now }
	return c
}

// consentConcept is a concept of an autorun playbook that begins its runs without a go card, with a term when `term` is not empty.
func consentConcept(term string) string {
	block := "  limit:  9 per 1d\n"
	if term != "" {
		block += "  term:    " + term + "\n"
	}
	block += "  go:     none\n"
	return strings.Replace(fmt.Sprintf(rollConcept, "tags: incident", ""), "  limit:  3 per 1d\n", block, 1)
}

// consentWorld is what the seed made: the digests of the concepts.
type consentWorld struct {
	c       *clkEnv
	digests map[string]string
}

// seedLatest migrates a database to the latest schema and puts the standing agreements, the grants, the open cards and the runs
// under them in it, and returns the plugin over it. The caller passes the database from openPG.
func seedLatest(t *testing.T, db *sql.DB) *consentWorld {
	t.Helper()
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	return seedConsent(t, NewSQLStore(db))
}

// seedConsent seeds a store (an empty one at version 17, or the memory store).
//
// Standing agreements: #1 of `roll` with no term; #2 of `term-pb` with a term of two hours; #3 of `gone-pb`, withdrawn after its run began.
// Grants: #1 by tag for a week; #2 by folder for an hour; #3 by names, withdrawn. Open cards: a consent and a withdraw card of both kinds.
// Runs: one under each right that a run can be under, five in all. At the end the clock stands two hours and a bit later: the term of
// #2 and the grant #2 are over, the week of the grant #1 is not.
func seedConsent(t *testing.T, store Store) *consentWorld {
	t.Helper()
	c := newConsentEnv(t, store)
	store = c.p.store
	e := c.trigEnv
	w := &consentWorld{c: c, digests: map[string]string{}}
	values := "HOST=host-a\nTAG=v1\n"
	for _, pb := range []struct{ name, term string }{{"roll", ""}, {"term-pb", "2h"}, {"gone-pb", ""}, {"fresh-pb", ""}, {"grant-pb", ""}, {"grant-pb2", ""}, {"names-pb", ""}} {
		w.digests[pb.name] = e.shareGrantRaw(pb.name, consentConcept(pb.term), values)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	now := c.now.Unix()
	for i, pb := range []string{"roll", "term-pb", "gone-pb"} {
		st := &Standing{Playbook: pb, Digest: w.digests[pb], GivenBy: "alice", GivenAt: now, Record: fmt.Sprintf("rec-s%d", i+1), Card: fmt.Sprintf("card-s%d", i+1)}
		if pb == "term-pb" {
			st.TermSecs = 7200
		}
		if err := store.AddStanding(st); err != nil {
			t.Fatal(err)
		}
	}
	item := func(pb string) GrantItem {
		return GrantItem{Playbook: pb, Digest: w.digests[pb], Title: "roll a release"}
	}
	for i, g := range []Grant{
		{Role: "alice-builder", Kind: "tag", Value: "incident", TermSecs: 7 * 86400, Items: []GrantItem{item("grant-pb")}},
		{Role: "alice-builder", Kind: "folder", Value: "playbooks/*", TermSecs: 3600, Items: []GrantItem{item("grant-pb2")}},
		{Role: "alice-ops", Kind: "names", Value: "names-pb", TermSecs: 3600, Items: []GrantItem{item("names-pb")}},
	} {
		g.GivenBy, g.GivenAt, g.Record, g.Card = "carol", now, fmt.Sprintf("rec-g%d", i+1), fmt.Sprintf("card-g%d", i+1)
		if err := store.AddGrant(&g); err != nil {
			t.Fatal(err)
		}
	}
	// a run under each right, asked for the way a role's bot asks
	for _, pb := range []string{"roll", "term-pb", "gone-pb", "grant-pb", "grant-pb2"} {
		e.name = pb
		if rec := e.request("bot-alice", okValues); rec.Code != 201 {
			t.Fatalf("request %s: %d %s", pb, rec.Code, rec.Body.String())
		}
		c.advance(time.Second)
	}
	_, err := store.WithdrawStandings("gone-pb", "", c.now.Unix(), "withdrawn on the card of carol")
	must(err)
	_, err = store.WithdrawGrant(3, c.now.Unix(), "withdrawn on the card of carol")
	must(err)
	c.advance(2*time.Hour + 5*time.Minute)
	now = c.now.Unix()
	// the cards in flight, drawn at the end so that they are open when the answers are read: a consent card for the standing agreement of fresh-pb, the withdraw card of #1; a consent card for a grant by
	// names, the withdraw card of the grant #1
	must(store.AddStandingCard(StandingCard{Card: "stand-on-1", Playbook: "fresh-pb", Digest: w.digests["fresh-pb"], State: "on", Thread: starterThread, Channel: starterChannel, At: now - 30}))
	must(store.AddStandingCard(StandingCard{Card: "stand-off-1", Playbook: "roll", Digest: w.digests["roll"], State: "off", Thread: starterThread, Channel: starterChannel, At: now - 20}))
	must(store.SetStandingWithdrawCard(1, "stand-off-1"))
	must(store.AddGrantCard(GrantCard{Card: "grant-on-1", Role: "alice-builder", Kind: "names", Value: "fresh-pb", State: "on", SetDigest: "set-1", TermSecs: 3600, Term: "1h", Thread: starterThread, Channel: starterChannel, At: now - 10}))
	must(store.AddGrantCard(GrantCard{Card: "grant-off-1", GrantID: 1, Role: "alice-builder", Kind: "tag", Value: "incident", State: "off", TermSecs: 7 * 86400, Thread: starterThread, Channel: starterChannel, At: now - 5}))
	must(store.SetGrantWithdrawCard(1, "grant-off-1"))
	return w
}

// consentLabels names the runs r1, r2, ... by the moment they were asked for and the playbook: the same names whichever plugin reads the
// store, whatever the ids were.
func consentLabels(store Store) map[string]string {
	all, _ := store.Runs("", 0)
	sort.Slice(all, func(i, j int) bool {
		if all[i].StartedAt != all[j].StartedAt {
			return all[i].StartedAt < all[j].StartedAt
		}
		return all[i].Playbook < all[j].Playbook
	})
	out := map[string]string{}
	for i, r := range all {
		out[r.ID] = fmt.Sprintf("r%d", i+1)
	}
	return out
}

// consentAnswers reads the answers of the API over a seeded store, as the route answers them.
func consentAnswers(t *testing.T, c *clkEnv) map[string]any {
	t.Helper()
	labels := consentLabels(c.p.store)
	norm := func(raw []byte) any {
		s := oracleRunRe.ReplaceAllStringFunc(string(raw), func(id string) string {
			if l, ok := labels[id]; ok {
				return l
			}
			return "run-?"
		})
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatalf("%v: %s", err, s)
		}
		return v
	}
	get := func(path, user string) any {
		w := c.do("GET", path, user, nil)
		return map[string]any{"code": w.Code, "body": norm(w.Body.Bytes())}
	}
	out := map[string]any{}
	for _, pb := range []string{"roll", "term-pb", "gone-pb", "fresh-pb", "grant-pb", "grant-pb2", "names-pb", "nothing-here"} {
		out["GET playbooks/"+pb+"/standing"] = get("/api/v1/playbooks/"+pb+"/standing", "carol")
	}
	for _, id := range []string{"1", "2", "3", "4", "x"} {
		out["GET permissions/"+id] = get("/api/v1/permissions/"+id, "carol")
		out["GET grants/"+id] = get("/api/v1/grants/"+id, "carol")
	}
	out["GET grants"] = get("/api/v1/grants", "carol")
	out["GET grants?role=alice-builder"] = get("/api/v1/grants?role=alice-builder", "carol")
	out["GET grants?role=alice-ops"] = get("/api/v1/grants?role=alice-ops", "carol")
	for _, user := range []string{"alice", "carol", "mallory", "bot-alice"} {
		out["GET runs?waits=me as "+user] = get("/api/v1/runs?waits=me", user)
	}
	var ids []string
	for id := range labels {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return labels[ids[i]] < labels[ids[j]] })
	for _, id := range ids {
		for _, role := range []string{"alice-builder", "alice-ops"} {
			q := url.Values{}
			q.Set("role", role)
			q.Set("command", "aipb playbook start "+id+" 0100-roll")
			q.Set("run", id)
			out["GET mandate "+labels[id]+" for "+role] = get("/api/v1/mandate?"+q.Encode(), "bot-alice")
		}
		out["GET runs/"+labels[id]] = get("/api/v1/runs/"+id, "carol")
	}
	return out
}

func consentBytes(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// checkConsentAnswers compares the answers with the file and names every question whose answer differs.
func checkConsentAnswers(t *testing.T, got map[string]any) {
	t.Helper()
	var round map[string]any
	if err := json.Unmarshal(consentBytes(t, got), &round); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(consentAnswersFile)
	if err != nil {
		t.Fatalf("%v (AIPB_WRITE_ORACLE=1 writes it from the memory store)", err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var names []string
	for n := range round {
		seen[n] = true
		names = append(names, n)
	}
	for n := range want {
		if !seen[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if !reflect.DeepEqual(round[n], want[n]) {
			t.Errorf("%s: the answer differs%s", n, firstDifference(want[n], round[n], ""))
		}
	}
}

func TestConsentAnswersOfTheMemoryStore(t *testing.T) {
	got := consentAnswers(t, seedConsent(t, nil).c)
	if len(got) < 40 {
		t.Fatalf("only %d answers", len(got))
	}
	if os.Getenv("AIPB_WRITE_ORACLE") != "" {
		if err := os.WriteFile(consentAnswersFile, consentBytes(t, got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s: %d answers", consentAnswersFile, len(got))
		return
	}
	checkConsentAnswers(t, got)
}

// TestMigration18KeepsOldRunEvents: a database at version 17 with a run line migrates to 18; the old line reads with attempt and
// round 0, and a new variant line round-trips its attempt and round.
func TestSQLStoreMigration18KeepsOldRunEvents(t *testing.T) {
	db := openPG(t)
	if err := migrateTo(db, 17); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO aipb_run (id, playbook, version, started_at, started_by, last_at) VALUES ('run-v17', 'roll', 1, 1, 'u1', 1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO aipb_run_event (run, seq, ts, t, ev, step, actor, sid, sha, sfp, via, performer, value, proof, why, what, how, sent_by, origin, client_at, late, record)
		VALUES ('run-v17', 0, 1, 't', 'start', '0100-install', 'u1', 's1', 'd', 'f', 'api', '', 'fresh', '', '', '', '', 'u1', 'aipb', 0, false, '')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	evs, err := s.RunEvents("run-v17")
	if err != nil || len(evs) != 1 || evs[0].Attempt != 0 || evs[0].Round != 0 {
		t.Fatalf("old event after migration 18: %+v %v", evs, err)
	}
	if _, err := s.AddRunEvents("roll", "run-v17", 1, "u1", 2, []RunEvent{{Seq: 1, TS: 2, T: "t", Ev: "done", Step: "0100-install",
		By: "u1", SID: "s2", SHA: "d", SFP: "f", Value: "fresh", Attempt: 2, Round: 3, Proof: "ok", Origin: OriginPlugin}}); err != nil {
		t.Fatal(err)
	}
	evs, err = s.RunEvents("run-v17")
	if err != nil || len(evs) != 2 || evs[1].Attempt != 2 || evs[1].Round != 3 {
		t.Fatalf("variant event after migration 18: %+v %v", evs, err)
	}
}

// TestConsentAnswersOnSQLStore seeds a real database at the latest schema and expects the very answers of the memory store. The
// name holds `SQLStore`, which pgtest.sh selects.
func TestConsentAnswersOnSQLStore(t *testing.T) {
	db := openPG(t)
	w := seedLatest(t, db)
	var top int
	if err := db.QueryRow("SELECT MAX(version) FROM aipb_migration").Scan(&top); err != nil || top != Migrations[len(Migrations)-1].Version {
		t.Fatalf("the seeded database is at version %d (%v), not the latest", top, err)
	}
	for _, q := range []struct {
		table string
		want  int
	}{{"aipb_standing", 3}, {"aipb_grant", 3}, {"aipb_grant_item", 3}, {"aipb_standing_card", 2}, {"aipb_grant_card", 2}, {"aipb_run", 5}} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + q.table).Scan(&n); err != nil || n != q.want {
			t.Fatalf("%s holds %d rows (%v), want %d", q.table, n, err, q.want)
		}
	}
	checkConsentAnswers(t, consentAnswers(t, w.c))
}
