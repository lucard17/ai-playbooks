package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// What the plugin keeps of a source of playbooks in git (design.md, Decision 27): the name's origin, the commits imported, the state of
// the import and the card of a version's agreement. Nothing here deletes a version: the store has no way to.

// SourceGit marks a playbook whose name belongs to the repository: only an import writes its versions.
const SourceGit = "git"

// ErrFromGit is what AddVersion returns for a name that comes from git: `share` of it is refused.
var ErrFromGit = errors.New("this playbook comes from git")

// PlaybookMeta is what the plugin knows of a playbook besides its versions.
type PlaybookMeta struct {
	Name       string `json:"name"`
	Source     string `json:"source,omitempty"`      // "git", or "" for a name that was shared
	Category   string `json:"category,omitempty"`    // the folder of the playbook's folder under the root of the source
	SourcePath string `json:"source_path,omitempty"` // the folder of the playbook in the repository, as of the last import that saw it
	GoneAt     int64  `json:"gone_at,omitempty"`     // the time an import did not find it in the tree (0: it is there)
	// ArchivedAt and ArchivedBy say a person archived the playbook on a card (design.md, Decision 42): it is hidden from the list and takes no new run
	ArchivedAt int64  `json:"archived_at,omitempty"` // the second it was archived (0: it is not archived)
	ArchivedBy string `json:"archived_by,omitempty"` // who archived it; empty once it is brought back
	// ArchiveChangedAt is the millisecond of the last change of the archive state, either way (0: never changed): a press made before it is
	// of a state that is gone
	ArchiveChangedAt int64 `json:"archive_changed_at,omitempty"`
}

// ArchiveAct is one change of the archive state on a person's press: `On` archives the playbook, otherwise it is brought back. `At` is the
// millisecond the plugin takes the act, `PressAt` the millisecond of the press the act rests on; `Record` is the press record and `Card` the
// post it was pressed on.
type ArchiveAct struct {
	Playbook string
	On       bool
	At       int64
	By       string
	Record   string
	Card     string
	PressAt  int64
}

// ErrArchiveState is what SetArchived returns when the playbook is in the state the act asks for already; ErrArchiveStale when the press is
// not after the last change of the state: it was made for a state that is gone.
var (
	ErrArchiveState = errors.New("the playbook is in that archive state already")
	ErrArchiveStale = errors.New("the press is older than the last change of the archive state")
)

// archiveSecond is the second an archive act is kept as in the meta (never 0 for an archive: 0 reads "not archived").
func archiveSecond(at int64) int64 {
	if s := at / 1000; s > 0 {
		return s
	}
	return 1
}

// SourceState is the state of the one source: the last commit imported, the import's status and what the next poll waits for.
type SourceState struct {
	LastSHA  string   `json:"last_sha,omitempty"` // the last commit imported (the baseline of the next compare)
	HeldSHA  string   `json:"held_sha,omitempty"` // the commit whose import is held (history rewound)
	Status   string   `json:"status,omitempty"`   // "ok", "failed" or "held"; "" before the first attempt
	Error    string   `json:"error,omitempty"`    // what failed or why held, without any secret
	At       int64    `json:"at,omitempty"`       // the time of the last attempt
	OKAt     int64    `json:"ok_at,omitempty"`    // the time of the last import that went through
	Fails    int      `json:"fails,omitempty"`    // failed attempts in a row
	NextAt   int64    `json:"next_at,omitempty"`  // the poll does not look before this time
	ETag     string   `json:"etag,omitempty"`     // of the ref's last answer
	Problems []string `json:"problems,omitempty"` // playbooks of the last commit that were not taken, and why
	// CardTries counts the failed tries to order the agreement card of a version ("name/n"): a few are made, then the page says it was given up
	CardTries map[string]int `json:"card_tries,omitempty"`
}

// ImportItem is one playbook of a commit: the version as built from the tree, and where it lives.
type ImportItem struct {
	Version  Version
	Path     string
	Category string
}

