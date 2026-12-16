package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// The one source of playbooks (design.md, Decision 27): a repository of GitHub or GitLab, read with a read token and never written to.
// The code outside this file and its two siblings names no platform: it reads through Source.

// Relation is what a platform says of one commit against another.
type Relation string

const (
	RelAhead     Relation = "ahead"     // head has commits that base has not, and base has none that head has
	RelIdentical Relation = "identical" // the same commit
	RelBehind    Relation = "behind"    // base has commits that head has not (the ref went back)
	RelDiverged  Relation = "diverged"  // each has commits the other has not, or one of them is not known to the platform
)

// TreeEntry is one file of the tree at a commit.
type TreeEntry struct {
	Path    string
	Exec    bool
	Symlink bool
	Size    int64 // 0 when the platform does not say
}

// Source reads one repository. Every method names a commit by its sha: what an import reads never moves under it (a ref is resolved
// once, by Head).
type Source interface {
	// Head resolves the ref to a commit. With the etag of the last answer, notModified says nothing changed (the platform answered 304).
	Head(ref, etag string) (sha, newETag string, notModified bool, err error)
	// List lists the files of the tree at the commit, every folder, no folder itself.
	List(sha string) ([]TreeEntry, error)
	// Get is the bytes of one file at the commit.
	Get(sha, path string) ([]byte, error)
	// Compare says what head is against base.
	Compare(base, head string) (Relation, error)
}

// SourceError is a failure of the platform or of the way to it; it holds no secret.
type SourceError struct {
	Op     string
	Status int // 0: no answer
	Msg    string
}

func (e *SourceError) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("the repository did not answer (%s): %s", e.Op, e.Msg)
	}
	return fmt.Sprintf("the repository answered %d (%s): %s", e.Status, e.Op, e.Msg)
}

// Limits of what is read from a platform.
const (
	maxAnswer     = 16 << 20 // a listing of a tree
	maxSourceFile = maxBytes // one file: as much as a whole share
)

var errTooBig = errors.New("a file is bigger than a share may be")

var hexSHA = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// sourceConfig is the source's part of the plugin settings, checked.
type sourceConfig struct {
	Kind, BaseURL, Repo, Ref, Root string
	token, hookSecret              string
}

func (c sourceConfig) secrets() []string { return []string{c.token, c.hookSecret} }

var (
	repoRe = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
	refRe  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// sourceSettings reads and checks the settings of the source. configured is false while no kind is set; an error says what is wrong.
func (p *Plugin) sourceSettings() (c sourceConfig, configured bool, err error) {
	s := p.settings()
	c.Kind = strings.ToLower(strings.TrimSpace(s.SourceKind))
	c.token, c.hookSecret = strings.TrimSpace(s.SourceToken), strings.TrimSpace(s.SourceHookSecret)
	if c.Kind == "" {
		return c, false, nil
	}
	if c.Kind != "github" && c.Kind != "gitlab" {
		return c, true, fmt.Errorf("the plugin setting SourceKind is %q: it is github or gitlab", clip(c.Kind, 20))
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(s.SourceBaseURL), "/")
	if c.BaseURL == "" {
		c.BaseURL = map[string]string{"github": "https://api.github.com", "gitlab": "https://gitlab.com"}[c.Kind]
	}
	if u, perr := url.Parse(c.BaseURL); perr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return c, true, errors.New("the plugin setting SourceBaseURL is not an http(s) address without a login in it")
	}
	if c.Repo = strings.Trim(strings.TrimSpace(s.SourceRepo), "/"); !repoRe.MatchString(c.Repo) || hasDotSegment(c.Repo) {
		return c, true, errors.New("the plugin setting SourceRepo is not a repository path such as owner/name")
	}
	if c.Ref = strings.TrimSpace(s.SourceRef); c.Ref == "" {
		c.Ref = "main"
	}
	if !refRe.MatchString(c.Ref) || hasDotSegment(c.Ref) || strings.Contains(c.Ref, "..") || strings.HasPrefix(c.Ref, "/") || strings.HasSuffix(c.Ref, "/") {
		return c, true, errors.New("the plugin setting SourceRef is not a branch name")
	}
	root := strings.Trim(strings.TrimSpace(s.SourceRoot), "/")
	if root != "" && (!safeTreePath(root) || path.Clean(root) != root) {
		return c, true, errors.New("the plugin setting SourceRoot is not a folder inside the repository")
	}
	c.Root = root
	if c.token == "" {
		return c, true, errors.New("the plugin setting SourceToken is empty: the repository is read with a read token")
	}
	return c, true, nil
}

