package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// Slice 5 of playbook-plugin-run, "playbooks from git" (design.md, Decision 27): the webhook, the poll, the import of a commit, the
// versions it makes and the agreement card of each. The platform is the fake `fakeSource` (the two real ones are read in source_test.go);
// the edge is the fake of trigger_test.go. The time is the test's.

type fakeFile struct {
	data []byte
	exec bool
	link bool
}

type fakeSource struct {
	mu      sync.Mutex
	commits map[string]ftree // commit -> path -> file
	head    string
	etag    string
	notMod  bool
	rel     map[string]Relation // "base>head" -> relation; a pair that is not set is diverged (the platform does not know the commit)
	err     error               // every call fails with it
	listErr error
	asked   []string
	tooBig  map[string]bool // paths whose reading says the file is bigger than a share may be
}

func newFakeSource() *fakeSource {
	return &fakeSource{commits: map[string]ftree{}, rel: map[string]Relation{}, tooBig: map[string]bool{}}
}

func (f *fakeSource) note(s string) { f.asked = append(f.asked, s) }

func (f *fakeSource) Head(ref, etag string) (string, string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.note("head:" + etag)
	if f.err != nil {
		return "", "", false, f.err
	}
	if f.notMod && etag != "" && etag == f.etag {
		return "", etag, true, nil
	}
	return f.head, f.etag, false, nil
}

