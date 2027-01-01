package main

import (
	"errors"
	"reflect"
	"sort"
	"strconv"
	"sync"
)

// ErrNotFound is what a Store returns for a playbook, a version or a blob it does not hold.
var ErrNotFound = errors.New("not found")

// ErrForbidden is what AddVersion returns when the account may not publish to the name.
var ErrForbidden = errors.New("forbidden")

// FileRef names one file of a version: its key in the plan, its path, the executable bit and the content by sha256.
type FileRef struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	Exec   bool   `json:"exec"`
	SHA256 string `json:"sha256"`
	// Size is the length of the copy in bytes; the version route fills it in, a store does not keep it in the reference.
	Size int `json:"size"`
}

// Version is one share of a playbook: the expanded text and the files it consists of.
type Version struct {
	Playbook string `json:"playbook"`
	N        int    `json:"n"`
	Text     string `json:"text"`
	TextSHA  string `json:"text_sha"`
	// Structure is the parsed plan as the publisher sent it, kept as text; it only lays out the steps (stage 2 parses
	// the text itself) and never decides anything.
	Structure string    `json:"structure"`
	SharedBy  string    `json:"shared_by"`
	SharedAt  int64     `json:"shared_at"`
	Files     []FileRef `json:"files"`
	// SourceSHA and SourcePath say where a version from git was read: the commit and the folder of the playbook in the repository
	// (empty for a share). SourceCard is the agreement card the plugin ordered for it (empty: none, or a share).
	SourceSHA  string `json:"source_sha,omitempty"`
	SourcePath string `json:"source_path,omitempty"`
	SourceCard string `json:"-"`
}

// ErrStale is what AddAgreement returns when the version it is for is not the latest one any more.
var ErrStale = errors.New("not the latest version")

// ErrRecordUsed is what AddAgreement returns for an edge record that already gave an agreement: one record, one agreement.
var ErrRecordUsed = errors.New("record already used")

// ErrAlreadyAgreed is what AddAgreement returns when the version already has an agreement.
var ErrAlreadyAgreed = errors.New("already agreed")

// Agreement is the person's agreement to one version of a playbook, with the proof it stands on: the edge's press record and the
// card it names. Entries are the files the agreement is of (key, path, executable bit, sha256), which a client compares with its
// checkout. An agreement ends when a later version is shared; it is never edited otherwise.
type Agreement struct {
	Playbook     string    `json:"playbook"`
	Version      int       `json:"version"`
	Digest       string    `json:"digest"`
	Entries      []FileRef `json:"entries"`
	TextSHA      string    `json:"text_sha"`
	AgreedBy     string    `json:"agreed_by"`      // the id of the account that pressed
	AgreedByName string    `json:"agreed_by_name"` // its login, as read when the agreement was taken
	AgreedAt     int64     `json:"agreed_at"`
	Via          string    `json:"via"`
	Record       string    `json:"record"`
	Card         string    `json:"card"`
	Requester    string    `json:"requester"`
	EndedAt      int64     `json:"ended_at,omitempty"`
	EndedWhy     string    `json:"ended_why,omitempty"`
}

// Standing is the standing agreement of a concept: the person's press on the edge card that gives it, for the digest of the concept,
// its includes and its files (design.md, Decision 30; D63: a term, a withdraw card in the thread and an id). It is withdrawn by a
// version that changes any of them, by an `off` card, or ends by itself when its term runs out.
type Standing struct {
	ID           int64  `json:"id,omitempty"`
	Playbook     string `json:"playbook"`
	Digest       string `json:"digest"`
	GivenBy      string `json:"given_by"` // the login of the person who pressed
	GivenAt      int64  `json:"given_at"`
	Record       string `json:"record"`
	Card         string `json:"card"`
	TermSecs     int64  `json:"term_secs,omitempty"`
	Term         string `json:"term,omitempty"`  // the term as a duration label, derived from TermSecs
	Until        int64  `json:"until,omitempty"` // GivenAt + TermSecs, derived
	WithdrawCard string `json:"withdraw_card,omitempty"`
	WithdrawnAt  int64  `json:"withdrawn_at,omitempty"`
	WithdrawnWhy string `json:"withdrawn_why,omitempty"`
	State        string `json:"state,omitempty"` // active | expired | withdrawn, read at the moment of the answer
}

// fillStanding sets what a Standing derives from its term: the label and the moment it ends.
func fillStanding(s *Standing) {
	if s.TermSecs > 0 {
		s.Term, s.Until = TermText(s.TermSecs), s.GivenAt+s.TermSecs
	}
}

// standingExpired says the term of the agreement has run out by this moment.
func standingExpired(s *Standing, now int64) bool {
	return s.TermSecs > 0 && s.GivenAt+s.TermSecs <= now
}

// standingState is the state of a standing row at `now`: active, expired (its term ended) or withdrawn.
func standingState(s Standing, now int64) string {
	if s.WithdrawnAt != 0 {
		if s.WithdrawnWhy == "term ended" {
			return "expired"
		}
		return "withdrawn"
	}
	if standingExpired(&s, now) {
		return "expired"
	}
	return "active"
}

// StandingCard is a card the plugin ordered for the standing agreement of a playbook: a consent card (`on`) or a withdrawal card
// (`off`), in the playbook's thread. A press on it is read through the edge's record and applied by the plugin (D63).
type StandingCard struct {
	Card     string `json:"card"`
	Playbook string `json:"playbook"`
	Digest   string `json:"digest"`
	State    string `json:"state"` // "on" | "off": the act the card orders
	Thread   string `json:"thread"`
	Channel  string `json:"channel"`
	At       int64  `json:"at"`
}

// ErrStandingGiven is what AddStanding returns for a digest that has an active standing agreement already.
var ErrStandingGiven = errors.New("the standing agreement is given already")

// Grant is the right of a role to run a set of playbooks for a term (D64): the set is a folder glob, a tag or a list of
// names, kept as a snapshot of the playbook names and the digests of the concepts the set had when the right was given. An
// edit of a playbook takes it out of the set: its digest is no longer the snapshot's.
type Grant struct {
	ID           int64       `json:"id,omitempty"`
	Role         string      `json:"role"`
	Kind         string      `json:"kind"` // folder | tag | names
	Value        string      `json:"value"`
	GivenBy      string      `json:"given_by"` // the login of the person who pressed
	GivenAt      int64       `json:"given_at"`
	Record       string      `json:"record"`
	Card         string      `json:"card"`
	WithdrawCard string      `json:"withdraw_card,omitempty"`
	WithdrawnAt  int64       `json:"withdrawn_at,omitempty"`
	WithdrawnWhy string      `json:"withdrawn_why,omitempty"`
	TermSecs     int64       `json:"term_secs,omitempty"`
	Term         string      `json:"term,omitempty"`  // the term as written (derived when empty)
	Until        int64       `json:"until,omitempty"` // GivenAt + TermSecs, derived
	State        string      `json:"state,omitempty"` // active | expired | withdrawn, read at the moment of the answer
	Items        []GrantItem `json:"items,omitempty"`
}

