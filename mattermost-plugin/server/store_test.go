package main

import (
	"errors"
	"regexp"
	"testing"
)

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
	n1, _ := s.AddVersion(Version{Playbook: "pb", Text: "a"})
	n2, _ := s.AddVersion(Version{Playbook: "pb", Text: "b"})
	if n1 != 1 || n2 != 2 {
		t.Fatalf("numbers %d %d", n1, n2)
	}
	if v, _ := s.Version("pb", 1); v.Text != "a" || v.N != 1 {
		t.Fatalf("version 1 = %+v", v)
	}
	vs, _ := s.Versions("pb")
	if len(vs) != 2 {
		t.Fatalf("versions = %d", len(vs))
	}
	if names, _ := s.Playbooks(); len(names) != 1 || names[0] != "pb" {
		t.Fatalf("playbooks = %v", names)
	}
}

func TestMigrationsAreOrderedAndPrefixed(t *testing.T) {
	for i, m := range Migrations {
		if m.Version != i+1 {
			t.Fatalf("migration %d has version %d", i, m.Version)
		}
	}
}

func TestMigrationTablesCarryThePrefix(t *testing.T) {
	create := regexp.MustCompile(`(?i)CREATE TABLE IF NOT EXISTS (\w+)`)
	for _, m := range Migrations {
		for _, g := range create.FindAllStringSubmatch(m.SQL, -1) {
			if len(g[1]) < 5 || g[1][:5] != "aipb_" {
				t.Fatalf("table %q has no aipb_ prefix", g[1])
			}
		}
	}
}
