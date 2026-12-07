package main

import (
	"errors"
	"sort"
	"sync"
)

// ErrNotFound is what a Store returns for a playbook, a version or a blob it does not hold.
var ErrNotFound = errors.New("not found")

// FileRef names one file of a version: its key in the plan, its path, the executable bit and the content by sha256.
type FileRef struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	Exec   bool   `json:"exec"`
	SHA256 string `json:"sha256"`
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

// Store is everything the plugin needs from storage. The production implementation is SQL on the plugin API's database
// handle; the plugin key-value store is the fallback. Contents are kept once per sha256.
type Store interface {
	// PutBlob stores content under its sha256; storing it again changes nothing.
	PutBlob(sha string, data []byte) error
	Blob(sha string) ([]byte, error)
	// Claim makes `by` the owner of the playbook name if it has none, and returns the owner either way; two accounts
	// publishing a new name at the same moment get the same answer.
	Claim(playbook, by string) (owner string, err error)
	// AddVersion stores v as the next version of its playbook, unless its text and files equal the latest version: then
	// nothing is stored and the latest number comes back with created false. v.N is ignored; the check and the write are
	// one step.
	AddVersion(v Version) (n int, created bool, err error)
	Version(playbook string, n int) (Version, error)
	// Versions lists the versions of a playbook, oldest first.
	Versions(playbook string) ([]Version, error)
	Playbooks() ([]string, error)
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
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{blobs: map[string][]byte{}, versions: map[string][]Version{}, owners: map[string]string{}}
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

func (m *MemoryStore) Claim(playbook, by string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o, ok := m.owners[playbook]; ok {
		return o, nil
	}
	m.owners[playbook] = by
	return by, nil
}

func (m *MemoryStore) AddVersion(v Version) (int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vs := m.versions[v.Playbook]
	v.Files = sortedFiles(v.Files)
	if len(vs) > 0 && sameContent(vs[len(vs)-1], v) {
		return len(vs), false, nil
	}
	v.N = len(vs) + 1
	m.versions[v.Playbook] = append(vs, v)
	return v.N, true, nil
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