// GrantItem is one playbook of a grant's snapshot: its name, the digest of its concept and its title.
type GrantItem struct {
	Playbook string `json:"playbook"`
	Digest   string `json:"digest"`
	Title    string `json:"title"`
	// N is the number of the version the digest was read from; 0 for a grant given before it was kept (and for the SQL store, which keeps no
	// column for it until a migration adds one).
	N int `json:"n,omitempty"`
	// flexible: the playbook's version is of a flexible agreement mode (read when the snapshot is taken; not kept)
	flexible bool
	// draft: the playbook's version is of a draft agreement mode, with its frame (read when the snapshot is taken; not kept)
	draft bool
	frame *DraftFrame
}

// GrantCard is a card the plugin ordered for a grant: a consent card (`on`) or a withdrawal card (`off`), in a thread. The
// snapshot digest (SetDigest) and the term are kept on it so that a press is checked against them.
type GrantCard struct {
	Card      string `json:"card"`
	GrantID   int64  `json:"grant_id"`
	Role      string `json:"role"`
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	State     string `json:"state"` // "on" | "off"
	SetDigest string `json:"set_digest,omitempty"`
	TermSecs  int64  `json:"term_secs,omitempty"`
	Term      string `json:"term,omitempty"`
	Thread    string `json:"thread"`
	Channel   string `json:"channel"`
	At        int64  `json:"at"`
}

// ErrGrantGiven is what AddGrant returns for a role that has an active grant for the same selector already.
var ErrGrantGiven = errors.New("the grant is given already")

// RequestLimit is the limit of autorun runs per period (design.md, Decision 20), judged where the run is made so that parallel requests
// cannot pass it together. The limit counts runs of trigger `autorun` of the playbook that took place (began: `go_at`) after Since.
type RequestLimit struct {
	Max    int
	Since  int64
	Repeat int64 // seconds: no new autorun run of the playbook after one started on its own (0 — no repeat)
}

// LimitError is what CreateRequest returns when the limit is reached: N runs took place in the window.
type LimitError struct{ N int }

func (e LimitError) Error() string { return "the limit of runs per period is reached" }

// RepeatError is what CreateRequest returns when a run the playbook started on its own is inside the repeat window: its id and start.
type RepeatError struct {
	Run string
	At  int64
}

func (e RepeatError) Error() string {
	return "the playbook started a run on its own inside the repeat window"
}

// TransitCtx is everything one decision of a run's state reads, as it stands in the step that writes: the run, its events, the
// agreements and standing agreements of its playbook and, for a run that names a lock, the other runs on that lock — those that hold
// it (running) and those that wait for it (queued, in the order of the presses or requests).
type TransitCtx struct {
	Run        Run
	Events     []RunEvent
	Agreements []Agreement
	Standings  []Standing
	Grants     []Grant // the grants of the run's role, with their items: its authority when the run is under a grant (D64)
	Holders    []Run
	Queue      []Run
	Clocks     []Clock // the rows of the run
}

// Transition is what a decision gives: lines to append to the run's journal (their Seq is set by the store; they are stored even
// when the decision also returns an error, as the record of a refusal) and the run as it is to be after it (nil: unchanged; only
// its state, version, digest, lock, go card, press, queue time, thread and authority are taken).
type Transition struct {
	Events []RunEvent
	Next   *Run
	// Clocks are rows to make in the same step (a row whose key exists is left as it is), Cancel the rows to remove.
	Clocks []Clock
	Cancel []ClockCancel
}