func (f *fakeSource) List(sha string) ([]TreeEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.note("list:" + short(sha))
	if f.err != nil {
		return nil, f.err
	}
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []TreeEntry
	for p, file := range f.commits[sha] {
		out = append(out, TreeEntry{Path: p, Exec: file.exec, Symlink: file.link, Size: int64(len(file.data))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (f *fakeSource) Get(sha, p string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.note("get:" + p)
	if f.err != nil {
		return nil, f.err
	}
	if f.tooBig[p] {
		return nil, errTooBig
	}
	file, ok := f.commits[sha][p]
	if !ok {
		return nil, &SourceError{Op: "file", Status: 404, Msg: "Not Found"}
	}
	return file.data, nil
}

func (f *fakeSource) Compare(base, head string) (Relation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.note("compare:" + short(base) + ">" + short(head))
	if f.err != nil {
		return "", f.err
	}
	if base == head {
		return RelIdentical, nil
	}
	if r, ok := f.rel[base+">"+head]; ok {
		return r, nil
	}
	return RelDiverged, nil
}

func (f *fakeSource) calls(prefix string) int {
	n := 0
	for _, a := range f.asked {
		if strings.HasPrefix(a, prefix) {
			n++
		}
	}
	return n
}

func sh(n int) string { return fmt.Sprintf("%040x", 0xabc000+n) }

type ftree map[string]fakeFile

func (t ftree) put(path, content string) ftree {
	out := ftree{}
	for k, v := range t {
		out[k] = v
	}
	out[path] = fakeFile{data: []byte(content)}
	return out
}

func (t ftree) without(prefix string) ftree {
	out := ftree{}
	for k, v := range t {
		if !strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out
}

// planOf is a plan that parses, approved by alice and carol, with `what` as the one thing its step does.
func planOf(what string) string {
	return strings.Replace(fmt.Sprintf(rollPlain, "", ""), "do       roll the release", "do       "+what, 1)
}

const hookSecret = "hook-SECRET-2"
const repoToken = "tok-SECRET-1"

type gitEnv struct {
	*clkEnv
	src  *fakeSource
	last string
}

func newGitEnv(t *testing.T) *gitEnv {
	c := newClkEnv(t)
	c.name = "backend"
	c.srv.users["root"] = "root"
	c.srv.admins = map[string]bool{"root": true}
	c.srv.settings["SourceKind"] = "github"
	c.srv.settings["SourceRepo"] = "acme/tools"
	c.srv.settings["SourceToken"] = repoToken
	c.srv.settings["SourceHookSecret"] = hookSecret
	c.srv.settings["SourceRoot"] = "ops"
	c.srv.settings["Confirmers"] = "alice,carol"
	g := &gitEnv{clkEnv: c, src: newFakeSource()}
	c.p.src = g.src
	c.p.spawn = func(f func()) { f() }
	return g
}

// commit stores a commit's tree and says it is ahead of `after` (or of nothing, for the first).
func (g *gitEnv) commit(sha string, t ftree, after string) string {
	g.src.commits[sha] = t
	if after != "" {
		g.src.rel[after+">"+sha] = RelAhead
	}
	return sha
}

func signature(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// hookPost sends the platform's call with no account (the platform has none).
func (g *gitEnv) hookPost(body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/v1/hooks/git", bytes.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	g.p.ServeHTTP(nil, w, r)
	return w
}

func pushBody(ref, sha string) []byte {
	b, _ := json.Marshal(map[string]any{"ref": ref, "after": sha, "before": sh(0), "repository": map[string]any{"full_name": "acme/tools"}})
	return b
}

// push is a signed push event of GitHub for the commit; the ref is where the commit is, and the call imports it.
func (g *gitEnv) push(sha string) *httptest.ResponseRecorder {
	g.src.head = sha
	body := pushBody("refs/heads/main", sha)
	return g.hookPost(body, map[string]string{"X-Hub-Signature-256": signature(hookSecret, body), "X-GitHub-Event": "push", "Content-Type": "application/json"})
}

func (g *gitEnv) mustPush(sha string) {
	g.t.Helper()
	if w := g.push(sha); w.Code != http.StatusAccepted {
		g.t.Fatalf("push %s: %d %s", short(sha), w.Code, w.Body.String())
	}
}

func (g *gitEnv) state() SourceState {
	g.t.Helper()
	st, err := g.p.store.SourceState()
	if err != nil {
		g.t.Fatal(err)
	}
	return st
}

func (g *gitEnv) versions(name string) []Version {
	g.t.Helper()
	vs, err := g.p.store.Versions(name)
	if err != nil {
		g.t.Fatal(err)
	}
	return vs
}

func (g *gitEnv) cardOf(name string, n int) string {
	g.t.Helper()
	vs := g.versions(name)
	if n > len(vs) || vs[n-1].SourceCard == "" {
		g.t.Fatalf("version %d of %s has no agreement card (versions %d)", n, name, len(vs))
	}
	return vs[n-1].SourceCard
}

// pressAgreement presses the agreement card as `user`, the way the edge records it.
func (g *gitEnv) pressAgreement(card, user, answer string) {
	g.t.Helper()
	o, ok := g.cards.orders[card]
	if !ok {
		g.t.Fatalf("%s is not a card the edge drew", card)
	}
	post := g.srv.posts[card]
	rec := g.press(post, pressOpts{user: user, answer: answer, requester: "pbot", id: o.ID, block: []any{o.Spec["commands"].([]string)[0]}})
	g.srv.seq++
	rec.RootId, rec.CreateAt = post.RootId, int64(g.srv.seq)
	if g.inCard {
		g.p.MessageHasBeenUpdated(nil, post, nil)
	} else {
		g.p.MessageHasBeenPosted(nil, rec)
	}
}

func (g *gitEnv) agreedNow() bool {
	g.t.Helper()
	m := decode(g.t, g.do("GET", "/api/v1/playbooks/"+g.name+"/agreement", "alice", nil))
	return m["agreed"] == true
}

// agree imports the commit and presses the agreement card of the playbook's latest version as alice.
func (g *gitEnv) agree(n int) {
	g.t.Helper()
	g.pressAgreement(g.cardOf(g.name, n), "alice", "yes")
	if !g.agreedNow() {
		g.t.Fatalf("version %d is not agreed after the press", n)
	}
}

// poll moves the clock past the wait and ticks: the tick runs the poll.
func (g *gitEnv) poll() {
	g.advance(pollEvery + time.Second)
	g.tick()
}

// gitNames are the names that came from git (the environment's own `retire` was shared).
func (g *gitEnv) gitNames() []string {
	g.t.Helper()
	metas, err := g.p.store.PlaybookMetas()
	if err != nil {
		g.t.Fatal(err)
	}
	out := []string{}
	for n, m := range metas {
		if m.Source == SourceGit {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// agreeCards are the agreement cards the plugin ordered, in order (the go cards of runs are the others).
func (g *gitEnv) agreeCards() []string {
	out := []string{}
	for _, id := range g.cards.order {
		if strings.HasPrefix(g.cards.orders[id].Spec["do"].(string), "agree to playbook") {
			out = append(out, id)
		}
	}
	return out
}

func baseTree() ftree {
	t := ftree{}
	root := filepath.Join("testdata", "tree")
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		t[filepath.ToSlash(rel)] = fakeFile{data: b, exec: info.Mode()&0o100 != 0}
		return nil
	})
	if err != nil {
		panic(err)
	}
	return t
}

func oneBackend(what string) ftree { return ftree{}.put("ops/rollout/backend/plan.md", planOf(what)) }

// ── the first commit, the card, the press ────────────────────────────────────────────────────────────────────────────────

func TestImportAPushMakesVersionOneWithItsCommitAndOrdersACardForIt(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	vs := g.versions("backend")
	if len(vs) != 1 || vs[0].SourceSHA != c1 || vs[0].SourcePath != "ops/rollout/backend" || vs[0].SharedBy != "pbot" || vs[0].N != 1 {
		t.Fatalf("version 1 from the commit: %+v", vs)
	}
	plan := []byte(planOf("roll the release"))
	want := hexsha([]byte("digest v2\nplan\t" + hexsha(plan) + "\n")) // what `aipb` computes from a checkout of that commit
	if d, _ := g.p.VersionDigest(vs[0]); d != want {
		t.Fatalf("digest %s, the tool's is %s", d, want)
	}
	meta, _ := g.p.store.PlaybookMeta("backend")
	if meta.Source != SourceGit || meta.Category != "rollout" || meta.SourcePath != "ops/rollout/backend" || meta.GoneAt != 0 {
		t.Fatalf("meta: %+v", meta)
	}
	st := g.state()
	if st.Status != StatusOK || st.LastSHA != c1 || st.OKAt == 0 || len(st.Problems) != 0 {
		t.Fatalf("state: %+v", st)
	}
	if len(g.agreeCards()) != 1 {
		t.Fatalf("one card for the one new version: %v", g.cards.order)
	}
	card := g.cards.order[0]
	o := g.cards.orders[card]
	if got := o.Spec["commands"].([]string)[0]; got != agreementLine("backend", 1, want) {
		t.Fatalf("the card's command block: %q", got)
	}
	if strings.Join(o.To, ",") != "alice,carol" || o.Channel != "chan-runs" || o.Root == "" {
		t.Fatalf("to the approvers, in the channel of the runs, in a thread: %+v", o)
	}
	if root := g.srv.posts[o.Root]; root == nil || root.UserId != "pbot" || !strings.Contains(root.Message, "commit "+short(c1)) {
		t.Fatalf("the thread opens with the plugin's own post naming the commit: %+v", root)
	}
	if name, n, err := g.p.store.VersionOfCard(card); err != nil || name != "backend" || n != 1 {
		t.Fatalf("the card is kept on the version: %s %d %v", name, n, err)
	}
	if g.agreedNow() {
		t.Fatal("a version read from git is not agreed until a person presses its card")
	}
}

func TestImportAPressOnTheAgreementCardAgreesAndNoOtherPressDoes(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll the release"), ""))
	card := g.cardOf("backend", 1)
	g.pressAgreement(card, "mallory", "yes") // not an approver
	if g.agreedNow() || !g.said("That press was not taken") {
		t.Fatal("a press that may not agree agrees nothing, and is answered on the card")
	}
	g.pressAgreement(card, "alice", "yes")
	m := decode(t, g.do("GET", "/api/v1/playbooks/backend/agreement", "alice", nil))
	ag, _ := m["agreement"].(map[string]any)
	if m["agreed"] != true || ag["agreed_by"] != "alice" || ag["via"] != "edge-card" || ag["card"] != card || ag["requester"] != "pbot" {
		t.Fatalf("agreement: %v", m)
	}
	if !g.said("Version 1 of backend is agreed by @alice") {
		t.Fatal("and said on the card")
	}
	g.pressAgreement(card, "carol", "yes") // a second yes adds nothing
	if ags, _ := g.p.store.Agreements("backend"); len(ags) != 1 {
		t.Fatalf("one agreement: %d", len(ags))
	}
}

func TestImportANoOnTheAgreementCardDeclinesItAndALaterYesDoesNotUndoIt(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll the release"), ""))
	card := g.cardOf("backend", 1)
	g.pressAgreement(card, "carol", "no")
	if !g.said("declined by @carol") {
		t.Fatal("said on the card")
	}
	g.pressAgreement(card, "alice", "yes") // the first valid press decides a card
	if g.agreedNow() {
		t.Fatal("a card that an approver declined agrees nothing")
	}
}

// A card that the plugin's bot did not ask for is no agreement card of a version from git, whatever its line says.
func TestImportACardAskedForByAnotherBotAgreesNothing(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll the release"), ""))
	vs := g.versions("backend")
	digest, _ := g.p.VersionDigest(vs[0])
	line := agreementLine("backend", 1, digest)
	text := g.headed("bot-alice", nil, "🛡 **Confirm: agree to playbook backend, version 1**\nRead the plan\n\n**Commands:**\n```\n"+line+"\n```")
	forged := g.card(cardOpts{requester: "bot-alice", block: line, text: text, id: "feed0001"})
	if err := g.p.store.SetVersionCard("backend", 1, forged.Id); err != nil {
		t.Fatal(err)
	}
	rec := g.press(forged, pressOpts{user: "alice", requester: "bot-alice", id: "feed0001", block: []any{line}})
	g.p.MessageHasBeenPosted(nil, rec)
	if g.agreedNow() {
		t.Fatal("a person's own bot cannot order the agreement card of a name that comes from git")
	}
}

// ── what a commit changes ────────────────────────────────────────────────────────────────────────────────────────────────

func TestImportAnUnrelatedMergeMakesNoVersionAndNoCard(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	g.agree(1)
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/elsewhere/notes.txt", "other folders only"), c1)
	g.mustPush(c2)
	if vs := g.versions("backend"); len(vs) != 1 || vs[0].SourceSHA != c1 {
		t.Fatalf("no new version: %+v", vs)
	}
	if len(g.agreeCards()) != 1 || !g.agreedNow() || g.state().LastSHA != c2 {
		t.Fatalf("no new card, the agreement stands, the baseline follows: %v %v %+v", g.cards.order, g.agreedNow(), g.state())
	}
}

func TestImportAChangedScriptMakesTheNextVersionAndARunUnderWayKeepsItsOwn(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	g.agree(1)
	id := g.asked()
	g.pressGo(id, "carol", "yes")
	digest1 := g.run(id).Digest
	if r := g.run(id); r.Phase != PhaseRunning || r.Version != 1 || digest1 == "" {
		t.Fatalf("the run is under way on version 1: %+v", r)
	}
	g.advance(time.Minute)
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll the release twice")), c1)
	g.mustPush(c2)
	vs := g.versions("backend")
	if len(vs) != 2 || vs[1].SourceSHA != c2 || vs[1].N != 2 || !strings.Contains(vs[1].Text, "roll the release twice") {
		t.Fatalf("version 2 with its commit: %+v", vs)
	}
	if g.agreedNow() {
		t.Fatal("the agreement of version 1 ended with the new version")
	}
	ags, _ := g.p.store.Agreements("backend")
	if len(ags) != 1 || ags[0].EndedAt == 0 || !strings.Contains(ags[0].EndedWhy, "version 2") {
		t.Fatalf("the old agreement ended and says why: %+v", ags)
	}
	if len(g.agreeCards()) != 2 || g.cards.orders[g.cardOf("backend", 2)].Spec["do"] != "agree to playbook backend, version 2" {
		t.Fatalf("a card for version 2: %v", g.cards.order)
	}
	if len(g.cards.closed) != 1 || g.cards.closed[0] != g.cardOf("backend", 1) {
		t.Fatalf("the card of version 1, which nobody needs now, is closed: %v", g.cards.closed)
	}
	if r := g.run(id); r.Phase != PhaseRunning || r.Version != 1 {
		t.Fatalf("the run keeps its version and goes on: %+v", r)
	}
	// the run is judged on its own version, never on the new one: the rule of the agreement that ended is the one a share of a new
	// version has always had (authority.go agreementOf), and it names version 1
	if res := g.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"}); res.code != http.StatusConflict || !strings.Contains(res.body, "the agreement of version 1 ended: version 2 was imported from git") {
		t.Fatalf("a mark of the run is read against version 1: %d %s", res.code, res.body)
	}
	if r := g.run(id); r.Version != 1 || r.Digest != digest1 {
		t.Fatalf("still version 1, and its digest: %+v", r)
	}
	g.agree(2)
	if r := g.run(id); r.Version != 1 || r.Digest != digest1 || r.Phase != PhaseRunning {
		t.Fatalf("the agreement of version 2 does not move a run that started on version 1: %+v", r)
	}
}

func TestImportARevertCommitIsOrdinaryVersionThreeAndNeedsItsOwnAgreement(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll twice")), c1)
	g.mustPush(c2)
	c3 := g.commit(sh(3), oneBackend("roll the release"), c2) // the content of version 1 again, in a new commit
	g.mustPush(c3)
	vs := g.versions("backend")
	if len(vs) != 3 || vs[2].SourceSHA != c3 || vs[2].Text != vs[0].Text {
		t.Fatalf("a revert is the next version: %d", len(vs))
	}
	if len(g.agreeCards()) != 3 {
		t.Fatalf("and asks again: %v", g.cards.order)
	}
}

// ── a commit is imported once ────────────────────────────────────────────────────────────────────────────────────────────

func TestImportARedeliveredPushAndAPollOfTheSameCommitAreNoOps(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	g.mustPush(c1) // the platform delivers the same push again
	g.poll()       // and the poll meets the commit too
	g.poll()
	if vs := g.versions("backend"); len(vs) != 1 || len(g.agreeCards()) != 1 {
		t.Fatalf("one version, one card: %d %v", len(vs), g.cards.order)
	}
	if n := g.src.calls("list:"); n != 1 {
		t.Fatalf("the tree of a commit is read once: %d", n)
	}
	// yesterday's push arrives late, after a newer one: it is not a rewind
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll twice")), c1)
	g.mustPush(c2)
	g.src.head = c2
	body := pushBody("refs/heads/main", c1)
	if w := g.hookPost(body, map[string]string{"X-Hub-Signature-256": signature(hookSecret, body), "X-GitHub-Event": "push"}); w.Code != http.StatusAccepted {
		t.Fatalf("%d", w.Code)
	}
	if st := g.state(); st.Status != StatusOK || st.LastSHA != c2 || st.HeldSHA != "" {
		t.Fatalf("a late push of an older commit holds nothing: %+v", st)
	}
	if len(g.versions("backend")) != 2 {
		t.Fatal("and makes nothing")
	}
}

func TestImportTheSameCommitRaisedAtTheSameMomentIsImportedOnce(t *testing.T) {
	for name, st := range map[string]Store{"memory": NewMemoryStore()} {
		var wg sync.WaitGroup
		var mu sync.Mutex
		fresh := 0
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := st.ImportCommit(oneItemCommit(sh(1), "roll"))
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if !res.Dup {
					fresh++
				}
			}()
		}
		wg.Wait()
		if vs, _ := st.Versions("backend"); fresh != 1 || len(vs) != 1 {
			t.Fatalf("%s: %d imports went through, %d versions", name, fresh, len(vs))
		}
	}
}

func oneItemCommit(sha, what string) CommitImport {
	text := planOf(what)
	blob := []byte(text)
	b := hexsha(blob)
	return CommitImport{SHA: sha, At: 100, By: "pbot", Present: []string{"backend"}, Blobs: map[string][]byte{b: blob},
		Items: []ImportItem{{Version: Version{Playbook: "backend", Text: text, TextSHA: hexsha(blob), Files: []FileRef{{Key: planKey, Path: "plan.md", SHA256: b}}}, Path: "ops/backend", Category: ""}},
		State: SourceState{LastSHA: sha, Status: StatusOK}}
}

// ── a rewound ref ────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestImportARewoundRefIsHeldAndNoVersionEndsOrGoes(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll twice")), c1)
	g.mustPush(c2)
	g.agree(2)
	asked := len(g.src.asked)
	g.src.rel[c2+">"+c1] = RelBehind // the ref is force-pushed back one commit
	if w := g.push(c1); w.Code != http.StatusAccepted {
		t.Fatalf("%d", w.Code)
	}
	st := g.state()
	if st.Status != StatusHeld || st.HeldSHA != c1 || st.LastSHA != c2 || !strings.Contains(st.Error, "history rewound") {
		t.Fatalf("held, with the reason: %+v", st)
	}
	if vs := g.versions("backend"); len(vs) != 2 || vs[1].SourceSHA != c2 {
		t.Fatalf("no version is made or removed: %d", len(vs))
	}
	if !g.agreedNow() {
		t.Fatal("the live agreement stands")
	}
	if g.src.calls("list:") != 2 || len(g.src.asked) == asked {
		t.Fatalf("no tree of the rewound commit is read: %v", g.src.asked)
	}
	// the poll does not turn a hold into a loop of reads
	reads := len(g.src.asked)
	g.poll()
	g.poll()
	if st := g.state(); st.Status != StatusHeld || st.HeldSHA != c1 {
		t.Fatalf("still held: %+v", st)
	}
	if g.src.calls("list:") != 2 {
		t.Fatalf("held, so nothing is imported: %v", g.src.asked[reads:])
	}
	if len(g.versions("backend")) != 2 {
		t.Fatal("still two versions")
	}
}

func TestImportADivergedRefIsHeldToo(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	other := g.commit(sh(9), oneBackend("something else"), "") // no relation known: the platform does not know the history
	g.mustPush(other)
	if st := g.state(); st.Status != StatusHeld || st.HeldSHA != other || len(g.versions("backend")) != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestImportAnAdministratorsReimportDecidesAHeldImport(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll twice")), c1)
	g.mustPush(c2)
	g.src.rel[c2+">"+c1] = RelBehind
	g.push(c1)
	if st := g.state(); st.Status != StatusHeld {
		t.Fatalf("%+v", st)
	}
	if w := g.do("POST", "/api/v1/sources/import", "alice", nil); w.Code != http.StatusForbidden {
		t.Fatalf("a person who is not an administrator decides nothing: %d", w.Code)
	}
	if w := g.do("POST", "/api/v1/sources/import", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("no account: %d", w.Code)
	}
	if st := g.state(); st.Status != StatusHeld {
		t.Fatalf("still held: %+v", st)
	}
	w := g.do("POST", "/api/v1/sources/import", "root", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("the administrator's re-import: %d %s", w.Code, w.Body.String())
	}
	// the commit at the head was imported before, and the latest version has the content of c2: the re-import makes the content of c1 the
	// current version, as a new version (nothing is deleted), and asks for its agreement like for any other
	vs := g.versions("backend")
	if st := g.state(); st.Status != StatusOK || st.LastSHA != c1 || st.HeldSHA != "" || len(vs) != 3 || vs[2].Text != vs[0].Text || vs[2].SourceSHA != c1 || vs[1].SourceSHA != c2 {
		t.Fatalf("%+v %d", st, len(vs))
	}
	if len(g.agreeCards()) != 3 || g.versions("backend")[2].SourceCard == "" {
		t.Fatalf("a card for version 3: %v", g.agreeCards())
	}
	// the ref goes forward again to the commit imported before: its content is current again, as version 4
	g.mustPush(c2)
	if st := g.state(); st.LastSHA != c2 || len(g.versions("backend")) != 4 || g.versions("backend")[3].Text != vs[1].Text || len(g.agreeCards()) != 4 {
		t.Fatalf("a commit imported before is taken again when the ref is at it: %+v %d", st, len(g.versions("backend")))
	}
	g.mustPush(c2)
	if len(g.versions("backend")) != 4 {
		t.Fatal("and once: the same content again makes nothing")
	}
	// a commit the administrator names that was never imported is imported, though it is not ahead
	c3 := g.commit(sh(3), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll thrice")), "")
	w = g.do("POST", "/api/v1/sources/import", "root", map[string]any{"sha": c3})
	if w.Code != http.StatusOK || len(g.versions("backend")) != 5 || g.state().LastSHA != c3 {
		t.Fatalf("a named commit: %d %s", w.Code, w.Body.String())
	}
	if w := g.do("POST", "/api/v1/sources/import", "root", map[string]any{"sha": "main; drop"}); w.Code != http.StatusBadRequest {
		t.Fatalf("a commit id is checked: %d", w.Code)
	}
}

// ── the repository fails ─────────────────────────────────────────────────────────────────────────────────────────────────

func TestImportAFailedRepositoryStopsNothingAndIsTriedAgainWithBackoff(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	g.agree(1)
	id := g.asked()
	g.pressGo(id, "carol", "yes")
	g.src.err = &SourceError{Op: "head of main", Status: 401, Msg: "Bad credentials " + repoToken + " " + hookSecret}
	failedAt := g.now.Unix()
	g.poll()
	st := g.state()
	if st.Status != StatusFailed || st.Fails != 1 || st.At < failedAt || !strings.Contains(st.Error, "401") {
		t.Fatalf("failed, with the time and the error: %+v", st)
	}
	if strings.Contains(st.Error, repoToken) || strings.Contains(st.Error, hookSecret) {
		t.Fatalf("the error holds a secret: %q", st.Error)
	}
	if st.NextAt != g.now.Unix()+int64(pollEvery/time.Second) {
		t.Fatalf("the first retry waits the poll's own gap: %d vs %d", st.NextAt, g.now.Unix())
	}
	// what is stored goes on being served and run
	if w := g.do("GET", "/api/v1/playbooks/backend/versions/1", "alice", nil); w.Code != http.StatusOK {
		t.Fatalf("a stored version is served: %d", w.Code)
	}
	if r := g.run(id); r.Phase != PhaseRunning {
		t.Fatalf("a run under way is unaffected: %+v", r)
	}
	if res := g.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"}); res.code != http.StatusOK {
		t.Fatalf("its steps go on: %d %s", res.code, res.body)
	}
	// the poll waits, then waits twice as long
	calls := g.src.calls("head")
	g.advance(pollEvery - time.Minute)
	g.tick()
	if g.src.calls("head") != calls {
		t.Fatal("the poll looked again before its wait was over")
	}
	g.advance(2 * time.Minute)
	g.tick()
	st = g.state()
	if st.Fails != 2 || st.NextAt != g.now.Unix()+int64(2*pollEvery/time.Second) {
		t.Fatalf("the wait doubles: %+v", st)
	}
	for i := 0; i < 8; i++ {
		g.advance(time.Duration(st.NextAt-g.now.Unix()+1) * time.Second)
		g.tick()
		st = g.state()
	}
	if want := g.now.Unix() + int64(maxBackoff/time.Second); st.NextAt != want {
		t.Fatalf("the wait stops growing at its limit: %d vs %d", st.NextAt, want)
	}
	// the page shows it, with no secret
	w := g.do("GET", "/api/v1/source", "alice", nil)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `"status":"failed"`) || strings.Contains(body, repoToken) || strings.Contains(body, hookSecret) {
		t.Fatalf("status route: %d %s", w.Code, body)
	}
	for _, l := range g.srv.logs {
		if strings.Contains(l, repoToken) || strings.Contains(l, hookSecret) {
			t.Fatalf("a log line holds a secret: %q", l)
		}
	}
	// the repository is back: the next poll imports what came, and the failure is over
	g.src.err = nil
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll twice")), c1)
	g.src.head = c2
	g.advance(time.Duration(st.NextAt-g.now.Unix()+1) * time.Second)
	g.tick()
	if st := g.state(); st.Status != StatusOK || st.Fails != 0 || st.LastSHA != c2 || len(g.versions("backend")) != 2 {
		t.Fatalf("recovered: %+v", st)
	}
}

func TestImportAFailureInTheMiddleOfACommitTakesNothingOfIt(t *testing.T) {
	g := newGitEnv(t)
	tr := oneBackend("roll the release").put("ops/rollout/second/plan.md", planOf("roll another"))
	c1 := g.commit(sh(1), tr, "")
	g.src.commits[c1] = tr
	g.src.err = nil
	failing := &failOnSecond{fakeSource: g.src, path: "ops/rollout/second/plan.md"}
	g.p.src = failing
	g.mustPush(c1)
	if names := g.gitNames(); len(names) != 0 {
		t.Fatalf("all or nothing per commit: %v", names)
	}
	if st := g.state(); st.Status != StatusFailed || st.LastSHA != "" {
		t.Fatalf("%+v", st)
	}
	failing.path = ""
	g.advance(pollEvery*2 + time.Second)
	g.src.head = c1
	g.tick()
	if names := g.gitNames(); len(names) != 2 {
		t.Fatalf("and the next look takes it all: %v", names)
	}
}

type failOnSecond struct {
	*fakeSource
	path string
}

func (f *failOnSecond) Get(sha, p string) ([]byte, error) {
	if f.path != "" && p == f.path {
		return nil, &SourceError{Op: "file", Status: 502, Msg: "Bad Gateway"}
	}
	return f.fakeSource.Get(sha, p)
}

func TestImportThePollKeepsTheETagOnlyOnceWhatItStandsForWasTaken(t *testing.T) {
	g := newGitEnv(t)
	g.src.etag, g.src.notMod = `W/"e1"`, true
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.src.head = c1
	g.src.listErr = &SourceError{Op: "tree", Status: 502, Msg: "Bad Gateway"}
	g.poll() // the head is new, the tree cannot be read
	if st := g.state(); st.Status != StatusFailed || st.ETag != "" {
		t.Fatalf("a failed import keeps no etag: %+v", st)
	}
	g.src.listErr = nil
	g.poll()
	st := g.state()
	if st.Status != StatusOK || st.ETag != `W/"e1"` || len(g.versions("backend")) != 1 {
		t.Fatalf("taken, so the etag is kept: %+v", st)
	}
	listed := g.src.calls("list:")
	g.poll() // the platform answers 304 to the etag
	if g.src.calls("list:") != listed || g.state().Status != StatusOK {
		t.Fatal("not modified is no change")
	}
	if g.src.asked[len(g.src.asked)-1] != `head:W/"e1"` {
		t.Fatalf("the etag is sent: %v", g.src.asked[len(g.src.asked)-1])
	}
}

func TestImportThePollLooksOnlyWhenItsTimeComesAndNeedsASource(t *testing.T) {
	g := newGitEnv(t)
	g.commit(sh(1), oneBackend("roll the release"), "")
	g.src.head = sh(1)
	g.tick() // NextAt is 0: due now
	if len(g.versions("backend")) != 1 {
		t.Fatal("the poll covers a lost webhook")
	}
	calls := len(g.src.asked)
	g.advance(time.Minute)
	g.tick()
	g.tick()
	if len(g.src.asked) != calls {
		t.Fatalf("no look before the gap is over: %v", g.src.asked[calls:])
	}
	delete(g.srv.settings, "SourceKind")
	g.advance(pollEvery * 2)
	g.tick()
	if len(g.src.asked) != calls {
		t.Fatal("no source configured, no look")
	}
}

// ── gone from the repository ─────────────────────────────────────────────────────────────────────────────────────────────

func TestImportAPlaybookThatLeavesTheTreeIsGoneAndTakesNoNewRuns(t *testing.T) {
	g := newGitEnv(t)
	tr := oneBackend("roll the release").put("ops/rollout/other/plan.md", planOf("roll another"))
	c1 := g.commit(sh(1), tr, "")
	g.mustPush(c1)
	g.agree(1)
	id := g.asked()
	g.pressGo(id, "carol", "yes")
	c2 := g.commit(sh(2), tr.without("ops/rollout/backend/"), c1) // backend is gone from the tree
	g.mustPush(c2)
	if meta, _ := g.p.store.PlaybookMeta("backend"); meta.GoneAt == 0 {
		t.Fatalf("marked gone: %+v", meta)
	}
	if meta, _ := g.p.store.PlaybookMeta("other"); meta.GoneAt != 0 {
		t.Fatalf("what is in the tree is not: %+v", meta)
	}
	if len(g.versions("backend")) != 1 {
		t.Fatal("a version stays when its playbook leaves the tree")
	}
	if w := g.request("alice", nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "gone from the repository") {
		t.Fatalf("no new runs: %d %s", w.Code, w.Body.String())
	}
	if r := g.run(id); r.Phase != PhaseRunning {
		t.Fatalf("its runs continue: %+v", r)
	}
	if res := g.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"}); res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	var list []map[string]any
	_ = json.Unmarshal(g.do("GET", "/api/v1/playbooks", "alice", nil).Body.Bytes(), &list)
	gone := false
	for _, x := range list {
		if x["name"] == "backend" && x["gone"] == true && x["source"] == "git" {
			gone = true
		}
	}
	if !gone {
		t.Fatalf("the list says so: %v", list)
	}
	if v := decode(t, g.do("GET", "/api/v1/source", "alice", nil)); fmt.Sprint(v["gone"]) != "[backend]" {
		t.Fatalf("and the status: %v", v["gone"])
	}
	c3 := g.commit(sh(3), g.src.commits[c2].put("ops/rollout/backend/plan.md", planOf("roll the release")), c2) // it comes back
	g.mustPush(c3)
	if meta, _ := g.p.store.PlaybookMeta("backend"); meta.GoneAt != 0 {
		t.Fatalf("back in the tree: %+v", meta)
	}
}

func TestImportAPlaybookThatCannotBeTakenIsNotGoneAndDoesNotStopTheOthers(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release").put("ops/rollout/other/plan.md", planOf("roll another")), "")
	g.mustPush(c1)
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", "not a plan at all").put("ops/rollout/other/plan.md", planOf("roll another twice")), c1)
	g.mustPush(c2)
	if meta, _ := g.p.store.PlaybookMeta("backend"); meta.GoneAt != 0 || len(g.versions("backend")) != 1 {
		t.Fatalf("a playbook that is in the tree but cannot be read is not gone, and keeps its version: %+v", meta)
	}
	if len(g.versions("other")) != 2 {
		t.Fatal("the rest of the commit is taken")
	}
	st := g.state()
	if len(st.Problems) != 1 || !strings.Contains(st.Problems[0], "ops/rollout/backend") {
		t.Fatalf("and the problem is on the page: %+v", st.Problems)
	}
}

// ── a name from git belongs to the source ────────────────────────────────────────────────────────────────────────────────

func TestImportShareOfANameFromGitIsRefusedAndStoresNothing(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll the release"), ""))
	text := planOf("a share that must not land")
	w := g.publish("backend", "bot-alice", text)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "this playbook comes from git") {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	if len(g.versions("backend")) != 1 {
		t.Fatal("no version from a share")
	}
	if _, err := g.p.store.Blob(hexsha([]byte(text))); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the refused share cost the server no copy: %v", err)
	}
	// the store refuses it too, whoever asks
	if _, _, err := g.p.store.AddVersion(Version{Playbook: "backend", Text: "x", SharedBy: "pbot"}, func(string) bool { return true }); !errors.Is(err, ErrFromGit) {
		t.Fatalf("the store: %v", err)
	}
	// a name that never came from git is still the first publisher's
	if w := g.publish("handmade", "bot-alice", planOf("by hand")); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestImportAShareredNameIsNotTakenByGit(t *testing.T) {
	g := newGitEnv(t)
	if w := g.publish("backend", "bot-alice", planOf("by hand")); w.Code != http.StatusCreated {
		t.Fatalf("%d", w.Code)
	}
	g.mustPush(g.commit(sh(1), oneBackend("from git"), ""))
	vs := g.versions("backend")
	if len(vs) != 1 || vs[0].SourceSHA != "" || !strings.Contains(vs[0].Text, "by hand") {
		t.Fatalf("the shared playbook is left as it was: %+v", vs)
	}
	if st := g.state(); len(st.Problems) != 1 || !strings.Contains(st.Problems[0], "backend") {
		t.Fatalf("and the page says why: %+v", st.Problems)
	}
	if len(g.agreeCards()) != 0 {
		t.Fatal("no card for a name that was not taken")
	}
}

// ── the category is the folder ───────────────────────────────────────────────────────────────────────────────────────────

func TestImportTheCategoryOfAPlaybookIsItsFolder(t *testing.T) {
	g := newGitEnv(t)
	g.srv.settings["SourceRoot"] = ""
	tr := ftree{}.put("ops/rollout/backend/plan.md", planOf("roll")).put("ops/rollout/api/plan.md", planOf("roll api")).
		put("ops/lone/plan.md", planOf("roll lone")).put("top/plan.md", planOf("roll top")).put("deep/a/b/c/plan.md", planOf("roll deep"))
	g.mustPush(g.commit(sh(1), tr, ""))
	for name, want := range map[string]string{"backend": "ops/rollout", "api": "ops/rollout", "lone": "ops", "top": "", "c": "deep/a/b"} {
		if m, err := g.p.store.PlaybookMeta(name); err != nil || m.Category != want {
			t.Fatalf("%s: %+v %v, want %q", name, m, err, want)
		}
	}
	var groups []struct {
		Category  string   `json:"category"`
		Playbooks []string `json:"playbooks"`
	}
	w := g.do("GET", "/api/v1/categories", "alice", nil)
	if err := json.Unmarshal(w.Body.Bytes(), &groups); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	got := []string{}
	for _, gr := range groups {
		got = append(got, gr.Category+"="+strings.Join(gr.Playbooks, "+"))
	}
	if strings.Join(got, " ") != "=retire+top deep/a/b=c ops=lone ops/rollout=api+backend" {
		t.Fatalf("the list is grouped by it: %v", got)
	}
	// a playbook that was shared has no folder: it is in the group with no name
	g.publish("handmade", "bot-alice", planOf("by hand"))
	w = g.do("GET", "/api/v1/categories", "alice", nil)
	if !strings.Contains(w.Body.String(), `{"category":"","playbooks":["handmade","retire","top"]}`) {
		t.Fatalf("%s", w.Body.String())
	}
}

func TestImportCategoryRelativeToTheRoot(t *testing.T) {
	g := newGitEnv(t) // SourceRoot is ops
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	if m, _ := g.p.store.PlaybookMeta("backend"); m.Category != "rollout" {
		t.Fatalf("under the root ops, ops/rollout/backend is in rollout: %+v", m)
	}
}

// ── what is read from the tree ───────────────────────────────────────────────────────────────────────────────────────────

func TestImportNothingOutsideTheRootIsReadAndNoUnsafePathIsUsed(t *testing.T) {
	g := newGitEnv(t)
	tr := oneBackend("roll").put("elsewhere/plan.md", planOf("outside the root")).put("opsx/plan.md", planOf("a sibling of the root")).
		put("ops/../evil/plan.md", planOf("unsafe")).put("/abs/plan.md", planOf("absolute")).put("ops/back\\slash/plan.md", planOf("backslash")).
		put("ops/ctl\x01/plan.md", planOf("control")).put("ops/x'; DROP TABLE aipb_version; --/plan.md", planOf("injection"))
	g.mustPush(g.commit(sh(1), tr, ""))
	for _, a := range g.src.asked {
		for _, bad := range []string{"elsewhere", "opsx", "..", "/abs", "\\", "\x01"} {
			if strings.Contains(a, bad) {
				t.Fatalf("read %q, outside the root or unsafe", a)
			}
		}
	}
	if names := g.gitNames(); strings.Join(names, ",") != "backend" {
		t.Fatalf("only what is clean and inside the root: %v", names)
	}
	if st := g.state(); len(st.Problems) == 0 || !strings.Contains(strings.Join(st.Problems, "\n"), "not a clean path") {
		t.Fatalf("the unsafe paths are counted on the page: %+v", st.Problems)
	}
}

func TestImportAnIncludeOutsideTheRootIsRefusedWithItsPlaybook(t *testing.T) {
	g := newGitEnv(t)
	tr := baseTree().put("ops/backend/plan.md", strings.Replace(string(baseTree()["ops/backend/plan.md"].data), "ops/shared/guard.md", "secrets/guard.md", 1)).
		put("secrets/guard.md", "## Proposal\nx\n")
	g.mustPush(g.commit(sh(1), tr, ""))
	for _, a := range g.src.asked {
		if strings.Contains(a, "secrets") {
			t.Fatalf("read outside the root: %s", a)
		}
	}
	if names := g.gitNames(); strings.Contains(strings.Join(names, ","), "backend-rollout") {
		t.Fatalf("the case with an include outside the root is not taken: %v", names)
	}
	if st := g.state(); !strings.Contains(strings.Join(st.Problems, "\n"), "the include secrets/guard.md is not a file of the tree under the root") {
		t.Fatalf("%+v", st.Problems)
	}
}

// What the tool computes from a checkout of tests/testdata/tree (the case ops/backend/runs/20261221-0900_backend-rollout):
//
//	cp -a testdata/tree/. $D && cd $D && git init && git add -A && git commit
//	python3 -c 'from aipb import plan_source as ps; src,_=ps.case_source("ops/backend/runs/20261221-0900_backend-rollout");
//	  print(ps.digest(src, ps.files(src)))'
const caseDigestOfTheTool = "fd5779fd34242f330c5e526883da33e3cd5a94d8d34189923993de77f61f2ec5"

func TestImportACaseFolderMakesTheTextAndTheDigestTheToolMakesFromACheckout(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), baseTree(), ""))
	vs := g.versions("backend-rollout")
	if len(vs) != 1 {
		t.Fatalf("the case is a playbook named without its start prefix: %v", g.state().Problems)
	}
	v := vs[0]
	keys := []string{}
	for _, f := range v.Files {
		keys = append(keys, f.Key+"="+f.Path)
	}
	sort.Strings(keys)
	if strings.Join(keys, " ") != strings.Join([]string{
		"concept-file:lib/helper.sh=lib/helper.sh", "concept=ops/backend/plan.md", "file:notes/todo.txt=notes/todo.txt",
		"include:ops/shared/guard.md=ops/shared/guard.md", "readme=ops/backend/runs/20261221-0900_backend-rollout/README.md",
		"values=ops/backend/runs/20261221-0900_backend-rollout/values.env"}, " ") {
		t.Fatalf("the keys and paths of the digest: %v", keys)
	}
	if d, _ := g.p.VersionDigest(v); d != caseDigestOfTheTool {
		t.Fatalf("digest %s, the tool's %s", d, caseDigestOfTheTool)
	}
	for _, f := range v.Files {
		if f.Key == "concept-file:lib/helper.sh" && !f.Exec {
			t.Fatal("the executable bit comes from the tree's mode")
		}
	}
	if !strings.Contains(v.Text, "roll v1 on") && !strings.Contains(v.Text, "ops/backend/lib/helper.sh v1 host-a") {
		t.Fatalf("the text is the concept with its values and its include: %s", v.Text)
	}
	if m, _ := g.p.store.PlaybookMeta("backend-rollout"); m.Category != "backend/runs" || m.SourcePath != "ops/backend/runs/20261221-0900_backend-rollout" {
		t.Fatalf("%+v", m)
	}
	// the plain plans of the same tree are there too, and the concept itself is not a playbook
	if names := g.gitNames(); strings.Join(names, ",") != "backend-rollout,lone-plan,plan-three" {
		t.Fatalf("%v", names)
	}
}

