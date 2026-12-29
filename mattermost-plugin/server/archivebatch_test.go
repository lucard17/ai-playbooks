package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Archiving a list of playbooks on one card (design.md, D87).

// batchEnv: `retire` (approvers alice), `roll` (alice, carol) and `backup` (carol), all of alice's bot.
func batchEnv(t *testing.T) *trigEnv {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.name = "backup"
	e.share(strings.Replace(approverPlan, "Approvers: alice", "Approvers: carol", 1))
	e.name = "roll"
	return e
}

func (e *trigEnv) batchLines(state string, names ...string) []string {
	e.t.Helper()
	var lines []string
	for _, n := range names {
		vs, _ := e.p.store.Versions(n)
		d, err := e.p.VersionDigest(vs[len(vs)-1])
		if err != nil {
			e.t.Fatal(err)
		}
		lines = append(lines, archiveLine(n, state, d))
	}
	return lines
}

// pressBatch draws the card of the lines as the edge does and presses it as `user`; the record is returned.
func (e *trigEnv) pressBatch(state string, lines []string, user string) string {
	e.t.Helper()
	return e.pressBatchBy("bot-alice", state, lines, user)
}

func (e *trigEnv) pressBatchBy(requester, state string, lines []string, user string) string {
	e.t.Helper()
	text := "🛡 **Confirm: " + archiveBatchDoLang("en", state, lines) + "**\nx\n\n**Commands:**\n```\n" + strings.Join(lines, "\n```\n```\n") + "\n```"
	card := e.card(cardOpts{requester: requester, text: e.headed(requester, nil, text), block: lines[0]})
	block := []any{}
	for _, l := range lines {
		block = append(block, l)
	}
	e.advance(time.Second)
	return e.press(card, pressOpts{user: user, requester: requester, block: block, at: e.p.now().UnixMilli()}).Id
}

func (e *trigEnv) sendBatch(state, record, sender string, names ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	e.advance(time.Second)
	return e.do("POST", "/api/v1/playbooks/archive-batch", sender, map[string]any{"record": record, "state": state, "names": names})
}

func (e *trigEnv) batch(state, user, sender string, names ...string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.sendBatch(state, e.pressBatch(state, e.batchLines(state, names...), user), sender, names...)
}

func (e *trigEnv) nothingArchived() {
	e.t.Helper()
	if got := e.listed("?archived=1"); len(got) != 0 {
		e.t.Fatalf("something was archived: %v", got)
	}
}

func TestArchiveBatchTitleSaysOnePlaybookWhenOneNameIsLeft(t *testing.T) {
	lines := []string{archiveLine("roll", "on", strings.Repeat("a", 64))}
	for state, want := range map[string]string{
		"on":  "archive 1 playbook, batch " + archiveBatchDigest(lines),
		"off": "bring 1 playbook back from the archive, batch " + archiveBatchDigest(lines),
	} {
		if got := archiveBatchDoLang("en", state, lines); got != want {
			t.Errorf("%s: %q, want %q", state, got, want)
		}
		if got := archiveBatchDoLang("ru", state, lines); !strings.Contains(got, "1") || strings.Contains(got, "1 playbook") {
			t.Errorf("%s: the Russian title: %q", state, got)
		}
		title := "🛡 **Confirm: " + archiveBatchDoLang("en", state, lines) + "**"
		if !confirmTitled(title+"\nx", archiveBatchDoLang("en", state, lines), archiveBatchDoLang("ru", state, lines)) {
			t.Errorf("%s: the title is not read back: %q", state, title)
		}
	}
}