// Store is everything the plugin needs from storage. The production implementation is SQL on the plugin API's database
// handle; the plugin key-value store is the fallback. Contents are kept once per sha256.
type Store interface {
	// PutBlob stores content under its sha256; storing it again changes nothing.
	PutBlob(sha string, data []byte) error
	Blob(sha string) ([]byte, error)
	// BlobSize is the length of a stored copy, without reading it.
	BlobSize(sha string) (int, error)
	// Owner is the owner of a playbook name, or ErrNotFound when nobody has published it.
	Owner(playbook string) (string, error)
	// AddVersion stores v as the next version of its playbook, unless its text and files equal the latest version: then
	// nothing is stored and the latest number comes back with created false. v.N is ignored. The first version of a name
	// makes v.SharedBy its owner; may is asked with the owner (the new one included) and a false answer stores nothing and
	// returns ErrForbidden. The claim of the name, the check and the write are one step: a failed first version leaves the
	// name unclaimed, and two accounts publishing a new name at the same moment end with one owner.
	AddVersion(v Version, may func(owner string) bool) (n int, created bool, err error)
	Version(playbook string, n int) (Version, error)
	// Versions lists the versions of a playbook, oldest first.
	Versions(playbook string) ([]Version, error)
	Playbooks() ([]string, error)
	// LatestVersions is the number of the latest version of every playbook, in one read that loads no text.
	LatestVersions() (map[string]int, error)
	// AddAgreement stores a as the agreement of its version in one step with the checks that must not race: the version is the
	// latest (ErrStale), the version has no agreement yet (ErrAlreadyAgreed) and the record gave none before, for any playbook
	// (ErrRecordUsed).
	AddAgreement(a Agreement) error
	// Agreements lists the agreements of a playbook, oldest first, the ended ones too.
	Agreements(playbook string) ([]Agreement, error)
	// AddRunEvents appends a batch of a run's events (consecutive seq) in one step. A run that does not exist is made, with
	// `by` and `at` as its starter and time; a seq below the count stored must equal the stored event (else RunConflict, nothing
	// is stored), the next seq is stored, one beyond it is RunGap. A run of another playbook is ErrRunOther. Version is the
	// first batch's and never changes. Every new event carries `by` as the account that sent it. Events are never changed or removed. Returns the next seq the run expects.
	AddRunEvents(playbook, run string, version int, by string, at int64, evs []RunEvent) (next int, err error)
	// Run is the head of a run, or ErrNotFound.
	Run(id string) (Run, error)
	// Runs lists the runs of a playbook (all of them when the name is empty), newest first, at most limit of them (all when 0).
	Runs(playbook string, limit int) ([]Run, error)
	// RunsPage is one page of the runs of a playbook (all when the name is empty) and how many there are in all: the runs that stand first,
	// then the newest. It reads the run rows only, never their events.
	RunsPage(playbook string, offset, limit int) ([]Run, int, error)
	// RunCounts is how many runs each playbook has.
	RunCounts() (map[string]int, error)
	// RunNeighbours are the runs of a playbook that began just before (prev) and just after (next) the run `id` that began at `at`, in the order
	// Runs lists them (newest first, the id settling runs of one second); "" for none. It reads no events.
	RunNeighbours(playbook, id string, at int64) (prev, next string, err error)
	// RunFolds is what the list kept of the fold of each run of a playbook (all when the name is empty), keyed by run id; it reads no events.
	RunFolds(playbook string) (map[string]RunFold, error)
	// SaveRunFolds keeps the folds the list has just computed.
	SaveRunFolds(folds map[string]RunFold) error
	// EventsOfRuns lists the events of several runs at once, in seq order, keyed by run id.
	EventsOfRuns(ids []string) (map[string][]RunEvent, error)
	// RunEvents lists a run's events in seq order.
	RunEvents(id string) ([]RunEvent, error)
	// NewPluginRun makes a run that is the plugin's from its first line, with no event yet (ErrTooManyRuns at the limit, an error
	// when the id is taken). `by` and `at` are its starter and time.
	NewPluginRun(playbook, id string, version int, by string, at int64) error
	// AppendMark reads a run's events and decides on them in one step: decide gets the run and its events and returns what to do
	// (a line to append, the state the run is put in, whether the run flips to `plugin`) or an error. A line it returns is
	// stored even when it also returns an error (the record of a refused late mark); its Seq is set here. decide gets the agreements
	// of the run's playbook as they are in the same step, and must not call the store. A run that does not exist is ErrNotFound. Returns the line stored (or the error's own line, see MarkDup).
	AppendMark(id string, at int64, decide func(Run, []RunEvent, []Agreement) (MarkDecision, error)) (RunEvent, error)
	// CreateRequest makes a run in the state its row says (`requested`), with its first line, the request: it is the plugin's from its
	// first line. ErrTooManyRuns at the limit, ErrRunConflict when the id is taken.
	// `limit` is counted in the same step as the insert (under the playbook's lock): at most limit.Max runs of trigger `autorun` of the
	// playbook that took place (began: `go_at`, not declined) after limit.Since, else ErrLimit (zero Max: no limit).
	CreateRequest(r Run, first RunEvent, limit RequestLimit) error
	// Transit decides a change of a run's state in one step, like AppendMark but with the lock's other runs in view; `lock` is the
	// lock the decision is about ("" for none): one writer per lock name, so two runs never both find it free. Returns the run as it
	// is after the decision and the lines stored. A run that does not exist is ErrNotFound.
	Transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error)
	// LockRuns lists the runs that hold or wait for a lock (running or queued), the holders first, the queue in its order.
	LockRuns(lock string) ([]Run, error)
	// RunOfGoCard is the run whose go card is the post, or ErrNotFound.
	RunOfGoCard(card string) (Run, error)
	// AddStanding stores a standing agreement as the next id: a standing agreement whose term ended is closed first (withdrawn_at =
	// its GivenAt, withdrawn_why "term ended"), then a digest that still has an active one is ErrStandingGiven, and a record that gave
	// one before is ErrRecordUsed. It sets ID, Term and Until.
	AddStanding(s *Standing) error
	Standings(playbook string) ([]Standing, error)
	// StandingByID is a standing agreement by its id, or ErrNotFound.
	StandingByID(id int64) (Standing, error)
	// SetStandingWithdrawCard remembers the card that withdraws the standing agreement `id`.
	SetStandingWithdrawCard(id int64, card string) error
	WithdrawStandings(playbook, keep string, at int64, why string) (int, error)
	// RunsOfStanding lists the runs started under the standing agreement `id`, newest first.
	RunsOfStanding(id int64) ([]Run, error)
	// The cards the plugin ordered for a playbook's standing agreement (D63): AddStandingCard keeps one, StandingCardByKey finds one
	// by its card id (ErrNotFound), StandingCards lists the cards of a playbook, DeleteStandingCard forgets one.
	AddStandingCard(c StandingCard) error
	StandingCardByKey(card string) (StandingCard, error)
	StandingCards(playbook string) ([]StandingCard, error)
	DeleteStandingCard(card string) error
	// The grants of a set of playbooks (D64): AddGrant stores a grant with its snapshot items as the next id — an expired
	// grant of the same (role, kind, value) is closed first (withdrawn_at = its GivenAt, withdrawn_why "term ended"), then an
	// active one is ErrGrantGiven, and a record that gave one before is ErrRecordUsed. Grantee lists grants (of one role,
	// or all when role is ""), each with its items, oldest first. GrantByID is one grant with its items, or ErrNotFound.
	AddGrant(g *Grant) error
	Grants(role string) ([]Grant, error)
	GrantByID(id int64) (Grant, error)
	SetGrantWithdrawCard(id int64, card string) error
	WithdrawGrant(id, at int64, why string) (int, error)
	// RunsOfGrant lists the runs begun under the grant `id`, newest first.
	RunsOfGrant(id int64) ([]Run, error)
	// The cards the plugin ordered for grants: AddGrantCard keeps one, GrantCardByKey finds one (ErrNotFound), GrantCards
	// lists the cards of a selector ("" matches any part), DeleteGrantCard forgets one.
	AddGrantCard(c GrantCard) error
	GrantCardByKey(card string) (GrantCard, error)
	GrantCards(role, kind, value string) ([]GrantCard, error)
	DeleteGrantCard(card string) error
	// RunOfStandCard is the run whose stand card is the post, or ErrNotFound.
	RunOfStandCard(card string) (Run, error)

	// The clocks (design.md, Decision 22). DueClocks lists the rows that are due and have not fired, then the rows that fired and whose
	// notice was not delivered, oldest first, at most limit. Clocks lists the rows of a run. FireClock fires one row in one step with its
	// run's decision: the row must still be due and unfired, and a row another node holds is skipped (`FOR UPDATE SKIP LOCKED`); decide
	// must not call the store. A Hold moves the row's due time and fires nothing. Returns whether it fired and what the firing gave.
	// ClockPosted says the notice of a fired row was delivered. NoteTick and LastTick keep the time of the last tick of the plugin;
	// QueuedLocks names the locks that runs wait for.
	DueClocks(now int64, limit int) ([]Clock, error)
	Clocks(run string) ([]Clock, error)
	FireClock(id, now int64, decide func(ClockCtx) (ClockFiring, error)) (bool, ClockFiring, error)
	ClockPosted(id, at int64) error
	NoteTick(at int64) error
	LastTick() (int64, error)
	QueuedLocks() ([]string, error)
	// ClockNotice replaces the notice kept on a fired row (what is still to be said of it: recipients that were told are taken out).
	ClockNotice(id int64, notice string) error
	// The playbooks of a git source (design.md, Decision 27); gitstore.go.
	GitStore
	// The cards ordered for a person's request from the page (Decision 46); orders.go.
	OrderStore
	// The cards that ask to re-agree a run to a newer version (Decision 57); reagree.go.
	ReagreeStore

	// UnclockedRuns lists the runs of the plugin that should have a clock and have none that has not fired: a run waiting for its go with a
	// card, a run that runs or stands. The tick looks at them again (runs older than the clocks, or one whose rows could not be made).
	UnclockedRuns() ([]Run, error)
}

