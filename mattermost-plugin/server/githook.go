package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// The webhook and the routes of the source (design.md, Decision 27). The webhook is the one route that an unauthenticated caller
// reaches, so it does the least: it reads the body up to a limit, proves the sender by the signature over the exact bytes, and only then
// parses anything. It carries a commit's name and nothing else; what is imported is read from the platform with the plugin's own token.

const (
	hookRoute   = "/api/v1/hooks/git"
	maxHookBody = 1 << 20 // a push event is a few kilobytes
)

// verifyHook proves that the platform sent the body: GitHub signs it (HMAC-SHA256 in X-Hub-Signature-256), GitLab sends the secret
// itself (X-Gitlab-Token). Both comparisons take the same time whatever the guess.
func verifyHook(kind, secret string, h http.Header, body []byte) bool {
	if secret == "" {
		return false
	}
	if kind == "github" {
		got, ok := strings.CutPrefix(h.Get("X-Hub-Signature-256"), "sha256=")
		raw, err := hex.DecodeString(got)
		if !ok || err != nil {
			return false
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		return hmac.Equal(raw, mac.Sum(nil))
	}
	got, want := sha256.Sum256([]byte(h.Get("X-Gitlab-Token"))), sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// hookGit is the platform's push event. The signature is checked before the body is read as anything but bytes.
func (p *Plugin) hookGit(w http.ResponseWriter, r *http.Request) {
	cfg, configured, _ := p.sourceSettings()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHookBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, "the body is too long")
		} else {
			fail(w, http.StatusBadRequest, "the body could not be read")
		}
		return
	}
	if !configured || !verifyHook(cfg.Kind, cfg.hookSecret, r.Header, body) {
		fail(w, http.StatusUnauthorized, "the signature is not valid")
		return
	}
	// from here the sender is the platform
	event := r.Header.Get("X-GitHub-Event")
	if cfg.Kind == "gitlab" {
		event = map[bool]string{true: "push", false: ""}[r.Header.Get("X-Gitlab-Event") == "Push Hook"]
	}
	if event == "ping" {
		writeJSON(w, http.StatusOK, map[string]string{"ok": "pong"})
		return
	}
	if event != "push" {
		writeJSON(w, http.StatusOK, map[string]string{"ignored": "not a push"})
		return
	}
	var ev struct {
		Ref         string `json:"ref"`
		After       string `json:"after"`
		CheckoutSHA string `json:"checkout_sha"`
		Deleted     bool   `json:"deleted"`
	}
	if json.Unmarshal(body, &ev) != nil {
		fail(w, http.StatusBadRequest, "the body is not a push event")
		return
	}
	if ev.Ref != "refs/heads/"+cfg.Ref || ev.Deleted {
		writeJSON(w, http.StatusOK, map[string]string{"ignored": "not a push to the ref the plugin reads"})
		return
	}
	sha := ev.After
	if sha == "" {
		sha = ev.CheckoutSHA
	}
	if !hexSHA.MatchString(sha) {
		fail(w, http.StatusBadRequest, "the push names no commit")
		return
	}
	if strings.Trim(sha, "0") == "" {
		writeJSON(w, http.StatusOK, map[string]string{"ignored": "the ref was deleted"})
		return
	}
	if _, _, err := p.sourceSettings(); err != nil {
		p.slog(cfg, "a push came, but the source settings are not usable: %v", err)
		fail(w, http.StatusConflict, "the source settings are not usable: "+err.Error())
		return
	}
	src := p.source(cfg)
	p.run(func() { p.consider(cfg, src, sha, "hook") })
	writeJSON(w, http.StatusAccepted, map[string]string{"accepted": short(sha)})
}