// CommitImport is everything one commit gives, written in one step or not at all: the contents, the versions, the marks of the names
// that are gone, the commit's own row (a commit is imported once) and the state after it.
type CommitImport struct {
	SHA     string
	At      int64
	By      string // the account the versions are shared by (the plugin's bot)
	Items   []ImportItem
	Blobs   map[string][]byte
	Present []string // every name the tree holds, also those that were not taken: those are not gone
	State   SourceState
	// Base is the commit the decision to import was made against (the baseline the comparison read). With CheckBase the store looks at the
	// baseline again in the step that writes, and a baseline that moved meanwhile (another node imported) writes nothing: Moved.
	Base      string
	CheckBase bool
	// Force imports a commit that was imported before, to make its content the current version (an administrator's re-import, or a ref
	// that came back to it): a playbook whose latest version already has that content gets no version, so it is no second import of anything.
	Force bool
}

// CreatedVersion is a version an import made.
type CreatedVersion struct {
	Name string
	N    int
}

// CommitResult says what an import did. Dup: the commit was imported before and nothing was written.
type CommitResult struct {
	Dup       bool
	Moved     bool // the baseline was not the one the decision was made against: nothing was written, decide again
	Created   []CreatedVersion
	Conflicts []string // names that belong to a shared playbook: not taken
	Gone      []string // names marked gone from the repository by this commit
}

// GitStore is the part of Store that a source needs.
type GitStore interface {
	// ImportCommit writes a commit in one step. A commit that is imported already (its sha is a key) is Dup and writes nothing, whatever
	// reaches the store at the same moment: one commit, one import. A name that is not from git is not taken (Conflicts); a playbook
	// whose content equals its latest version's gets no version; a name that is not Present is marked gone, a name that is back is not.
	ImportCommit(c CommitImport) (CommitResult, error)
	CommitImported(sha string) (bool, error)
	SourceState() (SourceState, error)
	SetSourceState(s SourceState) error
	// PlaybookMeta is ErrNotFound for a name the store does not know. PlaybookMetas lists every name.
	PlaybookMeta(name string) (PlaybookMeta, error)
	PlaybookMetas() (map[string]PlaybookMeta, error)
	// SetArchived archives the playbook or brings it back on a press, in one atomic step: ErrNotFound for a name the store does not know,
	// ErrRecordUsed when that press, or another press of the same card, gave an archive act before (a refused act burns nothing),
	// ErrArchiveState when the playbook is in the state asked for, ErrArchiveStale when the press is not after the last change of the state.
	// The time of every change is kept, a return too. The history of the playbook is never touched.
	SetArchived(act ArchiveAct) error
	// SetArchivedBatch does the same for a list of names on one press, in one atomic step (`act.Playbook` is not read): every name changes
	// or none. A name in the state asked already is skipped (`skipped`, the others `done`, both in the order of `names`). ErrNotFound and
	// ErrArchiveStale name the name; ErrArchiveState — every one is in the state already. A refused act burns nothing.
	SetArchivedBatch(act ArchiveAct, names []string) (done, skipped []string, err error)
	// SetVersionCard keeps the agreement card ordered for a version; VersionOfCard reads it back (ErrNotFound for any other post).
	SetVersionCard(playbook string, n int, card string) error
	VersionOfCard(card string) (playbook string, n int, err error)
	// OpenAgreeCards lists the agreement cards of versions from git that wait for a press: the latest version of a playbook that has a card
	// and no agreement yet, oldest first.
	OpenAgreeCards() ([]OpenAgree, error)
}

// OpenAgree is the agreement card of a version from git that nobody has pressed yet.
type OpenAgree struct {
	Playbook string
	N        int
	Card     string
	At       int64 // when the version was imported
}

// archiveMark is the MemoryStore's archive mark of a playbook.
type archiveMark struct {
	at, changed int64
	by          string
}

// memGit is the MemoryStore's part of it.
type memGit struct {
	meta     map[string]PlaybookMeta
	imported map[string]bool
	state    SourceState
}

