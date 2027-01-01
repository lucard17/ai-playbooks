package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The limits of one share: the same as the local ones (plan_source.MAX_FILES, MAX_BYTES).
const (
	maxFiles    = 200
	maxBytes    = 5 << 20
	maxTextSize = 1 << 20
	maxBody     = 2*maxBytes + maxTextSize // base64 makes the files a third bigger; the rest is text, paths and structure
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type publishFile struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	Exec   bool   `json:"exec"`
	SHA256 string `json:"sha256"`
	Data   string `json:"data"` // base64 of the bytes
}

type publishRequest struct {
	Text      string        `json:"text"`
	Structure string        `json:"structure"`
	Files     []publishFile `json:"files"`
}

func (p *Plugin) routes() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		bot, why := p.botState()
		out := map[string]string{"status": "ok", "bot": bot, "site_url": p.siteURL()}
		if why != "" && p.isAdmin(userID(r)) { // the cause is for an administrator: it may name a setting or a permission
			out["bot_error"] = why
		}
		writeJSON(w, http.StatusOK, out) // site_url: where the tool takes the base of its links (empty when the server has none)
	})
	m.HandleFunc("GET /api/v1/playbooks", p.list)
	m.HandleFunc("POST /api/v1/playbooks/{name}/versions", p.publish)
	m.HandleFunc("GET /api/v1/playbooks/{name}/versions", p.versions)
	m.HandleFunc("GET /api/v1/playbooks/{name}/versions/{n}", p.version)
	m.HandleFunc("GET /api/v1/playbooks/{name}/versions/{n}/file", p.file)
	m.HandleFunc("GET /api/v1/playbooks/{name}/diff", p.diff)
	m.HandleFunc("GET /api/v1/playbooks/{name}/agreement", p.agreement)
	m.HandleFunc("POST /api/v1/playbooks/{name}/versions/{n}/agreement", p.agree)
	m.HandleFunc("POST /api/v1/playbooks/{name}/runs/{run}/events", p.runEvents)
	m.HandleFunc("POST /api/v1/runs/{run}/marks", p.runMark)
	m.HandleFunc("POST /api/v1/runs/{run}/revision", p.runRevision)
	m.HandleFunc("POST /api/v1/runs/{run}/finish", p.runFinish)
	m.HandleFunc("POST /api/v1/runs/{run}/pause", p.runPause)
	m.HandleFunc("POST /api/v1/runs/{run}/adopt", p.runAdopt)
	m.HandleFunc("POST /api/v1/runs/{run}/ping", p.ping)
	m.HandleFunc("GET /api/v1/playbooks/{name}/runs", p.playbookRuns)
	m.HandleFunc("POST /api/v1/playbooks/{name}/runs", p.requestRun)
	m.HandleFunc("GET /api/v1/playbooks/{name}/standing", p.standingState)
	m.HandleFunc("GET /api/v1/playbooks/{name}/roles", p.roleCheck)
	m.HandleFunc("POST /api/v1/playbooks/{name}/standing/card", p.standingCard)
	m.HandleFunc("POST /api/v1/grants/card", p.grantCard)
	m.HandleFunc("GET /api/v1/grants", p.grants)
	m.HandleFunc("GET /api/v1/grants/{id}", p.oneGrant)
	m.HandleFunc("POST /api/v1/grants/{id}/withdraw-request", p.grantWithdrawAsk)
	m.HandleFunc("POST /api/v1/permissions/{id}/withdraw-request", p.permissionWithdrawAsk)
	m.HandleFunc("POST /api/v1/playbooks/{name}/archive", p.archive)
	m.HandleFunc("GET /api/v1/playbooks/{name}/archive", p.archiveState)
	m.HandleFunc("POST /api/v1/playbooks/archive-batch", p.archiveBatch)
	m.HandleFunc("POST /api/v1/runs/{run}/cancel", p.runCancel)
	m.HandleFunc("POST /api/v1/runs/cancel-batch", p.runCancelBatch)
	m.HandleFunc("POST /api/v1/runs/cancel-batch/card", p.runCancelBatchAsk)
	m.HandleFunc("POST /api/v1/runs/{run}/withdraw", p.runWithdraw)
	m.HandleFunc("POST /api/v1/runs/{run}/cancel-request", p.runCancelAsk)
	m.HandleFunc("POST /api/v1/playbooks/{name}/archive-request", p.archiveAsk)
	m.HandleFunc("GET /api/v1/clocks", p.clocks)
	m.HandleFunc("GET /api/v1/runs", p.allRuns)
	m.HandleFunc("GET /api/v1/runs/{run}", p.oneRun)
	m.HandleFunc("GET /api/v1/permissions/{id}", p.permission)
	m.HandleFunc("GET /api/v1/mandate", p.mandate)
	m.HandleFunc("GET /api/v1/categories", p.categories)
	m.HandleFunc("GET /api/v1/source", p.sourceStatus)
	m.HandleFunc("POST /api/v1/sources/import", p.sourceImport)
	m.HandleFunc("POST "+hookRoute, p.hookGit)
	return m
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func storeErr(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	fail(w, http.StatusInternalServerError, "storage error")
}

