package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Slice 5 of playbook-plugin-run, "playbooks from git" (design.md, Decision 27): the two platforms are read through recorded answers.
// Each file under testdata/github and testdata/gitlab is a whole HTTP answer (status line, headers, body) written as the platform's
// public API documents it; the server below plays them back by the request's target and checks the token on the way.

const (
	shaA = "9fceb02d0ae598e95dc970b74767f19372d61724"
	shaB = "3a6f1c8e2b4d5f70918a2c3e4b5d6f708192a3b4"
	shaC = "c0ffee0123456789abcdef0123456789abcdef01"
)

// recorded serves the answers: target (the request line's path and query as sent) -> the file under testdata. A target that is not
// listed answers 599 and is counted, so that a test can say what the code asked for. A request with a wrong token is a 401 of the platform.
type recorded struct {
	t      *testing.T
	routes map[string]string
	token  string
	header string // the header the platform reads the token from
	prefix string // what comes before the token in it
	asked  []string
	seen   []http.Header
}

func newRecorded(t *testing.T, kind string, routes map[string]string) (*recorded, *httptest.Server) {
	r := &recorded{t: t, routes: routes, token: "ghp_TOKENECHO", header: "Authorization", prefix: "Bearer "}
	dir := "github"
	if kind == "gitlab" {
		r.token, r.header, r.prefix, dir = "glpat-TOKENECHO", "PRIVATE-TOKEN", "", "gitlab"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.asked = append(r.asked, req.RequestURI)
		r.seen = append(r.seen, req.Header.Clone())
		if req.Header.Get(r.header) != r.prefix+r.token {
			http.Error(w, `{"message":"no token"}`, http.StatusUnauthorized)
			return
		}
		file, ok := r.routes[req.RequestURI]
		if !ok {
			t.Logf("not recorded: %s", req.RequestURI)
			http.Error(w, "not recorded", 599)
			return
		}
		raw, err := os.ReadFile(filepath.Join("testdata", dir, file))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), req)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	return r, srv
}

func githubOn(srv *httptest.Server, token string) Source {
	return newSource(sourceConfig{Kind: "github", BaseURL: srv.URL, Repo: "acme/tools", token: token})
}

func gitlabOn(srv *httptest.Server, token string) Source {
	return newSource(sourceConfig{Kind: "gitlab", BaseURL: srv.URL, Repo: "acme/tools", token: token})
}

func TestSourceGitHubReadsRecordedAnswers(t *testing.T) {
	rec, srv := newRecorded(t, "github", map[string]string{
		"/repos/acme/tools/commits/main":                                   "commit-main.http",
		"/repos/acme/tools/git/trees/" + shaA + "?recursive=1":             "tree.http",
		"/repos/acme/tools/contents/ops/backend/lib/helper.sh?ref=" + shaA: "file-helper.http",
		"/repos/acme/tools/compare/" + shaB + "..." + shaA:                 "compare-ahead.http",
		"/repos/acme/tools/compare/" + shaA + "..." + shaA:                 "compare-identical.http",
		"/repos/acme/tools/compare/" + shaA + "..." + shaB:                 "compare-behind.http",
		"/repos/acme/tools/compare/" + shaC + "..." + shaA:                 "compare-diverged.http",
	})
	src := githubOn(srv, rec.token)

	sha, etag, notModified, err := src.Head("main", "")
	if err != nil || sha != shaA || etag != `W/"4c1b0e7d9a2f"` || notModified {
		t.Fatalf("head: %q %q %v %v", sha, etag, notModified, err)
	}
	entries, err := src.List(shaA)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]TreeEntry{}
	for _, e := range entries {
		got[e.Path] = e
	}
	if len(got) != 4 || !got["ops/backend/lib/helper.sh"].Exec || got["ops/backend/plan.md"].Exec || !got["ops/link"].Symlink || got["ops/backend/plan.md"].Size != 421 {
		t.Fatalf("the tree has files only, with their modes: %+v", got)
	}
	b, err := src.Get(shaA, "ops/backend/lib/helper.sh")
	if err != nil || string(b) != "#!/bin/sh\necho \"roll $1 on $2\"\n" {
		t.Fatalf("file: %q %v", b, err)
	}
	for _, c := range []struct {
		base, head string
		want       Relation
	}{{shaB, shaA, RelAhead}, {shaA, shaA, RelIdentical}, {shaA, shaB, RelBehind}, {shaC, shaA, RelDiverged}} {
		if rel, err := src.Compare(c.base, c.head); err != nil || rel != c.want {
			t.Fatalf("compare %s...%s: %q %v, want %q", short(c.base), short(c.head), rel, err, c.want)
		}
	}
	for _, h := range rec.seen {
		if h.Get("Authorization") != "Bearer "+rec.token || h.Get("User-Agent") != "ai-playbooks" {
			t.Fatalf("every request carries the token in the header and says who asks: %v", h)
		}
	}
	for _, target := range rec.asked {
		if strings.Contains(target, rec.token) {
			t.Fatalf("the token is in an address: %s", target)
		}
	}
}

