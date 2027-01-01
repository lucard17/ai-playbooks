package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Grants of a set of playbooks (D64, D65): the right of a role to run the playbooks of a folder, a tag or a list of names for a
// term. The set is kept as a snapshot of the playbook names and the digests of their concepts when the right was given; an edit of
// a playbook takes it out of the set. The plugin orders the cards in the asked thread — an ask card with the ladder of terms (or a
// confirmation card when the term is short), and after the consent the ask card that withdraws it (keep / withdraw now) in the
// same thread. A press on a card is checked on the server and applied by the plugin itself.

const (
	grantKindFolder = "folder"
	grantKindTag    = "tag"
	grantKindNames  = "names"
	maxGrantNames   = 32
	maxGrantValue   = 400
	maxSetLines     = 15
)

var (
	reTagName   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	reGrantTerm = regexp.MustCompile(`^([0-9]+)([mhd])$`)
)

// fillGrant sets what a Grant derives from its term: the label (when not written) and the moment it ends.
func fillGrant(g *Grant) {
	if g.TermSecs > 0 {
		if g.Term == "" {
			g.Term = TermText(g.TermSecs)
		}
		g.Until = g.GivenAt + g.TermSecs
	}
}

// grantExpired says the term of the grant has run out by this moment.
func grantExpired(g *Grant, now int64) bool {
	return g.TermSecs > 0 && g.GivenAt+g.TermSecs <= now
}

// grantState is the state of a grant at `now`: active, expired (its term ended) or withdrawn.
func grantState(g Grant, now int64) string {
	if g.WithdrawnAt != 0 {
		if g.WithdrawnWhy == "term ended" {
			return "expired"
		}
		return "withdrawn"
	}
	if grantExpired(&g, now) {
		return "expired"
	}
	return "active"
}

// covers says the grant's snapshot has this playbook at this digest of its concept.
func (g Grant) covers(playbook, digest string) bool {
	for _, it := range g.Items {
		if it.Playbook == playbook && it.Digest == digest {
			return true
		}
	}
	return false
}

// grantByID finds a grant of the list by its id.
func grantByID(gs []Grant, id int64) *Grant {
	for i := range gs {
		if gs[i].ID == id {
			return &gs[i]
		}
	}
	return nil
}

// grantCurrent is an active grant of the role for this playbook at this digest of its concept, or nil.
func grantCurrent(gs []Grant, role, playbook, digest string, now int64) *Grant {
	for i := range gs {
		g := &gs[i]
		if g.Role == role && grantState(*g, now) == "active" && g.covers(playbook, digest) {
			return g
		}
	}
	return nil
}

func grantHasPlaybook(g Grant, playbook string) bool {
	for _, it := range g.Items {
		if it.Playbook == playbook {
			return true
		}
	}
	return false
}

// grantTermLabel is the term label of a grant: as written, else derived from its seconds.
func grantTermLabel(g Grant) string {
	if g.Term != "" {
		return g.Term
	}
	if g.TermSecs > 0 {
		return TermText(g.TermSecs)
	}
	return "no term"
}

// authorityEnded says whether an autorun run of a concept is allowed to go on at now (D63, D64): a current standing agreement
// of the concept's digest or a current grant of the run's role covering the playbook's digest. When it is not, it gives the
// refusal message: which authority ended and how (expired with its term, withdrawn, or a grant that no longer covers the digest).
func authorityEnded(vi *verInfo, run Run, version int, st []Standing, gs []Grant, now int64) (bool, string) {
	give := "a person gives it again"
	if vi != nil && vi.plan != nil && vi.plan.Mode == "draft" {
		give = "renew the right — a person gives it again"
	}
	if vi != nil && vi.block != nil {
		if standingCurrent(st, vi.conceptDigest, now) != nil {
			return true, ""
		}
		if grantCurrent(gs, run.RequestedBy, run.Playbook, vi.conceptDigest, now) != nil {
			return true, ""
		}
	}
	var lastStanding *Standing
	if vi != nil {
		for i := range st {
			if st[i].Digest == vi.conceptDigest {
				lastStanding = &st[i]
			}
		}
	}
	var lastGrant *Grant
	if run.GrantID > 0 {
		lastGrant = grantByID(gs, run.GrantID)
	}
	if lastGrant == nil {
		for i := range gs {
			g := &gs[i]
			if g.Role == run.RequestedBy && grantHasPlaybook(*g, run.Playbook) {
				if lastGrant == nil || g.GivenAt > lastGrant.GivenAt || g.GivenAt == lastGrant.GivenAt && g.ID > lastGrant.ID {
					lastGrant = g
				}
			}
		}
	}
	preferGrant := lastGrant != nil && lastStanding == nil
	if run.GrantID > 0 && run.StandingID == 0 && lastGrant != nil {
		preferGrant = true
	} else if run.StandingID > 0 && lastStanding != nil {
		preferGrant = false
	}
	if preferGrant && lastGrant != nil {
		switch grantState(*lastGrant, now) {
		case "expired":
			return false, fmt.Sprintf("the grant #%d for role %s has expired (term %s): %s", lastGrant.ID, lastGrant.Role, grantTermLabel(*lastGrant), give)
		case "withdrawn":
			return false, fmt.Sprintf("the grant #%d for role %s %s: %s", lastGrant.ID, lastGrant.Role, grantEnded(*lastGrant), give)
		}
		return false, fmt.Sprintf("the grant #%d for role %s no longer covers %s: %s", lastGrant.ID, lastGrant.Role, run.Playbook, give)
	}
	if lastStanding != nil && standingState(*lastStanding, now) == "expired" {
		return false, fmt.Sprintf("the standing agreement of the concept of version %d has expired (term %s): %s", version, standingTermLabel(vi, lastStanding), give)
	}
	return false, fmt.Sprintf("the standing agreement of the concept of version %d is withdrawn: %s", version, give)
}

// grantLine is the one command line of a grant's consent card: the role, the selector, the term and the snapshot's digest.
func grantLine(role, kind, value, term, setDigest string) string {
	set := setDigest
	if len(set) > 12 {
		set = set[:12]
	}
	return fmt.Sprintf("grant playbooks to %s %s:%s term %s set %s", role, kind, value, term, set)
}

// withdrawGrantLine is the one command line of a grant's withdraw card.
func withdrawGrantLine(role, kind, value string, id int64) string {
	return fmt.Sprintf("withdraw the grant of playbooks to %s %s:%s grant #%d", role, kind, value, id)
}

func grantDo(role, kind, value, term string) string {
	return grantDoLang("en", role, kind, value, term)
}

func grantDoLang(lang, role, kind, value, term string) string {
	return trIn(lang, "grant.do", role, kind, value, term)
}

func grantTitled(rest, role, kind, value, term string) bool {
	return confirmTitled(rest, grantDoLang("en", role, kind, value, term), grantDoLang("ru", role, kind, value, term))
}

func withdrawGrantDo(role, kind, value string, id int64) string {
	return withdrawGrantDoLang("en", role, kind, value, id)
}

func withdrawGrantDoLang(lang, role, kind, value string, id int64) string {
	return trIn(lang, "grant.withdraw_do", role, kind, value, id)
}