func (m *MemoryStore) ImportCommit(c CommitImport) (CommitResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res CommitResult
	if m.git.imported[c.SHA] && !c.Force {
		res.Dup = true
		return res, nil
	}
	if c.CheckBase && m.git.state.LastSHA != c.Base {
		res.Moved = true
		return res, nil
	}
	if m.git.meta == nil {
		m.git.meta, m.git.imported = map[string]PlaybookMeta{}, map[string]bool{}
	}
	for sha, data := range c.Blobs {
		if _, ok := m.blobs[sha]; !ok {
			m.blobs[sha] = append([]byte(nil), data...)
		}
	}
	for _, it := range c.Items {
		v := it.Version
		name := v.Playbook
		if _, shared := m.owners[name]; shared && m.git.meta[name].Source != SourceGit {
			res.Conflicts = append(res.Conflicts, name)
			continue
		}
		v.Files = sortedFiles(v.Files)
		v.SharedBy, v.SharedAt, v.SourceSHA, v.SourcePath = c.By, c.At, c.SHA, it.Path
		blobOf := func(sha string) ([]byte, error) {
			b, ok := m.blobs[sha]
			if !ok {
				return nil, ErrNotFound
			}
			return b, nil
		}
		digest, flexible, derr := digestAndFlexibleOfVersion(v, blobOf) // an allowed edit of a flexible playbook keeps the agreement (D5)
		if derr != nil {
			return res, fmt.Errorf("the playbook %s cannot be imported: %w", name, derr)
		}
		m.git.meta[name] = PlaybookMeta{Name: name, Source: SourceGit, Category: it.Category, SourcePath: it.Path}
		if _, ok := m.owners[name]; !ok {
			m.owners[name] = c.By
		}
		vs := m.versions[name]
		if len(vs) > 0 && sameContent(vs[len(vs)-1], v) {
			continue
		}
		v.N = len(vs) + 1
		m.versions[name] = append(vs, v)
		for i := range m.agreed[name] { // a new version ends the agreement of the earlier one, unless a flexible version has the same digest
			if a := &m.agreed[name][i]; a.EndedAt == 0 && (!flexible || a.Digest != digest) {
				a.EndedAt, a.EndedWhy = c.At, "version "+strconv.Itoa(v.N)+" was imported from git"
			}
		}
		res.Created = append(res.Created, CreatedVersion{Name: name, N: v.N})
	}
	present := map[string]bool{}
	for _, n := range c.Present {
		present[n] = true
	}
	for name, meta := range m.git.meta {
		if meta.Source == SourceGit && meta.GoneAt == 0 && !present[name] {
			meta.GoneAt = c.At
			m.git.meta[name] = meta
			res.Gone = append(res.Gone, name)
		}
	}
	sort.Strings(res.Gone)
	m.git.imported[c.SHA] = true
	m.git.state = c.State
	return res, nil
}

func (m *MemoryStore) CommitImported(sha string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.git.imported[sha], nil
}

func (m *MemoryStore) SourceState() (SourceState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.git.state, nil
}

func (m *MemoryStore) SetSourceState(s SourceState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.git.state = s
	return nil
}

func (m *MemoryStore) PlaybookMeta(name string) (PlaybookMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if meta, ok := m.git.meta[name]; ok {
		return m.withArchive(meta), nil
	}
	if _, ok := m.owners[name]; ok {
		return m.withArchive(PlaybookMeta{Name: name}), nil
	}
	return PlaybookMeta{}, ErrNotFound
}

// withArchive puts the archive mark the store keeps apart (an import rewrites the meta of a name, never the mark) into a meta.
func (m *MemoryStore) withArchive(meta PlaybookMeta) PlaybookMeta {
	if a, ok := m.archive[meta.Name]; ok {
		meta.ArchivedAt, meta.ArchivedBy, meta.ArchiveChangedAt = a.at, a.by, a.changed
	}
	return meta
}

