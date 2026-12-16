package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// gitlabSource reads a project through the v4 REST API of GitLab (gitlab.com or a server of one's own).
type gitlabSource struct {
	h    *sourceHTTP
	repo string // group/.../project
}

func (g *gitlabSource) project(rest string) string {
	return "/api/v4/projects/" + url.PathEscape(g.repo) + rest
}

func (g *gitlabSource) Head(ref, etag string) (string, string, bool, error) {
	a, err := g.h.do("head of "+ref, g.project("/repository/commits/"+url.PathEscape(ref)), nil, "application/json", etag, maxAnswer)
	if err != nil {
		return "", "", false, err
	}
	if a.status == http.StatusNotModified {
		return "", etag, true, nil
	}
	var c struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(a.body, &c) != nil || needSHA("head of "+ref, c.ID) != nil {
		return "", "", false, &SourceError{Op: "head of " + ref, Status: a.status, Msg: "the answer names no commit"}
	}
	return c.ID, a.header.Get("ETag"), false, nil
}

const maxTreePages = 100 // pages of 100 entries: a tree of ten thousand files is the most that is read

func (g *gitlabSource) List(sha string) ([]TreeEntry, error) {
	if err := needSHA("tree", sha); err != nil {
		return nil, err
	}
	var out []TreeEntry
	page := "1"
	for i := 0; page != ""; i++ {
		if i >= maxTreePages {
			return nil, &SourceError{Op: "tree", Msg: "the tree has more files than are read"}
		}
		a, err := g.h.do("tree", g.project("/repository/tree"), url.Values{"ref": {sha}, "recursive": {"true"}, "per_page": {"100"}, "page": {page}}, "application/json", "", maxAnswer)
		if err != nil {
			return nil, err
		}
		var list []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Mode string `json:"mode"`
		}
		if json.Unmarshal(a.body, &list) != nil {
			return nil, &SourceError{Op: "tree", Status: a.status, Msg: "the answer is not a tree"}
		}
		for _, e := range list {
			if e.Type == "blob" {
				out = append(out, TreeEntry{Path: e.Path, Exec: e.Mode == "100755", Symlink: e.Mode == "120000"})
			}
		}
		page = a.header.Get("X-Next-Page")
		if n, err := strconv.Atoi(page); err != nil || n < 1 {
			page = ""
		}
	}
	return out, nil
}

func (g *gitlabSource) Get(sha, p string) ([]byte, error) {
	if err := needSHA("file", sha); err != nil {
		return nil, err
	}
	a, err := g.h.do("file", g.project("/repository/files/"+url.PathEscape(p)+"/raw"), url.Values{"ref": {sha}}, "application/octet-stream", "", maxSourceFile)
	if err != nil {
		return nil, bigFile(err)
	}
	return a.body, nil
}

// compared is how many commits `to` has that `from` has not; ok is false when the platform does not know one of them.
func (g *gitlabSource) compared(from, to string) (n int, ok bool, err error) {
	a, err := g.h.do("compare", g.project("/repository/compare"), url.Values{"from": {from}, "to": {to}, "straight": {"false"}}, "application/json", "", maxAnswer)
	if err != nil {
		if a != nil && a.status == http.StatusNotFound {
			return 0, false, nil
		}
		return 0, false, err
	}
	var c struct {
		Commits []json.RawMessage `json:"commits"`
	}
	if json.Unmarshal(a.body, &c) != nil {
		return 0, false, &SourceError{Op: "compare", Status: a.status, Msg: "the answer is not a comparison"}
	}
	return len(c.Commits), true, nil
}

// Compare: GitLab gives the commits of one side against the other, not a status, so the status is made of two comparisons.
func (g *gitlabSource) Compare(base, head string) (Relation, error) {
	if err := needSHA("compare", base, head); err != nil {
		return "", err
	}
	if base == head {
		return RelIdentical, nil
	}
	forward, ok, err := g.compared(base, head)
	if err != nil {
		return "", err
	}
	if !ok {
		return RelDiverged, nil
	}
	back, ok, err := g.compared(head, base)
	if err != nil {
		return "", err
	}
	switch {
	case !ok:
		return RelDiverged, nil
	case forward > 0 && back == 0:
		return RelAhead, nil
	case forward == 0 && back == 0:
		return RelIdentical, nil
	case forward == 0:
		return RelBehind, nil
	}
	return RelDiverged, nil
}