func TestImportCRLFIsReadAsGitReadsIt(t *testing.T) {
	g := newGitEnv(t)
	crlf := strings.ReplaceAll(planOf("roll"), "\n", "\r\n")
	g.mustPush(g.commit(sh(1), ftree{}.put("ops/rollout/backend/plan.md", crlf), ""))
	vs := g.versions("backend")
	if len(vs) != 1 || strings.Contains(vs[0].Text, "\r") {
		t.Fatalf("line ends as git reads them: %d", len(vs))
	}
	want := hexsha([]byte("digest v2\nplan\t" + hexsha([]byte(planOf("roll"))) + "\n"))
	if d, _ := g.p.VersionDigest(vs[0]); d != want {
		t.Fatalf("%s != %s", d, want)
	}
}

func TestImportLimitsAreTheSharesAndALargeOrSymlinkedPlaybookIsLeftOut(t *testing.T) {
	g := newGitEnv(t)
	tr := oneBackend("roll")
	many := baseTree()
	for i := 0; i < maxFiles+1; i++ {
		many = many.put(fmt.Sprintf("ops/backend/lib/f%03d.sh", i), "x")
	}
	tr = tr.put("ops/rollout/linked/plan.md", planOf("linked"))
	tr["ops/rollout/linked/plan.md"] = fakeFile{data: []byte("x"), link: true}
	for p, f := range many {
		tr[p] = f
	}
	tr = tr.put("ops/rollout/big/plan.md", planOf("big")) // a plain plan whose bytes are too big to read
	g.src.tooBig["ops/rollout/big/plan.md"] = true
	g.mustPush(g.commit(sh(1), tr, ""))
	if names := g.gitNames(); strings.Join(names, ",") != "backend,lone-plan,plan-three" {
		t.Fatalf("%v", names)
	}
	if n := g.src.calls("get:ops/backend/lib/f"); n != 0 {
		t.Fatalf("the files of a folder that has too many are not read: %d reads", n)
	}
	problems := strings.Join(g.state().Problems, "\n")
	for _, want := range []string{"ops/rollout/linked: plan.md is a symlink", "ops/rollout/big/plan.md: a file is bigger than a share may be", "at most 200 can be taken"} {
		if !strings.Contains(problems, want) {
			t.Fatalf("missing %q in\n%s", want, problems)
		}
	}
}