func sortedFiles(files []FileRef) []FileRef {
	out := append([]FileRef(nil), files...)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// sameContent: the text and the files (key, path, executable bit, content) are equal; who shared and when do not count.
func sameContent(a, b Version) bool {
	if a.Text != b.Text || len(a.Files) != len(b.Files) {
		return false
	}
	fa, fb := sortedFiles(a.Files), sortedFiles(b.Files)
	for i := range fa {
		if fa[i] != fb[i] {
			return false
		}
	}
	return true
}

// MemoryStore is the in-memory Store for tests.
type MemoryStore struct {
	mu            sync.Mutex
	blobs         map[string][]byte
	versions      map[string][]Version
	owners        map[string]string
	agreed        map[string][]Agreement
	runs          map[string]*Run
	runEvs        map[string][]RunEvent
	folds         map[string]RunFold
	standing      map[string][]Standing
	nextStanding  int64
	standingCards map[string]StandingCard
	grants        []Grant
	nextGrant     int64
	grantCards    map[string]GrantCard
	clocks        []Clock
	nextClk       int64
	tick          int64
	git           memGit
	// the archive marks of playbooks and the press records that gave an archive act
	archive    map[string]archiveMark
	actRecords map[string]bool
	actCards   map[string]bool
	orders     []Order
	reagrees   []Reagree
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{blobs: map[string][]byte{}, versions: map[string][]Version{}, owners: map[string]string{}, agreed: map[string][]Agreement{},
		runs: map[string]*Run{}, runEvs: map[string][]RunEvent{}, standing: map[string][]Standing{}, standingCards: map[string]StandingCard{},
		grantCards: map[string]GrantCard{}}
}

func (m *MemoryStore) PutBlob(sha string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.blobs[sha]; !ok {
		m.blobs[sha] = append([]byte(nil), data...)
	}
	return nil
}

func (m *MemoryStore) Blob(sha string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blobs[sha]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), b...), nil
}

func (m *MemoryStore) Owner(playbook string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o, ok := m.owners[playbook]; ok {
		return o, nil
	}
	return "", ErrNotFound
}

func (m *MemoryStore) BlobSize(sha string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blobs[sha]
	if !ok {
		return 0, ErrNotFound
	}
	return len(b), nil
}

func (m *MemoryStore) AddVersion(v Version, may func(owner string) bool) (int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	owner, ok := m.owners[v.Playbook]
	if !ok {
		owner = v.SharedBy
	}
	if m.git.meta[v.Playbook].Source == SourceGit {
		return 0, false, ErrFromGit
	}
	if !may(owner) {
		return 0, false, ErrForbidden
	}
	vs := m.versions[v.Playbook]
	v.Files = sortedFiles(v.Files)
	if len(vs) > 0 && sameContent(vs[len(vs)-1], v) {
		return len(vs), false, nil
	}
	blobOf := func(sha string) ([]byte, error) {
		b, ok := m.blobs[sha]
		if !ok {
			return nil, ErrNotFound
		}
		return b, nil
	}
	digest, flexible, derr := digestAndFlexibleOfVersion(v, blobOf) // an allowed edit of a flexible playbook keeps the agreement (D5)
	if derr != nil {
		return 0, false, derr // no version without a digest (a flexible text that cannot be masked is refused)
	}
	v.N = len(vs) + 1
	m.versions[v.Playbook] = append(vs, v)
	m.owners[v.Playbook] = owner
	for i := range m.agreed[v.Playbook] { // a new version ends the agreement of the earlier one, unless a flexible version has the same digest
		if a := &m.agreed[v.Playbook][i]; a.EndedAt == 0 && (!flexible || a.Digest != digest) {
			a.EndedAt, a.EndedWhy = v.SharedAt, "version "+strconv.Itoa(v.N)+" was shared"
		}
	}
	return v.N, true, nil
}

func (m *MemoryStore) AddAgreement(a Agreement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	vs := m.versions[a.Playbook]
	if a.Version < 1 || a.Version > len(vs) {
		return ErrStale
	}
	if len(vs) != a.Version {
		blobOf := func(sha string) ([]byte, error) {
			b, ok := m.blobs[sha]
			if !ok {
				return nil, ErrNotFound
			}
			return b, nil
		}
		dl, flexible, derr := digestAndFlexibleOfVersion(vs[len(vs)-1], blobOf)
		if derr != nil || !flexible || dl != a.Digest {
			return ErrStale
		}
	}
	for _, list := range m.agreed {
		for _, x := range list {
			if x.Record == a.Record {
				return ErrRecordUsed
			}
		}
	}
	for _, x := range m.agreed[a.Playbook] {
		if x.EndedAt == 0 && (x.Version == a.Version || x.Digest == a.Digest) {
			return ErrAlreadyAgreed
		}
	}
	a.Entries = sortedFiles(a.Entries)
	m.agreed[a.Playbook] = append(m.agreed[a.Playbook], a)
	return nil
}

func (m *MemoryStore) Agreements(playbook string) ([]Agreement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Agreement(nil), m.agreed[playbook]...), nil
}

func (m *MemoryStore) Version(playbook string, n int) (Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vs := m.versions[playbook]
	if n < 1 || n > len(vs) {
		return Version{}, ErrNotFound
	}
	return vs[n-1], nil
}

