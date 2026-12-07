package main

import (
	"database/sql"
	"os"
	"sync"
	"testing"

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
	for _, tb := range []string{"aipb_version_file", "aipb_version", "aipb_playbook", "aipb_blob", "aipb_migration"} {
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
	f := FileRef{Key: "concept", Path: "c.md", SHA256: hexsha([]byte("one"))}
	v := Version{Playbook: "pb", Text: "t", TextSHA: "x", Structure: "{}", SharedBy: "u", SharedAt: 5, Files: []FileRef{f}}
	n1, c1, err := s.AddVersion(v)
	n2, c2, _ := s.AddVersion(v)
	v.Text = "t2"
	n3, c3, _ := s.AddVersion(v)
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
			_, c, err := s.AddVersion(Version{Playbook: "race", Text: "same"})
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

func TestSQLStoreClaimIsAtomic(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	var wg sync.WaitGroup
	owners := make(chan string, 8)
	for _, who := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		wg.Add(1)
		go func(who string) {
			defer wg.Done()
			o, err := s.Claim("race", who)
			if err != nil {
				t.Error(err)
			}
			owners <- o
		}(who)
	}
	wg.Wait()
	close(owners)
	first := ""
	for o := range owners {
		if first == "" {
			first = o
		}
		if o != first {
			t.Fatalf("two owners: %q and %q", first, o)
		}
	}
}