func TestImportAFolderWithPlaybookMdIsAPlaybookAndSoIsTheOldPlanMd(t *testing.T) {
	g := newGitEnv(t)
	tr := ftree{}.put("ops/rollout/new-name/playbook.md", planOf("roll the new name")).put("ops/rollout/old-name/plan.md", planOf("roll the old name"))
	g.mustPush(g.commit(sh(1), tr, ""))
	if names := g.gitNames(); strings.Join(names, ",") != "new-name,old-name" {
		t.Fatalf("both names make a playbook: %v %v", names, g.state().Problems)
	}
	for name, file := range map[string]string{"new-name": "playbook.md", "old-name": "plan.md"} {
		vs := g.versions(name)
		if len(vs) != 1 || len(vs[0].Files) != 1 || vs[0].Files[0].Key != planKey || vs[0].Files[0].Path != file {
			t.Fatalf("%s: its one file is the plan, read from %s: %+v", name, file, vs)
		}
	}
	// the text digest has no file name in it: the same bytes under either name in a fresh folder agree to the same text digest
	g2 := newGitEnv(t)
	g2.mustPush(g2.commit(sh(1), ftree{}.put("ops/rollout/new-name/plan.md", planOf("roll the new name")), ""))
	if a, b := g.versions("new-name")[0].TextSHA, g2.versions("new-name")[0].TextSHA; a != b {
		t.Fatalf("the name of the file is not in the text: %s %s", a, b)
	}
}