func TestArchiveBatchOnePressArchivesEveryNameAndTheSameCardBringsThemBack(t *testing.T) {
	e := batchEnv(t)
	w := e.batch("on", "alice", "bot-alice", "retire", "roll")
	m := decode(t, w)
	if w.Code != http.StatusOK || m["by"] != "alice" || strings.Join(anyStrings(m["done"]), ",") != "retire,roll" || len(anyStrings(m["skipped"])) != 0 {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if got := e.listed("?archived=1"); len(got) != 2 || !got["retire"] || !got["roll"] {
		t.Fatalf("both: %v", got)
	}
	if w := e.batch("off", "carol", "bot-alice", "roll", "backup"); w.Code != http.StatusOK || strings.Join(anyStrings(decode(t, w)["done"]), ",") != "roll" ||
		strings.Join(anyStrings(decode(t, w)["skipped"]), ",") != "backup" {
		t.Fatalf("a name already in the state is skipped and reported: %d %s", w.Code, w.Body.String())
	}
	if got := e.listed("?archived=1"); len(got) != 1 || !got["retire"] {
		t.Fatalf("roll is back: %v", got)
	}
}

func TestArchiveBatchEveryNameNeedsThePresserAndTheBot(t *testing.T) {
	e := batchEnv(t)
	if w := e.batch("on", "carol", "bot-alice", "roll", "backup", "retire"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "approvers of retire") {
		t.Fatalf("an approver of some names only: %d %s", w.Code, w.Body.String())
	}
	e.nothingArchived()
	if w := e.batch("on", "mallory", "bot-alice", "backup", "roll"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "approvers of backup") {
		t.Fatalf("the first name that fails is named: %d %s", w.Code, w.Body.String())
	}
	if w := e.batch("on", "alice", "bot-bob", "roll", "retire"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "roll") {
		t.Fatalf("a bot that may not send the first name: %d %s", w.Code, w.Body.String())
	}
	if w := e.batch("on", "alice", "alice", "roll", "retire"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "only from a bot") {
		t.Fatalf("a person carrying the record: %d %s", w.Code, w.Body.String())
	}
	lines := e.batchLines("on", "retire", "roll")
	if w := e.sendBatch("on", e.pressBatchBy("bot-bob", "on", lines, "alice"), "bot-alice", "retire", "roll"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "may send retire") {
		t.Fatalf("a card asked for by a bot that may not send the first name: %d %s", w.Code, w.Body.String())
	}
	e.srv.settings["Confirmers"] = "carol"
	if w := e.batch("on", "alice", "bot-alice", "roll", "retire"); w.Code != http.StatusForbidden {
		t.Fatalf("not among the confirmers: %d %s", w.Code, w.Body.String())
	}
	e.nothingArchived()
}

func TestArchiveBatchTheCardNamesExactlyTheseLinesAndGivesOneAct(t *testing.T) {
	e := batchEnv(t)
	lines := e.batchLines("on", "retire", "roll")
	for why, c := range map[string]struct {
		card  []string
		names []string
	}{
		"a name the card lacks":  {lines[:1], []string{"retire", "roll"}},
		"a name the card adds":   {lines, []string{"retire"}},
		"another order":          {[]string{lines[1], lines[0]}, []string{"retire", "roll"}},
		"another state":          {e.batchLines("off", "retire", "roll"), []string{"retire", "roll"}},
		"another digest":         {[]string{lines[0], archiveLine("roll", "on", strings.Repeat("0", 64))}, []string{"retire", "roll"}},
		"another state's record": {e.batchLines("on", "roll", "retire"), []string{"retire", "roll"}},
	} {
		if w := e.sendBatch("on", e.pressBatch("on", c.card, "alice"), "bot-alice", c.names...); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", why, w.Code, w.Body.String())
		}
	}
	e.nothingArchived()
	rec := e.pressBatch("on", lines, "alice")
	if w := e.sendBatch("on", rec, "bot-alice", "retire", "roll"); w.Code != http.StatusOK {
		t.Fatalf("the card: %d %s", w.Code, w.Body.String())
	}
	if w := e.batch("off", "alice", "bot-alice", "retire", "roll"); w.Code != http.StatusOK {
		t.Fatalf("back: %d %s", w.Code, w.Body.String())
	}
	if w := e.sendBatch("on", rec, "bot-alice", "retire", "roll"); w.Code != http.StatusConflict {
		t.Fatalf("one press is one act: %d %s", w.Code, w.Body.String())
	}
	e.nothingArchived()
}

func TestArchiveBatchAPressOlderThanAChangeOfOneNameGivesNoActAtAll(t *testing.T) {
	e := batchEnv(t)
	rec := e.pressBatch("on", e.batchLines("on", "retire", "roll"), "alice")
	if w := e.batch("on", "alice", "bot-alice", "roll"); w.Code != http.StatusOK {
		t.Fatalf("on: %d %s", w.Code, w.Body.String())
	}
	if w := e.batch("off", "alice", "bot-alice", "roll"); w.Code != http.StatusOK {
		t.Fatalf("off: %d %s", w.Code, w.Body.String())
	}
	if w := e.sendBatch("on", rec, "bot-alice", "retire", "roll"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "roll") {
		t.Fatalf("a stale card: %d %s", w.Code, w.Body.String())
	}
	e.nothingArchived()
}

