package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// The import of a commit and the poll that covers a lost webhook (design.md, Decision 27). Everything here runs under importMu, one
// import at a time; the store's own key on the commit (one commit, one import) holds across nodes.

const (
	pollEvery  = 15 * time.Minute // the poll of the ref
	maxBackoff = 6 * time.Hour    // the longest wait after failures in a row
)

// StatusOK, StatusFailed and StatusHeld are the statuses of the import on the playbooks page.
const (
	StatusOK     = "ok"
	StatusFailed = "failed"
	StatusHeld   = "held"
)

// backoff is how long the poll waits after `fails` failures in a row: the poll's own gap, doubled each time, to a limit.
func backoff(fails int) time.Duration {
	d := pollEvery
	for i := 1; i < fails && d < maxBackoff; i++ {
		d *= 2
	}
	if d > maxBackoff {
		d = maxBackoff
	}
	return d
}

// source is the Source in use: a test's, or the platform's made from the settings.
func (p *Plugin) source(cfg sourceConfig) Source {
	if p.src != nil {
		return p.src
	}
	return newSource(cfg)
}

// run runs f off the request or the tick; a panic in it is a line in the log, not the end of the plugin.
func (p *Plugin) run(f func()) {
	safe := func() {
		defer func() {
			if r := recover(); r != nil {
				p.logf("a background job of the source failed: %v", r)
			}
		}()
		f()
	}
	if p.spawn != nil {
		p.spawn(safe)
		return
	}
	go safe()
}

// queueImport hands a pushed commit to the one import that runs at a time: while one runs or waits, a newer push replaces the one that
// waits (the newest commit holds the content of those before it), so a flood of pushes is one import after the one in hand.
func (p *Plugin) queueImport(cfg sourceConfig, src Source, sha string) {
	p.hookMu.Lock()
	p.hookPending = sha
	if p.hookRunning {
		p.hookMu.Unlock()
		return
	}
	p.hookRunning = true
	p.hookMu.Unlock()
	p.run(func() {
		defer func() {
			if r := recover(); r != nil {
				p.hookMu.Lock()
				p.hookRunning, p.hookPending = false, ""
				p.hookMu.Unlock()
				panic(r)
			}
		}()
		for {
			p.hookMu.Lock()
			next := p.hookPending
			p.hookPending = ""
			if next == "" {
				p.hookRunning = false
				p.hookMu.Unlock()
				return
			}
			p.hookMu.Unlock()
			p.consider(cfg, src, next, "hook")
		}
	})
}