// hasDotSegment says whether a path has a segment that is `.` or `..`, which an address would be read through.
func hasDotSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

// scrub takes a secret out of a text that is going to be stored, logged or shown.
func scrub(s string, secrets ...string) string {
	for _, x := range secrets {
		if x != "" {
			s = strings.ReplaceAll(s, x, "***")
		}
	}
	return s
}

// safeTreePath says whether a path that the platform names can be used at all: inside the repository, clean, with no control character.
// A path is never joined to a folder of the host (the plugin writes no file); it goes into a platform address (escaped) and into the
// store (as a parameter), and a path that is not safe is dropped before either.
func safeTreePath(s string) bool {
	if s == "" || len(s) > 1024 || strings.HasPrefix(s, "/") || strings.Contains(s, `\`) || path.Clean(s) != s || s == "." || s == ".." || strings.HasPrefix(s, "../") {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// newSource makes the Source of a checked configuration.
func newSource(c sourceConfig) Source {
	h := &sourceHTTP{base: c.BaseURL, token: c.token, secrets: c.secrets(), kind: c.Kind,
		client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect}}
	if c.Kind == "github" {
		return &githubSource{h: h, repo: c.Repo}
	}
	return &gitlabSource{h: h, repo: c.Repo}
}

// noRedirect: a redirect is an error, not a second request. The token travels in a header that the client library does not strip when
// a redirect leaves for another host (only `Authorization` is stripped), so no redirect is ever followed.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// sourceHTTP is the one way a platform is spoken to: the token goes in a header, the answer is read up to a limit, and any text of an
// error is cleaned of the secrets before it leaves.
type sourceHTTP struct {
	base, token, kind string
	secrets           []string
	client            *http.Client
}

type answer struct {
	status int
	body   []byte
	header http.Header
}

// do makes a GET. `escaped` is the path of the address with every segment already escaped; query values are encoded here.
func (h *sourceHTTP) do(op, escaped string, query url.Values, accept, etag string, limit int64) (*answer, error) {
	addr := h.base + escaped
	if len(query) > 0 {
		addr += "?" + query.Encode()
	}
	req, err := http.NewRequest(http.MethodGet, addr, nil)
	if err != nil {
		return nil, &SourceError{Op: op, Msg: "the address is not usable"}
	}
	req.Header.Set("User-Agent", "ai-playbooks")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if h.kind == "github" {
		req.Header.Set("Authorization", "Bearer "+h.token)
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	} else {
		req.Header.Set("PRIVATE-TOKEN", h.token)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, &SourceError{Op: op, Msg: clip(scrub(err.Error(), h.secrets...), 200)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, &SourceError{Op: op, Status: resp.StatusCode, Msg: clip(scrub(err.Error(), h.secrets...), 200)}
	}
	if int64(len(body)) > limit {
		return nil, &SourceError{Op: op, Status: resp.StatusCode, Msg: "the answer is too long"}
	}
	if resp.StatusCode == http.StatusNotModified {
		return &answer{status: resp.StatusCode, header: resp.Header}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return &answer{status: resp.StatusCode, body: body, header: resp.Header}, &SourceError{Op: op, Status: resp.StatusCode, Msg: clip(scrub(oneLine(string(body)), h.secrets...), 200)}
	}
	return &answer{status: resp.StatusCode, body: body, header: resp.Header}, nil
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// esc escapes each segment of a path of the platform's address (a slash inside a segment becomes %2F).
func esc(segments ...string) string {
	out := ""
	for _, s := range segments {
		out += "/" + url.PathEscape(s)
	}
	return out
}

// escPath escapes a path of the repository segment by segment, keeping its slashes.
func escPath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func needSHA(op string, shas ...string) error {
	for _, s := range shas {
		if !hexSHA.MatchString(s) {
			return &SourceError{Op: op, Msg: "not a commit id"}
		}
	}
	return nil
}