func TestArchiveBatchRefusalsOfTheRequest(t *testing.T) {
	e := batchEnv(t)
	many := make([]string, 31)
	for i := range many {
		many[i] = "p" + itoa(i)
	}
	for why, c := range map[string]struct {
		names []string
		state string
		want  int
	}{
		"no name":          {nil, "on", 400},
		"too many":         {many, "on", 400},
		"a name twice":     {[]string{"roll", "roll"}, "on", 400},
		"a bad name":       {[]string{"roll", "../x"}, "on", 400},
		"a bad state":      {[]string{"roll"}, "maybe", 400},
		"an unknown name":  {[]string{"roll", "nothere"}, "on", 404},
		"an unknown state": {[]string{"roll"}, "", 400},
	} {
		if w := e.do("POST", "/api/v1/playbooks/archive-batch", "bot-alice", map[string]any{"record": "x", "state": c.state, "names": c.names}); w.Code != c.want {
			t.Errorf("%s: %d %s", why, w.Code, w.Body.String())
		}
	}
}

// archiveBatchContract is what both stores do with a list: every name flips in one step or none, a name in the state asked is skipped, one
// press gives one act.
func archiveBatchContract(t *testing.T, s Store) {
	t.Helper()
	for _, n := range []string{"a", "b", "c"} {
		if _, _, err := s.AddVersion(Version{Playbook: n, Text: "t", TextSHA: "x", Structure: "{}", SharedBy: "u", SharedAt: 5}, anyone); err != nil {
			t.Fatal(err)
		}
	}
	act := func(on bool, at, pressAt int64, rec string, names ...string) (string, string, error) {
		done, skipped, err := s.SetArchivedBatch(ArchiveAct{On: on, At: at, By: "alice", Record: rec, Card: "card-" + rec, PressAt: pressAt}, names)
		return strings.Join(done, ","), strings.Join(skipped, ","), err
	}
	archived := func() string {
		var out []string
		for _, n := range []string{"a", "b", "c"} {
			if m, _ := s.PlaybookMeta(n); m.ArchivedAt != 0 {
				out = append(out, n)
			}
		}
		return strings.Join(out, ",")
	}
	if _, _, err := act(true, 10000, 9000, "r1", "a", "nobody"); !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "nobody") || archived() != "" {
		t.Fatalf("an unknown name stops all: %v, %q", err, archived())
	}
	if done, skipped, err := act(true, 10000, 9000, "r1", "b"); err != nil || done != "b" || skipped != "" {
		t.Fatalf("a refused act burns nothing: %q %q %v", done, skipped, err)
	}
	if _, _, err := act(true, 11000, 10500, "r1", "a"); !errors.Is(err, ErrRecordUsed) || archived() != "b" {
		t.Fatalf("one press, one act: %v", err)
	}
	if done, skipped, err := act(true, 12000, 11000, "r2", "c", "b", "a"); err != nil || done != "c,a" || skipped != "b" || archived() != "a,b,c" {
		t.Fatalf("the list: %q %q %v", done, skipped, err)
	}
	if _, _, err := act(true, 13000, 12500, "r3", "a", "b"); !errors.Is(err, ErrArchiveState) {
		t.Fatalf("nothing left to do: %v", err)
	}
	if done, _, err := act(false, 14000, 13500, "r3", "c"); err != nil || done != "c" {
		t.Fatalf("an act that did nothing burns nothing: %q %v", done, err)
	}
	// `a` changed at 12000: a press of 11500 is older than it, and `c` (changed at 14000, not archived now) is skipped
	if _, _, err := act(false, 15000, 11500, "r4", "b", "a"); !errors.Is(err, ErrArchiveStale) || !strings.HasPrefix(err.Error(), "a:") || archived() != "a,b" {
		t.Fatalf("a stale press changes nothing: %v, %q", err, archived())
	}
	if done, _, err := act(false, 16000, 15500, "r4", "b", "a"); err != nil || done != "b,a" || archived() != "" {
		t.Fatalf("back: %q %v", done, err)
	}
}

func TestMemoryStoreArchiveBatch(t *testing.T) { archiveBatchContract(t, NewMemoryStore()) }
