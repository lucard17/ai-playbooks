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
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{blobs: map[string][]byte{}, versions: map[string][]Version{}, owners: map[string]string{}, agreed: map[string][]Agreement{}}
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
