package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// githubSource reads a repository through the REST API of GitHub (api.github.com or an Enterprise server's /api/v3).
type githubSource struct {
	h    *sourceHTTP
	repo string // owner/name
}

func (g *githubSource) repoPath(rest ...string) string {
	return "/repos/" + escPath(g.repo) + strings.Join(rest, "")
}

const githubJSON = "application/vnd.github+json"

func (g *githubSource) Head(ref, etag string) (string, string, bool, error) {
	a, err := g.h.do("head of "+ref, g.repoPath("/commits/", escPath(ref)), nil, githubJSON, etag, maxAnswer)
	if err != nil {
		return "", "", false, err
	}
	if a.status == http.StatusNotModified {
		return "", etag, true, nil
	}
	var c struct {
		SHA string `json:"sha"`
	}
	if json.Unmarshal(a.body, &c) != nil || needSHA("head of "+ref, c.SHA) != nil {
		return "", "", false, &SourceError{Op: "head of " + ref, Status: a.status, Msg: "the answer names no commit"}
	}
	return c.SHA, a.header.Get("ETag"), false, nil
}

func (g *githubSource) List(sha string) ([]TreeEntry, error) {
	if err := needSHA("tree", sha); err != nil {
		return nil, err
	}
	a, err := g.h.do("tree", g.repoPath("/git/trees/", sha), url.Values{"recursive": {"1"}}, githubJSON, "", maxAnswer)
	if err != nil {
		return nil, err
	}
	var t struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		} `json:"tree"`
	}
	if json.Unmarshal(a.body, &t) != nil {
		return nil, &SourceError{Op: "tree", Status: a.status, Msg: "the answer is not a tree"}
	}
	if t.Truncated {
		return nil, &SourceError{Op: "tree", Status: a.status, Msg: "the tree is too big for the platform to list in one answer (narrow the repository, or move the playbooks to a smaller one)"}
	}
	var out []TreeEntry
	for _, e := range t.Tree {
		if e.Type != "blob" { // a folder, or a submodule ("commit"): neither is a file of a playbook
			continue
		}
		out = append(out, TreeEntry{Path: e.Path, Exec: e.Mode == "100755", Symlink: e.Mode == "120000", Size: e.Size})
	}
	return out, nil
}

func (g *githubSource) Get(sha, p string) ([]byte, error) {
	if err := needSHA("file", sha); err != nil {
		return nil, err
	}
	a, err := g.h.do("file", g.repoPath("/contents/", escPath(p)), url.Values{"ref": {sha}}, "application/vnd.github.raw+json", "", maxSourceFile)
	if err != nil {
		return nil, bigFile(err)
	}
	return a.body, nil
}

func (g *githubSource) Compare(base, head string) (Relation, error) {
	if err := needSHA("compare", base, head); err != nil {
		return "", err
	}
	a, err := g.h.do("compare", g.repoPath("/compare/", base, "...", head), nil, githubJSON, "", maxAnswer)
	if err != nil {
		if a != nil && a.status == http.StatusNotFound { // a commit the platform does not know any more: the history it was on is gone
			return RelDiverged, nil
		}
		return "", err
	}
	var c struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(a.body, &c) != nil {
		return "", &SourceError{Op: "compare", Status: a.status, Msg: "the answer is not a comparison"}
	}
	switch Relation(c.Status) {
	case RelAhead, RelIdentical, RelBehind, RelDiverged:
		return Relation(c.Status), nil
	}
	return "", &SourceError{Op: "compare", Status: a.status, Msg: "the comparison has a status that is not known"}
}

// bigFile turns the "answer too long" of a file into the error a playbook is refused with.
func bigFile(err error) error {
	if se, ok := err.(*SourceError); ok && se.Msg == "the answer is too long" {
		return errTooBig
	}
	return err
}