// A commit that renames the concept file is a new version, with the same text: the files of a version carry their paths. The agreement
// of version 1 stays the record of version 1; the person agrees version 2 again.
func TestImportACommitThatRenamesTheConceptFileIsANewVersionAndTheOldAgreementStandsForTheOldOne(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	g.agree(1)
	if !g.agreedNow() {
		t.Fatal("version 1 is agreed")
	}
	renamed := ftree{}.put("ops/rollout/backend/playbook.md", planOf("roll"))
	g.mustPush(g.commit(sh(2), renamed, sh(1)))
	vs := g.versions("backend")
	if len(vs) != 2 {
		t.Fatalf("the same bytes under another name are a new version: %d versions, %v", len(vs), g.state().Problems)
	}
	if vs[0].Text != vs[1].Text || vs[0].TextSHA != vs[1].TextSHA {
		t.Fatal("the text is the same")
	}
	ags, err := g.p.store.Agreements("backend")
	if err != nil || len(ags) != 1 || ags[0].Version != 1 || ags[0].EndedAt == 0 || !strings.Contains(ags[0].EndedWhy, "version 2 was imported") {
		t.Fatalf("the agreement stays the record of version 1 and ends with it: %+v %v", ags, err)
	}
	if g.agreedNow() {
		t.Fatal("version 2 is not agreed until a person agrees it again")
	}
}

func TestImportAnOrdinaryPlaybookMdIsAnOrdinaryDocumentAndMakesNoNoise(t *testing.T) {
	g := newGitEnv(t)
	prose := "Notes for the people who run the rollout.\n"
	tr := oneBackend("roll").put("ops/notes/playbook.md", prose).put("ops/docs/backend/playbook.md", prose).put("ops/rollout/backend/playbook.md", prose)
	g.mustPush(g.commit(sh(1), tr, ""))
	if names := g.gitNames(); strings.Join(names, ",") != "backend" {
		t.Fatalf("the plan.md is the one playbook, the documents are none: %v", names)
	}
	if p := g.state().Problems; len(p) != 0 {
		t.Fatalf("an ordinary document says nothing: %v", p)
	}
	if vs := g.versions("backend"); len(vs) != 1 || vs[0].Files[0].Path != "plan.md" {
		t.Fatalf("%+v", vs)
	}
}

func TestImportAConceptWithAnOrdinaryPlaybookMdBesideItAgreesThatFileAsAFileBesideIt(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), baseTree().put("ops/backend/playbook.md", "Notes.\n"), ""))
	vs := g.versions("backend-rollout")
	if len(vs) != 1 {
		t.Fatalf("%v", g.state().Problems)
	}
	for _, f := range vs[0].Files {
		if f.Key == "concept-file:playbook.md" {
			return
		}
	}
	t.Fatalf("the document is one of the files beside the concept, as before: %+v", vs[0].Files)
}

// tests/vectors/concept-names.json: which file of a folder is the concept and when the names clash — the Python tool runs the same cases.
func TestConceptNamesVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/concept-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Cases []struct {
			Name     string
			Files    map[string]string
			Symlinks []string
			Dirs     []string
			Concept  string
			Clash    bool
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Cases) < 12 {
		t.Fatalf("vectors: %v (%d)", err, len(v.Cases))
	}
	for _, c := range v.Cases {
		tr := &tree{files: map[string]TreeEntry{}}
		for n := range c.Files {
			tr.files["d/"+n] = TreeEntry{Path: "d/" + n}
		}
		for _, n := range c.Symlinks {
			tr.files["d/"+n] = TreeEntry{Path: "d/" + n, Symlink: true}
		}
		for _, n := range c.Dirs {
			tr.files["d/"+n+"/inside"] = TreeEntry{Path: "d/" + n + "/inside"}
		}
		file, why, err := tr.conceptIn("d", func(p string) ([]byte, string, error) { return []byte(c.Files[strings.TrimPrefix(p, "d/")]), "", nil })
		if err != nil {
			t.Fatal(err)
		}
		if file != c.Concept || (why != "") != c.Clash {
			t.Errorf("%s: got %q %q, want %q clash=%v", c.Name, file, why, c.Concept, c.Clash)
		}
	}
}

func TestImportAFolderThatHoldsBothConceptNamesIsRefusedWithAClearMessage(t *testing.T) {
	g := newGitEnv(t)
	tr := ftree{}.put("ops/rollout/both/playbook.md", planOf("roll")).put("ops/rollout/both/plan.md", planOf("roll")).put("ops/rollout/fine/playbook.md", planOf("roll fine"))
	g.mustPush(g.commit(sh(1), tr, ""))
	if names := g.gitNames(); strings.Join(names, ",") != "fine" {
		t.Fatalf("neither file of the clash is taken: %v", names)
	}
	if p := strings.Join(g.state().Problems, "\n"); !strings.Contains(p, "ops/rollout/both: holds both playbook.md and plan.md — keep one") || strings.Count(p, "holds both") != 1 {
		t.Fatalf("one message: %s", p)
	}
}

func TestImportAConceptNamedEitherWayOwnsItsFolderAndAClashThereRefusesTheRun(t *testing.T) {
	for _, name := range []string{"playbook.md", "plan.md"} {
		g := newGitEnv(t)
		tr := baseTree()
		g.mustPush(g.commit(sh(1), renameConcept(tr, "ops/backend/plan.md", "ops/backend/"+name), ""))
		vs := g.versions("backend-rollout")
		if len(vs) != 1 {
			t.Fatalf("%s: %v", name, g.state().Problems)
		}
		found := false
		for _, f := range vs[0].Files {
			if f.Key == "concept-file:lib/helper.sh" {
				found = true
			}
			if f.Key == "concept-file:"+name {
				t.Fatalf("%s: the concept is not one of the files beside it", name)
			}
		}
		if !found {
			t.Fatalf("%s: the files beside a concept of either name are agreed too", name)
		}
	}
	g := newGitEnv(t)
	tr := renameConcept(baseTree(), "ops/backend/plan.md", "ops/backend/playbook.md").put("ops/backend/plan.md", planOf("a second concept"))
	g.mustPush(g.commit(sh(1), tr, ""))
	if len(g.versions("backend-rollout")) != 0 || !strings.Contains(strings.Join(g.state().Problems, "\n"), "holds both playbook.md and plan.md") {
		t.Fatalf("%v", g.state().Problems)
	}
}

// renameConcept moves the concept file and points the values at the new name.
func renameConcept(t ftree, from, to string) ftree {
	out := ftree{}
	for k, v := range t {
		if k == from {
			k = to
		}
		if strings.HasSuffix(k, "/values.env") {
			v.data = []byte(strings.Replace(string(v.data), "# concept: "+from, "# concept: "+to, 1))
		}
		out[k] = v
	}
	return out
}

func TestImportTwoFoldersOfTheSameNameAreNeitherTaken(t *testing.T) {
	g := newGitEnv(t)
	tr := oneBackend("roll").put("ops/other/backend/plan.md", planOf("roll elsewhere")).put("ops/rollout/Bad Name/plan.md", planOf("bad"))
	g.mustPush(g.commit(sh(1), tr, ""))
	if names := g.gitNames(); len(names) != 0 {
		t.Fatalf("%v", names)
	}
	problems := strings.Join(g.state().Problems, "\n")
	if !strings.Contains(problems, "more than one folder makes the playbook name backend") || !strings.Contains(problems, "is not a playbook name") {
		t.Fatalf("%s", problems)
	}
}

func TestImportNoAgreementCardWithoutApproversButTheVersionIsImported(t *testing.T) {
	g := newGitEnv(t)
	noApprovers := strings.Replace(planOf("roll"), "Approvers: alice, carol\n", "", 1)
	g.mustPush(g.commit(sh(1), ftree{}.put("ops/rollout/backend/plan.md", noApprovers), ""))
	if len(g.versions("backend")) != 1 || len(g.agreeCards()) != 0 {
		t.Fatalf("imported, no card: %d %v", len(g.versions("backend")), g.cards.order)
	}
	if p := strings.Join(g.state().Problems, "\n"); !strings.Contains(p, "version 1 has no agreement card") || !strings.Contains(p, "nobody can press it") {
		t.Fatalf("%s", p)
	}
	if got := g.p.approvers(g.versions("backend")[0], "pbot"); len(got) != 0 {
		t.Fatalf("the plugin's own name has no person to fall back on: %v", got)
	}
}

func TestImportNoCardWithoutAChannelButTheVersionIsImported(t *testing.T) {
	g := newGitEnv(t)
	delete(g.srv.settings, "RunChannel")
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	if len(g.versions("backend")) != 1 || len(g.agreeCards()) != 0 || !strings.Contains(strings.Join(g.state().Problems, "\n"), "RunChannel") {
		t.Fatalf("%v %v", g.cards.order, g.state().Problems)
	}
}