func TestSourceGitHubAnswersThatAreNotThePlatformsHappyPath(t *testing.T) {
	rec, srv := newRecorded(t, "github", map[string]string{
		"/repos/acme/tools/commits/main":                       "commit-main-304.http",
		"/repos/acme/tools/commits/odd":                        "commit-main-notsha.http",
		"/repos/acme/tools/git/trees/" + shaA + "?recursive=1": "tree-truncated.http",
		"/repos/acme/tools/compare/" + shaB + "..." + shaA:     "compare-404.http",
		"/repos/acme/tools/compare/" + shaC + "..." + shaA:     "compare-unknown-status.http",
		"/repos/acme/tools/contents/gone.md?ref=" + shaA:       "not-found.http",
	})
	src := githubOn(srv, rec.token)
	if _, etag, nm, err := src.Head("main", `W/"4c1b0e7d9a2f"`); err != nil || !nm || etag != `W/"4c1b0e7d9a2f"` {
		t.Fatalf("a 304 is not a change: %q %v %v", etag, nm, err)
	}
	if got := rec.seen[0].Get("If-None-Match"); got != `W/"4c1b0e7d9a2f"` {
		t.Fatalf("the etag of the last look is sent back: %q", got)
	}
	if _, _, _, err := src.Head("odd", ""); err == nil {
		t.Fatal("an answer that names no commit is not a head")
	}
	if _, err := src.List(shaA); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Fatalf("a truncated tree is not taken as the whole tree: %v", err)
	}
	if rel, err := src.Compare(shaB, shaA); err != nil || rel != RelDiverged {
		t.Fatalf("a commit the platform no longer knows is a history that went: %q %v", rel, err)
	}
	if _, err := src.Compare(shaC, shaA); err == nil {
		t.Fatal("a status that is not known is not guessed")
	}
	var se *SourceError
	if _, err := src.Get(shaA, "gone.md"); !errors.As(err, &se) || se.Status != 404 {
		t.Fatalf("a file that is not there: %v", err)
	}
	// a name that is not a commit id never reaches the platform
	before := len(rec.asked)
	if _, err := src.List("main"); err == nil {
		t.Fatal("a ref is not a commit")
	}
	if _, err := src.Get("../x", "a"); err == nil {
		t.Fatal("a commit id is checked")
	}
	if _, err := src.Compare(shaA, "x y"); err == nil {
		t.Fatal("a commit id is checked")
	}
	if len(rec.asked) != before {
		t.Fatalf("asked for what is not a commit: %v", rec.asked[before:])
	}
}