func (m *MemoryStore) Versions(playbook string) ([]Version, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Version(nil), m.versions[playbook]...), nil
}

func (m *MemoryStore) LatestVersions() (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]int, len(m.versions))
	for name, vs := range m.versions {
		if len(vs) > 0 {
			out[name] = vs[len(vs)-1].N
		}
	}
	return out, nil
}

func (m *MemoryStore) Playbooks() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.versions))
	for name := range m.versions {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func (m *MemoryStore) AddRunEvents(playbook, id string, version int, by string, at int64, evs []RunEvent) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, exists := m.runs[id]
	if exists && run.Playbook != playbook {
		return 0, ErrRunOther
	}
	if exists && run.Authority == AuthorityPlugin {
		return 0, ErrRunPlugin
	}
	stored := m.runEvs[id]
	fresh, held, err := planRunAppend(stored, evs)
	if err != nil {
		if errors.Is(err, ErrRunFull) {
			return held, err // a full run says how many events it holds: the client goes on after them
		}
		return 0, err
	}
	if !exists {
		n := 0
		for _, r := range m.runs {
			if r.Playbook == playbook {
				n++
			}
		}
		if n >= maxRunsOf {
			return 0, ErrTooManyRuns
		}
		run = &Run{ID: id, Playbook: playbook, StartedAt: runStart(at, evs[0]), StartedBy: by, Authority: AuthorityMirror}
	}
	if !exists {
		run.Version = version // the version the run began on: a later batch naming another does not move it
	}
	if len(fresh) > 0 {
		run.LastAt = at
	}
	m.runs[id] = run
	for i := range fresh {
		fresh[i].SentBy = by
		fresh[i].Origin = OriginMirror
	}
	m.runEvs[id] = append(stored[:len(stored):len(stored)], fresh...)
	return len(m.runEvs[id]), nil
}

// sameLine: the lines are equal but for the account that sent them (a bot of the owner may send what the owner sent).
func sameLine(a, b RunEvent) bool {
	for _, e := range []*RunEvent{&a, &b} { // what the server sets is not part of what the tool wrote
		e.SentBy, e.Origin, e.ClientAt, e.Late, e.Record = "", "", 0, false, ""
	}
	return reflect.DeepEqual(a, b)
}

// planRunAppend decides a batch against the stored events: the events that are new, or the error. It is what both stores
// share, so that the SQL store and the memory store refuse the same batches.
func planRunAppend(stored, evs []RunEvent) (fresh []RunEvent, next int, err error) {
	next = len(stored)
	for _, e := range evs {
		switch {
		case e.Seq < next && e.Seq < len(stored):
			if !sameLine(stored[e.Seq], e) {
				return nil, len(stored), RunConflict{Seq: e.Seq, Next: len(stored)}
			}
		case e.Seq == next:
			if next >= maxRunEvents {
				return nil, len(stored), ErrRunFull
			}
			fresh = append(fresh, e)
			next++
		default:
			return nil, len(stored), RunGap{Next: next}
		}
	}
	return fresh, next, nil
}

func (m *MemoryStore) Run(id string) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, ErrNotFound
	}
	out := *r
	out.Events = len(m.runEvs[id])
	return out, nil
}

func (m *MemoryStore) Runs(playbook string, limit int) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Run{}
	for id, r := range m.runs {
		if playbook == "" || r.Playbook == playbook {
			c := *r
			c.Events = len(m.runEvs[id])
			out = append(out, c)
		}
	}
	sortRuns(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) RunsPage(playbook string, offset, limit int) ([]Run, int, error) {
	all, err := m.Runs(playbook, 0)
	if err != nil {
		return nil, 0, err
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Phase == PhaseStood && all[j].Phase != PhaseStood })
	n := len(all)
	if offset > n {
		offset = n
	}
	all = all[offset:]
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, n, nil
}

func (m *MemoryStore) RunNeighbours(playbook, id string, at int64) (prev, next string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	older := func(r *Run) bool { return r.StartedAt < at || (r.StartedAt == at && r.ID > id) }
	for _, r := range m.runs {
		if r.Playbook != playbook || r.ID == id {
			continue
		}
		if older(r) {
			if prev == "" || !older(m.runs[prev]) || r.StartedAt > m.runs[prev].StartedAt || (r.StartedAt == m.runs[prev].StartedAt && r.ID < prev) {
				prev = r.ID
			}
		} else if next == "" || r.StartedAt < m.runs[next].StartedAt || (r.StartedAt == m.runs[next].StartedAt && r.ID > next) {
			next = r.ID
		}
	}
	return prev, next, nil
}

func (m *MemoryStore) RunFolds(playbook string) (map[string]RunFold, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]RunFold{}
	for id, f := range m.folds {
		if r, ok := m.runs[id]; ok && (playbook == "" || r.Playbook == playbook) {
			out[id] = f
		}
	}
	return out, nil
}

func (m *MemoryStore) SaveRunFolds(folds map[string]RunFold) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.folds == nil {
		m.folds = map[string]RunFold{}
	}
	for id, f := range folds {
		if _, ok := m.runs[id]; ok {
			m.folds[id] = f
		}
	}
	return nil
}

func (m *MemoryStore) RunCounts() (map[string]int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]int{}
	for _, r := range m.runs {
		out[r.Playbook]++
	}
	return out, nil
}

// sortRuns puts the newest first; the id settles runs that began in the same second.
func sortRuns(rs []Run) {
	sort.Slice(rs, func(i, j int) bool {
		if rs[i].StartedAt != rs[j].StartedAt {
			return rs[i].StartedAt > rs[j].StartedAt
		}
		return rs[i].ID < rs[j].ID
	})
}

func (m *MemoryStore) RunEvents(id string) ([]RunEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.runs[id]; !ok {
		return nil, ErrNotFound
	}
	return append([]RunEvent{}, m.runEvs[id]...), nil
}

// runStart is when a run began: the time of its first event, which the tool wrote before the mirror heard of it; a time that
// is missing or lies after the moment the server took the event in (a wrong clock) is not believed, `at` stands.
func runStart(at int64, first RunEvent) int64 {
	if t := int64(first.TS); t > 0 && t < at {
		return t
	}
	return at
}

func (m *MemoryStore) EventsOfRuns(ids []string) (map[string][]RunEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]RunEvent{}
	for _, id := range ids {
		out[id] = append([]RunEvent{}, m.runEvs[id]...)
	}
	return out, nil
}