// ── the webhook ──────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestHookAForgedCallIsRefusedBeforeAnythingIsReadOrFetched(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll"), "")
	g.src.head = c1
	body := pushBody("refs/heads/main", c1)
	for name, hdr := range map[string]map[string]string{
		"no signature":        {"X-GitHub-Event": "push"},
		"wrong secret":        {"X-Hub-Signature-256": signature("not-the-secret", body), "X-GitHub-Event": "push"},
		"signature of other":  {"X-Hub-Signature-256": signature(hookSecret, []byte("other body")), "X-GitHub-Event": "push"},
		"not hex":             {"X-Hub-Signature-256": "sha256=zz", "X-GitHub-Event": "push"},
		"no prefix":           {"X-Hub-Signature-256": strings.TrimPrefix(signature(hookSecret, body), "sha256="), "X-GitHub-Event": "push"},
		"the old sha1 header": {"X-Hub-Signature": "sha1=" + strings.Repeat("0", 40), "X-GitHub-Event": "push"},
		"gitlab's header":     {"X-Gitlab-Token": hookSecret, "X-GitHub-Event": "push"},
	} {
		if w := g.hookPost(body, hdr); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if len(g.src.asked) != 0 || len(g.versions("backend")) != 0 || g.state().LastSHA != "" {
		t.Fatalf("a forged call changes nothing and fetches nothing: %v", g.src.asked)
	}
	// the signature is checked before the body is read as anything: a body that is not even JSON is refused as forged, not as bad
	if w := g.hookPost([]byte("{not json"), map[string]string{"X-GitHub-Event": "push"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("an unsigned body that is not JSON: %d", w.Code)
	}
	// signed, it is the platform: now a body that is not a push event is refused as such
	junk := []byte("{not json")
	if w := g.hookPost(junk, map[string]string{"X-Hub-Signature-256": signature(hookSecret, junk), "X-GitHub-Event": "push"}); w.Code != http.StatusBadRequest {
		t.Fatalf("a signed body that is not JSON: %d", w.Code)
	}
	// no secret set: no signature can be right, not even the one made with the empty key
	g.srv.settings["SourceHookSecret"] = ""
	if w := g.hookPost(body, map[string]string{"X-Hub-Signature-256": signature("", body), "X-GitHub-Event": "push"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("an empty secret accepts nothing: %d", w.Code)
	}
	delete(g.srv.settings, "SourceKind")
	g.srv.settings["SourceHookSecret"] = hookSecret
	if w := g.hookPost(body, map[string]string{"X-Hub-Signature-256": signature(hookSecret, body), "X-GitHub-Event": "push"}); w.Code != http.StatusUnauthorized {
		t.Fatalf("no source configured: %d", w.Code)
	}
	if len(g.src.asked) != 0 {
		t.Fatalf("%v", g.src.asked)
	}
}

func TestHookOnlyTheWebhookIsOpenToACallWithoutAnAccount(t *testing.T) {
	g := newGitEnv(t)
	for _, p := range []string{"/api/v1/source", "/api/v1/categories", "/api/v1/playbooks", "/api/v1/hooks/git"} {
		r := httptest.NewRequest("GET", p, nil)
		w := httptest.NewRecorder()
		g.p.ServeHTTP(nil, w, r)
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	// the webhook with a method that is not POST is not served, with or without an account
	r := httptest.NewRequest("GET", "/api/v1/hooks/git", nil)
	w := httptest.NewRecorder()
	g.p.ServeHTTP(nil, w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("GET of the webhook without an account: %d", w.Code)
	}
	if w := g.do("POST", "/api/v1/sources/import", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("%d", w.Code)
	}
}

func TestHookABodyOverTheLimitIsRefusedUnread(t *testing.T) {
	g := newGitEnv(t)
	big := append([]byte(`{"ref":"refs/heads/main","after":"`+sh(1)+`","pad":"`), bytes.Repeat([]byte("x"), 1048576)...)
	big = append(big, []byte(`"}`)...)
	w := g.hookPost(big, map[string]string{"X-Hub-Signature-256": signature(hookSecret, big), "X-GitHub-Event": "push"})
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("%d", w.Code)
	}
	if len(g.src.asked) != 0 {
		t.Fatal("nothing was fetched")
	}
	// a body just inside the limit is read
	ok := pushBody("refs/heads/main", sh(1))
	ok = append(ok[:len(ok)-1], append([]byte(`,"pad":"`), append(bytes.Repeat([]byte("x"), 1048576-len(ok)-12), []byte(`"}`)...)...)...)
	if len(ok) > 1048576 {
		t.Fatalf("the test body is %d", len(ok))
	}
	g.commit(sh(1), oneBackend("roll"), "")
	g.src.head = sh(1)
	if w := g.hookPost(ok, map[string]string{"X-Hub-Signature-256": signature(hookSecret, ok), "X-GitHub-Event": "push"}); w.Code != http.StatusAccepted {
		t.Fatalf("a body inside the limit: %d %s", w.Code, w.Body.String())
	}
}

func TestHookOnlyAPushToTheConfiguredRefWithACommitIsTaken(t *testing.T) {
	g := newGitEnv(t)
	g.commit(sh(1), oneBackend("roll"), "")
	send := func(event string, body []byte) *httptest.ResponseRecorder {
		return g.hookPost(body, map[string]string{"X-Hub-Signature-256": signature(hookSecret, body), "X-GitHub-Event": event})
	}
	if w := send("ping", []byte(`{"zen":"Keep it logically awesome."}`)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "pong") {
		t.Fatalf("ping: %d %s", w.Code, w.Body.String())
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"issues":         send("issues", []byte(`{"action":"opened"}`)),
		"another branch": send("push", pushBody("refs/heads/feature", sh(1))),
		"a tag":          send("push", pushBody("refs/tags/v1", sh(1))),
		"deleted":        send("push", pushBody("refs/heads/main", strings.Repeat("0", 40))),
	} {
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "ignored") {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	for name, sha := range map[string]string{"empty": "", "not hex": "main", "short": "abc123", "injection": sh(1) + "/../x", "upper": strings.ToUpper(sh(1))} {
		if w := send("push", pushBody("refs/heads/main", sha)); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", name, w.Code)
		}
	}
	if len(g.src.asked) != 0 {
		t.Fatalf("none of those reached the repository: %v", g.src.asked)
	}
}

func TestHookGitLabsTokenIsComparedAndItsPushEventIsRead(t *testing.T) {
	g := newGitEnv(t)
	g.srv.settings["SourceKind"] = "gitlab"
	c1 := g.commit(sh(1), oneBackend("roll"), "")
	g.src.head = c1
	body, _ := json.Marshal(map[string]any{"object_kind": "push", "ref": "refs/heads/main", "checkout_sha": c1, "after": c1})
	for name, hdr := range map[string]map[string]string{
		"no token":       {"X-Gitlab-Event": "Push Hook"},
		"wrong token":    {"X-Gitlab-Token": "nope", "X-Gitlab-Event": "Push Hook"},
		"a prefix of it": {"X-Gitlab-Token": hookSecret[:5], "X-Gitlab-Event": "Push Hook"},
		"longer":         {"X-Gitlab-Token": hookSecret + "x", "X-Gitlab-Event": "Push Hook"},
		"githubs header": {"X-Hub-Signature-256": signature(hookSecret, body), "X-Gitlab-Event": "Push Hook"},
	} {
		if w := g.hookPost(body, hdr); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: %d", name, w.Code)
		}
	}
	if len(g.src.asked) != 0 {
		t.Fatal("nothing fetched for a forged call")
	}
	if w := g.hookPost(body, map[string]string{"X-Gitlab-Token": hookSecret, "X-Gitlab-Event": "Tag Push Hook"}); w.Code != http.StatusOK || len(g.src.asked) != 0 {
		t.Fatalf("a tag push is not a push to the ref: %d", w.Code)
	}
	if w := g.hookPost(body, map[string]string{"X-Gitlab-Token": hookSecret, "X-Gitlab-Event": "Push Hook"}); w.Code != http.StatusAccepted {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(g.versions("backend")) != 1 {
		t.Fatal("imported")
	}
}

func TestHookTheCallsGoThroughTheGoroutineThePluginGivesAndNeverBlockTheAnswer(t *testing.T) {
	g := newGitEnv(t)
	var queued []func()
	g.p.spawn = func(f func()) { queued = append(queued, f) }
	c1 := g.commit(sh(1), oneBackend("roll"), "")
	if w := g.push(c1); w.Code != http.StatusAccepted || len(queued) != 1 || len(g.src.asked) != 0 {
		t.Fatalf("the answer comes before the import: %d %d %v", w.Code, len(queued), g.src.asked)
	}
	queued[0]()
	if len(g.versions("backend")) != 1 {
		t.Fatal("imported when it ran")
	}
}

// ── the page and the settings ────────────────────────────────────────────────────────────────────────────────────────────

func TestSourceStatusShowsTheStateAndNeverASecret(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	for _, user := range []string{"alice", "root"} {
		w := g.do("GET", "/api/v1/source", user, nil)
		body := w.Body.String()
		if w.Code != http.StatusOK || strings.Contains(body, repoToken) || strings.Contains(body, hookSecret) {
			t.Fatalf("%d %s", w.Code, body)
		}
		var v map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		if v["configured"] != true || v["status"] != "ok" || v["last_sha"] != sh(1) || v["token_set"] != true || v["hook_secret_set"] != true || v["repo"] != "acme/tools" || v["can_reimport"] != (user == "root") {
			t.Fatalf("%s: %v", user, v)
		}
		for k := range v {
			if strings.Contains(strings.ToLower(k), "token") && k != "token_set" || strings.Contains(strings.ToLower(k), "secret") && k != "hook_secret_set" {
				t.Fatalf("a key that could carry a secret: %s", k)
			}
		}
	}
	// a state that holds a secret (kept by an older plugin, or by a bug) is still shown without it
	_ = g.p.store.SetSourceState(SourceState{Status: StatusFailed, Error: "boom " + repoToken, Problems: []string{"x " + hookSecret}})
	if body := g.do("GET", "/api/v1/source", "alice", nil).Body.String(); strings.Contains(body, repoToken) || strings.Contains(body, hookSecret) || !strings.Contains(body, "boom ***") {
		t.Fatalf("the page shows a secret: %s", body)
	}
	g.srv.settings["SourceRepo"] = "../etc"
	if v := decode(t, g.do("GET", "/api/v1/source", "alice", nil)); v["config_error"] == nil {
		t.Fatalf("a bad setting is on the page: %v", v)
	}
}

func TestImportABadSettingImportsNothingAndSaysWhy(t *testing.T) {
	g := newGitEnv(t)
	g.srv.settings["SourceToken"] = ""
	body := pushBody("refs/heads/main", sh(1))
	w := g.hookPost(body, map[string]string{"X-Hub-Signature-256": signature(hookSecret, body), "X-GitHub-Event": "push"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "SourceToken") || len(g.src.asked) != 0 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	g.advance(time.Second)
	g.tick()
	if st := g.state(); st.Status != StatusFailed || !strings.Contains(st.Error, "SourceToken") {
		t.Fatalf("the poll notes it: %+v", st)
	}
	if w := g.do("POST", "/api/v1/sources/import", "root", nil); w.Code != http.StatusConflict {
		t.Fatalf("%d", w.Code)
	}
}

func TestImportALogLineOfTheSourceIsCleanOfSecrets(t *testing.T) {
	g := newGitEnv(t)
	cfg, _, _ := g.p.sourceSettings()
	g.srv.logs = nil // the activation's own line is not the subject
	g.p.slog(cfg, "the platform said %s and %s", repoToken, hookSecret)
	if len(g.srv.logs) != 1 || strings.Contains(g.srv.logs[0], repoToken) || strings.Contains(g.srv.logs[0], hookSecret) || !strings.Contains(g.srv.logs[0], "said *** and ***") {
		t.Fatalf("%v", g.srv.logs)
	}
}

func TestImportScrubTakesSecretsOutOfAnyText(t *testing.T) {
	if got := scrub("a tok-1 b hs-2 c tok-1", "tok-1", "hs-2", ""); got != "a *** b *** c ***" {
		t.Fatal(got)
	}
	if got := scrub("nothing here", ""); got != "nothing here" {
		t.Fatal(got)
	}
}

func TestImportBackoffDoublesToItsLimit(t *testing.T) {
	want := []time.Duration{pollEvery, 2 * pollEvery, 4 * pollEvery, 8 * pollEvery, 16 * pollEvery, maxBackoff, maxBackoff}
	for i, w := range want {
		if got := backoff(i + 1); got != w {
			t.Fatalf("%d failures: %v, want %v", i+1, got, w)
		}
	}
	if backoff(0) != pollEvery {
		t.Fatal("no failure, the poll's own gap")
	}
}

func TestImportTheStoreKeepsTheContractOnBothStores(t *testing.T) {
	importContract(t, NewMemoryStore())
	openAgreeContract(t, NewMemoryStore())
}

// openAgreeContract: the agreement card of the latest version of a playbook waits for a press until the version is agreed.
func openAgreeContract(t *testing.T, s Store) {
	t.Helper()
	// a latest version that is agreed waits for no press, whatever card it holds
	if _, _, err := s.AddVersion(Version{Playbook: "agreed-one", Text: "t", TextSHA: "x", SharedBy: "u"}, anyone); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVersionCard("agreed-one", 1, "card-agreed"); err != nil {
		t.Fatal(err)
	}
	if open, err := s.OpenAgreeCards(); err != nil || len(open) != 1 || open[0].Playbook != "agreed-one" || open[0].N != 1 || open[0].Card != "card-agreed" {
		t.Fatalf("the card of a version nobody agreed yet waits: %+v %v", open, err)
	}
	if err := s.AddAgreement(Agreement{Playbook: "agreed-one", Version: 1, Digest: "d", Record: "r-agreed", Card: "card-agreed", AgreedBy: "u", AgreedByName: "alice", Via: "edge-card", TextSHA: "x"}); err != nil {
		t.Fatal(err)
	}
	if open, err := s.OpenAgreeCards(); err != nil || len(open) != 0 {
		t.Fatalf("a version that is agreed waits for no press: %+v %v", open, err)
	}
}

// importContract is what ImportCommit, the marks and the cards must do, whichever store is under them.
func importContract(t *testing.T, s Store) {
	t.Helper()
	res, err := s.ImportCommit(oneItemCommit(sh(1), "roll"))
	if err != nil || res.Dup || len(res.Created) != 1 || res.Created[0] != (CreatedVersion{"backend", 1}) {
		t.Fatalf("first: %+v %v", res, err)
	}
	if st, _ := s.SourceState(); st.LastSHA != sh(1) || st.Status != StatusOK {
		t.Fatalf("the state is written with the commit: %+v", st)
	}
	if done, _ := s.CommitImported(sh(1)); !done {
		t.Fatal("the commit is recorded")
	}
	if done, _ := s.CommitImported(sh(2)); done {
		t.Fatal("another is not")
	}
	// a second import of the same commit writes nothing, not even the state
	again := oneItemCommit(sh(1), "roll twice")
	again.State = SourceState{LastSHA: "other", Status: StatusFailed}
	if res, err := s.ImportCommit(again); err != nil || !res.Dup || len(res.Created) != 0 {
		t.Fatalf("dup: %+v %v", res, err)
	}
	if vs, _ := s.Versions("backend"); len(vs) != 1 {
		t.Fatalf("%d versions", len(vs))
	}
	if st, _ := s.SourceState(); st.LastSHA != sh(1) {
		t.Fatalf("a dup does not touch the state: %+v", st)
	}
	v, _ := s.Version("backend", 1)
	if v.SourceSHA != sh(1) || v.SourcePath != "ops/backend" || v.SharedBy != "pbot" || v.SharedAt != 100 {
		t.Fatalf("the version says where it came from: %+v", v)
	}
	if o, _ := s.Owner("backend"); o != "pbot" {
		t.Fatalf("owner %q", o)
	}
	if b, err := s.Blob(v.Files[0].SHA256); err != nil || !strings.Contains(string(b), "roll the release") && !strings.Contains(string(b), "roll") {
		t.Fatalf("blob %v", err)
	}
	// same content, next commit: no version
	same := oneItemCommit(sh(2), "roll")
	if res, err := s.ImportCommit(same); err != nil || res.Dup || len(res.Created) != 0 {
		t.Fatalf("same content: %+v %v", res, err)
	}
	// a change: version 2, and an agreement of version 1 ends
	if err := s.AddAgreement(Agreement{Playbook: "backend", Version: 1, Digest: "d", Record: "r1", Card: "c", AgreedBy: "u", AgreedByName: "alice", Via: "edge-card", TextSHA: v.TextSHA}); err != nil {
		t.Fatal(err)
	}
	res, err = s.ImportCommit(oneItemCommit(sh(3), "roll twice"))
	if err != nil || len(res.Created) != 1 || res.Created[0].N != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if ags, _ := s.Agreements("backend"); len(ags) != 1 || ags[0].EndedAt == 0 {
		t.Fatalf("the old agreement ended: %+v", ags)
	}
	// the card of a version
	if err := s.SetVersionCard("backend", 2, "card-2"); err != nil {
		t.Fatal(err)
	}
	if name, n, err := s.VersionOfCard("card-2"); err != nil || name != "backend" || n != 2 {
		t.Fatalf("%s %d %v", name, n, err)
	}
	if open, err := s.OpenAgreeCards(); err != nil || len(open) != 1 || open[0].Playbook != "backend" || open[0].N != 2 || open[0].Card != "card-2" {
		t.Fatalf("the card of the latest version that nobody agreed waits: %+v %v", open, err)
	}
	if _, _, err := s.VersionOfCard("card-x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	if _, _, err := s.VersionOfCard(""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an empty card id is no card: %v", err)
	}
	if err := s.SetVersionCard("backend", 9, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	// the name is the source's
	if _, _, err := s.AddVersion(Version{Playbook: "backend", Text: "by hand"}, anyone); !errors.Is(err, ErrFromGit) {
		t.Fatalf("a share of a name from git: %v", err)
	}
	meta, err := s.PlaybookMeta("backend")
	if err != nil || meta.Source != SourceGit || meta.SourcePath != "ops/backend" {
		t.Fatalf("%+v %v", meta, err)
	}
	if _, err := s.PlaybookMeta("nothing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	// a name that was shared is not taken, and is not marked gone either
	if _, _, err := s.AddVersion(Version{Playbook: "handmade", Text: "by hand", SharedBy: "u"}, anyone); err != nil {
		t.Fatal(err)
	}
	item := oneItemCommit(sh(4), "roll twice")
	item.Items = append(item.Items, ImportItem{Version: Version{Playbook: "handmade", Text: "from git", TextSHA: "x"}, Path: "ops/handmade"})
	item.Present = []string{"backend", "handmade"}
	res, err = s.ImportCommit(item)
	if err != nil || len(res.Conflicts) != 1 || res.Conflicts[0] != "handmade" || len(res.Created) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if vs, _ := s.Versions("handmade"); len(vs) != 1 || vs[0].Text != "by hand" {
		t.Fatalf("%+v", vs)
	}
	if m, _ := s.PlaybookMeta("handmade"); m.Source != "" {
		t.Fatalf("%+v", m)
	}
	// gone: not in the tree of a commit; back: in the tree of a later one; versions never go
	gone := oneItemCommit(sh(5), "roll twice")
	gone.Items, gone.Present = nil, nil
	res, err = s.ImportCommit(gone)
	if err != nil || len(res.Gone) != 1 || res.Gone[0] != "backend" {
		t.Fatalf("%+v %v", res, err)
	}
	if m, _ := s.PlaybookMeta("backend"); m.GoneAt != 100 {
		t.Fatalf("%+v", m)
	}
	if m, _ := s.PlaybookMeta("handmade"); m.GoneAt != 0 {
		t.Fatalf("a shared name is never gone: %+v", m)
	}
	if vs, _ := s.Versions("backend"); len(vs) != 2 {
		t.Fatalf("a version stays: %d", len(vs))
	}
	res, err = s.ImportCommit(oneItemCommit(sh(6), "roll twice"))
	if err != nil || len(res.Gone) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if m, _ := s.PlaybookMeta("backend"); m.GoneAt != 0 {
		t.Fatalf("back in the tree: %+v", m)
	}
	metas, _ := s.PlaybookMetas()
	if len(metas) != 2 || metas["backend"].Source != SourceGit || metas["handmade"].Source != "" {
		t.Fatalf("%+v", metas)
	}
	if err := s.SetSourceState(SourceState{Status: StatusFailed, Error: "e", Fails: 3, Problems: []string{"p"}}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.SourceState(); st.Status != StatusFailed || st.Fails != 3 || len(st.Problems) != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestImportASymlinkInACasesConceptFolderRefusesThatCase(t *testing.T) {
	g := newGitEnv(t)
	tr := baseTree()
	tr["ops/backend/lib/ln.sh"] = fakeFile{data: []byte("helper.sh"), link: true}
	g.mustPush(g.commit(sh(1), tr, ""))
	if names := g.gitNames(); strings.Contains(strings.Join(names, ","), "backend-rollout") {
		t.Fatalf("a file read through a link is not agreed: %v", names)
	}
	if p := strings.Join(g.state().Problems, "\n"); !strings.Contains(p, "ops/backend/lib/ln.sh is a symlink") {
		t.Fatalf("%s", p)
	}
	for _, a := range g.src.asked {
		if strings.Contains(a, "ln.sh") {
			t.Fatalf("the link was read: %s", a)
		}
	}
}

// ── review findings ──────────────────────────────────────────────────────────────────────────────────────────────────────

// Finding 1: another node moved the baseline between the decision (a comparison against the baseline read) and the write.
type movingStore struct {
	*MemoryStore
	moved bool
	to    string
}

func (m *movingStore) ImportCommit(c CommitImport) (CommitResult, error) {
	if !m.moved {
		m.moved = true
		st, _ := m.MemoryStore.SourceState()
		st.LastSHA = m.to
		_ = m.MemoryStore.SetSourceState(st)
	}
	return m.MemoryStore.ImportCommit(c)
}

func TestImportABaselineThatMovedUnderTheDecisionIsDecidedAgain(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll the release"), "")
	g.mustPush(c1)
	other := sh(8) // a commit another node imported while this node compared against c1
	g.p.store = &movingStore{MemoryStore: g.p.store.(*MemoryStore), to: other}
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll twice")), c1)
	g.mustPush(c2)
	if vs := g.versions("backend"); len(vs) != 1 {
		t.Fatalf("the decision rested on a baseline that was gone: nothing is written (%d versions)", len(vs))
	}
	if st := g.state(); st.Status != StatusHeld || st.HeldSHA != c2 || st.LastSHA != other {
		t.Fatalf("it is decided again against the new baseline (which the platform does not tie to c2): %+v", st)
	}
	if g.src.calls("compare:") != 2 {
		t.Fatalf("compared twice: %v", g.src.asked)
	}
}

func TestImportTheStoreWritesNothingWhenTheBaselineIsNotTheOneDecidedOn(t *testing.T) {
	moveContract(t, NewMemoryStore())
}

func moveContract(t *testing.T, s Store) {
	t.Helper()
	first := oneItemCommit(sh(1), "roll")
	first.Base, first.CheckBase = "", true
	if res, err := s.ImportCommit(first); err != nil || res.Moved || len(res.Created) != 1 {
		t.Fatalf("an empty baseline that is still empty: %+v %v", res, err)
	}
	stale := oneItemCommit(sh(2), "roll twice")
	stale.Base, stale.CheckBase = "", true // decided when nothing had been imported
	res, err := s.ImportCommit(stale)
	if err != nil || !res.Moved || len(res.Created) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if vs, _ := s.Versions("backend"); len(vs) != 1 {
		t.Fatalf("%d versions", len(vs))
	}
	if done, _ := s.CommitImported(sh(2)); done {
		t.Fatal("nor is the commit recorded")
	}
	right := oneItemCommit(sh(2), "roll twice")
	right.Base, right.CheckBase = sh(1), true
	if res, err := s.ImportCommit(right); err != nil || res.Moved || len(res.Created) != 1 {
		t.Fatalf("the baseline it was decided on: %+v %v", res, err)
	}
	// Force: a commit imported before is taken again; the content of the first becomes the current version, the row stays one
	again := oneItemCommit(sh(1), "roll")
	again.Force = true
	res, err = s.ImportCommit(again)
	if err != nil || res.Dup || len(res.Created) != 1 || res.Created[0].N != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if vs, _ := s.Versions("backend"); len(vs) != 3 || vs[2].Text != vs[0].Text || vs[2].SourceSHA != sh(1) {
		t.Fatalf("a new version with the old content, none deleted: %d", len(vs))
	}
	res, err = s.ImportCommit(again)
	if err != nil || res.Dup || len(res.Created) != 0 {
		t.Fatalf("the same content again makes no version: %+v %v", res, err)
	}
	plain := oneItemCommit(sh(1), "roll")
	if res, err := s.ImportCommit(plain); err != nil || !res.Dup {
		t.Fatalf("without Force an imported commit is a duplicate: %+v %v", res, err)
	}
}

// Finding 3: a folder that cannot be read is still in the tree.
func TestImportAFolderThatCannotBeReadIsNotGoneAndKeepsItsVersions(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll").put("ops/rollout/other/plan.md", planOf("roll another")), "")
	g.mustPush(c1)
	g.src.tooBig["ops/rollout/backend/plan.md"] = true
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/other/plan.md", planOf("roll another twice")), c1)
	g.mustPush(c2)
	if m, _ := g.p.store.PlaybookMeta("backend"); m.GoneAt != 0 || len(g.versions("backend")) != 1 {
		t.Fatalf("not gone, and its version stays: %+v", m)
	}
	if len(g.versions("other")) != 2 {
		t.Fatal("the rest is taken")
	}
	if p := strings.Join(g.state().Problems, "\n"); !strings.Contains(p, "ops/rollout/backend/plan.md: a file is bigger than a share may be (the playbook keeps its versions)") {
		t.Fatalf("%s", p)
	}
	// a case whose values.env cannot be read
	g.src.tooBig["ops/rollout/backend/plan.md"] = false
	c3 := g.commit(sh(3), baseTree(), c2)
	g.mustPush(c3)
	g.src.tooBig["ops/backend/runs/20261221-0900_backend-rollout/values.env"] = true
	c4 := g.commit(sh(4), baseTree().put("ops/lone-plan/note.txt", "x"), c3)
	g.mustPush(c4)
	if m, _ := g.p.store.PlaybookMeta("backend-rollout"); m.GoneAt != 0 || m.Source != SourceGit {
		t.Fatalf("a case with an unreadable values file is not gone: %+v", m)
	}
}

func TestImportTheBudgetOfACommitLeavesTheRestOfItsFoldersPresentAndTakesWhatFits(t *testing.T) {
	old := importBudget
	defer func() { importBudget = old }()
	big := planOf("roll a big one")
	small := planOf("s")
	importBudget = len(small)*2 + 10 // room for the small plans only
	g := newGitEnv(t)
	tr := ftree{}.put("ops/rollout/a-big/plan.md", big+strings.Repeat("# padding\n", 200)).put("ops/rollout/b-small/plan.md", small).put("ops/rollout/c-small/plan.md", planOf("t"))
	g.mustPush(g.commit(sh(1), tr, ""))
	if names := g.gitNames(); strings.Join(names, ",") != "b-small,c-small" {
		t.Fatalf("what fits is taken, also after the one that did not: %v", names)
	}
	c2 := g.commit(sh(2), tr.put("ops/rollout/b-small/plan.md", planOf("changed")), sh(1))
	g.mustPush(c2)
	if m, _ := g.p.store.PlaybookMeta("b-small"); m.GoneAt != 0 {
		t.Fatalf("%+v", m)
	}
	_ = g.state()
	if p := strings.Join(g.state().Problems, "\n"); !strings.Contains(p, "a-big") {
		t.Fatalf("%s", p)
	}
}

// Finding 4: a version without a card gets it with the next look at the same commit.
func TestImportAVersionWithoutACardGetsItWithTheNextLookAtTheSameCommit(t *testing.T) {
	g := newGitEnv(t)
	delete(g.srv.settings, "RunChannel")
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	if len(g.agreeCards()) != 0 || !strings.Contains(strings.Join(g.state().Problems, "\n"), "RunChannel") {
		t.Fatalf("%v %v", g.cards.order, g.state().Problems)
	}
	g.srv.settings["RunChannel"] = "ops/runs"
	g.poll() // the head is the commit imported: nothing new, the card is what is missing
	if len(g.agreeCards()) != 1 || g.versions("backend")[0].SourceCard == "" || len(g.state().Problems) != 0 {
		t.Fatalf("%v %v", g.cards.order, g.state().Problems)
	}
	g.poll()
	g.mustPush(sh(1))
	if len(g.agreeCards()) != 1 {
		t.Fatalf("a card once: %v", g.cards.order)
	}
	// an agreed version needs none
	g2 := newGitEnv(t)
	g2.mustPush(g2.commit(sh(1), oneBackend("roll"), ""))
	g2.agree(1)
	g2.poll()
	if len(g2.agreeCards()) != 1 {
		t.Fatalf("%v", g2.cards.order)
	}
}

func TestImportACardTheEdgeRefusesIsTriedAFewTimesThenGivenUpAndAReimportTriesAgain(t *testing.T) {
	g := newGitEnv(t)
	g.cards.fail = errors.New("the edge refused: no such place")
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	for i := 0; i < 5; i++ {
		g.poll()
	}
	st := g.state()
	if st.CardTries["backend/1"] != maxCardTries || !strings.Contains(strings.Join(st.Problems, "\n"), "given up after 3 tries") {
		t.Fatalf("bounded: %+v", st)
	}
	g.cards.fail = nil
	g.poll()
	if len(g.agreeCards()) != 0 {
		t.Fatal("given up is given up until an administrator asks")
	}
	if w := g.do("POST", "/api/v1/sources/import", "root", nil); w.Code != http.StatusOK {
		t.Fatalf("%d", w.Code)
	}
	if len(g.agreeCards()) != 1 || len(g.state().Problems) != 0 {
		t.Fatalf("%v %v", g.cards.order, g.state().Problems)
	}
}

// Finding 5: the approvers come from the repository, so the server must name who may agree.
func TestImportWithoutConfirmersNoCardIsOrderedAndNoPressAgreesAndTheCardComesWhenTheyAreSet(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	card := g.cardOf("backend", 1)
	delete(g.srv.settings, "Confirmers")
	g.pressAgreement(card, "alice", "yes")
	if g.agreedNow() {
		t.Fatal("no press agrees a version from git while the server names no confirmers")
	}
	g2 := newGitEnv(t)
	delete(g2.srv.settings, "Confirmers")
	g2.mustPush(g2.commit(sh(1), oneBackend("roll"), ""))
	if len(g2.versions("backend")) != 1 || len(g2.agreeCards()) != 0 {
		t.Fatalf("imported, no card: %v", g2.cards.order)
	}
	if p := strings.Join(g2.state().Problems, "\n"); !strings.Contains(p, "set Confirmers to let this source's versions be agreed") {
		t.Fatalf("%s", p)
	}
	g2.poll()
	g2.poll()
	g2.poll()
	g2.poll()
	if st := g2.state(); len(st.CardTries) != 0 || !strings.Contains(strings.Join(st.Problems, "\n"), "set Confirmers") {
		t.Fatalf("a problem of the settings is no failed try, and is said at every look: %+v", st)
	}
	g2.srv.settings["Confirmers"] = "alice,carol"
	g2.poll()
	if len(g2.agreeCards()) != 1 || len(g2.state().Problems) != 0 {
		t.Fatalf("%v %v", g2.cards.order, g2.state().Problems)
	}
}

// Finding 6: what the card says of runs under way is what happens to them.
func TestImportTheCardSaysWhatHappensToARunUnderWay(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	keeps := g.cards.orders[g.cardOf("backend", 1)].Spec["keeps"].(string)
	if !strings.Contains(keeps, "its marks are refused until the owner decides") || strings.Contains(keeps, "keeps the version it started on;") {
		t.Fatal(keeps)
	}
}

// Finding 8: a flood of pushes is one import after the one in hand; a panic is a log line; one import has a deadline.
func TestHookPushesQueueAsOneImportAfterTheOneInHand(t *testing.T) {
	g := newGitEnv(t)
	var queued []func()
	g.p.spawn = func(f func()) { queued = append(queued, f) }
	c1 := g.commit(sh(1), oneBackend("roll"), "")
	c2 := g.commit(sh(2), g.src.commits[c1].put("ops/rollout/backend/plan.md", planOf("roll twice")), c1)
	c3 := g.commit(sh(3), g.src.commits[c2].put("ops/rollout/backend/plan.md", planOf("roll thrice")), c2)
	for _, c := range []string{c1, c2, c3} {
		if w := g.push(c); w.Code != http.StatusAccepted {
			t.Fatal(w.Code)
		}
	}
	if len(queued) != 1 {
		t.Fatalf("one job for three pushes: %d", len(queued))
	}
	queued[0]()
	if vs := g.versions("backend"); len(vs) != 1 || vs[0].SourceSHA != c3 {
		t.Fatalf("the newest commit holds the content of the ones before it: %+v", vs)
	}
	if g.push(c3).Code != http.StatusAccepted || len(queued) != 2 {
		t.Fatal("a later push starts a job again")
	}
}

func TestHookAPanicInTheImportIsALogLineAndTheQueueGoesOn(t *testing.T) {
	g := newGitEnv(t)
	c1 := g.commit(sh(1), oneBackend("roll"), "")
	g.p.src = &panicSource{fakeSource: g.src}
	g.p.spawn = func(f func()) { f() }
	if w := g.push(c1); w.Code != http.StatusAccepted {
		t.Fatalf("%d", w.Code)
	}
	if !g.logged("a background job of the source failed") {
		t.Fatalf("%v", g.srv.logs)
	}
	g.p.src = g.src
	g.mustPush(c1)
	if len(g.versions("backend")) != 1 {
		t.Fatal("a later push is imported: the queue was not left stuck")
	}
}

type panicSource struct{ *fakeSource }

func (p *panicSource) List(string) ([]TreeEntry, error) { panic("boom") }

func (g *gitEnv) logged(sub string) bool {
	for _, l := range g.srv.logs {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func TestImportOneImportHasADeadline(t *testing.T) {
	old := importTimeout
	importTimeout = -time.Second
	defer func() { importTimeout = old }()
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll"), ""))
	if st := g.state(); st.Status != StatusFailed || !strings.Contains(st.Error, "took longer than it may") || len(g.versions("backend")) != 0 {
		t.Fatalf("%+v", st)
	}
}