func (m *MemoryStore) SetArchivedBatch(a ArchiveAct, names []string) (done, skipped []string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.actRecords[a.Record] || (a.Card != "" && m.actCards[a.Card]) {
		return nil, nil, ErrRecordUsed
	}
	changed := map[string]bool{}
	for _, name := range names {
		if _, ok := m.owners[name]; !ok {
			return nil, nil, fmt.Errorf("%s: %w", name, ErrNotFound)
		}
		cur := m.archive[name]
		if a.On == (cur.at != 0) {
			continue
		}
		if a.PressAt <= cur.changed {
			return nil, nil, fmt.Errorf("%s: %w", name, ErrArchiveStale)
		}
		changed[name] = true
	}
	done, skipped = splitNames(names, changed)
	if len(done) == 0 {
		return nil, nil, ErrArchiveState
	}
	if m.actRecords == nil {
		m.actRecords, m.actCards = map[string]bool{}, map[string]bool{}
	}
	if m.archive == nil {
		m.archive = map[string]archiveMark{}
	}
	m.actRecords[a.Record], m.actCards[a.Card] = true, true
	mark := archiveMark{changed: a.At}
	if a.On {
		mark.at, mark.by = archiveSecond(a.At), a.By
	}
	for _, name := range done {
		m.archive[name] = mark
	}
	return done, skipped, nil
}

func (m *MemoryStore) SetArchived(a ArchiveAct) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.owners[a.Playbook]; !ok {
		return ErrNotFound
	}
	if m.actRecords[a.Record] || (a.Card != "" && m.actCards[a.Card]) {
		return ErrRecordUsed
	}
	cur := m.archive[a.Playbook]
	switch {
	case a.On == (cur.at != 0):
		return ErrArchiveState
	case a.PressAt <= cur.changed:
		return ErrArchiveStale
	}
	if m.actRecords == nil {
		m.actRecords, m.actCards = map[string]bool{}, map[string]bool{}
	}
	if m.archive == nil {
		m.archive = map[string]archiveMark{}
	}
	m.actRecords[a.Record], m.actCards[a.Card] = true, true
	mark := archiveMark{changed: a.At}
	if a.On {
		mark.at, mark.by = archiveSecond(a.At), a.By
	}
	m.archive[a.Playbook] = mark
	return nil
}

func (m *MemoryStore) PlaybookMetas() (map[string]PlaybookMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]PlaybookMeta{}
	for name := range m.owners {
		out[name] = m.withArchive(PlaybookMeta{Name: name})
	}
	for name, meta := range m.git.meta {
		out[name] = m.withArchive(meta)
	}
	return out, nil
}

func (m *MemoryStore) SetVersionCard(playbook string, n int, card string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	vs := m.versions[playbook]
	if n < 1 || n > len(vs) {
		return ErrNotFound
	}
	vs[n-1].SourceCard = card
	return nil
}

func (m *MemoryStore) OpenAgreeCards() ([]OpenAgree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []OpenAgree
	for name, vs := range m.versions {
		if len(vs) == 0 {
			continue
		}
		v := vs[len(vs)-1]
		if v.SourceCard == "" {
			continue
		}
		agreed := false
		for _, a := range m.agreed[name] {
			if a.Version == v.N {
				agreed = true
			}
		}
		if !agreed {
			out = append(out, OpenAgree{Playbook: name, N: v.N, Card: v.SourceCard, At: v.SharedAt})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].At < out[j].At || (out[i].At == out[j].At && out[i].Playbook < out[j].Playbook)
	})
	return out, nil
}

func (m *MemoryStore) VersionOfCard(card string) (string, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if card == "" {
		return "", 0, ErrNotFound
	}
	for name, vs := range m.versions {
		for _, v := range vs {
			if v.SourceCard == card {
				return name, v.N, nil
			}
		}
	}
	return "", 0, ErrNotFound
}

// ── SQL ───────────────────────────────────────────────────────────────────────────────────────────────────────────────────

