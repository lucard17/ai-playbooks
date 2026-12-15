package main

import (
	"errors"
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
// its includes and its files (design.md, Decision 30). It is withdrawn by a version that changes any of them, or by an `off` card.
type Standing struct {
	Playbook     string `json:"playbook"`
	Digest       string `json:"digest"`
	GivenBy      string `json:"given_by"` // the login of the person who pressed
	GivenAt      int64  `json:"given_at"`
	Record       string `json:"record"`
	Card         string `json:"card"`
	WithdrawnAt  int64  `json:"withdrawn_at,omitempty"`
	WithdrawnWhy string `json:"withdrawn_why,omitempty"`
}

// ErrStandingGiven is what AddStanding returns for a digest that has an active standing agreement already.
var ErrStandingGiven = errors.New("the standing agreement is given already")

// RequestLimit is the limit of autorun runs per period (design.md, Decision 20), judged where the run is made so that parallel requests
// cannot pass it together.
type RequestLimit struct {
	Max   int
	Since int64
}

// LimitError is what CreateRequest returns when the limit is reached: N runs are in the window.
type LimitError struct{ N int }

func (e LimitError) Error() string { return "the limit of runs per period is reached" }

// TransitCtx is everything one decision of a run's state reads, as it stands in the step that writes: the run, its events, the
// agreements and standing agreements of its playbook and, for a run that names a lock, the other runs on that lock — those that hold
// it (running) and those that wait for it (queued, in the order of the presses or requests).
type TransitCtx struct {
	Run        Run
	Events     []RunEvent
	Agreements []Agreement
	Standings  []Standing
	Holders    []Run
	Queue      []Run
}

// Transition is what a decision gives: lines to append to the run's journal (their Seq is set by the store; they are stored even
// when the decision also returns an error, as the record of a refusal) and the run as it is to be after it (nil: unchanged; only
// its state, version, digest, lock, go card, press, queue time, thread and authority are taken).
type Transition struct {
	Events []RunEvent
	Next   *Run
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
	// playbook began after limit.Since, else ErrLimit (zero Max: no limit).
	CreateRequest(r Run, first RunEvent, limit RequestLimit) error
	// Transit decides a change of a run's state in one step, like AppendMark but with the lock's other runs in view; `lock` is the
	// lock the decision is about ("" for none): one writer per lock name, so two runs never both find it free. Returns the run as it
	// is after the decision and the lines stored. A run that does not exist is ErrNotFound.
	Transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error)
	// LockRuns lists the runs that hold or wait for a lock (running or queued), the holders first, the queue in its order.
	LockRuns(lock string) ([]Run, error)
	// RunOfGoCard is the run whose go card is the post, or ErrNotFound.
	RunOfGoCard(card string) (Run, error)
	// AddStanding stores a standing agreement (ErrStandingGiven when the digest has one, ErrRecordUsed for a record that gave one before);
	// Standings lists those of a playbook, oldest first, the withdrawn ones too; WithdrawStandings withdraws the active ones whose digest
	// is not keep ("" keeps none), and says how many it withdrew.
	AddStanding(s Standing) error
	Standings(playbook string) ([]Standing, error)
	WithdrawStandings(playbook, keep string, at int64, why string) (int, error)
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
	mu       sync.Mutex
	blobs    map[string][]byte
	versions map[string][]Version
	owners   map[string]string
	agreed   map[string][]Agreement
	runs     map[string]*Run
	runEvs   map[string][]RunEvent
	standing map[string][]Standing
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{blobs: map[string][]byte{}, versions: map[string][]Version{}, owners: map[string]string{}, agreed: map[string][]Agreement{},
		runs: map[string]*Run{}, runEvs: map[string][]RunEvent{}, standing: map[string][]Standing{}}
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
	if !may(owner) {
		return 0, false, ErrForbidden
	}
	vs := m.versions[v.Playbook]
	v.Files = sortedFiles(v.Files)
	if len(vs) > 0 && sameContent(vs[len(vs)-1], v) {
		return len(vs), false, nil
	}
	v.N = len(vs) + 1
	m.versions[v.Playbook] = append(vs, v)
	m.owners[v.Playbook] = owner
	for i := range m.agreed[v.Playbook] { // a new version ends the agreement of the earlier one
		if a := &m.agreed[v.Playbook][i]; a.EndedAt == 0 {
			a.EndedAt, a.EndedWhy = v.SharedAt, "version "+strconv.Itoa(v.N)+" was shared"
		}
	}
	return v.N, true, nil
}

func (m *MemoryStore) AddAgreement(a Agreement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.versions[a.Playbook]) != a.Version {
		return ErrStale
	}
	for _, list := range m.agreed {
		for _, x := range list {
			if x.Record == a.Record {
				return ErrRecordUsed
			}
		}
	}
	for _, x := range m.agreed[a.Playbook] {
		if x.Version == a.Version {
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
	return a == b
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
	n, asked := 0, 0
	for _, x := range m.runs {
		if x.Playbook == r.Playbook {
			n++
			if x.Trigger == "autorun" && x.StartedAt > limit.Since {
				asked++
			}
		}
	}
	if n >= maxRunsOf {
		return ErrTooManyRuns
	}
	if limit.Max > 0 && r.Trigger == "autorun" && asked >= limit.Max {
		return LimitError{asked}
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
		case PhaseRunning:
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
		Standings: append([]Standing(nil), m.standing[run.Playbook]...)}
	ctx.Holders, ctx.Queue = m.lockRuns(lock, id)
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

func (m *MemoryStore) AddStanding(s Standing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, list := range m.standing {
		for _, x := range list {
			if x.Record == s.Record {
				return ErrRecordUsed
			}
		}
	}
	for _, x := range m.standing[s.Playbook] {
		if x.Digest == s.Digest && x.WithdrawnAt == 0 {
			return ErrStandingGiven
		}
	}
	m.standing[s.Playbook] = append(m.standing[s.Playbook], s)
	return nil
}

func (m *MemoryStore) Standings(playbook string) ([]Standing, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Standing(nil), m.standing[playbook]...), nil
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
