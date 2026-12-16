package main

import (
	"fmt"
	"sort"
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

func (p *Plugin) run(f func()) {
	if p.spawn != nil {
		p.spawn(f)
		return
	}
	go f()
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

// consider decides what a commit that a webhook (via "hook") or a poll ("poll") says the ref is at means for the import. It returns
// whether the platform answered every question (a failure is noted, and the poll must look again).
func (p *Plugin) consider(cfg sourceConfig, src Source, sha, via string) bool {
	p.importMu.Lock()
	defer p.importMu.Unlock()
	st, err := p.store.SourceState()
	if err != nil {
		p.slog(cfg, "the state of the source could not be read: %v", err)
		return false
	}
	if sha == st.LastSHA {
		p.reached(cfg, st)
		return true
	}
	if st.Status == StatusHeld && st.HeldSHA == sha {
		return true // held already for this very commit
	}
	if st.LastSHA != "" {
		rel, err := src.Compare(st.LastSHA, sha)
		if err != nil {
			p.failed(cfg, st, err)
			return false
		}
		switch rel {
		case RelIdentical:
			p.reached(cfg, st)
			return true
		case RelAhead:
		default: // behind or diverged: the ref went back, or was rewritten
			if via == "hook" { // a push delivered late is not a rewind: the ref has moved on since, and the poll or its own hook has it
				head, _, _, err := src.Head(cfg.Ref, "")
				if err != nil {
					p.failed(cfg, st, err)
					return false
				}
				if head != sha {
					return true
				}
			}
			p.hold(cfg, st, sha, rel)
			return true
		}
	}
	return p.importLocked(cfg, src, sha, st)
}

// importLocked reads the tree at the commit and writes it in one step. importMu is held.
func (p *Plugin) importLocked(cfg sourceConfig, src Source, sha string, st SourceState) bool {
	entries, err := src.List(sha)
	if err != nil {
		p.failed(cfg, st, err)
		return false
	}
	found, present, problems, err := readPlaybooks(src, sha, cfg.Root, entries)
	if err != nil {
		p.failed(cfg, st, err)
		return false
	}
	bot, err := p.botUserID()
	if err != nil {
		p.failed(cfg, st, err)
		return false
	}
	now := p.now().Unix()
	ci := CommitImport{SHA: sha, At: now, By: bot, Present: present, Blobs: map[string][]byte{}}
	for _, f := range found {
		v := f.Version
		v.SharedBy, v.SharedAt = bot, now
		for k, b := range f.Blobs {
			ci.Blobs[k] = b
		}
		ci.Items = append(ci.Items, ImportItem{Version: v, Path: f.Dir, Category: f.Category})
	}
	ci.State = SourceState{LastSHA: sha, Status: StatusOK, At: now, OKAt: now, NextAt: now + int64(pollEvery/time.Second), ETag: st.ETag, Problems: problems}
	res, err := p.store.ImportCommit(ci)
	if err != nil {
		p.failed(cfg, st, err)
		return false
	}
	if res.Dup { // imported before: nothing is written, the baseline follows the ref
		st.LastSHA = sha
		p.reached(cfg, st)
		return true
	}
	for _, name := range res.Conflicts {
		problems = append(problems, name+": the name belongs to a playbook that was shared, not read from git; it was not taken")
	}
	sort.Strings(res.Gone)
	for _, c := range res.Created {
		p.withdrawStanding(c.Name, c.N)
		if err := p.orderAgreement(c.Name, c.N, sha); err != nil {
			problems = append(problems, fmt.Sprintf("%s: version %d has no agreement card: %s", c.Name, c.N, clip(err.Error(), 200)))
			p.slog(cfg, "%s version %d: no agreement card: %v", c.Name, c.N, err)
		}
	}
	if len(problems) != len(ci.State.Problems) {
		ci.State.Problems = problems
		p.saveState(cfg, ci.State)
	}
	return true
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
// one. A commit imported before writes nothing (one commit, one import) and only moves the baseline there.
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
	p.importLocked(cfg, src, sha, st)
	return p.store.SourceState()
}

// mu runs f with the import lock held.
func (p *Plugin) mu(f func()) {
	p.importMu.Lock()
	defer p.importMu.Unlock()
	f()
}
