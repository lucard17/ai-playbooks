package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func anyone(string) bool { return true }

func TestMemoryStoreVersionsAndBlobs(t *testing.T) {
	var s Store = NewMemoryStore()
	if _, err := s.Version("pb", 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty store: %v", err)
	}
	_ = s.PutBlob("aa", []byte("one"))
	_ = s.PutBlob("aa", []byte("two")) // same sha: kept once, first content stays
	if b, _ := s.Blob("aa"); string(b) != "one" {
		t.Fatalf("blob = %q", b)
	}
	n1, c1, _ := s.AddVersion(Version{Playbook: "pb", Text: "a"}, anyone)
	n2, c2, _ := s.AddVersion(Version{Playbook: "pb", Text: "b"}, anyone)
	n3, c3, _ := s.AddVersion(Version{Playbook: "pb", Text: "b", SharedBy: "someone else"}, anyone)
	if n1 != 1 || n2 != 2 || !c1 || !c2 || n3 != 2 || c3 {
		t.Fatalf("numbers %d %d %d, created %v %v %v", n1, n2, n3, c1, c2, c3)
	}
	f := FileRef{Key: "include:a", Path: "a", SHA256: "aa"}
	_, c4, _ := s.AddVersion(Version{Playbook: "pb", Text: "b", Files: []FileRef{f}}, anyone)
	g := f
	g.Exec = true
	_, c5, _ := s.AddVersion(Version{Playbook: "pb", Text: "b", Files: []FileRef{g}}, anyone)
	_, c6, _ := s.AddVersion(Version{Playbook: "pb", Text: "b", Files: []FileRef{g}}, anyone)
	if !c4 || !c5 || c6 {
		t.Fatalf("file changes: %v %v %v", c4, c5, c6)
	}
	if v, _ := s.Version("pb", 1); v.Text != "a" || v.N != 1 {
		t.Fatalf("version 1 = %+v", v)
	}
	vs, _ := s.Versions("pb")
	if len(vs) != 4 {
		t.Fatalf("versions = %d", len(vs))
	}
	if names, _ := s.Playbooks(); len(names) != 1 || names[0] != "pb" {
		t.Fatalf("playbooks = %v", names)
	}
}

func TestMigrationsAreInOrder(t *testing.T) {
	for i, m := range Migrations {
		if m.Version != i+1 {
			t.Fatalf("migration %d has version %d", i, m.Version)
		}
	}
}

// Every statement must be of a known form and name only tables with the aipb_ prefix: the plugin shares the server's schema.
var statementTable = []*regexp.Regexp{
	regexp.MustCompile(`(?is)^CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(\S+)`),
	regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?(\S+)`),
	regexp.MustCompile(`(?is)^DROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?(\S+)`),
	regexp.MustCompile(`(?is)^INSERT\s+INTO\s+(\S+)`),
	regexp.MustCompile(`(?is)^UPDATE\s+(\S+)`),
	regexp.MustCompile(`(?is)^DELETE\s+FROM\s+(\S+)`),
	regexp.MustCompile(`(?is)^CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?\S+\s+ON\s+(\S+)`),
}
var referencedTable = regexp.MustCompile(`(?i)\bREFERENCES\s+(\S+)`)

// checkStatements returns the problems of one migration's SQL: unknown statement forms and unprefixed tables.
func checkStatements(sql string) []string {
	var bad []string
	for _, st := range strings.Split(sql, ";") {
		st = strings.TrimSpace(st)
		if st == "" {
			continue
		}
		var tables []string
		known := false
		for _, re := range statementTable {
			if g := re.FindStringSubmatch(st); g != nil {
				known = true
				tables = append(tables, g[1])
			}
		}
		if !known {
			bad = append(bad, "unknown statement: "+st)
		}
		for _, g := range referencedTable.FindAllStringSubmatch(st, -1) {
			tables = append(tables, g[1])
		}
		for _, tb := range tables {
			if !strings.HasPrefix(strings.ToLower(strings.Trim(tb, `"(`)), "aipb_") {
				bad = append(bad, "table without the aipb_ prefix: "+tb)
			}
		}
	}
	return bad
}

func TestMigrationTablesCarryThePrefix(t *testing.T) {
	for _, m := range Migrations {
		if bad := checkStatements(m.SQL); len(bad) > 0 {
			t.Fatalf("migration %d: %v", m.Version, bad)
		}
	}
}

func TestPrefixCheckRejectsOtherTables(t *testing.T) {
	for _, sql := range []string{
		"CREATE TABLE users (id int)",
		"ALTER TABLE posts ADD COLUMN x int",
		"DROP TABLE IF EXISTS channels",
		"INSERT INTO posts VALUES (1)",
		"UPDATE users SET x = 1",
		"DELETE FROM posts",
		"CREATE INDEX i ON posts (id)",
		"CREATE TABLE aipb_a (x int REFERENCES users(id))",
		"TRUNCATE aipb_a",
	} {
		if len(checkStatements(sql)) == 0 {
			t.Fatalf("accepted: %s", sql)
		}
	}
	if bad := checkStatements("CREATE TABLE IF NOT EXISTS aipb_a (x int REFERENCES aipb_b(y)); CREATE INDEX i ON aipb_a (x);"); len(bad) > 0 {
		t.Fatal(bad)
	}
}

func TestMemoryStoreOwnerAndRefusal(t *testing.T) {
	s := NewMemoryStore()
	if _, err := s.Owner("pb"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner of a free name: %v", err)
	}
	only := func(who string) func(string) bool { return func(owner string) bool { return owner == who } }
	if _, _, err := s.AddVersion(Version{Playbook: "pb", Text: "a", SharedBy: "alice"}, only("alice")); err != nil {
		t.Fatal(err)
	}
	if o, _ := s.Owner("pb"); o != "alice" {
		t.Fatalf("owner %q", o)
	}
	if _, _, err := s.AddVersion(Version{Playbook: "pb", Text: "b", SharedBy: "bob"}, only("bob")); !errors.Is(err, ErrForbidden) {
		t.Fatalf("bob: %v", err)
	}
	if vs, _ := s.Versions("pb"); len(vs) != 1 {
		t.Fatalf("a refused version was stored: %d", len(vs))
	}
	// a refusal on a free name claims nothing
	if _, _, err := s.AddVersion(Version{Playbook: "free", Text: "a", SharedBy: "bob"}, func(string) bool { return false }); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := s.Owner("free"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a refused first version claimed the name: %v", err)
	}
}