func (m *MemoryStore) NewPluginRun(playbook, id string, version int, by string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.runs[id]; taken {
		return ErrRunConflict
	}
	n := 0
	for _, r := range m.runs {
		if r.Playbook == playbook {
			n++
		}
	}
	if n >= maxRunsOf {
		return ErrTooManyRuns
	}
	m.runs[id] = &Run{ID: id, Playbook: playbook, Version: version, StartedAt: at, StartedBy: by, LastAt: at, Authority: AuthorityPlugin}
	return nil
}

func (m *MemoryStore) AppendMark(id string, at int64, decide func(Run, []RunEvent, []Agreement) (MarkDecision, error)) (RunEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	if !ok {
		return RunEvent{}, ErrNotFound
	}
	stored := m.runEvs[id]
	head := *run
	head.Events = len(stored)
	dec, err := decide(head, append([]RunEvent(nil), stored...), append([]Agreement(nil), m.agreed[run.Playbook]...))
	out := dec.Event
	if out.Ev != "" {
		if len(stored) >= maxRunEvents {
			if err != nil {
				return RunEvent{}, err // a refusal of a full run says why it was refused, not that there is no room to say so
			}
			return RunEvent{}, ErrRunFull
		}
		out.Seq = len(stored)
		m.runEvs[id] = append(stored[:len(stored):len(stored)], out)
		run.LastAt = at
	}
	if err == nil && dec.Phase != "" {
		run.Phase = dec.Phase
	}
	if err == nil && dec.Adopt {
		run.Authority = AuthorityPlugin
	}
	return out, err
}

func (m *MemoryStore) CreateRequest(r Run, first RunEvent, limit RequestLimit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, taken := m.runs[r.ID]; taken {
		return ErrRunConflict
	}
	n, took := 0, 0
	for _, x := range m.runs {
		if x.Playbook == r.Playbook {
			n++
			if x.Trigger == "autorun" && x.Phase != PhaseDeclined && x.GoAt > 0 && x.GoAt > limit.Since {
				took++
			}
		}
	}
	if n >= maxRunsOf {
		return ErrTooManyRuns
	}
	if limit.Max > 0 && r.Trigger == "autorun" && took >= limit.Max {
		return LimitError{took}
	}
	if r.Trigger == "autorun" && limit.Repeat > 0 {
		window := r.StartedAt - limit.Repeat
		var last *Run
		for _, x := range m.runs {
			if x.Playbook != r.Playbook || x.Trigger != "autorun" || x.StartedAt <= window {
				continue
			}
			if last == nil || x.StartedAt > last.StartedAt {
				last = x
			}
		}
		if last != nil {
			return RepeatError{Run: last.ID, At: last.StartedAt}
		}
	}
	r.Authority, r.LastAt = AuthorityPlugin, r.StartedAt
	first.Seq = 0
	m.runs[r.ID] = &r
	m.runEvs[r.ID] = []RunEvent{first}
	return nil
}

// lockRuns are the other runs of a lock: the holders in the order they began, the queue in the order of its presses.
func (m *MemoryStore) lockRuns(lock, except string) (holders, queue []Run) {
	if lock == "" {
		return nil, nil
	}
	for id, r := range m.runs {
		if id == except || r.Lock != lock || r.Authority != AuthorityPlugin {
			continue
		}
		c := *r
		c.Events = len(m.runEvs[id])
		switch r.Phase {
		case PhaseRunning, PhaseStood:
			holders = append(holders, c)
		case PhaseQueued:
			queue = append(queue, c)
		}
	}
	sort.Slice(holders, func(i, j int) bool {
		return holders[i].StartedAt < holders[j].StartedAt || holders[i].StartedAt == holders[j].StartedAt && holders[i].ID < holders[j].ID
	})
	sort.Slice(queue, func(i, j int) bool {
		return queue[i].QueuedAt < queue[j].QueuedAt || queue[i].QueuedAt == queue[j].QueuedAt && queue[i].ID < queue[j].ID
	})
	return holders, queue
}

func (m *MemoryStore) Transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	if !ok {
		return Run{}, nil, ErrNotFound
	}
	stored := m.runEvs[id]
	head := *run
	head.Events = len(stored)
	ctx := TransitCtx{Run: head, Events: append([]RunEvent(nil), stored...), Agreements: append([]Agreement(nil), m.agreed[run.Playbook]...),
		Standings: append([]Standing(nil), m.standing[run.Playbook]...), Grants: m.grantsOfLocked(head.RequestedBy)}
	ctx.Holders, ctx.Queue = m.lockRuns(lock, id)
	ctx.Clocks = m.clocksOf(id)
	tr, err := decide(ctx)
	var wrote []RunEvent
	for _, e := range tr.Events {
		if len(m.runEvs[id]) >= maxRunEvents {
			if err != nil {
				return Run{}, nil, err
			}
			return Run{}, nil, ErrRunFull
		}
		e.Seq = len(m.runEvs[id])
		m.runEvs[id] = append(m.runEvs[id][:len(m.runEvs[id]):len(m.runEvs[id])], e)
		wrote = append(wrote, e)
		run.LastAt = at
	}
	if err == nil && tr.Next != nil {
		n := tr.Next
		run.Phase, run.Version, run.Digest, run.Lock, run.GoCard, run.GoBy, run.GoAt, run.QueuedAt, run.Thread, run.Channel, run.Authority =
			n.Phase, n.Version, n.Digest, n.Lock, n.GoCard, n.GoBy, n.GoAt, n.QueuedAt, n.Thread, n.Channel, n.Authority
		run.StoodAt, run.StoodTotal, run.StandCard = n.StoodAt, n.StoodTotal, n.StandCard
		run.Reagreed = n.Reagreed
		run.StandingID, run.GrantID = n.StandingID, n.GrantID
	}
	if err == nil {
		m.applyClocks(id, tr)
	}
	out := *run
	out.Events = len(m.runEvs[id])
	return out, wrote, err
}

func (m *MemoryStore) LockRuns(lock string) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, q := m.lockRuns(lock, "")
	return append(h, q...), nil
}

func (m *MemoryStore) RunOfGoCard(card string) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, r := range m.runs {
		if card != "" && r.GoCard == card {
			out := *r
			out.Events = len(m.runEvs[id])
			return out, nil
		}
	}
	return Run{}, ErrNotFound
}