func grantWithdrawTitled(rest, role, kind, value string, id int64) bool {
	return confirmTitled(rest, withdrawGrantDoLang("en", role, kind, value, id), withdrawGrantDoLang("ru", role, kind, value, id))
}

// grantSetDigest is the digest of the snapshot's set: sha256 over `name:digest` lines in the order of the names.
func grantSetDigest(items []GrantItem) string {
	cp := append([]GrantItem(nil), items...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].Playbook < cp[j].Playbook })
	h := sha256.New()
	for _, it := range cp {
		h.Write([]byte(it.Playbook + ":" + it.Digest + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// normalizeGrantValue trims a selector's value and checks it: "" when it is not one the plugin reads, else the reason.
// The value of `names` is canonical: the trimmed names in sorted order joined by commas.
func normalizeGrantValue(kind, value string) (string, string) {
	value = strings.TrimSpace(value)
	switch kind {
	case grantKindFolder:
		if value == "" || len(value) > maxGrantValue || strings.HasPrefix(value, "/") || strings.Contains(value, "..") || strings.Contains(value, `\`) {
			return "", "folder: a path glob in the source, like playbooks/web-*"
		}
		if _, err := path.Match(value, ""); err != nil {
			return "", "folder: the glob cannot be read: " + err.Error()
		}
		return value, ""
	case grantKindTag:
		if !reTagName.MatchString(value) || len(value) > 64 {
			return "", "tag: a tag name: lowercase letters, digits, _ and -"
		}
		return value, ""
	case grantKindNames:
		var names []string
		seen := map[string]bool{}
		for _, x := range strings.Split(value, ",") {
			x = strings.TrimSpace(x)
			if x == "" || !nameRe.MatchString(x) || len(x) > 64 {
				return "", "names: playbook names separated by commas"
			}
			if !seen[x] {
				seen[x] = true
				names = append(names, x)
			}
		}
		if len(names) == 0 || len(names) > maxGrantNames {
			return "", fmt.Sprintf("names: at most %d playbook names", maxGrantNames)
		}
		sort.Strings(names)
		if len(strings.Join(names, ",")) > maxGrantValue {
			return "", "names: the list is too long"
		}
		return strings.Join(names, ","), ""
	}
	return "", "kind: folder, tag or names"
}

// parseGrantTerm reads a grant's term: a duration like 12h or 2d, at most 7d; "" with the error message otherwise.
func parseGrantTerm(s string) (int64, string, string) {
	s = strings.TrimSpace(s)
	m := reGrantTerm.FindStringSubmatch(s)
	n, err := 0, error(nil)
	if m != nil {
		n, err = strconv.Atoi(m[1])
	}
	if m == nil || err != nil || n < 1 {
		return 0, "", "term: a duration like 12h, 2d (m, h, d); at most 7d"
	}
	secs := int64(n) * int64(map[string]int64{"m": 60, "h": 3600, "d": 86400}[m[2]])
	if secs > maxTerm {
		return 0, "", "term: a duration like 12h, 2d (m, h, d); at most 7d"
	}
	return secs, s, ""
}

// grantSnapshot computes the set of playbooks a selector covers right now: unarchived playbooks (not gone) with a latest
// version whose concept has a readable autorun: block. The item keeps the name, the digest of the concept and the title.
func (p *Plugin) grantSnapshot(kind, value string) ([]GrantItem, error) {
	metas, err := p.store.PlaybookMetas()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(metas))
	for name, meta := range metas {
		if meta.ArchivedAt != 0 || meta.GoneAt != 0 {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	wanted := map[string]bool{}
	if kind == grantKindNames {
		for _, x := range strings.Split(value, ",") {
			wanted[strings.TrimSpace(x)] = true
		}
	}
	out := []GrantItem{}
	for _, name := range names {
		if kind == grantKindNames && !wanted[name] {
			continue
		}
		vs, err := p.store.Versions(name)
		if err != nil {
			return nil, err
		}
		if len(vs) == 0 {
			continue
		}
		latest := vs[len(vs)-1]
		if kind == grantKindFolder {
			ok, _ := path.Match(value, latest.SourcePath)
			if latest.SourcePath == "" || !ok {
				continue
			}
		}
		vi, err := p.verInfo(latest)
		if err != nil {
			return nil, err
		}
		if !vi.hasBlock || vi.block == nil {
			continue
		}
		if kind == grantKindTag {
			ok := false
			if vi.plan != nil {
				for _, t := range vi.plan.Tags {
					if t == value {
						ok = true
						break
					}
				}
			}
			if !ok {
				continue
			}
		}
		title := name
		if vi.plan != nil && vi.plan.Title != "" {
			title = vi.plan.Title
		}
		it := GrantItem{Playbook: name, Digest: vi.conceptDigest, Title: title, N: latest.N,
			flexible: vi.plan != nil && planMode(vi.plan) == "flexible"}
		if vi.plan != nil && planMode(vi.plan) == "draft" {
			it.draft, it.frame = true, vi.plan.Frame
		}
		out = append(out, it)
	}
	return out, nil
}

func shortDigest8(d string) string {
	if len(d) > 8 {
		return d[:8]
	}
	return d
}

// anyFlexible says whether the snapshot holds a playbook of a flexible agreement mode.
// anyDraft says whether the snapshot holds a playbook of a draft agreement mode.
func anyDraft(items []GrantItem) bool {
	for _, it := range items {
		if it.draft {
			return true
		}
	}
	return false
}

// grantStepBudget is ai-most's limit of the lines of a confirmation card's steps (tests/ai_most_confirm_rules.py, STEPS_MAX).
const grantStepBudget = 7

// fitCardLine cuts s to at most max runes (the ai-most limit of a step line), an ellipsis marking what was left out.
func fitCardLine(s string, max int) string {
	rr := []rune(s)
	if len(rr) <= max {
		return s
	}
	if max <= 1 {
		return "…"
	}
	return strings.TrimRight(string(rr[:max-1]), " ") + "…"
}

// prefixCardLine puts the playbook's name before a card line and keeps the whole line within max runes.
func prefixCardLine(prefix, line string, max int) string {
	room := max - utf8.RuneCountInString(prefix)
	if room < 1 {
		return fitCardLine(prefix, max)
	}
	return prefix + fitCardLine(line, room)
}

// truncateCardLines keeps at most n lines of a draft frame, the dropped words carried in the last line with an ellipsis when they
// fit, and a line never over the card's limit.
func truncateCardLines(lines []string, n int) []string {
	if n <= 0 || len(lines) <= n {
		return lines
	}
	out := make([]string, n)
	copy(out, lines[:n-1])
	out[n-1] = fitCardLine(strings.Join(lines[n-1:], "; "), maxCardStep)
	return out
}

// grantDraftLines are the draft frames the card shows for the playbooks of the set (D15), fitted into maxLines lines in all:
// at most four lines per frame as draftCardLines packs them, every line within 200 characters including the playbook's name
// before its first line; when the budget is shared by several frames (or the flexible notes take part of it), the longest
// frames are cut first, each frame keeping at least one line while the budget allows, and the rest ending with an ellipsis.
func grantDraftLines(lang string, items []GrantItem, maxLines int) []string {
	if maxLines <= 0 {
		return nil
	}
	var frames [][]string
	seen := map[string]bool{}
	for _, it := range items {
		if !it.draft || it.frame == nil {
			continue
		}
		key := draftFrameText(it.frame)
		if seen[key] {
			continue
		}
		seen[key] = true
		lines := draftCardLines(lang, &Plan{Mode: "draft", Frame: it.frame})
		if len(lines) == 0 {
			continue
		}
		lines[0] = prefixCardLine(it.Playbook+": ", lines[0], maxCardStep)
		frames = append(frames, lines)
	}
	if len(frames) == 0 {
		return nil
	}
	total := 0
	for _, f := range frames {
		total += len(f)
	}
	if total <= maxLines {
		var out []string
		for _, f := range frames {
			out = append(out, f...)
		}
		return out
	}
	if maxLines >= len(frames) {
		takes := make([]int, len(frames))
		for i, f := range frames {
			takes[i] = len(f)
		}
		for total > maxLines {
			best := -1
			for i := range frames {
				if takes[i] > 1 && (best < 0 || takes[i] > takes[best]) {
					best = i
				}
			}
			if best < 0 {
				break
			}
			takes[best]--
			total--
		}
		var out []string
		for i, f := range frames {
			out = append(out, truncateCardLines(f, takes[i])...)
		}
		return out
	}
	var lines []string
	cur := ""
	for _, f := range frames {
		seg := f[0]
		if cur != "" && utf8.RuneCountInString(cur)+2+utf8.RuneCountInString(seg) <= maxCardStep {
			cur += "; " + seg
			continue
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		cur = seg
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return truncateCardLines(lines, maxLines)
}

func anyFlexible(items []GrantItem) bool {
	for _, it := range items {
		if it.flexible {
			return true
		}
	}
	return false
}

// setSummary is the human list of a grant's set: name (digest8) title, at most 15 lines and then "… and N more"; a flexible
// playbook carries its mark (D9).
func setSummary(lang string, items []GrantItem) string {
	var parts []string
	for i, it := range items {
		if i == maxSetLines {
			parts = append(parts, trIn(lang, "grant.set_more", len(items)-maxSetLines))
			break
		}
		line := it.Playbook + " (" + shortDigest8(it.Digest) + ")"
		if it.Title != "" {
			line += " " + it.Title
		}
		if it.flexible {
			line += trIn(lang, "grant.flexible_mark")
		}
		if it.draft {
			line += trIn(lang, "grant.draft_mark")
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, "; ")
}

func grantGives(lang, role, kind, value string, items []GrantItem, noGo []string) string {
	text := trIn(lang, "grant.gives", role)
	text += trIn(lang, "grant.gives_set", len(items), kind, value, setSummary(lang, items))
	if anyFlexible(items) {
		text += trIn(lang, "grant.gives_flexible")
	}
	if anyDraft(items) {
		text += trIn(lang, "grant.gives_draft")
	}
	if len(noGo) > 0 && len(noGo) == len(items) {
		return text + trIn(lang, "grant.gives_allnogo")
	}
	if len(noGo) > 0 {
		return text + trIn(lang, "grant.gives_nogo", strings.Join(noGo, ", "))
	}
	return text + trIn(lang, "grant.gives_go")
}

// grantConfirmSpec is the confirmation card of a grant (ai-most's confirm_spec): the term is short enough for one option.
func grantConfirmSpec(lang, role, kind, value, term string, termSecs int64, setDigest string, items []GrantItem, noGo []string) (map[string]any, string) {
	do := grantDoLang(lang, role, kind, value, term)
	why := trIn(lang, "grant.confirm_why", role, term, len(items), setSummary(lang, items))
	if len(noGo) > 0 { // the full list of the playbooks that begin by themselves, when the card has room for it
		if full := why + trIn(lang, "grant.nogo_list", strings.Join(noGo, ", ")); utf8.RuneCountInString(full) <= maxConfirmWhy {
			why = full
		}
	}
	steps := []string{
		trIn(lang, "grant.step1", role, term),
		trIn(lang, "grant.step2"),
		trIn(lang, "grant.step3"),
	}
	if anyFlexible(items) {
		steps = append(steps, trIn(lang, "grant.step_flexible1"), trIn(lang, "grant.step_flexible2"))
	}
	room := grantStepBudget - len(steps)
	for i := range steps {
		steps[i] = fitCardLine(steps[i], maxCardStep)
	}
	steps = append(steps, grantDraftLines(lang, items, room)...)
	keeps := trIn(lang, "grant.keeps")
	switch {
	case len(noGo) > 0 && len(noGo) == len(items):
		keeps = trIn(lang, "grant.keeps_allnogo")
	case len(noGo) > 0: // the names of the playbooks are listed as far as the 300 characters of the field allow, and the rest is counted
		keeps = fitNames(lang, noGo, func(list string) string { return trIn(lang, "grant.keeps_nogo", list) }, maxConfirmKeeps)
	}
	rollback := trIn(lang, "grant.rollback")
	spec := map[string]any{
		"do":       do,
		"why":      clipRunes(why, maxConfirmWhy),
		"steps":    steps,
		"keeps":    clipRunes(keeps, maxConfirmKeeps),
		"rollback": clipRunes(rollback, maxConfirmRollback),
		"commands": []string{grantLine(role, kind, value, term, setDigest)},
	}
	if len([]rune(do)) > maxConfirmDo {
		return nil, "the card of the grant does not fit ai-most's limits (the selector is too long)"
	}
	return spec, ""
}

// grantAskSpec is the ask card of a grant (ai-most's questions spec): one part that asks how long the right stands, with the
// term ladder as its options and the full term recommended.
func grantAskSpec(lang, role, kind, value, term string, setDigest string, items []GrantItem, noGo []string, to []string, opts []TermOption) map[string]any {
	ctx := grantLine(role, kind, value, term, setDigest) + "\n" + trIn(lang, "grant.ask_question", role, kind, value)
	labels, explain := make([]string, len(opts)), make([]string, len(opts))
	for i, o := range opts {
		m := trIn(lang, "term.meaning_ends", o.Label)
		if i == len(opts)-1 {
			m = trIn(lang, "term.meaning_whole")
		}
		labels[i], explain[i] = o.Label, m
	}
	askText := grantGives(lang, role, kind, value, items, noGo)
	if lines := grantDraftLines(lang, items, 4); len(lines) > 0 {
		askText += " " + strings.Join(lines, " ")
	}
	part := map[string]any{
		"title":   clipRunes(trIn(lang, "grant.ask_title", role, kind, value), 300),
		"text":    askText,
		"options": labels,
		"explain": explain,
		"rec":     len(opts),
	}
	return map[string]any{"context": ctx, "parts": []any{part}, "to": to, "mention": to}
}

// grantAskMatches checks the ask card the press came on: its context names this selector, term and snapshot, and its single
// part's options equal the ladder recomputed from the card's term (so a bot cannot smuggle in another term).
func grantAskMatches(spec map[string]any, role, kind, value, term string, termSecs int64, setDigest string) bool {
	return grantAskMatchesIn("en", spec, role, kind, value, term, termSecs, setDigest) ||
		grantAskMatchesIn("ru", spec, role, kind, value, term, termSecs, setDigest)
}

func grantAskMatchesIn(lang string, spec map[string]any, role, kind, value, term string, termSecs int64, setDigest string) bool {
	if spec == nil || !inContext(spec, grantLine(role, kind, value, term, setDigest)) {
		return false
	}
	parts, _ := spec["parts"].([]any)
	if len(parts) != 1 {
		return false
	}
	part, _ := parts[0].(map[string]any)
	if part == nil {
		return false
	}
	opts := standingTermOptionsIn(lang, termSecs, term)
	labels := anyStrings(part["options"])
	if len(opts) < 2 || len(labels) != len(opts) {
		return false
	}
	for i, l := range labels {
		if l != opts[i].Label {
			return false
		}
	}
	if explain, ok := part["explain"]; ok && explain != nil {
		es := anyStrings(explain)
		if len(es) != len(opts) {
			return false
		}
		for i, e := range es {
			if e != opts[i].Meaning {
				return false
			}
		}
	}
	return numProp(part, "rec") == int64(len(opts))
}

// grantAddressees is everyone who may press a withdraw card of a grant: the Confirmers of the server, sorted (withdrawing is the
// safe direction, D70).
func (p *Plugin) grantAddressees() ([]string, *refusal) { return p.confirmerAddressees("a grant") }

// confirmerAddressees are all the confirmers of this server: the logins a withdraw card goes to (D70, D77), whoever approves the playbooks.
func (p *Plugin) confirmerAddressees(what string) ([]string, *refusal) {
	ids, set, why := p.confirmerIDs()
	if why != nil {
		return nil, why
	}
	if !set || len(ids) == 0 {
		return nil, refuse(http.StatusConflict, "nobody can press the card of %s: the plugin setting Confirmers names nobody", what)
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		u, appErr := p.API.GetUser(id)
		if appErr != nil || u == nil {
			return nil, refuse(http.StatusConflict, "a confirmer of this server could not be read")
		}
		out = append(out, u.Username)
	}
	sort.Strings(out)
	return out, nil
}

// grantApprovers reads the approvers of every playbook of a grant's set (the latest version, as the snapshot took it), by name.
func (p *Plugin) grantApprovers(items []GrantItem) (map[string]map[string]bool, *refusal) {
	out := map[string]map[string]bool{}
	for _, it := range items {
		vs, err := p.store.Versions(it.Playbook)
		if err != nil || len(vs) == 0 {
			return nil, refuse(http.StatusConflict, "the playbook %s could not be read", it.Playbook)
		}
		owner, err := p.store.Owner(it.Playbook)
		if err != nil {
			return nil, refuse(http.StatusConflict, "the playbook %s could not be read", it.Playbook)
		}
		out[it.Playbook] = p.approvers(vs[len(vs)-1], owner)
	}
	return out, nil
}

// grantMissingApprover names the first playbook of the set (by name) whose approvers do not include the login, or "".
func grantMissingApprover(approvers map[string]map[string]bool, login string) string {
	names := make([]string, 0, len(approvers))
	for n := range approvers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !approvers[n][strings.ToLower(login)] {
			return n
		}
	}
	return ""
}

// grantGivers is everyone who may press the consent card of a grant (D70): the confirmers who are approvers of every playbook of
// the set, sorted.
func (p *Plugin) grantGivers(kind, value string, items []GrantItem) ([]string, *refusal) {
	all, bad := p.grantAddressees()
	if bad != nil {
		return nil, bad
	}
	approvers, bad := p.grantApprovers(items)
	if bad != nil {
		return nil, bad
	}
	out := []string{}
	for _, l := range all {
		if grantMissingApprover(approvers, l) == "" {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		return nil, refuse(http.StatusConflict, "nobody may give this right: no confirmer approves every playbook of %s:%s", kind, value)
	}
	return out, nil
}

func (p *Plugin) teamOf(channel string) string {
	if ch, appErr := p.API.GetChannel(channel); appErr == nil && ch != nil {
		return ch.TeamId
	}
	return ""
}

// fitNames puts the names into a text of at most `max` characters: as many as fit, then " and N more"; when not even one fits, only their number.
func fitNames(lang string, names []string, build func(list string) string, max int) string {
	for n := len(names); n >= 1; n-- {
		list := strings.Join(names[:n], ", ")
		if n < len(names) {
			list += trIn(lang, "list.and_more", len(names)-n)
		}
		if text := build(list); utf8.RuneCountInString(text) <= max {
			return text
		}
	}
	return clipRunes(build(trIn(lang, "list.n_playbooks", len(names))), max)
}

// grantNoGo is the playbooks of the set whose runs a role asks begin with no go card, read from the version each item names (and no other)
// the way the request path gives a run its go. An item whose version cannot be read, or is no longer what the set recorded, refuses the card:
// a card must not say "every run waits for a go" of what it did not read.
func (p *Plugin) grantNoGo(items []GrantItem) ([]string, *refusal) {
	var out []string
	for _, it := range items {
		var vi *verInfo
		var err error
		if it.N > 0 {
			vi, err = p.versionInfoOf(it.Playbook, it.N)
		} else if vs, verr := p.store.Versions(it.Playbook); verr == nil && len(vs) > 0 {
			vi, err = p.verInfo(vs[len(vs)-1])
		} else {
			err = errors.New("no version")
		}
		if err != nil {
			return nil, refuse(http.StatusConflict, "the version of %s that the set names cannot be read: the card is not ordered", it.Playbook)
		}
		if vi.conceptDigest != it.Digest {
			return nil, refuse(http.StatusConflict, "%s is not what the set recorded: ask for the card again", it.Playbook)
		}
		none, err := standingNoGo(vi)
		if err != nil {
			return nil, refuse(http.StatusConflict, "%s: %s", it.Playbook, err.Error())
		}
		if none {
			out = append(out, it.Playbook)
		}
	}
	return out, nil
}

// orderGrantConsentCard orders the consent card of a grant in the thread: an ask card with the term ladder when it has at least
// two options, else a confirmation card naming the term.
func (p *Plugin) orderGrantConsentCard(role, kind, value, term string, termSecs int64, setDigest string, items []GrantItem, thread, channel string) (string, *refusal) {
	to, bad := p.grantGivers(kind, value, items)
	if bad != nil {
		return "", bad
	}
	noGo, bad := p.grantNoGo(items)
	if bad != nil {
		return "", bad
	}
	order := CardOrder{Channel: channel, Root: thread, TeamID: p.teamOf(channel), ID: newConfirmID(), To: to, Mention: to, Agreement: true}
	if opts := StandingTermOptions(termSecs, term); len(opts) >= 2 {
		order.Kind, order.Q = "ask", newAskQ()
		order.Spec = grantAskSpec(p.lang(), role, kind, value, term, setDigest, items, noGo, to, opts)
	}
	if order.Spec == nil {
		spec, why := grantConfirmSpec(p.lang(), role, kind, value, term, termSecs, setDigest, items, noGo)
		if why != "" {
			return "", refuse(http.StatusConflict, "%s", why)
		}
		order.Spec = spec
	}
	card, err := p.orderer().Order(order)
	if err != nil {
		return "", refuse(http.StatusBadGateway, "the card could not be drawn: %s", err.Error())
	}
	return card, nil
}

// grantItemsWithMode fills each item's flexible mark from the version it names (or the snapshot digest, else the latest):
// the mode is not kept in a grant's rows, so a grant read back from the store (both stores alike) still names its flexible
// playbooks on the withdraw card (D9).
func (p *Plugin) grantItemsWithMode(items []GrantItem) []GrantItem {
	out := make([]GrantItem, len(items))
	for i, it := range items {
		out[i] = it
		if it.flexible {
			continue
		}
		vs, err := p.store.Versions(it.Playbook)
		if err != nil || len(vs) == 0 {
			continue
		}
		var found *verInfo
		if it.N > 0 && it.N <= len(vs) {
			if vi, verr := p.verInfo(vs[it.N-1]); verr == nil && (it.Digest == "" || vi.conceptDigest == it.Digest) {
				found = vi
			}
		}
		if found == nil {
			for j := len(vs) - 1; j >= 0; j-- {
				vi, verr := p.verInfo(vs[j])
				if verr != nil {
					continue
				}
				if it.Digest != "" && vi.conceptDigest == it.Digest {
					found = vi
					break
				}
			}
		}
		if found == nil {
			if vi, verr := p.verInfo(vs[len(vs)-1]); verr == nil {
				found = vi
			}
		}
		if found != nil && found.plan != nil && planMode(found.plan) == "flexible" {
			out[i].flexible = true
		}
		if found != nil && found.plan != nil && planMode(found.plan) == "draft" {
			out[i].draft, out[i].frame = true, found.plan.Frame
		}
	}
	return out
}

// grantWithdrawSpec is the ask card that withdraws a grant (D65): two words on its buttons, keep the grant (recommended) or
// withdraw it now, with what the role has right now in its text.
func grantWithdrawSpec(lang string, g Grant, to []string) map[string]any {
	ctx := withdrawGrantLine(g.Role, g.Kind, g.Value, g.ID) + "\n" + trIn(lang, "grant.withdraw_question", g.Role, g.Kind, g.Value)
	text := trIn(lang, "grant.withdraw_given", g.Role, g.GivenBy, time.Unix(g.GivenAt, 0).UTC().Format("2006-01-02 15:04 UTC"))
	if g.TermSecs > 0 {
		until := g.Until
		if until == 0 {
			until = g.GivenAt + g.TermSecs
		}
		term := g.Term
		if term == "" {
			term = TermText(g.TermSecs)
		}
		text += trIn(lang, "term.until", term, time.Unix(until, 0).UTC().Format("2006-01-02 15:04 UTC"))
	}
	text += trIn(lang, "grant.withdraw_set", len(g.Items), g.Kind, g.Value, setSummary(lang, g.Items))
	text += trIn(lang, "grant.withdraw_effects")
	part := map[string]any{
		"title":   clipRunes(trIn(lang, "grant.withdraw_question", g.Role, g.Kind, g.Value), 300),
		"text":    text,
		"options": []string{trIn(lang, "grant.withdraw_keep"), trIn(lang, "grant.withdraw_now")},
		"explain": []string{trIn(lang, "grant.withdraw_explain_keep"), trIn(lang, "grant.withdraw_explain_now")},
		"rec":     1,
	}
	return map[string]any{"context": ctx, "parts": []any{part}, "to": to, "mention": to}
}

func grantWithdrawMatches(spec map[string]any, role, kind, value string, grantID int64) bool {
	return grantWithdrawMatchesIn("en", spec, role, kind, value, grantID) ||
		grantWithdrawMatchesIn("ru", spec, role, kind, value, grantID)
}

func grantWithdrawMatchesIn(lang string, spec map[string]any, role, kind, value string, grantID int64) bool {
	if spec == nil || !inContext(spec, withdrawGrantLine(role, kind, value, grantID)) {
		return false
	}
	parts, _ := spec["parts"].([]any)
	if len(parts) != 1 {
		return false
	}
	part, _ := parts[0].(map[string]any)
	if part == nil {
		return false
	}
	labels := anyStrings(part["options"])
	if len(labels) != 2 || labels[0] != trIn(lang, "grant.withdraw_keep") || labels[1] != trIn(lang, "grant.withdraw_now") {
		return false
	}
	es := anyStrings(part["explain"])
	if len(es) != 2 || !chatTextIs(lang, "grant.withdraw_explain_keep", es[0]) ||
		!chatTextIs(lang, "grant.withdraw_explain_now", es[1]) {
		return false
	}
	return numProp(part, "rec") == 1
}

// orderGrantWithdrawCard orders the ask card that withdraws the grant in the same thread.
func (p *Plugin) orderGrantWithdrawCard(g Grant, thread, channel string, ttl int) (string, *refusal) {
	to, bad := p.grantAddressees()
	if bad != nil {
		return "", bad
	}
	order := CardOrder{Channel: channel, Root: thread, TeamID: p.teamOf(channel), ID: newConfirmID(), To: to, Mention: to, TTL: ttl, Agreement: true}
	order.Kind, order.Q = "ask", newAskQ()
	g.Items = p.grantItemsWithMode(g.Items)
	order.Spec = grantWithdrawSpec(p.lang(), g, to)
	card, err := p.orderer().Order(order)
	if err != nil {
		return "", refuse(http.StatusBadGateway, "the card could not be drawn: %s", err.Error())
	}
	return card, nil
}

type grantCardRequest struct {
	State  string `json:"state"` // "on" or "off"
	Role   string `json:"role"`
	Kind   string `json:"kind"` // folder | tag | names
	Value  string `json:"value"`
	Term   string `json:"term"` // a duration like 12h
	Thread string `json:"thread"`
	Grant  int64  `json:"grant"` // the grant to withdraw (state off)
}

// grantCard orders the card of a grant of a set of playbooks in the thread named by the role's own bot: a consent card
// (`on`) or the withdraw card (`off`). Nothing is given until a person presses the card.
func (p *Plugin) grantCard(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var req grantCardRequest
	if err := decodeBody(w, r, &req); err != nil || (req.State != "on" && req.State != "off") || strings.TrimSpace(req.Thread) == "" {
		fail(w, http.StatusBadRequest, "a grant card names `on` or `off` and the post of the thread it goes into")
		return
	}
	if p.API == nil || p.botOwner(uid) == "" {
		fail(w, http.StatusForbidden, "a grant comes only from a bot, through aimost api; the page has no button that decides")
		return
	}
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil || u.Username == "" {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	login := u.Username
	now := p.now().Unix()
	root, channel, _, bad := p.runThread(req.Thread)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	switch req.State {
	case "on":
		role := strings.TrimSpace(req.Role)
		if !reRole.MatchString(role) || len(role) > 64 {
			fail(w, http.StatusBadRequest, "role: a role name (the username of the role's bot)")
			return
		}
		if login != role {
			fail(w, http.StatusForbidden, "a grant is asked by the role's own bot")
			return
		}
		kind := strings.TrimSpace(req.Kind)
		value, why := normalizeGrantValue(kind, req.Value)
		if why != "" {
			fail(w, http.StatusBadRequest, why)
			return
		}
		termSecs, term, why := parseGrantTerm(req.Term)
		if why != "" {
			fail(w, http.StatusBadRequest, why)
			return
		}
		items, err := p.grantSnapshot(kind, value)
		if err != nil {
			storeErr(w, err)
			return
		}
		if len(items) == 0 {
			fail(w, http.StatusConflict, fmt.Sprintf("no playbooks match %s:%s for role %s", kind, value, role))
			return
		}
		gs, err := p.grantsOf(role)
		if err != nil {
			storeErr(w, err)
			return
		}
		for _, g := range gs {
			if g.Kind == kind && g.Value == value && grantState(g, now) == "active" {
				fail(w, http.StatusConflict, fmt.Sprintf("a grant for %s:%s is given to role %s already", kind, value, role))
				return
			}
		}
		setDigest := grantSetDigest(items)
		card, bad := p.orderGrantConsentCard(role, kind, value, term, termSecs, setDigest, items, root, channel)
		if bad != nil {
			fail(w, bad.code, bad.msg)
			return
		}
		if err := p.store.AddGrantCard(GrantCard{Card: card, Role: role, Kind: kind, Value: value, State: "on", SetDigest: setDigest, TermSecs: termSecs, Term: term, Thread: root, Channel: channel, At: now}); err != nil {
			_ = p.orderer().Close(card)
			storeErr(w, err)
			return
		}
		options := []string{}
		for _, o := range StandingTermOptions(termSecs, term) {
			options = append(options, o.Label)
		}
		writeJSON(w, http.StatusCreated, map[string]any{"card": card, "link": p.permalink(card), "role": role, "kind": kind, "value": value,
			"term": term, "term_secs": termSecs, "set_digest": setDigest, "items": items, "options": options})
	case "off":
		if req.Grant <= 0 {
			fail(w, http.StatusBadRequest, "a withdraw card names the grant: --off <id>")
			return
		}
		g, err := p.grantByID(req.Grant)
		if errors.Is(err, ErrNotFound) {
			fail(w, http.StatusNotFound, fmt.Sprintf("no grant #%d", req.Grant))
			return
		} else if err != nil {
			storeErr(w, err)
			return
		}
		if g.Role != login {
			fail(w, http.StatusForbidden, "a grant is withdrawn only by the role's own bot")
			return
		}
		if grantState(g, now) != "active" {
			fail(w, http.StatusConflict, fmt.Sprintf("no active grant #%d to withdraw", g.ID))
			return
		}
		card, bad := p.orderGrantWithdrawCard(g, root, channel, withdrawTTL(g.Until, now))
		if bad != nil {
			fail(w, bad.code, bad.msg)
			return
		}
		if err := p.store.AddGrantCard(GrantCard{Card: card, GrantID: g.ID, Role: g.Role, Kind: g.Kind, Value: g.Value, State: "off", TermSecs: g.TermSecs, Term: g.Term, Thread: root, Channel: channel, At: now}); err != nil {
			_ = p.orderer().Close(card)
			storeErr(w, err)
			return
		}
		if err := p.store.SetGrantWithdrawCard(g.ID, card); err != nil {
			p.logf("grant #%d: the withdraw card was not kept: %v", g.ID, err)
		}
		writeJSON(w, http.StatusCreated, map[string]any{"card": card, "link": p.permalink(card), "grant": g.ID, "role": g.Role, "kind": g.Kind, "value": g.Value, "state": "off"})
	}
}

// closeGrantCards closes and forgets the cards of the selector (the consent cards and the withdraw cards alike).
func (p *Plugin) closeGrantCards(role, kind, value string) {
	cards, err := p.store.GrantCards(role, kind, value)
	if err != nil {
		p.logf("grant %s:%s: the cards were not read: %v", kind, value, err)
		return
	}
	for _, c := range cards {
		_ = p.orderer().Close(c.Card)
		_ = p.store.DeleteGrantCard(c.Card)
	}
}

// grantPresser checks the presser of a grant's answer: a person who is a confirmer of this server. The answer of a withdraw card needs no more (D70).
func (p *Plugin) grantPresser(uid string) (string, *refusal) {
	u, appErr := p.API.GetUser(uid)
	if uid == "" || appErr != nil || u == nil || u.IsBot || p.botOwner(uid) != "" {
		return "", refuse(http.StatusForbidden, "the press was not made by a person")
	}
	if why := p.confirmed(uid, u.Username); why != nil {
		return "", refuse(why.code, "%s", why.msg)
	}
	return u.Username, nil
}

// grantGiver checks the presser of a consent card (D70): a confirmer who is on the `Approvers:` line of every playbook of the set.
func (p *Plugin) grantGiver(uid string, approvers map[string]map[string]bool) (string, *refusal) {
	login, why := p.grantPresser(uid)
	if why != nil {
		return "", why
	}
	if n := grantMissingApprover(approvers, login); n != "" {
		return "", refuse(http.StatusForbidden, "%s is not among the approvers of playbook %s", login, n)
	}
	return login, nil
}

// grantCardOn carries out a yes on a consent card: stores the grant with its snapshot and says in the thread that the grant is given,
// to the role and how to withdraw it (D82); no withdraw card is ordered until it is asked for.
func (p *Plugin) grantCardOn(row GrantCard, items []GrantItem, login, record, card string, chosen, now int64) bool {
	g := &Grant{Role: row.Role, Kind: row.Kind, Value: row.Value, GivenBy: login, GivenAt: now, Record: record, Card: card, TermSecs: chosen, Items: items}
	err := p.store.AddGrant(g)
	if err != nil && !errors.Is(err, ErrGrantGiven) && !errors.Is(err, ErrRecordUsed) { // not stored: the cards stay for the press to be read again
		p.logf("grant: not stored: %v", err)
		p.sayInThread(row.Channel, row.Thread, p.tr("grant.not_stored"))
		return false
	}
	p.closeGrantCards(row.Role, row.Kind, row.Value)
	switch {
	case errors.Is(err, ErrGrantGiven):
		p.sayInThread(row.Channel, row.Thread, p.tr("grant.already", row.Role, row.Kind, row.Value))
		return true
	case errors.Is(err, ErrRecordUsed):
		p.sayInThread(row.Channel, row.Thread, p.tr("press.act_already"))
		return true
	}
	if gp, err := p.newGrantPass(); err == nil { // a version may have been taken between the check of the set and the write
		if edited, _ := gp.check(*g); edited != "" {
			p.withdrawGrantByEdit(*g, edited, row.Channel, row.Thread)
			return true
		}
	}
	msg := p.mayLine("grant.may_now", p.roleList("", []string{g.Role}), row.Kind, row.Value)
	msg += p.tr("grant.given", g.Role, row.Kind, row.Value, g.ID, login)
	if g.TermSecs > 0 {
		msg += p.tr("term.until", g.Term, time.Unix(g.Until, 0).UTC().Format("2006-01-02 15:04 UTC"))
	}
	msg += "." + p.tr("grant.how_withdraw", g.ID, row.Thread)
	p.sayInThread(row.Channel, row.Thread, withLink(msg, p.grantLink(g.ID)))
	return true
}

// grantCardOff carries out a yes on a withdraw card: withdraws the grant, closes the selector's cards and says in the thread
// that it was withdrawn.
func (p *Plugin) grantCardOff(row GrantCard, login string, now int64) bool {
	g, err := p.grantByID(row.GrantID)
	if errors.Is(err, ErrNotFound) {
		p.closeGrantCards(row.Role, row.Kind, row.Value)
		p.sayInThread(row.Channel, row.Thread, p.tr("grant.not_found"))
		return true
	}
	if err != nil { // a read that failed says nothing about the grant: the press is read again
		p.logf("grant #%d: not read: %v", row.GrantID, err)
		p.sayInThread(row.Channel, row.Thread, p.tr("grant.could_not_withdraw", row.GrantID))
		return false
	}
	if grantState(g, now) != "active" {
		p.closeGrantCards(row.Role, row.Kind, row.Value)
		p.sayInThread(row.Channel, row.Thread, p.tr("grant.not_active", g.ID))
		return true
	}
	n, err := p.store.WithdrawGrant(g.ID, now, "withdrawn on the card of "+login)
	if err != nil || n == 0 {
		p.logf("grant #%d: not withdrawn: %v", g.ID, err)
		p.sayInThread(row.Channel, row.Thread, p.tr("grant.could_not_withdraw", g.ID))
		if err != nil {
			return false // a store that failed: the press is read again
		}
		p.closeGrantCards(row.Role, row.Kind, row.Value) // a grant taken meanwhile is done: its cards are of no use
		return true
	}
	p.closeGrantCards(row.Role, row.Kind, row.Value)
	p.sayInThread(row.Channel, row.Thread, p.mayLine("grant.may_not", p.roleList("", []string{g.Role}), g.Kind, g.Value)+p.tr("grant.withdrawn", g.Role, g.Kind, g.Value, g.ID, login))
	return true
}

// grantView is what the grant's page and the list read: the grant, its snapshot items with links to the playbooks, and for
// the page of one grant its runs.
type grantView struct {
	ID           int64           `json:"id"`
	Role         string          `json:"role"`
	Kind         string          `json:"kind"`
	Value        string          `json:"value"`
	GivenBy      string          `json:"given_by"`
	GivenAt      int64           `json:"given_at"`
	TermSecs     int64           `json:"term_secs,omitempty"`
	Term         string          `json:"term,omitempty"`
	Until        int64           `json:"until,omitempty"`
	WithdrawCard string          `json:"withdraw_card,omitempty"`
	WithdrawnAt  int64           `json:"withdrawn_at,omitempty"`
	WithdrawnWhy string          `json:"withdrawn_why,omitempty"`
	State        string          `json:"state"` // active | expired | withdrawn
	Items        []grantItemView `json:"items"`
	Runs         []RunView       `json:"runs,omitempty"`
	// MayWithdraw: the viewer is a person who may press the withdraw card, so the page offers to order it (D82); WithdrawOpenCard is the one
	// that can still be pressed.
	MayWithdraw      bool   `json:"may_withdraw,omitempty"`
	WithdrawOpenCard string `json:"withdraw_open_card,omitempty"`
}

type grantItemView struct {
	GrantItem
	PlaybookLink string `json:"playbook_link,omitempty"`
}

func (p *Plugin) grantViewOf(g Grant, now int64) grantView {
	out := grantView{ID: g.ID, Role: g.Role, Kind: g.Kind, Value: g.Value, GivenBy: g.GivenBy, GivenAt: g.GivenAt,
		TermSecs: g.TermSecs, Term: g.Term, Until: g.Until, WithdrawCard: g.WithdrawCard,
		WithdrawnAt: g.WithdrawnAt, WithdrawnWhy: g.WithdrawnWhy, State: grantState(g, now), Items: []grantItemView{}}
	for _, it := range g.Items {
		out.Items = append(out.Items, grantItemView{GrantItem: it, PlaybookLink: p.playbookLink(it.Playbook)})
	}
	return out
}

// grants answers `GET /api/v1/grants[?role=<role>]`: the grants newest first, each with its items.
func (p *Plugin) grants(w http.ResponseWriter, r *http.Request) {
	role := strings.TrimSpace(r.URL.Query().Get("role"))
	if role != "" && (!reRole.MatchString(role) || len(role) > 64) {
		fail(w, http.StatusBadRequest, "bad role")
		return
	}
	gs, err := p.grantsOf(role)
	if err != nil {
		storeErr(w, err)
		return
	}
	now := p.now().Unix()
	out := make([]grantView, 0, len(gs))
	for i := len(gs) - 1; i >= 0; i-- {
		out = append(out, p.grantViewOf(gs[i], now))
	}
	writeJSON(w, http.StatusOK, out)
}

// oneGrant answers `GET /api/v1/grants/{id}`: the grant, its snapshot items with links and the runs it began.
func (p *Plugin) oneGrant(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "bad grant id")
		return
	}
	g, err := p.grantByID(id)
	if errors.Is(err, ErrNotFound) {
		fail(w, http.StatusNotFound, "not found")
		return
	} else if err != nil {
		storeErr(w, err)
		return
	}
	runs, err := p.store.RunsOfGrant(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	ids := make([]string, len(runs))
	for i, run := range runs {
		ids[i] = run.ID
	}
	evs, err := p.store.EventsOfRuns(ids)
	if err != nil {
		storeErr(w, err)
		return
	}
	rr := p.newRunReader()
	out := p.grantViewOf(g, p.now().Unix())
	if out.State == "active" {
		out.WithdrawOpenCard = p.openGrantWithdrawCard(g, p.now().Unix())
		_, bad := p.mayAskGrantWithdraw(userID(r))
		out.MayWithdraw = bad == nil && len(p.confirmerLogins()) > 0 // with no Confirmers nobody can press the card, so there is no button
	}
	out.Runs = []RunView{}
	for _, run := range runs {
		v := rr.detail(run, evs[run.ID]).RunView
		p.withQueue(&v)
		out.Runs = append(out.Runs, v)
	}
	writeJSON(w, http.StatusOK, out)
}

// grantPass is one look at the grants: the latest version number of every playbook (one read) and the versions of a playbook, read
// once and only when a grant has a version it has not looked at yet.
type grantPass struct {
	p        *Plugin
	latest   map[string]int
	versions map[string][]Version
}

func (p *Plugin) newGrantPass() (*grantPass, error) {
	latest, err := p.store.LatestVersions()
	if err != nil {
		return nil, err
	}
	return &grantPass{p: p, latest: latest, versions: map[string][]Version{}}, nil
}

// check says which playbook of an active grant's set was edited after the grant's snapshot (D77), or which version could not be
// read (unchecked, a reason). A version is an edit when its number is above the snapshot's and its concept digest is not the
// snapshot's, so a revert does not revive the grant; a grant without the snapshot's number (given before it was kept) is judged by
// the latest version and by the versions shared after it was given. The last number looked at is kept per grant and playbook, so a
// pass costs the versions that are new.
func (gp *grantPass) check(g Grant) (edited, unchecked string) {
	p := gp.p
	for _, it := range g.Items {
		ln := gp.latest[it.Playbook]
		key := strconv.FormatInt(g.ID, 10) + "|" + it.Playbook
		seen := 0
		if v, ok := p.grantSeen.Load(key); ok {
			seen = v.(int)
		}
		if ln == 0 || seen >= ln || (it.N > 0 && ln <= it.N) {
			continue
		}
		vs, ok := gp.versions[it.Playbook]
		if !ok {
			var err error
			if vs, err = p.store.Versions(it.Playbook); err != nil {
				p.logOnce(g.ID, it.Playbook, 0, "the versions of "+it.Playbook+" were not read", err)
				unchecked = "cannot be checked against edits"
				continue
			}
			gp.versions[it.Playbook] = vs
		}
		clean := true
		for _, v := range vs {
			switch {
			case v.N <= seen:
				continue
			case it.N > 0 && v.N <= it.N:
				continue
			case it.N == 0 && v.N != ln && v.SharedAt <= g.GivenAt:
				continue
			}
			d, err := p.conceptDigestOf(v)
			if err != nil {
				p.logOnce(g.ID, it.Playbook, v.N, "version "+strconv.Itoa(v.N)+" of "+it.Playbook+" was not read", err)
				unchecked, clean = "cannot be checked against edits", false
				continue
			}
			if d != it.Digest {
				return it.Playbook, ""
			}
		}
		if clean {
			p.grantSeen.Store(key, ln)
		}
	}
	return "", unchecked
}

// logOnce writes one line for a grant, a playbook and a version, not one at every tick.
func (p *Plugin) logOnce(id int64, playbook string, n int, what string, err error) {
	key := fmt.Sprintf("%d|%s|%d", id, playbook, n)
	if _, dup := p.grantLogged.LoadOrStore(key, true); dup {
		return
	}
	p.logf("grant #%d: %s: %v", id, what, err)
}

// conceptDigestOf is the digest of a version's concept, its includes and its files; a version never changes, so it is kept.
func (p *Plugin) conceptDigestOf(v Version) (string, error) {
	key := v.Playbook + "#" + strconv.Itoa(v.N) + "#" + v.TextSHA
	if d, ok := p.conceptDigests.Load(key); ok {
		return d.(string), nil
	}
	vi, err := p.verInfo(v)
	if err != nil {
		return "", err
	}
	p.conceptDigests.Store(key, vi.conceptDigest)
	return vi.conceptDigest, nil
}

// withdrawGrantsByEdit is called when a version of a playbook is taken: it withdraws every grant that an edit ended (D77), whatever
// else the version did.
func (p *Plugin) withdrawGrantsByEdit() {
	p.sweepGrants()
}

// sweepGrants withdraws, once and for good, every active grant whose set was edited after its snapshot. It runs when a version is
// taken and before every read of a grant and every transition of a run, so a grant that an eager withdrawal missed (a race, a failed
// step, a grant given before D77) is withdrawn at the first read; each step is best effort. A grant that cannot be checked is kept
// as such (grantUnchecked) and authorizes nothing until a later pass can read it.
func (p *Plugin) sweepGrants() {
	gs, err := p.store.Grants("")
	if err != nil {
		p.logf("the grants were not looked at: %v", err)
		return
	}
	now := p.now().Unix()
	var active []Grant
	for _, g := range gs {
		if grantState(g, now) == "active" {
			active = append(active, g)
		}
	}
	if len(active) == 0 {
		return
	}
	gp, err := p.newGrantPass()
	if err != nil {
		for _, g := range active {
			p.logOnce(g.ID, "", 0, "the versions were not listed", err)
			p.grantUnchecked.Store(g.ID, "cannot be checked against edits")
		}
		return
	}
	for _, g := range active {
		edited, unchecked := gp.check(g)
		switch {
		case edited != "":
			if p.withdrawGrantByEdit(g, edited, "", "") {
				p.grantUnchecked.Delete(g.ID)
			} else { // the write failed: the grant reads as withdrawn until a later pass can keep it
				p.grantUnchecked.Store(g.ID, "withdrawn by an edit of "+edited)
			}
		case unchecked != "":
			p.grantUnchecked.Store(g.ID, unchecked)
		default:
			p.grantUnchecked.Delete(g.ID)
		}
	}
}

// markUnchecked is the grants as a decision reads them: a grant that cannot be checked against edits reads as withdrawn, for the
// moment and in memory only.
func (p *Plugin) markUnchecked(gs []Grant) []Grant {
	out := make([]Grant, len(gs))
	copy(out, gs)
	now := p.now().Unix()
	for i := range out {
		if why, bad := p.grantUnchecked.Load(out[i].ID); bad && out[i].WithdrawnAt == 0 {
			out[i].WithdrawnAt, out[i].WithdrawnWhy = now, why.(string)
		}
	}
	return out
}

// grantEnded is how a refusal says a withdrawn grant ended.
func grantEnded(g Grant) string {
	if g.WithdrawnWhy == "cannot be checked against edits" {
		return "cannot be checked against edits"
	}
	return "was withdrawn"
}

// grantsOf is store.Grants after the sweep: a grant that an edit ended reads as withdrawn.
func (p *Plugin) grantsOf(role string) ([]Grant, error) {
	p.sweepGrants()
	gs, err := p.store.Grants(role)
	return p.markUnchecked(gs), err
}

func (p *Plugin) grantByID(id int64) (Grant, error) {
	p.sweepGrants()
	g, err := p.store.GrantByID(id)
	if err == nil {
		g = p.markUnchecked([]Grant{g})[0]
	}
	return g, err
}

// transit is store.Transit after the sweep: the grants a decision reads are those no edit has ended.
func (p *Plugin) transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error) {
	p.sweepGrants()
	return p.store.Transit(id, lock, at, func(ctx TransitCtx) (Transition, error) {
		ctx.Grants = p.markUnchecked(ctx.Grants)
		return decide(ctx)
	})
}

// withdrawGrantByEdit withdraws one grant, closes its cards and says why in its thread (the given one, else the thread of its
// cards, else the thread of the post of its consent or withdraw card).
func (p *Plugin) withdrawGrantByEdit(g Grant, name, channel, thread string) bool {
	cards, _ := p.store.GrantCards(g.Role, g.Kind, g.Value)
	n, err := p.store.WithdrawGrant(g.ID, p.now().Unix(), "withdrawn by an edit of "+name)
	if err != nil || n == 0 {
		if err != nil {
			p.logf("grant #%d: not withdrawn by an edit of %s: %v", g.ID, name, err)
			return false
		}
		return true // another reader withdrew it first, and said so
	}
	p.closeGrantCards(g.Role, g.Kind, g.Value)
	if thread == "" { // the grant's own thread first (its consent or withdraw card), then any other card of its selector
		channel, thread = p.grantThread(g, cards)
	}
	if thread == "" {
		p.logf("grant #%d: withdrawn by an edit of %s, but no thread was found to say so", g.ID, name)
		return true
	}
	p.sayInThread(channel, thread, p.mayLine("grant.may_not", p.roleList("", []string{g.Role}), g.Kind, g.Value)+p.tr("grant.withdrawn_by_edit", g.Role, g.Kind, g.Value, g.ID, name))
	return true
}
