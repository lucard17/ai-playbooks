package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// The SQL store against a real PostgreSQL: set AIPB_TEST_PG to a connection string (mattermost-plugin/pgtest.sh does).
func openPG(t *testing.T) *sql.DB {
	dsn := os.Getenv("AIPB_TEST_PG")
	if dsn == "" {
		t.Skip("AIPB_TEST_PG is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, tb := range []string{"aipb_import", "aipb_source_state", "aipb_clock", "aipb_tick", "aipb_run_event", "aipb_run", "aipb_agreement", "aipb_standing_card", "aipb_standing", "aipb_grant_card", "aipb_grant_item", "aipb_grant", "aipb_act", "aipb_order", "aipb_reagree", "aipb_version_file", "aipb_version", "aipb_playbook", "aipb_blob", "aipb_migration"} {
		if _, err := db.Exec("DROP TABLE IF EXISTS " + tb + " CASCADE"); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestSQLStoreOnPostgres(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil { // idempotent
		t.Fatal(err)
	}
	var applied int
	_ = db.QueryRow("SELECT COUNT(*) FROM aipb_migration").Scan(&applied)
	if applied != len(Migrations) {
		t.Fatalf("applied %d", applied)
	}
	var s Store = NewSQLStore(db)
	_ = s.PutBlob(hexsha([]byte("one")), []byte("one"))
	_ = s.PutBlob(hexsha([]byte("one")), []byte("one"))
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM aipb_blob").Scan(&n)
	if n != 1 {
		t.Fatalf("a content stored %d times", n)
	}
	if b, err := s.Blob(hexsha([]byte("one"))); err != nil || string(b) != "one" {
		t.Fatalf("blob %q %v", b, err)
	}
	if n, err := s.BlobSize(hexsha([]byte("one"))); err != nil || n != 3 {
		t.Fatalf("blob size %d %v", n, err)
	}
	if _, err := s.BlobSize("nocopy"); err != ErrNotFound {
		t.Fatalf("size of a missing copy: %v", err)
	}
	f := FileRef{Key: "concept", Path: "c.md", SHA256: hexsha([]byte("one"))}
	v := Version{Playbook: "pb", Text: "t", TextSHA: "x", Structure: "{}", SharedBy: "u", SharedAt: 5, Files: []FileRef{f}}
	n1, c1, err := s.AddVersion(v, anyone)
	n2, c2, _ := s.AddVersion(v, anyone)
	v.Text = "t2"
	n3, c3, _ := s.AddVersion(v, anyone)
	if err != nil || n1 != 1 || !c1 || n2 != 1 || c2 || n3 != 2 || !c3 {
		t.Fatalf("%d %v %d %v %d %v %v", n1, c1, n2, c2, n3, c3, err)
	}
	got, err := s.Version("pb", 1)
	if err != nil || got.Text != "t" || len(got.Files) != 1 || got.Files[0] != f || got.SharedAt != 5 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.Version("pb", 9); err != ErrNotFound {
		t.Fatalf("%v", err)
	}
	if vs, _ := s.Versions("pb"); len(vs) != 2 {
		t.Fatalf("%d versions", len(vs))
	}
	if names, _ := s.Playbooks(); len(names) != 1 {
		t.Fatalf("%v", names)
	}
}

func TestSQLStoreConcurrentSameShare(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	var wg sync.WaitGroup
	created := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, c, err := s.AddVersion(Version{Playbook: "race", Text: "same"}, anyone)
			if err != nil {
				t.Error(err)
			}
			created <- c
		}()
	}
	wg.Wait()
	close(created)
	count := 0
	for c := range created {
		if c {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%d versions created for one content, want 1", count)
	}
}

func TestSQLStoreOneOwnerWhenTwoPublishAtOnce(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	var wg sync.WaitGroup
	won := make(chan string, 8)
	for _, who := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		wg.Add(1)
		go func(who string) {
			defer wg.Done()
			_, created, err := s.AddVersion(Version{Playbook: "race", Text: "t " + who, SharedBy: who}, func(owner string) bool { return owner == who })
			if err == nil && created {
				won <- who
			} else if err != nil && err != ErrForbidden {
				t.Error(err)
			}
		}(who)
	}
	wg.Wait()
	close(won)
	var winners []string
	for w := range won {
		winners = append(winners, w)
	}
	owner, _ := s.Owner("race")
	if len(winners) != 1 || winners[0] != owner {
		t.Fatalf("winners %v, owner %q", winners, owner)
	}
}

func TestSQLStoreFailedFirstVersionLeavesTheNameFree(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	// a file whose copy was never stored breaks the version row's reference: the whole step fails
	bad := Version{Playbook: "free", Text: "t", SharedBy: "alice", Files: []FileRef{{Key: "k", Path: "p", SHA256: "nocopy"}}}
	if _, _, err := s.AddVersion(bad, anyone); err == nil {
		t.Fatal("the version without its copy was stored")
	}
	if _, err := s.Owner("free"); err != ErrNotFound {
		t.Fatalf("the failed first version claimed the name: %v", err)
	}
	if _, _, err := s.AddVersion(Version{Playbook: "free", Text: "t", SharedBy: "bob"}, anyone); err != nil {
		t.Fatal(err)
	}
	if o, _ := s.Owner("free"); o != "bob" {
		t.Fatalf("owner %q", o)
	}
	if _, _, err := s.AddVersion(Version{Playbook: "free", Text: "t2", SharedBy: "alice"}, func(o string) bool { return o == "alice" }); err != ErrForbidden {
		t.Fatalf("%v", err)
	}
}

func TestSQLStoreAgreements(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	_ = s.PutBlob(hexsha([]byte("c")), []byte("c"))
	f := FileRef{Key: "concept", Path: "c.md", SHA256: hexsha([]byte("c"))}
	for _, pb := range []string{"one", "two"} {
		if _, _, err := s.AddVersion(Version{Playbook: pb, Text: "t", SharedBy: "u", SharedAt: 1, Files: []FileRef{f}}, anyone); err != nil {
			t.Fatal(err)
		}
	}
	ag := func(pb string, n int, rec string) Agreement {
		return Agreement{Playbook: pb, Version: n, Digest: "d", Entries: []FileRef{f}, TextSHA: "x", AgreedBy: "alice", AgreedByName: "alice", AgreedAt: 7, Via: "edge-card", Record: rec, Card: "card", Requester: "bot"}
	}
	if err := s.AddAgreement(ag("one", 2, "r0")); err != ErrStale {
		t.Fatalf("a version that is not the latest: %v", err)
	}
	if err := s.AddAgreement(ag("one", 1, "r1")); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAgreement(ag("one", 1, "r2")); err != ErrAlreadyAgreed {
		t.Fatalf("the version twice: %v", err)
	}
	if err := s.AddAgreement(ag("two", 1, "r1")); err != ErrRecordUsed {
		t.Fatalf("a record twice, for another playbook: %v", err)
	}
	got, err := s.Agreements("one")
	if err != nil || len(got) != 1 || got[0].Record != "r1" || len(got[0].Entries) != 1 || got[0].Entries[0] != f || got[0].EndedAt != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	// a changed share ends it
	if _, _, err := s.AddVersion(Version{Playbook: "one", Text: "t2", SharedBy: "u", SharedAt: 9, Files: []FileRef{f}}, anyone); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Agreements("one")
	if got[0].EndedAt != 9 || !strings.Contains(got[0].EndedWhy, "version 2") {
		t.Fatalf("not ended: %+v", got[0])
	}
}

func TestSQLStoreOneRecordOneAgreementWhenTwoPlaybooksUseItAtOnce(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	names := []string{"p1", "p2", "p3", "p4", "p5", "p6"}
	for _, pb := range names {
		if _, _, err := s.AddVersion(Version{Playbook: pb, Text: "t", SharedBy: "u"}, anyone); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	ok := make(chan string, len(names))
	for _, pb := range names {
		wg.Add(1)
		go func(pb string) {
			defer wg.Done()
			err := s.AddAgreement(Agreement{Playbook: pb, Version: 1, Digest: "d", Record: "same-record", Entries: []FileRef{}})
			if err == nil {
				ok <- pb
			} else if err != ErrRecordUsed {
				t.Error(err)
			}
		}(pb)
	}
	wg.Wait()
	close(ok)
	if len(ok) != 1 {
		t.Fatalf("%d agreements on one record", len(ok))
	}
}

func TestSQLStoreRuns(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	runStoreContract(t, NewSQLStore(db))
}

// Two writers that send the same batch at the same moment end with the events stored once; two that send different content for
// one seq end with one of them refused.
func TestSQLStoreRunsTwoWriters(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := evs(0, 3)
			if i%2 == 1 {
				e[1].What = "other"
			}
			_, errs[i] = s.AddRunEvents("pb", "run-race01", 1, "u1", 10, e)
		}(i)
	}
	wg.Wait()
	ok, conflicts := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrRunConflict):
			conflicts++
		default:
			t.Fatalf("%v", err)
		}
	}
	got, _ := s.RunEvents("run-race01")
	if len(got) != 3 || ok+conflicts != 6 || ok == 0 || conflicts == 0 {
		t.Fatalf("%d events, %d ok, %d conflicts", len(got), ok, conflicts)
	}
	// the winner's content is whole: all three events are of one writer
	if (got[1].What == "other") != (errs[1] == nil) && (got[1].What == "other") != (errs[3] == nil) {
		t.Fatalf("a mixed run: %+v", got)
	}
}

