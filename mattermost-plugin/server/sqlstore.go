package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// SQLStore is the Store on the server's database (PostgreSQL) through the plugin API's database handle; its tables are
// the aipb_ ones of Migrations.
type SQLStore struct {
	db *sql.DB
}

// NewSQLStore wraps an open handle; Migrate must have run on it.
func NewSQLStore(db *sql.DB) *SQLStore { return &SQLStore{db: db} }

func (s *SQLStore) PutBlob(sha string, data []byte) error {
	_, err := s.db.Exec("INSERT INTO aipb_blob (sha256, bytes) VALUES ($1, $2) ON CONFLICT (sha256) DO NOTHING", sha, data)
	return err
}

func (s *SQLStore) Blob(sha string) ([]byte, error) {
	var b []byte
	err := s.db.QueryRow("SELECT bytes FROM aipb_blob WHERE sha256 = $1", sha).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

func (s *SQLStore) BlobSize(sha string) (int, error) {
	var n int
	err := s.db.QueryRow("SELECT octet_length(bytes) FROM aipb_blob WHERE sha256 = $1", sha).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return n, err
}

type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func loadVersion(q queryer, playbook string, n int) (Version, error) {
	v := Version{Playbook: playbook}
	err := q.QueryRow("SELECT n, text, text_sha, structure, shared_by, shared_at FROM aipb_version WHERE playbook = $1 AND n = $2",
		playbook, n).Scan(&v.N, &v.Text, &v.TextSHA, &v.Structure, &v.SharedBy, &v.SharedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	rows, err := q.Query("SELECT key, path, exec, sha256 FROM aipb_version_file WHERE playbook = $1 AND n = $2 ORDER BY key", playbook, n)
	if err != nil {
		return Version{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var f FileRef
		if err := rows.Scan(&f.Key, &f.Path, &f.Exec, &f.SHA256); err != nil {
			return Version{}, err
		}
		v.Files = append(v.Files, f)
	}
	return v, rows.Err()
}

func (s *SQLStore) Owner(playbook string) (string, error) {
	var owner string
	err := s.db.QueryRow("SELECT created_by FROM aipb_playbook WHERE name = $1", playbook).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return owner, err
}

func (s *SQLStore) AddVersion(v Version, may func(owner string) bool) (int, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	// One writer per playbook: the comparison with the latest version and the insert are one step.
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_version:"+v.Playbook); err != nil {
		return 0, false, err
	}
	// The name is claimed in this transaction: it stays claimed only if the first version is stored with it.
	if _, err := tx.Exec("INSERT INTO aipb_playbook (name, created_by, created_at) VALUES ($1, $2, $3) ON CONFLICT (name) DO NOTHING",
		v.Playbook, v.SharedBy, time.Now().Unix()); err != nil {
		return 0, false, err
	}
	var owner string
	if err := tx.QueryRow("SELECT created_by FROM aipb_playbook WHERE name = $1", v.Playbook).Scan(&owner); err != nil {
		return 0, false, err
	}
	if !may(owner) {
		return 0, false, ErrForbidden // the deferred Rollback also undoes a claim made just now
	}
	var latest int
	if err := tx.QueryRow("SELECT COALESCE(MAX(n), 0) FROM aipb_version WHERE playbook = $1", v.Playbook).Scan(&latest); err != nil {
		return 0, false, err
	}
	v.Files = sortedFiles(v.Files)
	if latest > 0 {
		last, err := loadVersion(tx, v.Playbook, latest)
		if err != nil {
			return 0, false, err
		}
		if sameContent(last, v) {
			return latest, false, nil
		}
	}
	n := latest + 1
	if _, err := tx.Exec("INSERT INTO aipb_version (playbook, n, text, text_sha, structure, shared_by, shared_at) VALUES ($1, $2, $3, $4, $5, $6, $7)",
		v.Playbook, n, v.Text, v.TextSHA, v.Structure, v.SharedBy, v.SharedAt); err != nil {
		return 0, false, err
	}
	for _, f := range v.Files {
		if _, err := tx.Exec("INSERT INTO aipb_version_file (playbook, n, key, path, sha256, exec) VALUES ($1, $2, $3, $4, $5, $6)",
			v.Playbook, n, f.Key, f.Path, f.SHA256, f.Exec); err != nil {
			return 0, false, err
		}
	}
	// a new version ends the agreement of the earlier one
	if _, err := tx.Exec("UPDATE aipb_agreement SET ended_at = $1, ended_why = $2 WHERE playbook = $3 AND ended_at = 0",
		v.SharedAt, "version "+strconv.Itoa(n)+" was shared", v.Playbook); err != nil {
		return 0, false, err
	}
	return n, true, tx.Commit()
}

func (s *SQLStore) AddAgreement(a Agreement) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// the same lock as AddVersion: "the version is the latest" and the insert are one step
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_version:"+a.Playbook); err != nil {
		return err
	}
	var latest int
	if err := tx.QueryRow("SELECT COALESCE(MAX(n), 0) FROM aipb_version WHERE playbook = $1", a.Playbook).Scan(&latest); err != nil {
		return err
	}
	if latest != a.Version {
		return ErrStale
	}
	var one int
	switch err := tx.QueryRow("SELECT 1 FROM aipb_agreement WHERE record = $1", a.Record).Scan(&one); err {
	case nil:
		return ErrRecordUsed
	case sql.ErrNoRows:
	default:
		return err
	}
	switch err := tx.QueryRow("SELECT 1 FROM aipb_agreement WHERE playbook = $1 AND version = $2", a.Playbook, a.Version).Scan(&one); err {
	case nil:
		return ErrAlreadyAgreed
	case sql.ErrNoRows:
	default:
		return err
	}
	entries, err := json.Marshal(sortedFiles(a.Entries))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO aipb_agreement (playbook, version, digest, entries_json, text_sha, agreed_by, agreed_by_name, agreed_at, via, record, card, requester)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		a.Playbook, a.Version, a.Digest, string(entries), a.TextSHA, a.AgreedBy, a.AgreedByName, a.AgreedAt, a.Via, a.Record, a.Card, a.Requester); err != nil {
		if isUniqueViolation(err) { // another playbook used the same record at the same moment: the unique index decides
			return ErrRecordUsed
		}
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) Agreements(playbook string) ([]Agreement, error) {
	rows, err := s.db.Query(`SELECT version, digest, entries_json, text_sha, agreed_by, agreed_by_name, agreed_at, via, record, card, requester, ended_at, ended_why
		FROM aipb_agreement WHERE playbook = $1 ORDER BY version`, playbook)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Agreement
	for rows.Next() {
		a := Agreement{Playbook: playbook}
		var entries string
		if err := rows.Scan(&a.Version, &a.Digest, &entries, &a.TextSHA, &a.AgreedBy, &a.AgreedByName, &a.AgreedAt, &a.Via, &a.Record, &a.Card, &a.Requester, &a.EndedAt, &a.EndedWhy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(entries), &a.Entries); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *SQLStore) Version(playbook string, n int) (Version, error) {
	return loadVersion(s.db, playbook, n)
}

func (s *SQLStore) Versions(playbook string) ([]Version, error) {
	rows, err := s.db.Query("SELECT n FROM aipb_version WHERE playbook = $1 ORDER BY n", playbook)
	if err != nil {
		return nil, err
	}
	var ns []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		ns = append(ns, n)
	}
	rows.Close()
	var out []Version
	for _, n := range ns {
		v, err := loadVersion(s.db, playbook, n)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *SQLStore) Playbooks() ([]string, error) {
	rows, err := s.db.Query("SELECT DISTINCT playbook FROM aipb_version ORDER BY playbook")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// isUniqueViolation tells a PostgreSQL unique violation (SQLSTATE 23505) from any other error without knowing which driver the
// host gives the plugin (lib/pq, pgx): a driver error that names its state is asked; any other is read by its text.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var withState interface{ SQLState() string }
	if errors.As(err, &withState) {
		return withState.SQLState() == "23505"
	}
	msg := err.Error()
	return strings.Contains(msg, "23505") || strings.Contains(msg, "duplicate key value violates unique constraint")
}