func (s *SQLStore) ImportCommit(c CommitImport) (CommitResult, error) {
	var res CommitResult
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	// One import at a time: a webhook and a poll (on this node or another) that meet the same commit are told apart here.
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('aipb_import'))"); err != nil {
		return res, err
	}
	var one int
	switch err := tx.QueryRow("SELECT 1 FROM aipb_import WHERE sha = $1", c.SHA).Scan(&one); err {
	case nil:
		if !c.Force {
			res.Dup = true
			return res, nil
		}
	case sql.ErrNoRows:
	default:
		return res, err
	}
	if c.CheckBase {
		var body string
		var cur SourceState
		switch err := tx.QueryRow("SELECT body FROM aipb_source_state WHERE id = 1").Scan(&body); err {
		case nil:
			if err := json.Unmarshal([]byte(body), &cur); err != nil {
				return res, err
			}
		case sql.ErrNoRows:
		default:
			return res, err
		}
		if cur.LastSHA != c.Base {
			res.Moved = true
			return res, nil
		}
	}
	for sha, data := range c.Blobs {
		if _, err := tx.Exec("INSERT INTO aipb_blob (sha256, bytes) VALUES ($1, $2) ON CONFLICT (sha256) DO NOTHING", sha, data); err != nil {
			return res, err
		}
	}
	for _, it := range c.Items {
		v := it.Version
		name := v.Playbook
		if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_version:"+name); err != nil {
			return res, err
		}
		if _, err := tx.Exec("INSERT INTO aipb_playbook (name, created_by, created_at, source) VALUES ($1, $2, $3, $4) ON CONFLICT (name) DO NOTHING",
			name, c.By, c.At, SourceGit); err != nil {
			return res, err
		}
		var source string
		if err := tx.QueryRow("SELECT source FROM aipb_playbook WHERE name = $1", name).Scan(&source); err != nil {
			return res, err
		}
		if source != SourceGit {
			res.Conflicts = append(res.Conflicts, name)
			continue
		}
		if _, err := tx.Exec("UPDATE aipb_playbook SET category = $2, source_path = $3, gone_at = 0 WHERE name = $1", name, it.Category, it.Path); err != nil {
			return res, err
		}
		var latest int
		if err := tx.QueryRow("SELECT COALESCE(MAX(n), 0) FROM aipb_version WHERE playbook = $1", name).Scan(&latest); err != nil {
			return res, err
		}
		v.Files = sortedFiles(v.Files)
		if latest > 0 {
			last, err := loadVersion(tx, name, latest)
			if err != nil {
				return res, err
			}
			if sameContent(last, v) {
				continue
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
			return res, fmt.Errorf("the playbook %s cannot be imported: %w", name, derr)
		}
		n := latest + 1
		if _, err := tx.Exec("INSERT INTO aipb_version (playbook, n, text, text_sha, structure, shared_by, shared_at, source_sha, source_path) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)",
			name, n, v.Text, v.TextSHA, v.Structure, c.By, c.At, c.SHA, it.Path); err != nil {
			return res, err
		}
		for _, f := range v.Files {
			if _, err := tx.Exec("INSERT INTO aipb_version_file (playbook, n, key, path, sha256, exec) VALUES ($1, $2, $3, $4, $5, $6)",
				name, n, f.Key, f.Path, f.SHA256, f.Exec); err != nil {
				return res, err
			}
		}
		if flexible {
			if _, err := tx.Exec("UPDATE aipb_agreement SET ended_at = $1, ended_why = $2 WHERE playbook = $3 AND ended_at = 0 AND digest <> $4",
				c.At, "version "+strconv.Itoa(n)+" was imported from git", name, digest); err != nil {
				return res, err
			}
		} else if _, err := tx.Exec("UPDATE aipb_agreement SET ended_at = $1, ended_why = $2 WHERE playbook = $3 AND ended_at = 0",
			c.At, "version "+strconv.Itoa(n)+" was imported from git", name); err != nil {
			return res, err
		}
		res.Created = append(res.Created, CreatedVersion{Name: name, N: n})
	}
	present := map[string]bool{}
	for _, n := range c.Present {
		present[n] = true
	}
	rows, err := tx.Query("SELECT name FROM aipb_playbook WHERE source = $1 AND gone_at = 0", SourceGit)
	if err != nil {
		return res, err
	}
	var live []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return res, err
		}
		live = append(live, name)
	}
	rows.Close()
	for _, name := range live {
		if !present[name] {
			if _, err := tx.Exec("UPDATE aipb_playbook SET gone_at = $2 WHERE name = $1", name, c.At); err != nil {
				return res, err
			}
			res.Gone = append(res.Gone, name)
		}
	}
	sort.Strings(res.Gone)
	record := "INSERT INTO aipb_import (sha, at, created) VALUES ($1, $2, $3)"
	if c.Force { // the commit's row exists when it is taken again
		record += " ON CONFLICT (sha) DO UPDATE SET at = EXCLUDED.at"
	}
	if _, err := tx.Exec(record, c.SHA, c.At, len(res.Created)); err != nil {
		return res, err
	}
	if err := putSourceState(tx, c.State); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func putSourceState(x execer, st SourceState) error {
	body, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = x.Exec("INSERT INTO aipb_source_state (id, body) VALUES (1, $1) ON CONFLICT (id) DO UPDATE SET body = EXCLUDED.body", string(body))
	return err
}