func TestSourceGitLabReadsRecordedAnswers(t *testing.T) {
	proj := "/api/v4/projects/acme%2Ftools"
	rec, srv := newRecorded(t, "gitlab", map[string]string{
		proj + "/repository/commits/main":                                          "commit-main.http",
		proj + "/repository/tree?page=1&per_page=100&recursive=true&ref=" + shaA:   "tree-page1.http",
		proj + "/repository/tree?page=2&per_page=100&recursive=true&ref=" + shaA:   "tree-page2.http",
		proj + "/repository/files/ops%2Fbackend%2Flib%2Fhelper.sh/raw?ref=" + shaA: "file-helper.http",
		proj + "/repository/compare?from=" + shaB + "&straight=false&to=" + shaA:   "compare-commits.http",
		proj + "/repository/compare?from=" + shaA + "&straight=false&to=" + shaB:   "compare-empty.http",
		proj + "/repository/compare?from=" + shaC + "&straight=false&to=" + shaA:   "compare-commits.http",
		proj + "/repository/compare?from=" + shaA + "&straight=false&to=" + shaC:   "compare-commits.http",
	})
	src := gitlabOn(srv, rec.token)
	sha, etag, nm, err := src.Head("main", "")
	if err != nil || sha != shaA || etag != `W/"7b1d9c0e5f3a"` || nm {
		t.Fatalf("head: %q %q %v %v", sha, etag, nm, err)
	}
	entries, err := src.List(shaA)
	if err != nil || len(entries) != 4 {
		t.Fatalf("the tree is read page by page, files only: %+v %v", entries, err)
	}
	modes := map[string]TreeEntry{}
	for _, e := range entries {
		modes[e.Path] = e
	}
	if !modes["ops/backend/lib/helper.sh"].Exec || !modes["ops/link"].Symlink || modes["ops/backend/plan.md"].Exec {
		t.Fatalf("modes: %+v", modes)
	}
	b, err := src.Get(shaA, "ops/backend/lib/helper.sh")
	if err != nil || string(b) != "#!/bin/sh\necho \"roll $1 on $2\"\n" {
		t.Fatalf("file: %q %v", b, err)
	}
	// GitLab gives the commits of one side, not a status: the status is made of two comparisons
	for _, c := range []struct {
		base, head string
		want       Relation
	}{{shaB, shaA, RelAhead}, {shaA, shaA, RelIdentical}, {shaC, shaA, RelDiverged}} {
		if rel, err := src.Compare(c.base, c.head); err != nil || rel != c.want {
			t.Fatalf("compare %s...%s: %q %v, want %q", short(c.base), short(c.head), rel, err, c.want)
		}
	}
	for _, h := range rec.seen {
		if h.Get("PRIVATE-TOKEN") != rec.token || h.Get("Authorization") != "" {
			t.Fatalf("the token goes in the header GitLab reads: %v", h)
		}
	}
}

func TestSourceGitLabBehindAndUnknownCommit(t *testing.T) {
	proj := "/api/v4/projects/acme%2Ftools"
	rec, srv := newRecorded(t, "gitlab", map[string]string{
		proj + "/repository/compare?from=" + shaA + "&straight=false&to=" + shaB: "compare-empty.http",
		proj + "/repository/compare?from=" + shaB + "&straight=false&to=" + shaA: "compare-commits.http",
		proj + "/repository/compare?from=" + shaC + "&straight=false&to=" + shaB: "compare-404.http",
		proj + "/repository/commits/main":                                        "commit-main-304.http",
	})
	src := gitlabOn(srv, rec.token)
	if rel, err := src.Compare(shaA, shaB); err != nil || rel != RelBehind {
		t.Fatalf("base has commits head has not: %q %v", rel, err)
	}
	if rel, err := src.Compare(shaC, shaB); err != nil || rel != RelDiverged {
		t.Fatalf("a commit the platform does not know: %q %v", rel, err)
	}
	if _, _, nm, err := src.Head("main", `W/"7b1d9c0e5f3a"`); err != nil || !nm {
		t.Fatalf("304: %v %v", nm, err)
	}
}

func TestSourceTheTokenIsNotInAnyErrorText(t *testing.T) {
	for _, kind := range []string{"github", "gitlab"} {
		file, target := "bad-credentials.http", "/repos/acme/tools/commits/main"
		if kind == "gitlab" {
			file, target = "unauthorized.http", "/api/v4/projects/acme%2Ftools/repository/commits/main"
		}
		rec, srv := newRecorded(t, kind, map[string]string{target: file})
		cfg := sourceConfig{Kind: kind, BaseURL: srv.URL, Repo: "acme/tools", token: rec.token, hookSecret: "hook-SECRET-2"}
		var se *SourceError
		_, _, _, err := newSource(cfg).Head("main", "")
		if !errors.As(err, &se) || se.Status != 401 {
			t.Fatalf("%s: the platform said 401: %v", kind, err)
		}
		// the platform's own answer repeats the token (`Bad credentials: <token>`); the error says what it said without it
		if strings.Contains(err.Error(), rec.token) || !strings.Contains(err.Error(), "***") {
			t.Fatalf("%s: the error text holds the token: %q", kind, err.Error())
		}
	}
	// an answer from a server that is not there: the error holds neither the token nor the address's login
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	_, _, _, err := newSource(sourceConfig{Kind: "github", BaseURL: srv.URL, Repo: "acme/tools", token: "tok-NOT-SHOWN"}).Head("main", "")
	if err == nil || strings.Contains(err.Error(), "tok-NOT-SHOWN") {
		t.Fatalf("no answer: %v", err)
	}
}