func (m *MemoryStore) AddStanding(s *Standing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, list := range m.standing {
		for _, x := range list {
			if x.Record == s.Record {
				return ErrRecordUsed
			}
		}
	}
	now := s.GivenAt
	for i := range m.standing[s.Playbook] {
		x := &m.standing[s.Playbook][i]
		if x.WithdrawnAt == 0 && x.Digest == s.Digest && standingExpired(x, now) {
			x.WithdrawnAt, x.WithdrawnWhy = now, "term ended"
		}
	}
	for _, x := range m.standing[s.Playbook] {
		if x.Digest == s.Digest && x.WithdrawnAt == 0 {
			return ErrStandingGiven
		}
	}
	m.nextStanding++
	s.ID = m.nextStanding
	fillStanding(s)
	m.standing[s.Playbook] = append(m.standing[s.Playbook], *s)
	return nil
}

func (m *MemoryStore) Standings(playbook string) ([]Standing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]Standing(nil), m.standing[playbook]...)
	for i := range out {
		fillStanding(&out[i])
	}
	return out, nil
}

func (m *MemoryStore) StandingByID(id int64) (Standing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, list := range m.standing {
		for _, x := range list {
			if x.ID == id {
				fillStanding(&x)
				return x, nil
			}
		}
	}
	return Standing{}, ErrNotFound
}

func (m *MemoryStore) SetStandingWithdrawCard(id int64, card string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for pb := range m.standing {
		for i := range m.standing[pb] {
			if m.standing[pb][i].ID == id {
				m.standing[pb][i].WithdrawCard = card
				return nil
			}
		}
	}
	return ErrNotFound
}

func (m *MemoryStore) RunsOfStanding(id int64) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Run
	for rid, r := range m.runs {
		if r.StandingID == id {
			x := *r
			x.Events = len(m.runEvs[rid])
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (m *MemoryStore) AddStandingCard(c StandingCard) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.standingCards[c.Card] = c
	return nil
}

func (m *MemoryStore) StandingCardByKey(card string) (StandingCard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.standingCards[card]; ok {
		return c, nil
	}
	return StandingCard{}, ErrNotFound
}

func (m *MemoryStore) StandingCards(playbook string) ([]StandingCard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []StandingCard
	for _, c := range m.standingCards {
		if playbook == "" || c.Playbook == playbook {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].Card < out[j].Card
	})
	return out, nil
}

func (m *MemoryStore) DeleteStandingCard(card string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.standingCards, card)
	return nil
}

// grantsOfLocked returns copies of the grants of one role (or all when role is ""), items included; the caller holds mu.
func (m *MemoryStore) grantsOfLocked(role string) []Grant {
	out := []Grant{}
	for _, g := range m.grants {
		if role != "" && g.Role != role {
			continue
		}
		x := g
		x.Items = append([]GrantItem(nil), g.Items...)
		fillGrant(&x)
		out = append(out, x)
	}
	return out
}

func (m *MemoryStore) AddGrant(g *Grant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.grants {
		if x.Record == g.Record {
			return ErrRecordUsed
		}
	}
	now := g.GivenAt
	for i := range m.grants {
		x := &m.grants[i]
		if x.WithdrawnAt == 0 && x.Role == g.Role && x.Kind == g.Kind && x.Value == g.Value && grantExpired(x, now) {
			x.WithdrawnAt, x.WithdrawnWhy = now, "term ended"
		}
	}
	for _, x := range m.grants {
		if x.Role == g.Role && x.Kind == g.Kind && x.Value == g.Value && x.WithdrawnAt == 0 && !grantExpired(&x, now) {
			return ErrGrantGiven
		}
	}
	m.nextGrant++
	g.ID = m.nextGrant
	fillGrant(g)
	g.Items = append([]GrantItem(nil), g.Items...)
	sort.Slice(g.Items, func(i, j int) bool { return g.Items[i].Playbook < g.Items[j].Playbook })
	m.grants = append(m.grants, *g)
	return nil
}

func (m *MemoryStore) Grants(role string) ([]Grant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.grantsOfLocked(role), nil
}

func (m *MemoryStore) GrantByID(id int64) (Grant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, g := range m.grants {
		if g.ID == id {
			x := g
			x.Items = append([]GrantItem(nil), g.Items...)
			fillGrant(&x)
			return x, nil
		}
	}
	return Grant{}, ErrNotFound
}

func (m *MemoryStore) SetGrantWithdrawCard(id int64, card string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.grants {
		if m.grants[i].ID == id {
			m.grants[i].WithdrawCard = card
			return nil
		}
	}
	return ErrNotFound
}

func (m *MemoryStore) WithdrawGrant(id, at int64, why string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for i := range m.grants {
		if m.grants[i].ID == id && m.grants[i].WithdrawnAt == 0 && !grantExpired(&m.grants[i], at) {
			m.grants[i].WithdrawnAt, m.grants[i].WithdrawnWhy = at, why
			n++
		}
	}
	return n, nil
}

func (m *MemoryStore) RunsOfGrant(id int64) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Run{}
	for rid, r := range m.runs {
		if r.GrantID == id {
			x := *r
			x.Events = len(m.runEvs[rid])
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (m *MemoryStore) AddGrantCard(c GrantCard) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grantCards[c.Card] = c
	return nil
}

func (m *MemoryStore) GrantCardByKey(card string) (GrantCard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.grantCards[card]; ok {
		return c, nil
	}
	return GrantCard{}, ErrNotFound
}

func (m *MemoryStore) GrantCards(role, kind, value string) ([]GrantCard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []GrantCard{}
	for _, c := range m.grantCards {
		if (role == "" || c.Role == role) && (kind == "" || c.Kind == kind) && (value == "" || c.Value == value) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].Card < out[j].Card
	})
	return out, nil
}

func (m *MemoryStore) DeleteGrantCard(card string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.grantCards, card)
	return nil
}

func (m *MemoryStore) WithdrawStandings(playbook, keep string, at int64, why string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for i := range m.standing[playbook] {
		if x := &m.standing[playbook][i]; x.WithdrawnAt == 0 && (keep == "" || x.Digest != keep) {
			x.WithdrawnAt, x.WithdrawnWhy = at, why
			n++
		}
	}
	return n, nil
}

// ── the clocks ───────────────────────────────────────────────────────────────────────────────────────────────

func (m *MemoryStore) clocksOf(run string) []Clock {
	var out []Clock
	for _, c := range m.clocks {
		if c.Run == run {
			out = append(out, c)
		}
	}
	return out
}

func sameClockKey(a, b Clock) bool {
	return a.Run == b.Run && a.Kind == b.Kind && a.Step == b.Step && a.Performer == b.Performer && a.N == b.N
}