func (s *SQLStore) CommitImported(sha string) (bool, error) {
	var one int
	switch err := s.db.QueryRow("SELECT 1 FROM aipb_import WHERE sha = $1", sha).Scan(&one); err {
	case nil:
		return true, nil
	case sql.ErrNoRows:
		return false, nil
	default:
		return false, err
	}
}

func (s *SQLStore) SourceState() (SourceState, error) {
	var body string
	switch err := s.db.QueryRow("SELECT body FROM aipb_source_state WHERE id = 1").Scan(&body); err {
	case nil:
	case sql.ErrNoRows:
		return SourceState{}, nil
	default:
		return SourceState{}, err
	}
	var st SourceState
	return st, json.Unmarshal([]byte(body), &st)
}

func (s *SQLStore) SetSourceState(st SourceState) error { return putSourceState(s.db, st) }

func (s *SQLStore) PlaybookMeta(name string) (PlaybookMeta, error) {
	m := PlaybookMeta{Name: name}
	err := s.db.QueryRow("SELECT source, category, source_path, gone_at, archived_at, archived_by, archive_changed_at FROM aipb_playbook WHERE name = $1", name).Scan(&m.Source, &m.Category, &m.SourcePath, &m.GoneAt, &m.ArchivedAt, &m.ArchivedBy, &m.ArchiveChangedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PlaybookMeta{}, ErrNotFound
	}
	return m, err
}

func (s *SQLStore) PlaybookMetas() (map[string]PlaybookMeta, error) {
	rows, err := s.db.Query("SELECT name, source, category, source_path, gone_at, archived_at, archived_by, archive_changed_at FROM aipb_playbook")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PlaybookMeta{}
	for rows.Next() {
		var m PlaybookMeta
		if err := rows.Scan(&m.Name, &m.Source, &m.Category, &m.SourcePath, &m.GoneAt, &m.ArchivedAt, &m.ArchivedBy, &m.ArchiveChangedAt); err != nil {
			return nil, err
		}
		out[m.Name] = m
	}
	return out, rows.Err()
}