// Twenty runs begin at once when the playbook holds all but one of the runs it may: exactly one is made, the rest are refused.
func TestSQLStoreTheLastPlaceOfAPlaybookGoesToOneOfManyNewRuns(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	for i := 0; i < maxRunsOf-1; i++ {
		if _, err := s.AddRunEvents("capped", "run-cap-"+strconv.Itoa(1000+i), 1, "u1", 1, evs(0, 1)); err != nil {
			t.Fatal(err)
		}
	}
	afterRunCount = func() { time.Sleep(200 * time.Millisecond) } // every writer has counted before one of them makes its run
	t.Cleanup(func() { afterRunCount = nil })
	const writers = 20
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = s.AddRunEvents("capped", "run-new-"+strconv.Itoa(100+i), 1, "u1", 2, evs(0, 1))
		}(i)
	}
	wg.Wait()
	ok, refused := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrTooManyRuns):
			refused++
		default:
			t.Fatalf("%v", err)
		}
	}
	runs, _ := s.Runs("capped", 0)
	if ok != 1 || refused != writers-1 || len(runs) != maxRunsOf {
		t.Fatalf("%d made, %d refused, %d runs held", ok, refused, len(runs))
	}
}

// A full run says how many events it holds, and a batch that begins inside it is judged against what it overlaps.
func TestSQLStoreAFullRunSaysHowManyEventsItHolds(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	for i := 0; i < maxRunEvents; i += 500 {
		if _, err := s.AddRunEvents("pb", "run-full-01", 1, "u1", 1, evs(i, 500)); err != nil {
			t.Fatal(err)
		}
	}
	if next, err := s.AddRunEvents("pb", "run-full-01", 1, "u1", 1, evs(maxRunEvents-2, 4)); !errors.Is(err, ErrRunFull) || next != maxRunEvents {
		t.Fatalf("%d %v", next, err)
	}
}