// applyClocks makes and removes the rows a transition asks for (m.mu held): the removals first, then the new rows.
func (m *MemoryStore) applyClocks(run string, tr Transition) {
	for _, c := range tr.Cancel {
		kept := m.clocks[:0:0]
		for _, x := range m.clocks {
			gone := x.Run == run && (c.Kind == "" || x.Kind == c.Kind) && (c.Step == "" || x.Step == c.Step) && (c.Keep == "" || x.Performer != c.Keep) &&
				(x.FiredAt == 0 || c.Fired && (x.Notice == "" || x.PostedAt > 0))
			if !gone {
				kept = append(kept, x)
			}
		}
		m.clocks = kept
	}
	for _, c := range tr.Clocks {
		c.Run = run
		exists := false
		for _, x := range m.clocks {
			exists = exists || sameClockKey(x, c)
		}
		if exists {
			continue
		}
		m.nextClk++
		c.ID, c.Notice = m.nextClk, ""
		if c.FiredAt > 0 && c.PostedAt == 0 { // a row made as fired says nothing: it is a mark that something began
			c.PostedAt = c.FiredAt
		}
		m.clocks = append(m.clocks, c)
	}
}

func (m *MemoryStore) DueClocks(now int64, limit int) ([]Clock, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var due, retry []Clock
	for _, c := range m.clocks {
		switch {
		case c.FiredAt == 0 && c.DueAt <= now:
			due = append(due, c)
		case c.FiredAt > 0 && c.Notice != "" && c.PostedAt == 0:
			retry = append(retry, c)
		}
	}
	byDue := func(l []Clock) {
		sort.Slice(l, func(i, j int) bool { return l[i].DueAt < l[j].DueAt || l[i].DueAt == l[j].DueAt && l[i].ID < l[j].ID })
	}
	byDue(due)
	byDue(retry)
	out := append(due, retry...)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) Clocks(run string) ([]Clock, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Clock
	for _, c := range m.clocks {
		if c.Run == run {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *MemoryStore) FireClock(id, now int64, decide func(ClockCtx) (ClockFiring, error)) (bool, ClockFiring, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := -1
	for i, c := range m.clocks {
		if c.ID == id {
			at = i
		}
	}
	if at < 0 || m.clocks[at].FiredAt != 0 || m.clocks[at].DueAt > now {
		return false, ClockFiring{}, nil
	}
	row := m.clocks[at]
	run, ok := m.runs[row.Run]
	if !ok {
		return false, ClockFiring{}, ErrNotFound
	}
	stored := m.runEvs[row.Run]
	head := *run
	head.Events = len(stored)
	ctx := ClockCtx{TransitCtx: TransitCtx{Run: head, Events: append([]RunEvent(nil), stored...), Agreements: append([]Agreement(nil), m.agreed[run.Playbook]...),
		Standings: append([]Standing(nil), m.standing[run.Playbook]...)}, Clock: row}
	ctx.Clocks = m.clocksOf(row.Run)
	for _, c := range ctx.Clocks {
		if c.ID != id {
			ctx.Others = append(ctx.Others, c)
		}
	}
	f, err := decide(ctx)
	if err != nil {
		return false, f, err
	}
	if f.Hold > 0 {
		m.clocks[at].DueAt = f.Hold
		return false, f, nil
	}
	for _, e := range f.Events {
		if len(m.runEvs[row.Run]) >= maxRunEvents {
			return false, f, ErrRunFull
		}
		e.Seq = len(m.runEvs[row.Run])
		m.runEvs[row.Run] = append(m.runEvs[row.Run][:len(m.runEvs[row.Run]):len(m.runEvs[row.Run])], e)
		run.LastAt = now
	}
	if n := f.Next; n != nil {
		run.Phase, run.Version, run.Digest, run.Lock, run.GoCard, run.GoBy, run.GoAt, run.QueuedAt, run.Thread, run.Channel, run.Authority =
			n.Phase, n.Version, n.Digest, n.Lock, n.GoCard, n.GoBy, n.GoAt, n.QueuedAt, n.Thread, n.Channel, n.Authority
		run.StoodAt, run.StoodTotal, run.StandCard = n.StoodAt, n.StoodTotal, n.StandCard
		run.Reagreed = n.Reagreed
		run.StandingID, run.GrantID = n.StandingID, n.GrantID
	}
	m.applyClocks(row.Run, f.Transition)
	for i := range m.clocks { // the row itself: it fired, and what it must say waits with it
		if m.clocks[i].ID == id {
			m.clocks[i].FiredAt, m.clocks[i].Notice = now, f.Notice.json()
			if f.Notice == nil {
				m.clocks[i].PostedAt = now
			}
		}
	}
	return true, f, nil
}

func (m *MemoryStore) ClockPosted(id, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.clocks {
		if m.clocks[i].ID == id && m.clocks[i].FiredAt > 0 {
			m.clocks[i].PostedAt = at
		}
	}
	return nil
}

func (m *MemoryStore) NoteTick(at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tick = at
	return nil
}

func (m *MemoryStore) LastTick() (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tick, nil
}

func (m *MemoryStore) QueuedLocks() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, r := range m.runs {
		if r.Phase == PhaseQueued && r.Authority == AuthorityPlugin && r.Lock != "" && !seen[r.Lock] {
			seen[r.Lock] = true
			out = append(out, r.Lock)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *MemoryStore) RunOfStandCard(card string) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, r := range m.runs {
		if card != "" && r.StandCard == card {
			out := *r
			out.Events = len(m.runEvs[id])
			return out, nil
		}
	}
	return Run{}, ErrNotFound
}

func (m *MemoryStore) ClockNotice(id int64, notice string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.clocks {
		if m.clocks[i].ID == id && m.clocks[i].FiredAt > 0 {
			m.clocks[i].Notice = notice
		}
	}
	return nil
}

func (m *MemoryStore) UnclockedRuns() ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Run
	for id, r := range m.runs {
		if r.Authority != AuthorityPlugin || !(r.Phase == PhaseRequested && r.GoCard != "" || r.Phase == PhaseRunning || r.Phase == PhaseStood) {
			continue
		}
		open := false
		for _, c := range m.clocks {
			open = open || c.Run == id && c.FiredAt == 0
		}
		if !open {
			c := *r
			c.Events = len(m.runEvs[id])
			out = append(out, c)
		}
	}
	sortRuns(out)
	return out, nil
}