// The token travels in a header that Go's client does not drop when a redirect leaves for another host; no redirect is followed.
func TestSourceARedirectIsNotFollowedAndTheTokenStaysHome(t *testing.T) {
	var other []http.Header
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other = append(other, r.Header.Clone())
		_, _ = w.Write([]byte(`{"id":"` + shaA + `"}`))
	}))
	defer elsewhere.Close()
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusFound)
	}))
	defer home.Close()
	_, _, _, err := gitlabOn(home, "glpat-TOKENECHO").Head("main", "")
	if err == nil {
		t.Fatal("a redirect is an error, not a second request")
	}
	if len(other) != 0 {
		t.Fatalf("the other host was asked, with %v", other)
	}
}

func TestSourceAFileBiggerThanAShareIsNotRead(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), maxSourceFile+10))
	}))
	defer big.Close()
	if _, err := githubOn(big, "t").Get(shaA, "big.bin"); !errors.Is(err, errTooBig) {
		t.Fatalf("a file over the limit: %v", err)
	}
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), maxSourceFile))
	}))
	defer ok.Close()
	if b, err := githubOn(ok, "t").Get(shaA, "just-fits.bin"); err != nil || len(b) != maxSourceFile {
		t.Fatalf("a file of exactly the limit is read: %d %v", len(b), err)
	}
}

func TestSourceAPathOfThePlatformIsEscapedInTheAddress(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.RequestURI
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	if _, err := githubOn(srv, "t").Get(shaA, "ops/a b/c?d#e%2f.md"); err != nil {
		t.Fatal(err)
	}
	if got != "/repos/acme/tools/contents/ops/a%20b/c%3Fd%23e%252f.md?ref="+shaA {
		t.Fatalf("a path is escaped segment by segment, a query or a fragment in it is part of the name: %s", got)
	}
	if _, err := gitlabOn(srv, "t").Get(shaA, "ops/a b.md"); err != nil {
		t.Fatal(err)
	}
	if got != "/api/v4/projects/acme%2Ftools/repository/files/ops%2Fa%20b.md/raw?ref="+shaA {
		t.Fatalf("gitlab takes the whole path as one segment: %s", got)
	}
}

func TestSourceSettingsAreChecked(t *testing.T) {
	e := newClkEnv(t)
	set := func(kv map[string]any) { e.srv.settings = kv }
	good := map[string]any{"SourceKind": "github", "SourceRepo": "acme/tools", "SourceToken": "tok", "SourceHookSecret": "hs"}
	merge := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range good {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	set(map[string]any{})
	if _, configured, err := e.p.sourceSettings(); configured || err != nil {
		t.Fatalf("no kind, no source: %v %v", configured, err)
	}
	set(good)
	c, configured, err := e.p.sourceSettings()
	if !configured || err != nil || c.Ref != "main" || c.BaseURL != "https://api.github.com" || c.Root != "" {
		t.Fatalf("defaults: %+v %v %v", c, configured, err)
	}
	for name, extra := range map[string]map[string]any{
		"kind":    {"SourceKind": "svn"},
		"base":    {"SourceBaseURL": "ftp://example.com"},
		"login":   {"SourceBaseURL": "https://user:pw@example.com"},
		"repo":    {"SourceRepo": "acme/../etc"},
		"repo2":   {"SourceRepo": "acme/tools with space"},
		"repo3":   {"SourceRepo": "acme/./tools"},
		"ref":     {"SourceRef": "main/../x"},
		"root":    {"SourceRoot": "../outside"},
		"rootabs": {"SourceRoot": "ops/./x"},
		"token":   {"SourceToken": ""},
	} {
		set(merge(extra))
		if _, _, err := e.p.sourceSettings(); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	set(merge(map[string]any{"SourceRoot": "/ops/", "SourceRef": "release/2026", "SourceKind": "GitLab", "SourceBaseURL": "https://git.example.com/"}))
	if c, _, err := e.p.sourceSettings(); err != nil || c.Root != "ops" || c.Ref != "release/2026" || c.Kind != "gitlab" || c.BaseURL != "https://git.example.com" {
		t.Fatalf("normalised: %+v %v", c, err)
	}
}