// page is where the person reads the playbook (Mattermost's custom route of the plugin); it is relative to the server.
func page(name string) string { return "/plug/" + pluginID + "/" + name }

func (p *Plugin) publish(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	// An account known to the server: a person or a bot (a bot publishes through the token ai-most holds for its role).
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	// A name that comes from git belongs to the source: only an import writes it, so a share costs nothing here (design.md, Decision 27).
	if meta, err := p.store.PlaybookMeta(name); err == nil && meta.Source == SourceGit {
		fail(w, http.StatusConflict, fromGit(name))
		return
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		storeErr(w, err)
		return
	}
	var req publishRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	if strings.TrimSpace(req.Text) == "" || len(req.Text) > maxTextSize {
		fail(w, http.StatusBadRequest, "the playbook text is empty or too long")
		return
	}
	if len(req.Files) > maxFiles {
		fail(w, http.StatusRequestEntityTooLarge, "too many files")
		return
	}
	// The first account that publishes a name owns it; new versions come from the owner and the owner's bots only. This stops
	// accidents and name collisions between trusted accounts; it is not a defence against a hostile account. The check is made
	// before anything is decoded or built, so an account that may not publish the name costs the server nothing; the store
	// checks again, in the step that writes the version.
	if owner, err := p.store.Owner(name); err == nil && !p.mayPublish(uid, owner) {
		fail(w, http.StatusForbidden, notYours(name))
		return
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		storeErr(w, err)
		return
	}
	refs, blobs, byKey, bad, msg := buildFiles(req.Files)
	if bad != 0 {
		fail(w, bad, msg)
		return
	}
	// The text the person reads is the text the stored files make (the digest covers the files, not a text a bot sends), and it
	// is a plan the server itself can read.
	made, err := textOfVersion(name, byKey, maxTextSize)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if made != req.Text {
		fail(w, http.StatusBadRequest, "the playbook text sent is not the text the server builds from the files sent")
		return
	}
	plan, perrs := ParsePlan(req.Text)
	if plan == nil {
		fail(w, http.StatusBadRequest, "the server cannot parse the playbook: "+strings.Join(perrs, "; "))
		return
	}
	if bad := playbookProblems(plan); bad != "" {
		fail(w, http.StatusBadRequest, "the server refuses the playbook: "+bad)
		return
	}
	owner := uid
	if o, oerr := p.store.Owner(name); oerr == nil {
		owner = o
	} else if !errors.Is(oerr, ErrNotFound) {
		storeErr(w, oerr)
		return
	}
	if msg, why := p.variantPersonProblem(plan, owner); why != nil {
		why.write(w)
		return
	} else if msg != "" {
		fail(w, http.StatusBadRequest, "the server refuses the playbook: "+msg)
		return
	}
	if _, _, derr := digestAndFlexibleOfVersion(Version{Files: refs}, func(sha string) ([]byte, error) {
		b, ok := blobs[sha]
		if !ok {
			return nil, ErrNotFound
		}
		return b, nil
	}); derr != nil {
		fail(w, http.StatusBadRequest, "the server refuses the playbook: "+derr.Error())
		return
	}
	for sha, data := range blobs {
		if err := p.store.PutBlob(sha, data); err != nil {
			storeErr(w, err)
			return
		}
	}
	tsha := sha256.Sum256([]byte(req.Text))
	n, created, err := p.store.AddVersion(Version{
		Playbook: name, Text: req.Text, TextSHA: hex.EncodeToString(tsha[:]), Structure: req.Structure,
		SharedBy: uid, SharedAt: p.now().Unix(), Files: refs,
	}, func(owner string) bool { return p.mayPublish(uid, owner) })
	if errors.Is(err, ErrFromGit) {
		fail(w, http.StatusConflict, fromGit(name))
		return
	}
	if errors.Is(err, ErrForbidden) {
		fail(w, http.StatusForbidden, notYours(name))
		return
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	code := http.StatusOK
	if created {
		code = http.StatusCreated
		p.withdrawStanding(name, n)
		p.noteAllowedEdit(name, n)
		if runs, err := p.store.Runs(name, 0); err != nil {
			p.logf("%s: the runs were not looked at after version %d: %v", name, n, err)
		} else {
			for _, r := range runs {
				p.offerReagree(r)
			}
		}
	}
	writeJSON(w, code, map[string]any{"playbook": name, "version": n, "created": created, "page": page(name)})
}

// buildFiles checks the files of a share, or of a version read from git, and makes what is stored: the references, the contents by their
// sha256 and the bytes by key. code is 0 when the files are fine, else the status and the reason a share is refused with. The one place
// both ways in are held to the same limits and the same checks.
func buildFiles(files []publishFile) (refs []FileRef, blobs map[string][]byte, byKey map[string][]byte, code int, msg string) {
	refs = make([]FileRef, 0, len(files))
	blobs = map[string][]byte{}
	byKey = map[string][]byte{}
	seen := map[string]bool{}
	total := 0
	for _, f := range files {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil || f.Key == "" || len(f.Key) > 1024 || seen[f.Key] || badPath(f.Path) {
			return nil, nil, nil, http.StatusBadRequest, "bad file entry"
		}
		if why := badEntry(f); why != "" {
			return nil, nil, nil, http.StatusBadRequest, "bad file entry: " + why
		}
		seen[f.Key] = true
		byKey[f.Key] = data
		total += len(data)
		if total > maxBytes {
			return nil, nil, nil, http.StatusRequestEntityTooLarge, "too many bytes"
		}
		sum := sha256.Sum256(data) // the server's own hash: a hash sent with the bytes is only checked
		sha := hex.EncodeToString(sum[:])
		if f.SHA256 != sha {
			return nil, nil, nil, http.StatusBadRequest, "file " + f.Key + ": the sha256 does not match its bytes"
		}
		blobs[sha] = data
		refs = append(refs, FileRef{Key: f.Key, Path: f.Path, Exec: f.Exec, SHA256: sha})
	}
	return refs, blobs, byKey, 0, ""
}

func fromGit(name string) string {
	return "this playbook comes from git: " + name + " is read from the repository, change it there; a share cannot write it"
}

func notYours(name string) string {
	return "the playbook name " + name + " belongs to another account: only its owner and the owner's bots can publish a new version"
}

func (p *Plugin) knownAccount(uid string) bool {
	u, appErr := p.API.GetUser(uid)
	return appErr == nil && u != nil
}

// mayPublish: both accounts stand for the same person. A person stands for herself, a bot for the person who owns it, so the
// owner, her bots, and (when a bot owns the name) she and her other bots may publish; another person's bot may not.
func (p *Plugin) mayPublish(uid, owner string) bool {
	return p.principal(uid) == p.principal(owner)
}

func (p *Plugin) principal(id string) string {
	if o := p.botOwner(id); o != "" {
		return o
	}
	return id
}

// botOwner is the owner of a Mattermost bot account, or "" when the account is not a bot.
func (p *Plugin) botOwner(id string) string {
	b, appErr := p.API.GetBot(id, false)
	if appErr != nil || b == nil {
		return ""
	}
	return b.OwnerId
}

// badEntry says what is wrong with a file entry's key and path together: the line of a byte key in the digest has no path, so the
// path the page shows must be the one the key names (`file:<path>`, `concept-file:<path>`), and the plan's file is not executable.
func badEntry(f publishFile) string {
	for _, prefix := range []string{"file:", "concept-file:"} {
		if tail, is := strings.CutPrefix(f.Key, prefix); is && f.Path != tail {
			return "the path of " + f.Key + " is not " + tail
		}
	}
	if f.Key == planKey && f.Exec {
		return "the playbook file is not executable"
	}
	return ""
}

func badPath(s string) bool {
	return s == "" || strings.HasPrefix(s, "/") || strings.Contains(s, `\`) || path.Clean(s) != s || s == ".." || strings.HasPrefix(s, "../")
}

// list answers `GET /api/v1/playbooks`: the playbooks that are not archived (also `?archived=0`); `?archived=1` the archived ones only, `?archived=all`
// both. Each item says whether it is archived.
func (p *Plugin) list(w http.ResponseWriter, r *http.Request) {
	which := r.URL.Query().Get("archived")
	if !isIn(which, "", "0", "1", "all") {
		fail(w, http.StatusBadRequest, "archived is 0 (not archived), 1 (archived), all or left out")
		return
	}
	names, err := p.store.Playbooks()
	if err != nil {
		storeErr(w, err)
		return
	}
	metas, err := p.store.PlaybookMetas()
	if err != nil {
		storeErr(w, err)
		return
	}
	counts := map[string]int{} // how many runs each playbook has, for the sort "most runs"
	if c, err := p.store.RunCounts(); err == nil {
		counts = c
	}
	out := []map[string]any{}
	for _, name := range names {
		if archived := metas[name].ArchivedAt != 0; (which == "1" && !archived) || ((which == "" || which == "0") && archived) {
			continue
		}
		vs, err := p.store.Versions(name)
		if err != nil || len(vs) == 0 {
			continue
		}
		last := vs[len(vs)-1]
		item := map[string]any{"name": name, "version": last.N, "shared_by": last.SharedBy, "shared_at": last.SharedAt, "page": page(name), "runs": counts[name], "archived": metas[name].ArchivedAt != 0}
		if plan, _ := ParsePlan(last.Text); plan != nil { // what a search looks in: the title and the goal of the plan
			item["title"], item["goal"] = plan.Title, plan.Goal
		}
		if m := metas[name]; m.Source == SourceGit {
			item["source"], item["category"], item["source_sha"] = SourceGit, m.Category, last.SourceSHA
			if m.GoneAt != 0 {
				item["gone"] = true
			}
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *Plugin) versions(w http.ResponseWriter, r *http.Request) {
	vs, err := p.store.Versions(r.PathValue("name"))
	if err != nil {
		storeErr(w, err)
		return
	}
	if len(vs) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	out := make([]map[string]any, len(vs))
	for i, v := range vs {
		out[i] = map[string]any{"n": v.N, "text_sha": v.TextSHA, "shared_by": v.SharedBy, "shared_at": v.SharedAt, "files": len(v.Files)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *Plugin) version(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		fail(w, http.StatusBadRequest, "bad version")
		return
	}
	v, err := p.store.Version(r.PathValue("name"), n)
	if err != nil {
		storeErr(w, err)
		return
	}
	files := make([]FileRef, len(v.Files)) // a copy: the store's own slice is not changed
	for i, f := range v.Files {
		f.Size, err = p.store.BlobSize(f.SHA256)
		if err != nil {
			storeErr(w, err)
			return
		}
		files[i] = f
	}
	v.Files = files
	digest, err := p.VersionDigest(v)
	if err != nil {
		storeErr(w, err)
		return
	}
	// The steps are read from the text by the plugin itself, never from the structure the publisher sent.
	view := versionView{Version: v, Digest: digest, Approvers: ParseApprovers(v.Text)}
	if plan, errs := ParsePlan(v.Text); plan != nil {
		view.Plan, view.Fingerprints = plan.Canon(), Fingerprints(plan.Steps, planMode(plan))
		order := map[string][]string{}
		for _, st := range plan.Steps {
			if names := variantNames(st); len(names) > 0 {
				order[StepNum(st)] = names
			}
		}
		if len(order) > 0 {
			view.VariantOrder = order
		}
	} else {
		view.PlanErrors = errs
	}
	writeJSON(w, http.StatusOK, view)
}

// versionView is a version as the page reads it: what is stored, and what the plugin itself computed from it.
type versionView struct {
	Version
	Digest       string              `json:"digest"`
	Approvers    []string            `json:"approvers"`
	Plan         map[string]any      `json:"plan"`
	PlanErrors   []string            `json:"plan_errors,omitempty"`
	Fingerprints map[string]string   `json:"fingerprints,omitempty"`
	VariantOrder map[string][]string `json:"variant_order,omitempty"`
}

// file serves one copy in full, as bytes; the key is in the query because a key holds slashes and colons.
func (p *Plugin) file(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		fail(w, http.StatusBadRequest, "bad version")
		return
	}
	v, err := p.store.Version(r.PathValue("name"), n)
	if err != nil {
		storeErr(w, err)
		return
	}
	key := r.URL.Query().Get("key")
	for _, f := range v.Files {
		if f.Key != key {
			continue
		}
		b, err := p.store.Blob(f.SHA256)
		if err != nil {
			storeErr(w, err)
			return
		}
		if !setHeader(w, "Content-Type", "application/octet-stream") {
			return
		}
		setHeader(w, "X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b)
		return
	}
	fail(w, http.StatusNotFound, "not found")
}

type fileDiff struct {
	Key      string     `json:"key"`
	Path     string     `json:"path"`
	Status   string     `json:"status"` // same | changed | added | removed
	Binary   bool       `json:"binary,omitempty"`
	TooLarge bool       `json:"too_large,omitempty"`
	ExecFrom bool       `json:"exec_from,omitempty"`
	ExecTo   bool       `json:"exec_to,omitempty"`
	Diff     []DiffLine `json:"diff,omitempty"`
}

// diff compares two versions: the plan text and every file, with the line difference of each changed text.
func (p *Plugin) diff(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	a, errA := strconv.Atoi(r.URL.Query().Get("from"))
	b, errB := strconv.Atoi(r.URL.Query().Get("to"))
	if errA != nil || errB != nil {
		fail(w, http.StatusBadRequest, "from and to are version numbers")
		return
	}
	va, err := p.store.Version(name, a)
	if err != nil {
		storeErr(w, err)
		return
	}
	vb, err := p.store.Version(name, b)
	if err != nil {
		storeErr(w, err)
		return
	}
	textDiff := map[string]any{"changed": va.Text != vb.Text}
	if va.Text != vb.Text {
		if d, ok := lineDiff(va.Text, vb.Text); ok {
			textDiff["diff"] = d
		} else {
			textDiff["too_large"] = true
		}
	}
	byKey := func(v Version) map[string]FileRef {
		m := map[string]FileRef{}
		for _, f := range v.Files {
			m[f.Key] = f
		}
		return m
	}
	fa, fb := byKey(va), byKey(vb)
	keys := map[string]bool{}
	for k := range fa {
		keys[k] = true
	}
	for k := range fb {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	files := []fileDiff{}
	for _, k := range sorted {
		x, hasX := fa[k]
		y, hasY := fb[k]
		d := fileDiff{Key: k, Path: y.Path, ExecFrom: x.Exec, ExecTo: y.Exec}
		switch {
		case !hasX:
			d.Status = "added"
		case !hasY:
			d.Status, d.Path = "removed", x.Path
		case x.SHA256 == y.SHA256 && x == y:
			d.Status = "same"
		default:
			d.Status = "changed"
		}
		if d.Status == "changed" && x.SHA256 != y.SHA256 {
			ba, errA := p.store.Blob(x.SHA256)
			bb, errB := p.store.Blob(y.SHA256)
			if errA != nil || errB != nil {
				fail(w, http.StatusInternalServerError, "storage error")
				return
			}
			if !isText(ba) || !isText(bb) {
				d.Binary = true
			} else if ld, ok := lineDiff(string(ba), string(bb)); ok {
				d.Diff = ld
			} else {
				d.TooLarge = true
			}
		}
		files = append(files, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": a, "to": b, "text": textDiff, "files": files})
}

// withdrawStanding withdraws the standing agreements of a playbook that the new version n does not keep: one is of the digest of the
// concept, its includes and its files, so a version that changes any of them (or has no concept) ends it at once (design.md, Decision 30).
func (p *Plugin) withdrawStanding(name string, n int) {
	p.withdrawGrantsByEdit() // each step on its own: a failed look at the standing agreement does not keep a grant alive
	unlock := p.lockStanding(name)
	defer unlock()
	vi, err := p.versionInfoOf(name, n)
	if err != nil {
		p.logf("%s: the standing agreement was not looked at after version %d: %v", name, n, err)
		return
	}
	if vs, verr := p.store.Versions(name); verr == nil && len(vs) > 0 && vs[len(vs)-1].N > n {
		return // a newer version was stored meanwhile: its own call orders the card and says it
	}
	now := p.now().Unix()
	ended := p.standingsEndedBy(name, vi.conceptDigest, now)
	cards, _ := p.store.StandingCards(name)
	closedOpenAsk, oldAskDigest := false, ""
	for _, c := range cards {
		if c.State == "on" && c.Digest != vi.conceptDigest && now < p.standingCardEnds(c) {
			closedOpenAsk = true
			if oldAskDigest == "" {
				oldAskDigest = c.Digest
			}
		}
	}
	got, err := p.store.WithdrawStandings(name, vi.conceptDigest, now, fmt.Sprintf("version %d changed the concept, an include or a file", n))
	if err != nil {
		p.logf("%s: the standing agreement was not withdrawn: %v", name, err)
		return
	}
	p.closeStandingCards(name, vi.conceptDigest)
	if len(ended) > 0 && got == 0 {
		ended = nil
	}
	p.reaskFromEdit(name, n, vi, ended, cards, closedOpenAsk, oldAskDigest, now)
}

// standingsEndedBy is the active standing agreements of a playbook that a version of another digest ends.
func (p *Plugin) standingsEndedBy(name, keep string, now int64) []Standing {
	st, err := p.store.Standings(name)
	if err != nil {
		return nil
	}
	var out []Standing
	for _, s := range st {
		if s.Digest != keep && standingState(s, now) == "active" {
			out = append(out, s)
		}
	}
	return out
}

// noteAllowedEdit says one line in the playbook's thread when version n is an allowed edit of version n-1: the same contract
// digest and other explanations (D5), or for a draft the same frame digest and step revisions inside the frame (D12).
func (p *Plugin) noteAllowedEdit(name string, n int) {
	if n < 2 {
		return
	}
	vs, err := p.store.Versions(name)
	if err != nil || len(vs) < n {
		return
	}
	prev, cur := vs[n-2], vs[n-1]
	dp, errp := p.VersionDigest(prev)
	dc, errc := p.VersionDigest(cur)
	if errp != nil || errc != nil || dp != dc {
		return
	}
	channel, thread := p.playbookThread(name)
	if channel == "" || thread == "" {
		p.logf("%s: version %d is an allowed edit but the playbook has no thread to say so", name, n)
		return
	}
	key := "publish.same_contract"
	if plan, _ := ParsePlan(cur.Text); plan != nil && plan.Mode == "draft" {
		key = "publish.same_frame"
	}
	p.sayInThread(channel, thread, p.tr(key, n, name))
}

// playbookThread is the thread of the playbook: the card of its latest agreement, a standing card, or a run's thread.
func (p *Plugin) playbookThread(name string) (channel, thread string) {
	if ags, err := p.store.Agreements(name); err == nil {
		for i := len(ags) - 1; i >= 0; i-- {
			if ch, th := p.threadOfPosts(ags[i].Card, ags[i].Record); ch != "" && th != "" {
				return ch, th
			}
		}
	}
	if cards, err := p.store.StandingCards(name); err == nil {
		if ch, th := p.cardsThread(cards); ch != "" && th != "" {
			return ch, th
		}
	}
	if sts, err := p.store.Standings(name); err == nil {
		for i := len(sts) - 1; i >= 0; i-- {
			if ch, th := p.standingOwnThread(sts[i]); ch != "" && th != "" {
				return ch, th
			}
		}
	}
	if runs, err := p.store.Runs(name, 1); err == nil {
		for _, r := range runs {
			if r.Channel != "" && r.Thread != "" {
				return r.Channel, r.Thread
			}
		}
	}
	return "", ""
}