func TestSQLStorePluginRuns(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	pluginRunContract(t, NewSQLStore(db))
}

// A run and a line that were stored before migration 6 read `mirror` and `aipb` after it: the tool's journal decided them.
func TestSQLStoreEveryOlderRunReadsMirror(t *testing.T) {
	db := openPG(t)
	for _, m := range Migrations[:5] {
		if _, err := db.Exec(m.SQL); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS aipb_migration (version INTEGER PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, m := range Migrations[:5] {
		if _, err := db.Exec("INSERT INTO aipb_migration (version, applied_at) VALUES ($1, 1)", m.Version); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO aipb_run (id, playbook, version, started_at, started_by, last_at) VALUES ('run-old-1', 'pb', 1, 5, 'u1', 5)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO aipb_run_event (run, seq, ts, t, ev, step, actor, sid, sha, sfp, via, performer, value, proof, why, what, how, sent_by)
		VALUES ('run-old-1', 0, 5, 't', 'start', '1', 'a', '', '', '', '', '', '', '', '', '', '', 'u1')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	r, err := s.Run("run-old-1")
	if err != nil || r.Authority != AuthorityMirror || r.Phase != "" {
		t.Fatalf("%+v %v", r, err)
	}
	evs, _ := s.RunEvents("run-old-1")
	if len(evs) != 1 || evs[0].Origin != OriginMirror || evs[0].Late || evs[0].ClientAt != 0 || evs[0].Record != "" {
		t.Fatalf("%+v", evs)
	}
}

// A mark and the mirror's batch at the same moment: one writer per run, so a run that flips never takes a mirror line after it.
func TestSQLStoreAMarkAndAMirrorBatchDoNotInterleave(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	if _, err := s.AddRunEvents("pb", "run-race-1", 1, "u1", 1, evs(0, 1)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := s.AppendMark("run-race-1", 2, func(Run, []RunEvent, []Agreement) (MarkDecision, error) {
				return MarkDecision{Event: RunEvent{T: "t", TS: 5, Ev: "adopt", Origin: OriginPlugin}, Adopt: true}, nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.AddRunEvents("pb", "run-race-1", 1, "u1", 3, evs(1, 1)); err != nil && !errors.Is(err, ErrRunPlugin) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	all, _ := s.RunEvents("run-race-1")
	mirrored := 0
	for _, e := range all {
		if e.Origin == OriginMirror {
			mirrored++
		}
	}
	// the mirror's line 1 is stored at most once, and no mirrored line follows an adopt line
	seenAdopt := false
	for _, e := range all {
		if e.Ev == "adopt" {
			seenAdopt = true
		} else if seenAdopt && e.Origin == OriginMirror {
			t.Fatalf("a mirrored line after the flip: %+v", all)
		}
	}
	if mirrored > 2 {
		t.Fatalf("%d mirrored lines: %+v", mirrored, all)
	}
}

// Slice 5: the commits of a source, on a real PostgreSQL.
func TestSQLStoreImportKeepsTheContractOfTheMemoryStore(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	importContract(t, NewSQLStore(db))
}

func TestSQLStoreLatestVersions(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	latestContract(t, NewSQLStore(db))
}

func TestSQLStoreOpenAgreeCards(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	openAgreeContract(t, NewSQLStore(db))
}

func TestSQLStoreArchive(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	archiveContract(t, NewSQLStore(db))
	// the journal of acts keeps a real time and the person for the act that brought the playbook back too
	var at int64
	var actor string
	if err := db.QueryRow("SELECT at, actor FROM aipb_act WHERE record = 'rec-3'").Scan(&at, &actor); err != nil || at != 12000 || actor != "carol" {
		t.Fatalf("the act that brought it back: %d %q %v", at, actor, err)
	}
}

func TestSQLStoreImportOfOneCommitAtTheSameMomentWritesOnce(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	var wg sync.WaitGroup
	var mu sync.Mutex
	fresh := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.ImportCommit(oneItemCommit(sh(1), "roll"))
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if !res.Dup {
				fresh++
			}
		}()
	}
	wg.Wait()
	if vs, _ := s.Versions("backend"); fresh != 1 || len(vs) != 1 {
		t.Fatalf("%d imports went through, %d versions", fresh, len(vs))
	}
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM aipb_import").Scan(&n)
	if n != 1 {
		t.Fatalf("%d rows for one commit", n)
	}
}

// A failure in the middle of a commit leaves nothing of it: not a version, not the commit's row, not the state.
func TestSQLStoreImportIsAllOrNothing(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	c := oneItemCommit(sh(1), "roll")
	second := c.Items[0]
	second.Version.Playbook = "second"
	second.Version.Files = []FileRef{{Key: planKey, Path: "plan.md", SHA256: "no-such-copy"}} // its file reference breaks the foreign key
	c.Items = append(c.Items, second)
	c.Present = []string{"backend", "second"}
	if _, err := s.ImportCommit(c); err == nil {
		t.Fatal("a version of a copy that is not stored cannot be written")
	}
	if names, _ := s.Playbooks(); len(names) != 0 {
		t.Fatalf("nothing of the commit: %v", names)
	}
	if metas, _ := s.PlaybookMetas(); len(metas) != 0 {
		t.Fatalf("not even the claim of a name: %v", metas)
	}
	if done, _ := s.CommitImported(sh(1)); done {
		t.Fatal("the commit is not recorded as imported")
	}
	if st, _ := s.SourceState(); st.LastSHA != "" {
		t.Fatalf("%+v", st)
	}
}

// Rows of an older version of the plugin read as a share: no source, no category, not gone.
func TestSQLStoreImportOlderRowsReadAsShared(t *testing.T) {
	db := openPG(t)
	for _, m := range Migrations[:8] {
		if _, err := db.Exec(m.SQL); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("CREATE TABLE aipb_migration (version INTEGER PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, m := range Migrations[:8] {
		_, _ = db.Exec("INSERT INTO aipb_migration VALUES ($1, 1)", m.Version)
	}
	if _, err := db.Exec("INSERT INTO aipb_playbook (name, created_by, created_at) VALUES ('old', 'u', 1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO aipb_version (playbook, n, text, text_sha, shared_by, shared_at) VALUES ('old', 1, 't', 'x', 'u', 1)"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	m, err := s.PlaybookMeta("old")
	if err != nil || m.Source != "" || m.Category != "" || m.GoneAt != 0 {
		t.Fatalf("%+v %v", m, err)
	}
	if v, _ := s.Version("old", 1); v.SourceSHA != "" || v.SourcePath != "" || v.SourceCard != "" {
		t.Fatalf("%+v", v)
	}
	if st, err := s.SourceState(); err != nil || st.Status != "" {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestSQLStoreImportWritesNothingWhenTheBaselineIsNotTheOneDecidedOn(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	moveContract(t, NewSQLStore(db))
}

func TestSQLStoreRunPages(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	runPageContract(t, NewSQLStore(db))
}

func TestSQLStoreOrders(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	orderContract(t, NewSQLStore(db))
}

func TestSQLStoreStaleReadsWhatTheRowsKeep(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	staleContract(t, NewSQLStore(db))
}

func TestSQLStoreTwoRequestsAtOnceKeepOneOpenOrder(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = s.AddOrder(Order{Card: "card" + strconv.Itoa(i), Kind: OrderCancel, Target: "run-1", By: "carol", At: 100, ExpiresAt: 200})
		}(i)
	}
	wg.Wait()
	won := 0
	for _, err := range results {
		switch {
		case err == nil:
			won++
		case errors.Is(err, ErrOrderOpen):
		default:
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("one request wins: %d", won)
	}
}

func TestSQLStoreArchiveBatch(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	archiveBatchContract(t, NewSQLStore(db))
}

func TestSQLStoreRunEventRevisionRoundtrip(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	text := `{"num":"0100-check","who":"alice-builder","do":"bin/dedic-ssh 19511041 hostname -s","done":"host answers 200","require":"the host ${VMID} answers"}`
	rev := RunEvent{Seq: 0, T: "2027-01-01T00:00:00+0000", TS: 100, Ev: "revision", Step: "0100-check", By: "alice-builder",
		SID: "rev-1", SHA: strings.Repeat("a", 64), Rev: 1, Fp: strings.Repeat("b", 64),
		Text: json.RawMessage(text), Via: "api", Origin: OriginMirror}
	start := RunEvent{Seq: 1, T: "2027-01-01T00:00:01+0000", TS: 101, Ev: "start", Step: "0100-check", By: "alice-builder",
		SID: "start-1", SHA: strings.Repeat("a", 64), Rev: 1, Fp: strings.Repeat("b", 64), Via: "api", Origin: OriginMirror}
	if _, err := s.AddRunEvents("pb", "run-rev1", 1, "u1", 100, []RunEvent{rev, start}); err != nil {
		t.Fatal(err)
	}
	got, err := s.RunEvents("run-rev1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("events: %d", len(got))
	}
	if got[0].Ev != "revision" || got[0].Step != "0100-check" || got[0].Rev != 1 || got[0].Fp != rev.Fp ||
		string(got[0].Text) != text || got[0].By != "alice-builder" || got[0].SID != "rev-1" {
		t.Fatalf("the revision line did not round-trip: %+v text %s", got[0], string(got[0].Text))
	}
	if got[1].Ev != "start" || got[1].Rev != 1 || got[1].Fp != start.Fp || len(got[1].Text) != 0 {
		t.Fatalf("the start line did not round-trip: %+v text %s", got[1], string(got[1].Text))
	}
}

// TestSQLStoreDraftOnceConcurrentPermit: two concurrent reserves of one one-time operation on the SQL store leave one
// permit (the permit event round-trips its op); the other decision sees the permit inside the run's lock and refuses.
func TestSQLStoreDraftOnceConcurrentPermit(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	if err := s.NewPluginRun("pb", "run-0123456789ab", 1, "alice", 100); err != nil {
		t.Fatal(err)
	}
	taken := errors.New("the permit is taken")
	type result struct {
		wrote bool
		err   error
	}
	out := make(chan result, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, wrote, err := s.Transit("run-0123456789ab", "", 200+int64(i), func(tc TransitCtx) (Transition, error) {
				for _, e := range tc.Events {
					if e.Ev == "permit" && e.Op == "probe" {
						return Transition{}, taken
					}
				}
				return Transition{Events: []RunEvent{{Ev: "permit", Op: "probe", Step: "0100-check", Rev: 1, By: "alice-builder", TS: 200, Via: "api", Origin: OriginPlugin}}}, nil
			})
			out <- result{len(wrote) == 1 && err == nil, err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(out)
	ok, refused := 0, 0
	for r := range out {
		switch {
		case r.wrote && r.err == nil:
			ok++
		case errors.Is(r.err, taken):
			refused++
		default:
			t.Fatalf("unexpected transit result: %+v", r)
		}
	}
	if ok != 1 || refused != 1 {
		t.Fatalf("concurrent reserves: %d wrote, %d refused", ok, refused)
	}
	evs, err := s.RunEvents("run-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range evs {
		if e.Ev == "permit" {
			n++
			if e.Op != "probe" || e.Step != "0100-check" || e.Rev != 1 || e.By != "alice-builder" {
				t.Fatalf("the permit event round-trip: %+v", e)
			}
		}
	}
	if n != 1 {
		t.Fatalf("permits in the journal: %d", n)
	}
}