func (s *SQLStore) SetArchivedBatch(a ArchiveAct, names []string) (done, skipped []string, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	res, err := tx.Exec("INSERT INTO aipb_act (record, kind, subject, at, card, actor) VALUES ($1, 'archive', $2, $3, $4, $5) ON CONFLICT DO NOTHING",
		a.Record, strings.Join(names, ","), a.At, a.Card, a.By)
	if err != nil {
		return nil, nil, err
	}
	if k, err := res.RowsAffected(); err == nil && k == 0 {
		return nil, nil, ErrRecordUsed
	}
	var at int64
	by := a.By
	if a.On {
		at = archiveSecond(a.At)
	} else {
		by = ""
	}
	changed := map[string]bool{}
	sorted := slices.Sorted(slices.Values(names)) // the rows are taken in one order, so two lists at once cannot lock each other up
	for _, name := range sorted {
		res, err = tx.Exec("UPDATE aipb_playbook SET archived_at = $2, archived_by = $3, archive_changed_at = $4 WHERE name = $1 AND (archived_at <> 0) <> $5::boolean AND archive_changed_at < $6",
			name, at, by, a.At, a.On, a.PressAt)
		if err != nil {
			return nil, nil, err
		}
		if k, err := res.RowsAffected(); err == nil && k > 0 {
			changed[name] = true
			continue
		}
		var archived bool
		switch err := tx.QueryRow("SELECT archived_at <> 0 FROM aipb_playbook WHERE name = $1", name).Scan(&archived); {
		case errors.Is(err, sql.ErrNoRows):
			return nil, nil, fmt.Errorf("%s: %w", name, ErrNotFound)
		case err != nil:
			return nil, nil, err
		case archived != a.On:
			return nil, nil, fmt.Errorf("%s: %w", name, ErrArchiveStale)
		}
	}
	done, skipped = splitNames(names, changed)
	if len(done) == 0 {
		return nil, nil, ErrArchiveState
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return done, skipped, nil
}

// splitNames is the names that changed and the ones that did not, each in the order of the list.
func splitNames(names []string, changed map[string]bool) (done, skipped []string) {
	done, skipped = []string{}, []string{}
	for _, n := range names {
		if changed[n] {
			done = append(done, n)
		} else {
			skipped = append(skipped, n)
		}
	}
	return done, skipped
}

func (s *SQLStore) SetArchived(a ArchiveAct) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// the press and its card are burnt first: two presses at once on one card meet on the keys, and a refusal below rolls the burn back
	res, err := tx.Exec("INSERT INTO aipb_act (record, kind, subject, at, card, actor) VALUES ($1, 'archive', $2, $3, $4, $5) ON CONFLICT DO NOTHING",
		a.Record, a.Playbook, a.At, a.Card, a.By)
	if err != nil {
		return err
	}
	if k, err := res.RowsAffected(); err == nil && k == 0 {
		return ErrRecordUsed
	}
	var at int64
	by := a.By
	if a.On {
		at = archiveSecond(a.At)
	} else {
		by = "" // it is archived by no one now; the act's own row keeps who brought it back
	}
	// the state is checked in the write itself: a second change at once waits for the first and then finds the state it asks for
	res, err = tx.Exec("UPDATE aipb_playbook SET archived_at = $2, archived_by = $3, archive_changed_at = $4 WHERE name = $1 AND (archived_at <> 0) <> $5::boolean AND archive_changed_at < $6",
		a.Playbook, at, by, a.At, a.On, a.PressAt)
	if err != nil {
		return err
	}
	if k, err := res.RowsAffected(); err == nil && k == 0 {
		var archived bool
		switch err := tx.QueryRow("SELECT archived_at <> 0 FROM aipb_playbook WHERE name = $1", a.Playbook).Scan(&archived); {
		case errors.Is(err, sql.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case archived == a.On:
			return ErrArchiveState
		}
		return ErrArchiveStale
	}
	return tx.Commit()
}

func (s *SQLStore) SetVersionCard(playbook string, n int, card string) error {
	res, err := s.db.Exec("UPDATE aipb_version SET source_card = $3 WHERE playbook = $1 AND n = $2", playbook, n, card)
	if err != nil {
		return err
	}
	if k, err := res.RowsAffected(); err == nil && k == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLStore) OpenAgreeCards() ([]OpenAgree, error) {
	rows, err := s.db.Query(`SELECT v.playbook, v.n, v.source_card, v.shared_at FROM aipb_version v
		WHERE v.source_card <> '' AND v.n = (SELECT max(n) FROM aipb_version WHERE playbook = v.playbook)
		AND NOT EXISTS (SELECT 1 FROM aipb_agreement a WHERE a.playbook = v.playbook AND a.version = v.n)
		ORDER BY v.shared_at, v.playbook`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpenAgree{}
	for rows.Next() {
		var c OpenAgree
		if err := rows.Scan(&c.Playbook, &c.N, &c.Card, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *SQLStore) VersionOfCard(card string) (string, int, error) {
	if card == "" {
		return "", 0, ErrNotFound
	}
	var name string
	var n int
	err := s.db.QueryRow("SELECT playbook, n FROM aipb_version WHERE source_card = $1", card).Scan(&name, &n)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrNotFound
	}
	return name, n, err
}