// slog logs a line of the source: nothing of it may carry a secret.
func (p *Plugin) slog(cfg sourceConfig, format string, a ...any) {
	p.logf("%s", scrub(fmt.Sprintf(format, a...), cfg.secrets()...))
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func (p *Plugin) saveState(cfg sourceConfig, st SourceState) {
	if err := p.store.SetSourceState(st); err != nil {
		p.slog(cfg, "the state of the source could not be kept: %v", err)
	}
}

// failed notes an attempt that could not be made or finished: the status says so with the time and the error (cleaned of the secrets),
// the stored versions go on being served and run, and the poll waits longer each time.
func (p *Plugin) failed(cfg sourceConfig, st SourceState, err error) {
	now := p.now().Unix()
	st.Status, st.Error, st.At, st.Fails, st.ETag = StatusFailed, clip(scrub(err.Error(), cfg.secrets()...), 300), now, st.Fails+1, ""
	st.NextAt = now + int64(backoff(st.Fails)/time.Second)
	p.saveState(cfg, st)
	p.slog(cfg, "the import failed (%d in a row): %s", st.Fails, st.Error)
}

// hold notes a commit that is not ahead of the last one imported: nothing is imported, no version ends, an administrator decides.
func (p *Plugin) hold(cfg sourceConfig, st SourceState, sha string, rel Relation) {
	st.Status, st.HeldSHA, st.At, st.Fails = StatusHeld, sha, p.now().Unix(), 0
	st.Error = fmt.Sprintf("history rewound: the ref is at %s, which is %s the last commit imported, %s; nothing was imported and no version ended; an administrator's re-import decides",
		short(sha), rel, short(st.LastSHA))
	p.saveState(cfg, st)
	p.slog(cfg, "the import of %s is held: history rewound (%s)", short(sha), rel)
}

// reached notes that the ref is at the commit last imported (or a read that found nothing new): the repository answers.
func (p *Plugin) reached(cfg sourceConfig, st SourceState) {
	st.Status, st.Error, st.HeldSHA, st.Fails, st.At = StatusOK, "", "", 0, p.now().Unix()
	if st.OKAt == 0 {
		st.OKAt = st.At
	}
	p.saveState(cfg, st)
}

// maxMoved is how many times a decision is taken again when another node moved the baseline under it.
const maxMoved = 3

// maxCardTries is how many failed tries to order an agreement card are made for one version before the page says it was given up (a
// problem of the settings is no try: it is said on the page and looked at again at every poll).
const maxCardTries = 3

// importTimeout is the longest one import may take, reading the platform included.
var importTimeout = 10 * time.Minute

// consider decides what a commit that a webhook (via "hook") or a poll ("poll") says the ref is at means for the import. It returns
// whether the platform answered every question (a failure is noted, and the poll must look again). The decision rests on the baseline it
// read; the store looks at the baseline again where it writes, and a baseline another node moved meanwhile makes the decision again.
func (p *Plugin) consider(cfg sourceConfig, src Source, sha, via string) bool {
	p.importMu.Lock()
	defer p.importMu.Unlock()
	for try := 0; try < maxMoved; try++ {
		if ok, again := p.considerOnce(cfg, src, sha, via); !again {
			return ok
		}
	}
	return false
}

func (p *Plugin) considerOnce(cfg sourceConfig, src Source, sha, via string) (ok, again bool) {
	st, err := p.store.SourceState()
	if err != nil {
		p.slog(cfg, "the state of the source could not be read: %v", err)
		return false, false
	}
	if sha == st.LastSHA {
		p.reached(cfg, p.orderMissing(cfg, st))
		return true, false
	}
	if st.Status == StatusHeld && st.HeldSHA == sha {
		return true, false // held already for this very commit
	}
	if st.LastSHA != "" {
		rel, err := src.Compare(st.LastSHA, sha)
		if err != nil {
			p.failed(cfg, st, err)
			return false, false
		}
		switch rel {
		case RelIdentical:
			p.reached(cfg, p.orderMissing(cfg, st))
			return true, false
		case RelAhead:
		default: // behind or diverged: the ref went back, or was rewritten
			if via == "hook" { // a push delivered late is not a rewind: the ref has moved on since, and the poll or its own hook has it
				head, _, _, err := src.Head(cfg.Ref, "")
				if err != nil {
					p.failed(cfg, st, err)
					return false, false
				}
				if head != sha {
					return true, false
				}
			}
			p.hold(cfg, st, sha, rel)
			return true, false
		}
	}
	// a commit that was imported before and is ahead of the baseline again (the ref came back to it) is taken to make its content current
	again0, _ := p.store.CommitImported(sha)
	return p.importLocked(cfg, src, sha, st, importHow{base: st.LastSHA, checkBase: true, force: again0})
}

// importHow says what an import rests on: the baseline it was decided against (checked again where it is written), and whether it takes a
// commit that was imported before.
type importHow struct {
	base      string
	checkBase bool
	force     bool
}

// importLocked reads the tree at the commit and writes it in one step. importMu is held. again says that the baseline moved under the
// decision and nothing was written.
func (p *Plugin) importLocked(cfg sourceConfig, src Source, sha string, st SourceState, how importHow) (ok, again bool) {
	entries, err := src.List(sha)
	if err != nil {
		p.failed(cfg, st, err)
		return false, false
	}
	found, present, problems, err := readPlaybooks(src, sha, cfg.Root, entries, time.Now().Add(importTimeout))
	if err != nil {
		p.failed(cfg, st, err)
		return false, false
	}
	bot, err := p.botUserID()
	if err != nil {
		p.failed(cfg, st, err)
		return false, false
	}
	now := p.now().Unix()
	ci := CommitImport{SHA: sha, At: now, By: bot, Present: present, Blobs: map[string][]byte{}, Base: how.base, CheckBase: how.checkBase, Force: how.force}
	for _, f := range found {
		if plan, _ := ParsePlan(f.Version.Text); plan != nil {
			if msg, perr := p.variantPersonProblem(plan, ""); perr != nil {
				problems = append(problems, f.Dir+": "+perr.msg)
				continue
			} else if msg != "" {
				problems = append(problems, f.Dir+": "+msg)
				continue
			}
		}
		v := f.Version
		v.SharedBy, v.SharedAt = bot, now
		for k, b := range f.Blobs {
			ci.Blobs[k] = b
		}
		ci.Items = append(ci.Items, ImportItem{Version: v, Path: f.Dir, Category: f.Category})
	}
	ci.State = SourceState{LastSHA: sha, Status: StatusOK, At: now, OKAt: now, NextAt: now + int64(pollEvery/time.Second), ETag: st.ETag, Problems: problems, CardTries: st.CardTries}
	res, err := p.store.ImportCommit(ci)
	if err != nil {
		p.failed(cfg, st, err)
		return false, false
	}
	if res.Moved {
		return false, true
	}
	if res.Dup { // imported before and not taken again: nothing is written, the baseline follows the ref
		st.LastSHA = sha
		p.reached(cfg, p.orderMissing(cfg, st))
		return true, false
	}
	for _, name := range res.Conflicts {
		ci.State.Problems = append(ci.State.Problems, name+": the name belongs to a playbook that was shared, not read from git; it was not taken")
	}
	for _, c := range res.Created {
		p.withdrawStanding(c.Name, c.N)
		p.noteAllowedEdit(c.Name, c.N)
		if runs, err := p.store.Runs(c.Name, 0); err != nil {
			p.logf("%s: the runs were not looked at after version %d: %v", c.Name, c.N, err)
		} else {
			for _, r := range runs {
				p.offerReagree(r)
			}
		}
	}
	p.saveState(cfg, p.orderMissing(cfg, ci.State))
	return true, false
}

// cardLine is the line of the page about the card of a version that has none.
func cardLine(name string, n int, why string) string {
	return fmt.Sprintf("%s: version %d has no agreement card: %s", name, n, why)
}

// orderMissing orders the agreement card of every playbook from git whose latest version has none and is not agreed: the version an import
// just made, and one whose card could not be ordered before (no channel, no one to press it, a refusal of the edge). It returns the state with
// the page's lines about it. A problem of the settings is said and looked at again at every poll; any other failure is tried a few times.
func (p *Plugin) orderMissing(cfg sourceConfig, st SourceState) SourceState {
	metas, err := p.store.PlaybookMetas()
	if err != nil {
		return st
	}
	var names []string
	for n, m := range metas {
		if m.Source == SourceGit && m.GoneAt == 0 {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	tries := map[string]int{}
	for k, v := range st.CardTries {
		tries[k] = v
	}
	var lines []string
	for _, l := range st.Problems { // the lines of an earlier look are made again below
		if !strings.Contains(l, " has no agreement card: ") {
			lines = append(lines, l)
		}
	}
	for _, name := range names {
		vs, err := p.store.Versions(name)
		if err != nil || len(vs) == 0 {
			continue
		}
		latest := vs[len(vs)-1]
		if latest.SourceCard != "" || p.agreedNow(name, latest.N) {
			continue
		}
		key := fmt.Sprintf("%s/%d", name, latest.N)
		if tries[key] >= maxCardTries {
			lines = append(lines, cardLine(name, latest.N, fmt.Sprintf("given up after %d tries; an administrator's re-import tries again", maxCardTries)))
			continue
		}
		if err := p.orderAgreement(name, latest.N, latest.SourceSHA); err != nil {
			var cfgErr *cardSettingError
			if !errors.As(err, &cfgErr) {
				tries[key]++
			}
			lines = append(lines, cardLine(name, latest.N, clip(scrub(err.Error(), cfg.secrets()...), 200)))
			p.slog(cfg, "%s version %d: no agreement card: %v", name, latest.N, err)
			continue
		}
		delete(tries, key)
	}
	st.Problems, st.CardTries = lines, tries
	return st
}

// agreedNow says whether the version has an agreement that stands.
func (p *Plugin) agreedNow(name string, n int) bool {
	ags, err := p.store.Agreements(name)
	if err != nil {
		return true // not known: no card is ordered on a guess
	}
	v, err := p.store.Version(name, n)
	if err != nil {
		return false
	}
	digest, err := p.VersionDigest(v)
	if err != nil {
		return false
	}
	for _, a := range ags {
		if a.Digest == digest && a.EndedAt == 0 {
			return true
		}
	}
	return false
}

// pollDue says whether the poll has anything to do now.
func (p *Plugin) pollDue() bool {
	if p.store == nil {
		return false
	}
	_, configured, _ := p.sourceSettings()
	if !configured {
		return false
	}
	st, err := p.store.SourceState()
	return err == nil && st.NextAt <= p.now().Unix()
}

// pollSource looks at the ref (with the ETag of the last look where the platform gives one) and considers what it finds. A failure is
// noted with a longer wait; a webhook is never held back by that wait.
func (p *Plugin) pollSource() {
	if !p.polling.CompareAndSwap(false, true) {
		return
	}
	defer p.polling.Store(false)
	cfg, configured, cerr := p.sourceSettings()
	if !configured {
		return
	}
	st, err := p.store.SourceState()
	if err != nil { // pollDue has said it is time
		return
	}
	if cerr != nil {
		p.failed(cfg, st, cerr)
		return
	}
	src := p.source(cfg)
	head, etag, notModified, err := src.Head(cfg.Ref, st.ETag)
	if err != nil {
		p.failed(cfg, st, err)
		return
	}
	now := p.now().Unix()
	if notModified {
		st.NextAt = now + int64(pollEvery/time.Second)
		if st.Status == StatusFailed {
			st.Status, st.Error, st.Fails = StatusOK, "", 0
		}
		p.saveState(cfg, st)
		return
	}
	st.NextAt = now + int64(pollEvery/time.Second)
	p.saveState(cfg, st)
	if !p.consider(cfg, src, head, "poll") {
		return
	}
	// the ETag is kept only once what it stands for was taken: a failed import must be looked at again, not answered 304
	if st, err = p.store.SourceState(); err == nil {
		st.ETag = etag
		p.saveState(cfg, st)
	}
}

// reimport is an administrator's decision: the commit (the ref's head when none is named) is imported though it is not ahead of the last
// one, and a commit imported before is taken again to make its content the current version (a new version when the latest differs; no
// version is ever deleted). The tries to order cards begin again.
func (p *Plugin) reimport(cfg sourceConfig, sha string) (SourceState, error) {
	src := p.source(cfg)
	if sha == "" {
		head, _, _, err := src.Head(cfg.Ref, "")
		if err != nil {
			p.mu(func() { st, _ := p.store.SourceState(); p.failed(cfg, st, err) })
			return SourceState{}, err
		}
		sha = head
	}
	p.importMu.Lock()
	defer p.importMu.Unlock()
	st, err := p.store.SourceState()
	if err != nil {
		return st, err
	}
	st.CardTries = nil
	before, _ := p.store.CommitImported(sha)
	p.importLocked(cfg, src, sha, st, importHow{force: before})
	return p.store.SourceState()
}

// mu runs f with the import lock held.
func (p *Plugin) mu(f func()) {
	p.importMu.Lock()
	defer p.importMu.Unlock()
	f()
}
