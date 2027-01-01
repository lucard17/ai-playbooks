package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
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
	err := q.QueryRow("SELECT n, text, text_sha, structure, shared_by, shared_at, source_sha, source_path, source_card FROM aipb_version WHERE playbook = $1 AND n = $2",
		playbook, n).Scan(&v.N, &v.Text, &v.TextSHA, &v.Structure, &v.SharedBy, &v.SharedAt, &v.SourceSHA, &v.SourcePath, &v.SourceCard)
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
	var owner, source string
	if err := tx.QueryRow("SELECT created_by, source FROM aipb_playbook WHERE name = $1", v.Playbook).Scan(&owner, &source); err != nil {
		return 0, false, err
	}
	if source == SourceGit {
		return 0, false, ErrFromGit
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
	blobOf := func(sha string) ([]byte, error) {
		var b []byte
		err := tx.QueryRow("SELECT bytes FROM aipb_blob WHERE sha256 = $1", sha).Scan(&b)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return b, err
	}
	digest, flexible, derr := digestAndFlexibleOfVersion(Version{Files: v.Files}, blobOf)
	if derr != nil {
		return 0, false, derr // no version without a digest (a flexible text that cannot be masked is refused)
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
	// a new version ends the agreement of the earlier one, unless its digest is the same (an allowed edit, D5)
	if flexible {
		if _, err := tx.Exec("UPDATE aipb_agreement SET ended_at = $1, ended_why = $2 WHERE playbook = $3 AND ended_at = 0 AND digest <> $4",
			v.SharedAt, "version "+strconv.Itoa(n)+" was shared", v.Playbook, digest); err != nil {
			return 0, false, err
		}
	} else if _, err := tx.Exec("UPDATE aipb_agreement SET ended_at = $1, ended_why = $2 WHERE playbook = $3 AND ended_at = 0",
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
		if latest < 1 || a.Version < 1 || a.Version > latest {
			return ErrStale
		}
		lv, lerr := loadVersion(tx, a.Playbook, latest)
		if lerr != nil {
			return lerr
		}
		blobOf := func(sha string) ([]byte, error) {
			var b []byte
			err := tx.QueryRow("SELECT bytes FROM aipb_blob WHERE sha256 = $1", sha).Scan(&b)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return b, err
		}
		dl, flexible, derr := digestAndFlexibleOfVersion(lv, blobOf)
		if derr != nil || !flexible || dl != a.Digest {
			return ErrStale
		}
	}
	var one int
	switch err := tx.QueryRow("SELECT 1 FROM aipb_agreement WHERE record = $1", a.Record).Scan(&one); err {
	case nil:
		return ErrRecordUsed
	case sql.ErrNoRows:
	default:
		return err
	}
	switch err := tx.QueryRow("SELECT 1 FROM aipb_agreement WHERE playbook = $1 AND ended_at = 0 AND (version = $2 OR digest = $3)", a.Playbook, a.Version, a.Digest).Scan(&one); err {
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
	return agreementsOf(s.db, playbook)
}

// querier is what a database handle and a transaction both do.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func agreementsOf(q querier, playbook string) ([]Agreement, error) {
	rows, err := q.Query(`SELECT version, digest, entries_json, text_sha, agreed_by, agreed_by_name, agreed_at, via, record, card, requester, ended_at, ended_why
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

func (s *SQLStore) LatestVersions() (map[string]int, error) {
	rows, err := s.db.Query("SELECT playbook, max(n) FROM aipb_version GROUP BY playbook")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out[name] = n
	}
	return out, rows.Err()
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

const runEventColumns = "seq, ts, t, ev, step, actor, sid, sha, sfp, via, performer, value, proof, why, what, how, sent_by, origin, client_at, late, record, attempt, round, rev, fp, text_json, op"

// runEventInsert is the statement that stores one line of a run; its values are in runEventValues' order.
var runEventInsert = func() string {
	n := strings.Count(runEventColumns, ",") + 2 // the run's id and every column
	marks := make([]string, n)
	for i := range marks {
		marks[i] = "$" + strconv.Itoa(i+1)
	}
	return "INSERT INTO aipb_run_event (run, " + runEventColumns + ") VALUES (" + strings.Join(marks, ", ") + ")"
}()

func runEventValues(id string, e RunEvent, sentBy string) []any {
	text := ""
	if len(e.Text) > 0 {
		text = string(e.Text)
	}
	return []any{id, e.Seq, e.TS, e.T, e.Ev, e.Step, e.By, e.SID, e.SHA, e.SFP, e.Via, e.As, e.Value, e.Proof, e.Why, e.What, e.How, sentBy,
		e.Origin, e.ClientAt, e.Late, e.Record, e.Attempt, e.Round, e.Rev, e.Fp, text, e.Op}
}

func scanRunEvent(sc interface{ Scan(...any) error }) (RunEvent, error) {
	var e RunEvent
	var text string
	err := sc.Scan(&e.Seq, &e.TS, &e.T, &e.Ev, &e.Step, &e.By, &e.SID, &e.SHA, &e.SFP, &e.Via, &e.As, &e.Value, &e.Proof, &e.Why, &e.What, &e.How, &e.SentBy,
		&e.Origin, &e.ClientAt, &e.Late, &e.Record, &e.Attempt, &e.Round, &e.Rev, &e.Fp, &text, &e.Op)
	if err == nil && text != "" {
		e.Text = json.RawMessage(text)
	}
	return e, err
}

// afterRunCount is a pause a test puts between counting the runs of a playbook and making the new one, so that the race the
// lock closes is certain to be there; it is nil outside tests.
var afterRunCount func()

func (s *SQLStore) AddRunEvents(playbook, id string, version int, by string, at int64, evs []RunEvent) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// One writer per run: reading what is stored, comparing and appending are one step.
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_run:"+id); err != nil {
		return 0, err
	}
	var other, authority string
	exists := true
	switch err := tx.QueryRow("SELECT playbook, authority FROM aipb_run WHERE id = $1", id).Scan(&other, &authority); err {
	case nil:
		if other != playbook {
			return 0, ErrRunOther
		}
		if authority == AuthorityPlugin {
			return 0, ErrRunPlugin
		}
	case sql.ErrNoRows:
		exists = false
	default:
		return 0, err
	}
	var stored []RunEvent
	if exists {
		rows, err := tx.Query("SELECT "+runEventColumns+" FROM aipb_run_event WHERE run = $1 AND seq >= $2 ORDER BY seq", id, evs[0].Seq)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			e, err := scanRunEvent(rows)
			if err != nil {
				rows.Close()
				return 0, err
			}
			stored = append(stored, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
	}
	var count int
	if exists {
		if err := tx.QueryRow("SELECT COUNT(*) FROM aipb_run_event WHERE run = $1", id).Scan(&count); err != nil {
			return 0, err
		}
	}
	// the batch is judged against the stored events it overlaps; the places before it are not read
	base := evs[0].Seq
	if base > count {
		return 0, RunGap{Next: count}
	}
	window := make([]RunEvent, base, count)
	window = append(window, stored...)
	fresh, held, err := planRunAppend(window, evs)
	if err != nil {
		if errors.Is(err, ErrRunFull) {
			return held, err // a full run says how many events it holds: the client goes on after them
		}
		return 0, err
	}
	if !exists {
		// a new run is counted against its playbook under one lock, so two at once cannot both take the last place
		if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_runs:"+playbook); err != nil {
			return 0, err
		}
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM aipb_run WHERE playbook = $1", playbook).Scan(&n); err != nil {
			return 0, err
		}
		if n >= maxRunsOf {
			return 0, ErrTooManyRuns
		}
		if afterRunCount != nil {
			afterRunCount()
		}
		if _, err := tx.Exec("INSERT INTO aipb_run (id, playbook, version, started_at, started_by, last_at) VALUES ($1, $2, $3, $4, $5, $6)",
			id, playbook, version, runStart(at, evs[0]), by, at); err != nil {
			return 0, err
		}
	}
	for _, e := range fresh {
		e.Origin = OriginMirror // a line of the tool's journal; the server's other facts are none
		if _, err := tx.Exec(runEventInsert, runEventValues(id, e, by)...); err != nil {
			return 0, err
		}
	}
	if len(fresh) > 0 { // the version of a run is the one it began on: it is not touched here
		if _, err := tx.Exec("UPDATE aipb_run SET last_at = $2 WHERE id = $1", id, at); err != nil {
			return 0, err
		}
	}
	return count + len(fresh), tx.Commit()
}

const runColumns = "r.id, r.playbook, r.version, r.started_at, r.started_by, r.last_at, (SELECT COUNT(*) FROM aipb_run_event e WHERE e.run = r.id), r.authority, r.state, " +
	"r.values_json, r.req_trigger, r.requested_by, r.digest, r.lock_name, r.go_card, r.go_by, r.go_at, r.queued_at, r.thread, r.channel, r.stood_at, r.stood_total, r.stand_card, r.on_cond, r.reagreed, r.standing_id, r.grant_id"

func scanRun(sc interface{ Scan(...any) error }) (Run, error) {
	var r Run
	var values string
	err := sc.Scan(&r.ID, &r.Playbook, &r.Version, &r.StartedAt, &r.StartedBy, &r.LastAt, &r.Events, &r.Authority, &r.Phase,
		&values, &r.Trigger, &r.RequestedBy, &r.Digest, &r.Lock, &r.GoCard, &r.GoBy, &r.GoAt, &r.QueuedAt, &r.Thread, &r.Channel, &r.StoodAt, &r.StoodTotal, &r.StandCard, &r.On, &r.Reagreed, &r.StandingID, &r.GrantID)
	if err == nil && values != "" {
		err = json.Unmarshal([]byte(values), &r.Values)
	}
	return r, err
}

func (s *SQLStore) Run(id string) (Run, error) {
	r, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM aipb_run r WHERE r.id = $1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return r, err
}

func (s *SQLStore) Runs(playbook string, limit int) ([]Run, error) {
	rows, err := s.db.Query("SELECT "+runColumns+" FROM aipb_run r WHERE ($1 = '' OR r.playbook = $1) ORDER BY r.started_at DESC, r.id LIMIT CASE WHEN $2 > 0 THEN $2 END", playbook, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLStore) RunsPage(playbook string, offset, limit int) ([]Run, int, error) {
	var total int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM aipb_run r WHERE ($1 = '' OR r.playbook = $1)", playbook).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query("SELECT "+runColumns+" FROM aipb_run r WHERE ($1 = '' OR r.playbook = $1) ORDER BY (r.state = '"+PhaseStood+"') DESC, r.started_at DESC, r.id OFFSET $2 LIMIT CASE WHEN $3 > 0 THEN $3 END", playbook, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *SQLStore) RunNeighbours(playbook, id string, at int64) (prev, next string, err error) {
	one := func(query string) (string, error) {
		var out string
		switch err := s.db.QueryRow(query, playbook, id, at).Scan(&out); err {
		case nil:
			return out, nil
		case sql.ErrNoRows:
			return "", nil
		default:
			return "", err
		}
	}
	if prev, err = one("SELECT id FROM aipb_run WHERE playbook = $1 AND id <> $2 AND (started_at < $3 OR (started_at = $3 AND id > $2)) ORDER BY started_at DESC, id LIMIT 1"); err != nil {
		return "", "", err
	}
	if next, err = one("SELECT id FROM aipb_run WHERE playbook = $1 AND id <> $2 AND (started_at > $3 OR (started_at = $3 AND id < $2)) ORDER BY started_at, id DESC LIMIT 1"); err != nil {
		return "", "", err
	}
	return prev, next, nil
}

func (s *SQLStore) RunFolds(playbook string) (map[string]RunFold, error) {
	rows, err := s.db.Query("SELECT f.run, f.fold_key, f.state, f.waiting, f.awaits FROM aipb_run_fold f JOIN aipb_run r ON r.id = f.run WHERE ($1 = '' OR r.playbook = $1)", playbook)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]RunFold{}
	for rows.Next() {
		var id string
		var f RunFold
		if err := rows.Scan(&id, &f.Key, &f.State, &f.Waiting, &f.Awaits); err != nil {
			return nil, err
		}
		out[id] = f
	}
	return out, rows.Err()
}

func (s *SQLStore) SaveRunFolds(folds map[string]RunFold) error {
	if len(folds) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, f := range folds {
		if _, err := tx.Exec("INSERT INTO aipb_run_fold (run, fold_key, state, waiting, awaits) SELECT $1, $2, $3, $4, $5 WHERE EXISTS (SELECT 1 FROM aipb_run WHERE id = $1) "+
			"ON CONFLICT (run) DO UPDATE SET fold_key = EXCLUDED.fold_key, state = EXCLUDED.state, waiting = EXCLUDED.waiting, awaits = EXCLUDED.awaits",
			id, f.Key, f.State, f.Waiting, f.Awaits); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLStore) RunCounts() (map[string]int, error) {
	rows, err := s.db.Query("SELECT playbook, COUNT(*) FROM aipb_run GROUP BY playbook")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var n string
		var c int
		if err := rows.Scan(&n, &c); err != nil {
			return nil, err
		}
		out[n] = c
	}
	return out, rows.Err()
}

func (s *SQLStore) RunEvents(id string) ([]RunEvent, error) {
	var one int
	if err := s.db.QueryRow("SELECT 1 FROM aipb_run WHERE id = $1", id).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT "+runEventColumns+" FROM aipb_run_event WHERE run = $1 ORDER BY seq", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunEvent{}
	for rows.Next() {
		e, err := scanRunEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventsOfRuns reads the events of the runs in one query.
func (s *SQLStore) EventsOfRuns(ids []string) (map[string][]RunEvent, error) {
	out := map[string][]RunEvent{}
	if len(ids) == 0 {
		return out, nil
	}
	marks := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		marks[i], args[i] = "$"+strconv.Itoa(i+1), id
		out[id] = []RunEvent{}
	}
	rows, err := s.db.Query("SELECT run, "+runEventColumns+" FROM aipb_run_event WHERE run IN ("+strings.Join(marks, ", ")+") ORDER BY run, seq", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var e RunEvent
		var text string
		if err := rows.Scan(&id, &e.Seq, &e.TS, &e.T, &e.Ev, &e.Step, &e.By, &e.SID, &e.SHA, &e.SFP, &e.Via, &e.As, &e.Value, &e.Proof, &e.Why, &e.What, &e.How, &e.SentBy,
			&e.Origin, &e.ClientAt, &e.Late, &e.Record, &e.Attempt, &e.Round, &e.Rev, &e.Fp, &text, &e.Op); err != nil {
			return nil, err
		}
		if text != "" {
			e.Text = json.RawMessage(text)
		}
		out[id] = append(out[id], e)
	}
	return out, rows.Err()
}

func (s *SQLStore) NewPluginRun(playbook, id string, version int, by string, at int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_runs:"+playbook); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM aipb_run WHERE playbook = $1", playbook).Scan(&n); err != nil {
		return err
	}
	if n >= maxRunsOf {
		return ErrTooManyRuns
	}
	if _, err := tx.Exec("INSERT INTO aipb_run (id, playbook, version, started_at, started_by, last_at, authority) VALUES ($1, $2, $3, $4, $5, $4, $6)",
		id, playbook, version, at, by, AuthorityPlugin); err != nil {
		if isUniqueViolation(err) {
			return ErrRunConflict
		}
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) AppendMark(id string, at int64, decide func(Run, []RunEvent, []Agreement) (MarkDecision, error)) (RunEvent, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return RunEvent{}, err
	}
	defer tx.Rollback()
	// the same lock as the mirror's: one writer per run, whichever route it came by
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_run:"+id); err != nil {
		return RunEvent{}, err
	}
	run, err := scanRun(tx.QueryRow("SELECT "+runColumns+" FROM aipb_run r WHERE r.id = $1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return RunEvent{}, ErrNotFound
	} else if err != nil {
		return RunEvent{}, err
	}
	rows, err := tx.Query("SELECT "+runEventColumns+" FROM aipb_run_event WHERE run = $1 ORDER BY seq", id)
	if err != nil {
		return RunEvent{}, err
	}
	stored := []RunEvent{}
	for rows.Next() {
		e, err := scanRunEvent(rows)
		if err != nil {
			rows.Close()
			return RunEvent{}, err
		}
		stored = append(stored, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return RunEvent{}, err
	}
	ags, err := agreementsOf(tx, run.Playbook)
	if err != nil {
		return RunEvent{}, err
	}
	dec, derr := decide(run, stored, ags)
	out := dec.Event
	if out.Ev != "" {
		if len(stored) >= maxRunEvents {
			if derr != nil {
				return RunEvent{}, derr // a refusal of a full run says why it was refused
			}
			return RunEvent{}, ErrRunFull
		}
		out.Seq = len(stored)
		if _, err := tx.Exec(runEventInsert, runEventValues(id, out, out.SentBy)...); err != nil {
			return RunEvent{}, err
		}
		if _, err := tx.Exec("UPDATE aipb_run SET last_at = $2 WHERE id = $1", id, at); err != nil {
			return RunEvent{}, err
		}
	}
	if derr == nil && dec.Phase != "" {
		if _, err := tx.Exec("UPDATE aipb_run SET state = $2 WHERE id = $1", id, dec.Phase); err != nil {
			return RunEvent{}, err
		}
	}
	if derr == nil && dec.Adopt {
		if _, err := tx.Exec("UPDATE aipb_run SET authority = $2 WHERE id = $1", id, AuthorityPlugin); err != nil {
			return RunEvent{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return RunEvent{}, err
	}
	return out, derr
}

func (s *SQLStore) CreateRequest(r Run, first RunEvent, limit RequestLimit) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_runs:"+r.Playbook); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM aipb_run WHERE playbook = $1", r.Playbook).Scan(&n); err != nil {
		return err
	}
	if n >= maxRunsOf {
		return ErrTooManyRuns
	}
	if limit.Max > 0 && r.Trigger == "autorun" {
		var took int
		if err := tx.QueryRow("SELECT COUNT(*) FROM aipb_run WHERE playbook = $1 AND req_trigger = 'autorun' AND go_at > 0 AND go_at > $2 AND state <> 'declined'", r.Playbook, limit.Since).Scan(&took); err != nil {
			return err
		}
		if took >= limit.Max {
			return LimitError{took}
		}
	}
	if r.Trigger == "autorun" && limit.Repeat > 0 {
		var rep RepeatError
		switch err := tx.QueryRow("SELECT id, started_at FROM aipb_run WHERE playbook = $1 AND started_at > $2 AND req_trigger = 'autorun' ORDER BY started_at DESC LIMIT 1",
			r.Playbook, r.StartedAt-limit.Repeat).Scan(&rep.Run, &rep.At); {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		default:
			return rep
		}
	}
	values := ""
	if r.Values != nil { // an empty map is a request that carried no value: the run is assembled from it all the same
		b, _ := json.Marshal(r.Values)
		values = string(b)
	}
	if _, err := tx.Exec("INSERT INTO aipb_run (id, playbook, version, started_at, started_by, last_at, authority, state, values_json, req_trigger, requested_by, digest, lock_name, thread, channel, on_cond, standing_id, grant_id) "+
		"VALUES ($1, $2, $3, $4, $5, $4, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)",
		r.ID, r.Playbook, r.Version, r.StartedAt, r.StartedBy, AuthorityPlugin, r.Phase, values, r.Trigger, r.RequestedBy, r.Digest, r.Lock, r.Thread, r.Channel, r.On, r.StandingID, r.GrantID); err != nil {
		if isUniqueViolation(err) {
			return ErrRunConflict
		}
		return err
	}
	first.Seq = 0
	if _, err := tx.Exec(runEventInsert, runEventValues(r.ID, first, first.SentBy)...); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) Transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Run{}, nil, err
	}
	defer tx.Rollback()
	out, wrote, derr, err := transitIn(tx, id, lock, at, decide)
	if err != nil {
		return Run{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return Run{}, nil, err
	}
	return out, wrote, derr
}

// transitIn is one decision of a run in an open step: it takes the run's lock (then the lock name's), reads the run with its events and its
// neighbours, calls decide and writes what it gives. err is a failure of the store (the step is rolled back); derr is the decision's own
// error, which the step still commits with the lines the decision wrote (the record of a refusal).
func transitIn(tx *sql.Tx, id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (out Run, wrote []RunEvent, derr, err error) {
	// the order of the locks is always the run's, then the lock name's: two decisions never wait for each other
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_run:"+id); err != nil {
		return Run{}, nil, nil, err
	}
	if lock != "" {
		if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_lock:"+lock); err != nil {
			return Run{}, nil, nil, err
		}
	}
	run, err := scanRun(tx.QueryRow("SELECT "+runColumns+" FROM aipb_run r WHERE r.id = $1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, nil, nil, ErrNotFound
	} else if err != nil {
		return Run{}, nil, nil, err
	}
	rows, err := tx.Query("SELECT "+runEventColumns+" FROM aipb_run_event WHERE run = $1 ORDER BY seq", id)
	if err != nil {
		return Run{}, nil, nil, err
	}
	stored := []RunEvent{}
	for rows.Next() {
		e, err := scanRunEvent(rows)
		if err != nil {
			rows.Close()
			return Run{}, nil, nil, err
		}
		stored = append(stored, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Run{}, nil, nil, err
	}
	ags, err := agreementsOf(tx, run.Playbook)
	if err != nil {
		return Run{}, nil, nil, err
	}
	standing, err := standingsOf(tx, run.Playbook)
	if err != nil {
		return Run{}, nil, nil, err
	}
	grants, err := grantsOf(tx, run.RequestedBy)
	if err != nil {
		return Run{}, nil, nil, err
	}
	ctx := TransitCtx{Run: run, Events: stored, Agreements: ags, Standings: standing, Grants: grants}
	if ctx.Clocks, err = clocksOf(tx, id); err != nil {
		return Run{}, nil, nil, err
	}
	if lock != "" {
		lrows, err := tx.Query("SELECT "+runColumns+" FROM aipb_run r WHERE r.lock_name = $1 AND r.id <> $2 AND r.authority = $3 AND r.state IN ($4, $5, $6) ORDER BY r.queued_at, r.started_at, r.id",
			lock, id, AuthorityPlugin, PhaseRunning, PhaseStood, PhaseQueued)
		if err != nil {
			return Run{}, nil, nil, err
		}
		for lrows.Next() {
			x, err := scanRun(lrows)
			if err != nil {
				lrows.Close()
				return Run{}, nil, nil, err
			}
			if x.Phase == PhaseRunning || x.Phase == PhaseStood {
				ctx.Holders = append(ctx.Holders, x)
			} else {
				ctx.Queue = append(ctx.Queue, x)
			}
		}
		lrows.Close()
		if err := lrows.Err(); err != nil {
			return Run{}, nil, nil, err
		}
		sort.Slice(ctx.Holders, func(i, j int) bool {
			return ctx.Holders[i].StartedAt < ctx.Holders[j].StartedAt || ctx.Holders[i].StartedAt == ctx.Holders[j].StartedAt && ctx.Holders[i].ID < ctx.Holders[j].ID
		})
	}
	tr, derr := decide(ctx)
	count := len(stored)
	for _, e := range tr.Events {
		if count >= maxRunEvents {
			if derr != nil {
				return Run{}, nil, nil, derr
			}
			return Run{}, nil, nil, ErrRunFull
		}
		e.Seq = count
		if _, err := tx.Exec(runEventInsert, runEventValues(id, e, e.SentBy)...); err != nil {
			return Run{}, nil, nil, err
		}
		count++
		wrote = append(wrote, e)
	}
	out = run
	if len(wrote) > 0 {
		if _, err := tx.Exec("UPDATE aipb_run SET last_at = $2 WHERE id = $1", id, at); err != nil {
			return Run{}, nil, nil, err
		}
		out.LastAt = at
	}
	if derr == nil && tr.Next != nil {
		n := tr.Next
		if _, err := tx.Exec("UPDATE aipb_run SET state = $2, version = $3, digest = $4, lock_name = $5, go_card = $6, go_by = $7, go_at = $8, queued_at = $9, thread = $10, channel = $11, authority = $12, "+
			"stood_at = $13, stood_total = $14, stand_card = $15, reagreed = $16, standing_id = $17, grant_id = $18 WHERE id = $1",
			id, n.Phase, n.Version, n.Digest, n.Lock, n.GoCard, n.GoBy, n.GoAt, n.QueuedAt, n.Thread, n.Channel, n.Authority, n.StoodAt, n.StoodTotal, n.StandCard, n.Reagreed, n.StandingID, n.GrantID); err != nil {
			return Run{}, nil, nil, err
		}
		out.Phase, out.Version, out.Digest, out.Lock, out.GoCard, out.GoBy, out.GoAt, out.QueuedAt, out.Thread, out.Channel, out.Authority =
			n.Phase, n.Version, n.Digest, n.Lock, n.GoCard, n.GoBy, n.GoAt, n.QueuedAt, n.Thread, n.Channel, n.Authority
		out.StoodAt, out.StoodTotal, out.StandCard = n.StoodAt, n.StoodTotal, n.StandCard
		out.Reagreed = n.Reagreed
		out.StandingID, out.GrantID = n.StandingID, n.GrantID
	}
	if derr == nil {
		if err := applyClocks(tx, id, tr); err != nil {
			return Run{}, nil, nil, err
		}
	}
	out.Events = count
	return out, wrote, derr, nil
}

// applyClocks makes and removes the rows a transition asks for: the removals first, then the new rows (a row whose key exists stays as it is).
func applyClocks(tx *sql.Tx, run string, tr Transition) error {
	for _, c := range tr.Cancel {
		if _, err := tx.Exec("DELETE FROM aipb_clock WHERE run = $1 AND ($2 = '' OR kind = $2) AND ($3 = '' OR step = $3) AND ($4 = '' OR performer <> $4) AND "+
			"(fired_at = 0 OR ($5 AND (notice = '' OR posted_at > 0)))", run, c.Kind, c.Step, c.Keep, c.Fired); err != nil {
			return err
		}
	}
	for _, c := range tr.Clocks {
		posted := c.PostedAt
		if c.FiredAt > 0 && posted == 0 { // a row made as fired says nothing: it is a mark that something began
			posted = c.FiredAt
		}
		if _, err := tx.Exec("INSERT INTO aipb_clock (run, kind, step, performer, due_at, n, fired_at, posted_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (run, kind, step, performer, n) DO NOTHING",
			run, c.Kind, c.Step, c.Performer, c.DueAt, c.N, c.FiredAt, posted); err != nil {
			return err
		}
	}
	return nil
}

const clockColumns = "id, run, kind, step, performer, due_at, n, fired_at, posted_at, notice"

func scanClock(sc interface{ Scan(...any) error }) (Clock, error) {
	var c Clock
	err := sc.Scan(&c.ID, &c.Run, &c.Kind, &c.Step, &c.Performer, &c.DueAt, &c.N, &c.FiredAt, &c.PostedAt, &c.Notice)
	return c, err
}

func (s *SQLStore) DueClocks(now int64, limit int) ([]Clock, error) {
	rows, err := s.db.Query("SELECT "+clockColumns+" FROM aipb_clock WHERE (fired_at = 0 AND due_at <= $1) OR (fired_at > 0 AND posted_at = 0 AND notice <> '') "+
		"ORDER BY (fired_at > 0), due_at, id LIMIT CASE WHEN $2 > 0 THEN $2 END", now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Clock
	for rows.Next() {
		c, err := scanClock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func clocksOf(q querier, run string) ([]Clock, error) {
	rows, err := q.Query("SELECT "+clockColumns+" FROM aipb_clock WHERE run = $1 ORDER BY id", run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Clock
	for rows.Next() {
		c, err := scanClock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *SQLStore) Clocks(run string) ([]Clock, error) { return clocksOf(s.db, run) }

func (s *SQLStore) FireClock(id, now int64, decide func(ClockCtx) (ClockFiring, error)) (bool, ClockFiring, error) {
	var run string
	if err := s.db.QueryRow("SELECT run FROM aipb_clock WHERE id = $1", id).Scan(&run); errors.Is(err, sql.ErrNoRows) {
		return false, ClockFiring{}, nil
	} else if err != nil {
		return false, ClockFiring{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, ClockFiring{}, err
	}
	defer tx.Rollback()
	var f ClockFiring
	var row Clock
	taken := false
	// the run's lock is taken first, as every decision of the run does; the row is then taken for this node alone, and a row another node holds is skipped
	out, _, derr, err := transitIn(tx, run, "", now, func(ctx TransitCtx) (Transition, error) {
		r, err := scanClock(tx.QueryRow("SELECT "+clockColumns+" FROM aipb_clock WHERE id = $1 AND fired_at = 0 AND due_at <= $2 FOR UPDATE SKIP LOCKED", id, now))
		if errors.Is(err, sql.ErrNoRows) {
			return Transition{}, nil
		} else if err != nil {
			return Transition{}, err
		}
		cc := ClockCtx{TransitCtx: ctx, Clock: r}
		for _, o := range ctx.Clocks {
			if o.ID != id {
				cc.Others = append(cc.Others, o)
			}
		}
		row, taken = r, true
		f, err = decide(cc)
		return f.Transition, err
	})
	_ = out
	if err != nil {
		return false, ClockFiring{}, err
	}
	if derr != nil {
		_ = tx.Commit() // the lines of a refusal stay
		return false, f, derr
	}
	if !taken {
		return false, ClockFiring{}, nil
	}
	if f.Hold > 0 {
		if _, err := tx.Exec("UPDATE aipb_clock SET due_at = $2 WHERE id = $1", id, f.Hold); err != nil {
			return false, ClockFiring{}, err
		}
		return false, f, tx.Commit()
	}
	posted := int64(0)
	if f.Notice == nil {
		posted = now
	}
	if _, err := tx.Exec("UPDATE aipb_clock SET fired_at = $2, posted_at = $3, notice = $4 WHERE id = $1", id, now, posted, f.Notice.json()); err != nil {
		return false, ClockFiring{}, err
	}
	_ = row
	return true, f, tx.Commit()
}

func (s *SQLStore) ClockPosted(id, at int64) error {
	_, err := s.db.Exec("UPDATE aipb_clock SET posted_at = $2 WHERE id = $1 AND fired_at > 0", id, at)
	return err
}

func (s *SQLStore) NoteTick(at int64) error {
	_, err := s.db.Exec("INSERT INTO aipb_tick (id, at) VALUES (1, $1) ON CONFLICT (id) DO UPDATE SET at = EXCLUDED.at", at)
	return err
}

func (s *SQLStore) LastTick() (int64, error) {
	var at int64
	err := s.db.QueryRow("SELECT at FROM aipb_tick WHERE id = 1").Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return at, err
}

func (s *SQLStore) QueuedLocks() ([]string, error) {
	rows, err := s.db.Query("SELECT DISTINCT lock_name FROM aipb_run WHERE state = $1 AND authority = $2 AND lock_name <> '' ORDER BY lock_name", PhaseQueued, AuthorityPlugin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *SQLStore) RunOfStandCard(card string) (Run, error) {
	if card == "" {
		return Run{}, ErrNotFound
	}
	r, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM aipb_run r WHERE r.stand_card = $1", card))
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return r, err
}

func (s *SQLStore) LockRuns(lock string) ([]Run, error) {
	rows, err := s.db.Query("SELECT "+runColumns+" FROM aipb_run r WHERE r.lock_name = $1 AND r.authority = $2 AND r.state IN ($3, $4, $5) "+
		"ORDER BY (r.state = $5), r.queued_at, r.started_at, r.id", lock, AuthorityPlugin, PhaseRunning, PhaseStood, PhaseQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLStore) RunOfGoCard(card string) (Run, error) {
	if card == "" {
		return Run{}, ErrNotFound
	}
	r, err := scanRun(s.db.QueryRow("SELECT "+runColumns+" FROM aipb_run r WHERE r.go_card = $1", card))
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return r, err
}

const standingColumns = "id, playbook, digest, given_by, given_at, record, card, term_secs, withdraw_card, withdrawn_at, withdrawn_why"

func scanStanding(sc interface{ Scan(...any) error }) (Standing, error) {
	var x Standing
	err := sc.Scan(&x.ID, &x.Playbook, &x.Digest, &x.GivenBy, &x.GivenAt, &x.Record, &x.Card, &x.TermSecs, &x.WithdrawCard, &x.WithdrawnAt, &x.WithdrawnWhy)
	if err == nil {
		fillStanding(&x)
	}
	return x, err
}

func standingsOf(q querier, playbook string) ([]Standing, error) {
	rows, err := q.Query("SELECT "+standingColumns+" FROM aipb_standing WHERE playbook = $1 ORDER BY given_at, record", playbook)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Standing{}
	for rows.Next() {
		x, err := scanStanding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *SQLStore) Standings(playbook string) ([]Standing, error) { return standingsOf(s.db, playbook) }

func (s *SQLStore) StandingByID(id int64) (Standing, error) {
	x, err := scanStanding(s.db.QueryRow("SELECT "+standingColumns+" FROM aipb_standing WHERE id = $1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Standing{}, ErrNotFound
	}
	return x, err
}

func (s *SQLStore) SetStandingWithdrawCard(id int64, card string) error {
	res, err := s.db.Exec("UPDATE aipb_standing SET withdraw_card = $2 WHERE id = $1", id, card)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLStore) AddStanding(x *Standing) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_standing:"+x.Playbook); err != nil {
		return err
	}
	var one int
	if err := tx.QueryRow("SELECT 1 FROM aipb_standing WHERE record = $1", x.Record).Scan(&one); err == nil {
		return ErrRecordUsed
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec("UPDATE aipb_standing SET withdrawn_at = $3, withdrawn_why = 'term ended' WHERE playbook = $1 AND digest = $2 AND withdrawn_at = 0 AND term_secs > 0 AND given_at + term_secs <= $3",
		x.Playbook, x.Digest, x.GivenAt); err != nil {
		return err
	}
	if err := tx.QueryRow("SELECT 1 FROM aipb_standing WHERE playbook = $1 AND digest = $2 AND withdrawn_at = 0", x.Playbook, x.Digest).Scan(&one); err == nil {
		return ErrStandingGiven
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := tx.QueryRow("INSERT INTO aipb_standing (playbook, digest, given_by, given_at, record, card, term_secs) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id",
		x.Playbook, x.Digest, x.GivenBy, x.GivenAt, x.Record, x.Card, x.TermSecs).Scan(&x.ID); err != nil {
		return err
	}
	fillStanding(x)
	return tx.Commit()
}

func (s *SQLStore) RunsOfStanding(id int64) ([]Run, error) {
	rows, err := s.db.Query("SELECT "+runColumns+" FROM aipb_run r WHERE r.standing_id = $1 ORDER BY r.started_at DESC, r.id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLStore) AddStandingCard(c StandingCard) error {
	_, err := s.db.Exec("INSERT INTO aipb_standing_card (card, playbook, digest, state, thread, channel, at) VALUES ($1, $2, $3, $4, $5, $6, $7) "+
		"ON CONFLICT (card) DO UPDATE SET playbook = EXCLUDED.playbook, digest = EXCLUDED.digest, state = EXCLUDED.state, thread = EXCLUDED.thread, channel = EXCLUDED.channel, at = EXCLUDED.at",
		c.Card, c.Playbook, c.Digest, c.State, c.Thread, c.Channel, c.At)
	return err
}

func (s *SQLStore) StandingCardByKey(card string) (StandingCard, error) {
	var c StandingCard
	err := s.db.QueryRow("SELECT card, playbook, digest, state, thread, channel, at FROM aipb_standing_card WHERE card = $1", card).
		Scan(&c.Card, &c.Playbook, &c.Digest, &c.State, &c.Thread, &c.Channel, &c.At)
	if errors.Is(err, sql.ErrNoRows) {
		return StandingCard{}, ErrNotFound
	}
	return c, err
}

func (s *SQLStore) StandingCards(playbook string) ([]StandingCard, error) {
	rows, err := s.db.Query("SELECT card, playbook, digest, state, thread, channel, at FROM aipb_standing_card WHERE ($1 = '' OR playbook = $1) ORDER BY at, card", playbook)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StandingCard{}
	for rows.Next() {
		var c StandingCard
		if err := rows.Scan(&c.Card, &c.Playbook, &c.Digest, &c.State, &c.Thread, &c.Channel, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *SQLStore) DeleteStandingCard(card string) error {
	_, err := s.db.Exec("DELETE FROM aipb_standing_card WHERE card = $1", card)
	return err
}

func (s *SQLStore) WithdrawStandings(playbook, keep string, at int64, why string) (int, error) {
	res, err := s.db.Exec("UPDATE aipb_standing SET withdrawn_at = $1, withdrawn_why = $2 WHERE playbook = $3 AND withdrawn_at = 0 AND ($4 = '' OR digest <> $4)", at, why, playbook, keep)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// grantsOf lists the grants of one role (or all when role is "") with their snapshot items, oldest first, in one query.
func grantsOf(q querier, role string) ([]Grant, error) {
	rows, err := q.Query("SELECT g.id, g.role, g.kind, g.value, g.given_by, g.given_at, g.record, g.card, g.term_secs, g.withdraw_card, g.withdrawn_at, g.withdrawn_why, "+
		"i.playbook, i.digest, i.title FROM aipb_grant g LEFT JOIN aipb_grant_item i ON i.grant_id = g.id "+
		"WHERE ($1 = '' OR g.role = $1) ORDER BY g.given_at, g.id, i.playbook", role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		var g Grant
		var pb, dg, ti sql.NullString
		if err := rows.Scan(&g.ID, &g.Role, &g.Kind, &g.Value, &g.GivenBy, &g.GivenAt, &g.Record, &g.Card, &g.TermSecs, &g.WithdrawCard, &g.WithdrawnAt, &g.WithdrawnWhy, &pb, &dg, &ti); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != g.ID {
			fillGrant(&g)
			g.Items = []GrantItem{}
			out = append(out, g)
		}
		if pb.Valid {
			cur := &out[len(out)-1]
			cur.Items = append(cur.Items, GrantItem{Playbook: pb.String, Digest: dg.String, Title: ti.String})
		}
	}
	return out, rows.Err()
}

func (s *SQLStore) Grants(role string) ([]Grant, error) { return grantsOf(s.db, role) }

func (s *SQLStore) GrantByID(id int64) (Grant, error) {
	gs, err := grantsOf(s.db, "")
	if err != nil {
		return Grant{}, err
	}
	for _, g := range gs {
		if g.ID == id {
			return g, nil
		}
	}
	return Grant{}, ErrNotFound
}

func (s *SQLStore) SetGrantWithdrawCard(id int64, card string) error {
	res, err := s.db.Exec("UPDATE aipb_grant SET withdraw_card = $2 WHERE id = $1", id, card)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLStore) WithdrawGrant(id, at int64, why string) (int, error) {
	res, err := s.db.Exec("UPDATE aipb_grant SET withdrawn_at = $2, withdrawn_why = $3 WHERE id = $1 AND withdrawn_at = 0 AND NOT (term_secs > 0 AND given_at + term_secs <= $2)", id, at, why)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func (s *SQLStore) AddGrant(x *Grant) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_grant:"+x.Role+":"+x.Kind+":"+x.Value); err != nil {
		return err
	}
	var one int
	if err := tx.QueryRow("SELECT 1 FROM aipb_grant WHERE record = $1", x.Record).Scan(&one); err == nil {
		return ErrRecordUsed
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec("UPDATE aipb_grant SET withdrawn_at = $4, withdrawn_why = 'term ended' WHERE role = $1 AND kind = $2 AND value = $3 AND withdrawn_at = 0 AND term_secs > 0 AND given_at + term_secs <= $4",
		x.Role, x.Kind, x.Value, x.GivenAt); err != nil {
		return err
	}
	if err := tx.QueryRow("SELECT 1 FROM aipb_grant WHERE role = $1 AND kind = $2 AND value = $3 AND withdrawn_at = 0 AND NOT (term_secs > 0 AND given_at + term_secs <= $4)", x.Role, x.Kind, x.Value, x.GivenAt).Scan(&one); err == nil {
		return ErrGrantGiven
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := tx.QueryRow("INSERT INTO aipb_grant (role, kind, value, given_by, given_at, record, card, term_secs) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id",
		x.Role, x.Kind, x.Value, x.GivenBy, x.GivenAt, x.Record, x.Card, x.TermSecs).Scan(&x.ID); err != nil {
		return err
	}
	items := append([]GrantItem(nil), x.Items...)
	sort.Slice(items, func(i, j int) bool { return items[i].Playbook < items[j].Playbook })
	x.Items = items
	for _, it := range items {
		if _, err := tx.Exec("INSERT INTO aipb_grant_item (grant_id, playbook, digest, title) VALUES ($1, $2, $3, $4)", x.ID, it.Playbook, it.Digest, it.Title); err != nil {
			return err
		}
	}
	fillGrant(x)
	return tx.Commit()
}

func (s *SQLStore) RunsOfGrant(id int64) ([]Run, error) {
	rows, err := s.db.Query("SELECT "+runColumns+" FROM aipb_run r WHERE r.grant_id = $1 ORDER BY r.started_at DESC, r.id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLStore) AddGrantCard(c GrantCard) error {
	_, err := s.db.Exec("INSERT INTO aipb_grant_card (card, grant_id, role, kind, value, state, thread, channel, at, set_digest, term_secs, term_label) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) "+
		"ON CONFLICT (card) DO UPDATE SET grant_id = EXCLUDED.grant_id, role = EXCLUDED.role, kind = EXCLUDED.kind, value = EXCLUDED.value, state = EXCLUDED.state, thread = EXCLUDED.thread, channel = EXCLUDED.channel, at = EXCLUDED.at, set_digest = EXCLUDED.set_digest, term_secs = EXCLUDED.term_secs, term_label = EXCLUDED.term_label",
		c.Card, c.GrantID, c.Role, c.Kind, c.Value, c.State, c.Thread, c.Channel, c.At, c.SetDigest, c.TermSecs, c.Term)
	return err
}

func (s *SQLStore) GrantCardByKey(card string) (GrantCard, error) {
	var c GrantCard
	err := s.db.QueryRow("SELECT card, grant_id, role, kind, value, state, thread, channel, at, set_digest, term_secs, term_label FROM aipb_grant_card WHERE card = $1", card).
		Scan(&c.Card, &c.GrantID, &c.Role, &c.Kind, &c.Value, &c.State, &c.Thread, &c.Channel, &c.At, &c.SetDigest, &c.TermSecs, &c.Term)
	if errors.Is(err, sql.ErrNoRows) {
		return GrantCard{}, ErrNotFound
	}
	return c, err
}

func (s *SQLStore) GrantCards(role, kind, value string) ([]GrantCard, error) {
	rows, err := s.db.Query("SELECT card, grant_id, role, kind, value, state, thread, channel, at, set_digest, term_secs, term_label FROM aipb_grant_card "+
		"WHERE ($1 = '' OR role = $1) AND ($2 = '' OR kind = $2) AND ($3 = '' OR value = $3) ORDER BY at, card", role, kind, value)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GrantCard{}
	for rows.Next() {
		var c GrantCard
		if err := rows.Scan(&c.Card, &c.GrantID, &c.Role, &c.Kind, &c.Value, &c.State, &c.Thread, &c.Channel, &c.At, &c.SetDigest, &c.TermSecs, &c.Term); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *SQLStore) DeleteGrantCard(card string) error {
	_, err := s.db.Exec("DELETE FROM aipb_grant_card WHERE card = $1", card)
	return err
}

func (s *SQLStore) ClockNotice(id int64, notice string) error {
	_, err := s.db.Exec("UPDATE aipb_clock SET notice = $2 WHERE id = $1 AND fired_at > 0", id, notice)
	return err
}

func (s *SQLStore) UnclockedRuns() ([]Run, error) {
	rows, err := s.db.Query("SELECT "+runColumns+" FROM aipb_run r WHERE r.authority = $1 AND ((r.state = $2 AND r.go_card <> '') OR r.state IN ($3, $4)) "+
		"AND NOT EXISTS (SELECT 1 FROM aipb_clock c WHERE c.run = r.id AND c.fired_at = 0) ORDER BY r.started_at DESC, r.id", AuthorityPlugin, PhaseRequested, PhaseRunning, PhaseStood)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