// sourceView is the import's status for the page. It holds no token and no secret: only whether they are set.
type sourceView struct {
	Configured  bool     `json:"configured"`
	ConfigError string   `json:"config_error,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Repo        string   `json:"repo,omitempty"`
	Ref         string   `json:"ref,omitempty"`
	Root        string   `json:"root,omitempty"`
	TokenSet    bool     `json:"token_set"`
	HookSet     bool     `json:"hook_secret_set"`
	Status      string   `json:"status,omitempty"`
	Error       string   `json:"error,omitempty"`
	LastSHA     string   `json:"last_sha,omitempty"`
	HeldSHA     string   `json:"held_sha,omitempty"`
	At          int64    `json:"at,omitempty"`
	OKAt        int64    `json:"ok_at,omitempty"`
	Fails       int      `json:"fails,omitempty"`
	NextAt      int64    `json:"next_at,omitempty"`
	Problems    []string `json:"problems,omitempty"`
	Gone        []string `json:"gone,omitempty"`
	CanReimport bool     `json:"can_reimport"`
}

func (p *Plugin) viewOfSource(uid string) (sourceView, error) {
	cfg, configured, cerr := p.sourceSettings()
	out := sourceView{Configured: configured, Kind: cfg.Kind, Repo: cfg.Repo, Ref: cfg.Ref, Root: cfg.Root, TokenSet: cfg.token != "", HookSet: cfg.hookSecret != ""}
	if cerr != nil {
		out.ConfigError = cerr.Error()
	}
	st, err := p.store.SourceState()
	if err != nil {
		return out, err
	}
	out.Status, out.Error, out.LastSHA, out.HeldSHA = st.Status, scrub(st.Error, cfg.secrets()...), st.LastSHA, st.HeldSHA
	out.At, out.OKAt, out.Fails, out.NextAt = st.At, st.OKAt, st.Fails, st.NextAt
	for _, x := range st.Problems {
		out.Problems = append(out.Problems, scrub(x, cfg.secrets()...))
	}
	metas, err := p.store.PlaybookMetas()
	if err != nil {
		return out, err
	}
	for name, m := range metas {
		if m.Source == SourceGit && m.GoneAt != 0 {
			out.Gone = append(out.Gone, name)
		}
	}
	sort.Strings(out.Gone)
	out.CanReimport = p.isAdmin(uid)
	return out, nil
}

func (p *Plugin) isAdmin(uid string) bool {
	return p.API != nil && uid != "" && p.API.HasPermissionTo(uid, model.PermissionManageSystem)
}

// sourceStatus is what the playbooks page shows of the import.
func (p *Plugin) sourceStatus(w http.ResponseWriter, r *http.Request) {
	v, err := p.viewOfSource(userID(r))
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// sourceImport is an administrator's re-import: the ref's head, or the commit named, though it is not ahead of the last one imported.
func (p *Plugin) sourceImport(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	if !p.isAdmin(uid) {
		fail(w, http.StatusForbidden, "only a system administrator may decide an import")
		return
	}
	var req struct {
		SHA string `json:"sha"`
	}
	if r.ContentLength != 0 {
		if err := decodeBody(w, r, &req); err != nil {
			fail(w, http.StatusBadRequest, "bad body")
			return
		}
	}
	if req.SHA != "" && !hexSHA.MatchString(req.SHA) {
		fail(w, http.StatusBadRequest, "sha is a full commit id")
		return
	}
	cfg, configured, cerr := p.sourceSettings()
	if !configured || cerr != nil {
		why := "the plugin has no source of playbooks (the plugin settings SourceKind and the others)"
		if cerr != nil {
			why = cerr.Error()
		}
		fail(w, http.StatusConflict, why)
		return
	}
	if _, err := p.reimport(cfg, req.SHA); err != nil {
		fail(w, http.StatusBadGateway, clip(scrub(err.Error(), cfg.secrets()...), 300))
		return
	}
	v, err := p.viewOfSource(uid)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// categories groups the playbooks by their category: the folder that holds the playbook's folder in the repository (design.md,
// Decision 27); a playbook that was shared is in the group with the empty name.
func (p *Plugin) categories(w http.ResponseWriter, r *http.Request) {
	metas, err := p.store.PlaybookMetas()
	if err != nil {
		storeErr(w, err)
		return
	}
	groups := map[string][]string{}
	for name, m := range metas {
		if vs, err := p.store.Versions(name); err != nil || len(vs) == 0 {
			continue
		}
		groups[m.Category] = append(groups[m.Category], name)
	}
	cats := make([]string, 0, len(groups))
	for c := range groups {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	out := []map[string]any{}
	for _, c := range cats {
		sort.Strings(groups[c])
		out = append(out, map[string]any{"category": c, "playbooks": groups[c]})
	}
	writeJSON(w, http.StatusOK, out)
}
