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
			return false, fmt.Sprintf("the grant #%d for role %s has expired (term %s): a person gives it again", lastGrant.ID, lastGrant.Role, grantTermLabel(*lastGrant))
		case "withdrawn":
			return false, fmt.Sprintf("the grant #%d for role %s was withdrawn: a person gives it again", lastGrant.ID, lastGrant.Role)
		}
		return false, fmt.Sprintf("the grant #%d for role %s no longer covers %s: a person gives it again", lastGrant.ID, lastGrant.Role, run.Playbook)
	}
	if lastStanding != nil && standingState(*lastStanding, now) == "expired" {
		return false, fmt.Sprintf("the standing agreement of the concept of version %d has expired (term %s): a person gives it again", version, standingTermLabel(vi, lastStanding))
	}
	return false, fmt.Sprintf("the standing agreement of the concept of version %d is withdrawn: a person gives it again", version)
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
	return fmt.Sprintf("give role %s the right to run playbooks %s:%s for %s", role, kind, value, term)
}

func grantTitled(rest, role, kind, value, term string) bool {
	title, _, _ := strings.Cut(rest, "\n")
	return title == "🛡 **Confirm: "+grantDo(role, kind, value, term)+"**"
}

func withdrawGrantDo(role, kind, value string, id int64) string {
	return fmt.Sprintf("withdraw the right of role %s to run playbooks %s:%s (#%d)", role, kind, value, id)
}

func grantWithdrawTitled(rest, role, kind, value string, id int64) bool {
	title, _, _ := strings.Cut(rest, "\n")
	return title == "🛡 **Confirm: "+withdrawGrantDo(role, kind, value, id)+"**"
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
			return "", "folder: a path glob in the source, like playbooks/wb-*"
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
		out = append(out, GrantItem{Playbook: name, Digest: vi.conceptDigest, Title: title})
	}
	return out, nil
}

func shortDigest8(d string) string {
	if len(d) > 8 {
		return d[:8]
	}
	return d
}

// setSummary is the human list of a grant's set: name (digest8) title, at most 15 lines and then "… and N more".
func setSummary(items []GrantItem) string {
	var parts []string
	for i, it := range items {
		if i == maxSetLines {
			parts = append(parts, fmt.Sprintf("… and %d more", len(items)-maxSetLines))
			break
		}
		line := it.Playbook + " (" + shortDigest8(it.Digest) + ")"
		if it.Title != "" {
			line += " " + it.Title
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, "; ")
}

func grantGives(role, kind, value string, items []GrantItem) string {
	text := fmt.Sprintf("Role %s may start runs of these playbooks on its own, inside each playbook's own autorun: bounds. A person's step still waits for the person; the right ends by itself when its term ends, and a run then stands; an edit of a playbook takes it out of the set.", role)
	text += fmt.Sprintf(" Playbooks in the set (%d) of %s:%s: %s.", len(items), kind, value, setSummary(items))
	return text
}

// grantConfirmSpec is the confirmation card of a grant (ai-most's confirm_spec): the term is short enough for one option.
func grantConfirmSpec(role, kind, value, term string, termSecs int64, setDigest string, items []GrantItem) (map[string]any, string) {
	do := grantDo(role, kind, value, term)
	why := fmt.Sprintf("Role %s may start runs of these playbooks on its own, inside each playbook's own autorun: bounds. Term %s. Set of %d: %s.", role, term, len(items), setSummary(items))
	steps := []string{
		"Read the playbooks of the set first: press ✅ if role " + role + " may run them on its own for " + term + "; press ❌ if not.",
		"The plugin checks your press on the server and keeps the right for the term; a withdraw card follows in the same thread.",
		"The right ends by itself when its term ends, and a run then stands; an edit of a playbook takes it out of the set.",
	}
	keeps := "a run still waits for the go of an approver unless its playbook says go: none (then the right is the mandate); a person's step still waits for the person"
	rollback := "press the withdraw card in the same thread; the right also ends by itself when its term ends"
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
func grantAskSpec(role, kind, value, term string, setDigest string, items []GrantItem, to []string, opts []TermOption) map[string]any {
	ctx := grantLine(role, kind, value, term, setDigest) + "\nGive role " + role + " the right to run playbooks " + kind + ":" + value + "? Choose how long it stands."
	labels, explain := make([]string, len(opts)), make([]string, len(opts))
	for i, o := range opts {
		labels[i], explain[i] = o.Label, o.Meaning
	}
	part := map[string]any{
		"title":   clipRunes("For how long may role "+role+" run the playbooks of "+kind+":"+value+" on its own?", 300),
		"text":    grantGives(role, kind, value, items),
		"options": labels,
		"explain": explain,
		"rec":     len(opts),
	}
	return map[string]any{"context": ctx, "parts": []any{part}, "to": to, "mention": to}
}

// grantAskMatches checks the ask card the press came on: its context names this selector, term and snapshot, and its single
// part's options equal the ladder recomputed from the card's term (so a bot cannot smuggle in another term).
func grantAskMatches(spec map[string]any, role, kind, value, term string, termSecs int64, setDigest string) bool {
	if spec == nil || !strings.Contains(strProp(spec, "context"), grantLine(role, kind, value, term, setDigest)) {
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
	opts := StandingTermOptions(termSecs, term)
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

// grantAddressees is everyone who may press a grant's card: the Confirmers of the server, sorted.
func (p *Plugin) grantAddressees() ([]string, *refusal) {
	ids, set, why := p.confirmerIDs()
	if why != nil {
		return nil, why
	}
	if !set || len(ids) == 0 {
		return nil, refuse(http.StatusConflict, "nobody can press the card of a grant: the plugin setting Confirmers names nobody")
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

func (p *Plugin) teamOf(channel string) string {
	if ch, appErr := p.API.GetChannel(channel); appErr == nil && ch != nil {
		return ch.TeamId
	}
	return ""
}

// orderGrantConsentCard orders the consent card of a grant in the thread: an ask card with the term ladder when it has at least
// two options, else a confirmation card naming the term.
func (p *Plugin) orderGrantConsentCard(role, kind, value, term string, termSecs int64, setDigest string, items []GrantItem, thread, channel string) (string, *refusal) {
	to, bad := p.grantAddressees()
	if bad != nil {
		return "", bad
	}
	order := CardOrder{Channel: channel, Root: thread, TeamID: p.teamOf(channel), ID: newConfirmID(), To: to, Mention: to, Agreement: true}
	if opts := StandingTermOptions(termSecs, term); len(opts) >= 2 {
		order.Kind, order.Q = "ask", newAskQ()
		order.Spec = grantAskSpec(role, kind, value, term, setDigest, items, to, opts)
	}
	if order.Spec == nil {
		spec, why := grantConfirmSpec(role, kind, value, term, termSecs, setDigest, items)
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

// grantWithdrawSpec is the ask card that withdraws a grant (D65): two words on its buttons, keep the grant (recommended) or
// withdraw it now, with what the role has right now in its text.
func grantWithdrawSpec(g Grant, to []string) map[string]any {
	ctx := withdrawGrantLine(g.Role, g.Kind, g.Value, g.ID) + "\nWithdraw the grant of role " + g.Role + " for " + g.Kind + ":" + g.Value + "?"
	text := fmt.Sprintf("Role %s was given the right by @%s at %s", g.Role, g.GivenBy, time.Unix(g.GivenAt, 0).UTC().Format("2006-01-02 15:04 UTC"))
	if g.TermSecs > 0 {
		until := g.Until
		if until == 0 {
			until = g.GivenAt + g.TermSecs
		}
		term := g.Term
		if term == "" {
			term = TermText(g.TermSecs)
		}
		text += fmt.Sprintf(" (term %s, until %s)", term, time.Unix(until, 0).UTC().Format("2006-01-02 15:04 UTC"))
	}
	text += fmt.Sprintf(". Playbooks in the set (%d) of %s:%s: %s.", len(g.Items), g.Kind, g.Value, setSummary(g.Items))
	text += " If it is withdrawn, the role loses the right at once; runs under it stand at the next mark and no new run starts until a person gives it again. If it is kept, the role keeps the right until the term ends."
	part := map[string]any{
		"title":   clipRunes("Withdraw the grant of role "+g.Role+" for "+g.Kind+":"+g.Value+"?", 300),
		"text":    text,
		"options": []string{"keep the grant", "withdraw the grant now"},
		"explain": []string{"the role keeps the right until the term ends", "the role loses the right at once; runs under it stand at the next mark"},
		"rec":     1,
	}
	return map[string]any{"context": ctx, "parts": []any{part}, "to": to, "mention": to}
}

func grantWithdrawMatches(spec map[string]any, role, kind, value string, grantID int64) bool {
	if spec == nil || !strings.Contains(strProp(spec, "context"), withdrawGrantLine(role, kind, value, grantID)) {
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
	if len(labels) != 2 || labels[0] != "keep the grant" || labels[1] != "withdraw the grant now" {
		return false
	}
	es := anyStrings(part["explain"])
	if len(es) != 2 || es[0] != "the role keeps the right until the term ends" ||
		es[1] != "the role loses the right at once; runs under it stand at the next mark" {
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
	order.Spec = grantWithdrawSpec(g, to)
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
		gs, err := p.store.Grants(role)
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
		g, err := p.store.GrantByID(req.Grant)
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
		ttl := maxCardTTL
		if g.TermSecs > 0 && int(g.TermSecs) < ttl {
			ttl = int(g.TermSecs)
		}
		card, bad := p.orderGrantWithdrawCard(g, root, channel, ttl)
		if bad != nil {
			fail(w, bad.code, bad.msg)
			return
		}
		if err := p.store.AddGrantCard(GrantCard{Card: card, GrantID: g.ID, Role: g.Role, Kind: g.Kind, Value: g.Value, State: "off", TermSecs: g.TermSecs, Term: g.Term, Thread: root, Channel: channel, At: now}); err != nil {
			_ = p.orderer().Close(card)
			storeErr(w, err)
			return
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

// grantPresser checks the presser of a grant's answer: a person who is a confirmer of this server.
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

// grantCardPress reads a press on a grant's card: the consent card (confirm or ask with the term ladder), or the withdraw
// card (an ask card with keep / withdraw now, or an old confirmation card). It says whether the card is such a card.
func (p *Plugin) grantCardPress(card, record string) bool {
	row, err := p.store.GrantCardByKey(card)
	if err != nil {
		return false
	}
	edge := p.edgeID()
	if edge == "" {
		return true
	}
	prefix := p.settings().PropsPrefix
	press, _, _, bad := p.pressRecord(record, edge, prefix)
	if bad != nil || strProp(press, "post") != card {
		return true
	}
	post, appErr := p.API.GetPost(card)
	if appErr != nil || post == nil || post.UserId != edge || post.DeleteAt != 0 {
		return true
	}
	meta := mapProp(post, prefix+"_card")
	if meta == nil || strProp(meta, "requester") == "" {
		return true
	}
	bot, err := p.botUserID()
	if err != nil || bot == "" || strProp(meta, "requester") != bot {
		return true
	}
	if strProp(press, "author") != edge || strProp(press, "requester") != bot {
		return true
	}
	now := p.now().Unix()
	var login string
	var chosen int64
	var keep bool
	var items []GrantItem
	if row.State == "on" {
		cur, err := p.grantSnapshot(row.Kind, row.Value)
		if err != nil {
			p.logf("grant card: the set was not read: %v", err)
			return true
		}
		if grantSetDigest(cur) != row.SetDigest {
			_ = p.orderer().Close(card)
			_ = p.store.DeleteGrantCard(card)
			p.sayInThread(row.Channel, row.Thread, "The set of playbooks changed — order the card again.")
			return true
		}
		items = cur
		ask := len(StandingTermOptions(row.TermSecs, row.Term)) >= 2
		if ask {
			if strProp(press, "kind") != "answer" || strProp(press, "part") != "1" {
				return true
			}
			if strProp(meta, "kind") != "ask" {
				return true
			}
			q := strProp(meta, "q")
			question, _ := post.GetProp(prefix + "_question").(string)
			if q == "" || q != question {
				return true
			}
			if spec := mapProp(post, prefix+"_ask"); !grantAskMatches(spec, row.Role, row.Kind, row.Value, row.Term, row.TermSecs, row.SetDigest) {
				return true
			}
			opts := StandingTermOptions(row.TermSecs, row.Term)
			n := numProp(press, "option")
			if n < 1 || n > int64(len(opts)) {
				return true
			}
			chosen = opts[n-1].Secs
			who, why := p.grantPresser(strProp(press, "user_id"))
			if why != nil {
				return true
			}
			login = who
		} else {
			if strProp(meta, "kind") != "confirm" || strProp(press, "kind") != "confirm" || strProp(press, "answer") != "yes" {
				return true
			}
			if strProp(press, "id") != strProp(meta, "id") {
				return true
			}
			pid, who, _, why := p.checkEdgeRecord(edgeCheck{record: record, line: grantLine(row.Role, row.Kind, row.Value, row.Term, row.SetDigest), answer: "yes",
				titled:      func(rest string) bool { return grantTitled(rest, row.Role, row.Kind, row.Value, row.Term) },
				titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+grantDo(row.Role, row.Kind, row.Value, row.Term)+"**"),
				requesterOK: func(id string) bool { return id == bot },
				eligible:    func(id, l string) bool { return p.confirmed(id, l) == nil }})
			if why != nil {
				return true
			}
			if why = p.confirmed(pid, who); why != nil {
				return true
			}
			login = who
			chosen = row.TermSecs
		}
	} else if strProp(meta, "kind") == "ask" {
		if strProp(press, "kind") != "answer" || strProp(press, "part") != "1" {
			return true
		}
		q := strProp(meta, "q")
		question, _ := post.GetProp(prefix + "_question").(string)
		if q == "" || q != question {
			return true
		}
		if spec := mapProp(post, prefix+"_ask"); !grantWithdrawMatches(spec, row.Role, row.Kind, row.Value, row.GrantID) {
			return true
		}
		n := numProp(press, "option")
		if n != 1 && n != 2 {
			return true
		}
		keep = n == 1
		who, why := p.grantPresser(strProp(press, "user_id"))
		if why != nil {
			return true
		}
		login = who
	} else {
		if strProp(meta, "kind") != "confirm" || strProp(press, "kind") != "confirm" || strProp(press, "answer") != "yes" {
			return true
		}
		if strProp(press, "id") != strProp(meta, "id") {
			return true
		}
		pid, who, _, why := p.checkEdgeRecord(edgeCheck{record: record, line: withdrawGrantLine(row.Role, row.Kind, row.Value, row.GrantID), answer: "yes",
			titled:      func(rest string) bool { return grantWithdrawTitled(rest, row.Role, row.Kind, row.Value, row.GrantID) },
			titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+withdrawGrantDo(row.Role, row.Kind, row.Value, row.GrantID)+"**"),
			requesterOK: func(id string) bool { return id == bot },
			eligible:    func(id, l string) bool { return p.confirmed(id, l) == nil }})
		if why != nil {
			return true
		}
		if why = p.confirmed(pid, who); why != nil {
			return true
		}
		login = who
	}
	if _, seen := p.pressSaid.LoadOrStore(record, true); seen {
		return true
	}
	if row.State == "on" {
		p.grantCardOn(row, items, login, record, card, chosen, now)
	} else if keep {
		_ = p.store.DeleteGrantCard(card)
		p.sayInThread(row.Channel, row.Thread, fmt.Sprintf("The right of role %s to run playbooks %s:%s (#%d) is kept by @%s.", row.Role, row.Kind, row.Value, row.GrantID, login))
	} else {
		p.grantCardOff(row, login, now)
	}
	return true
}

// grantCardOn carries out a yes on a consent card: stores the grant with its snapshot, orders the withdraw card in the same
// thread and says in the thread that the grant is given.
func (p *Plugin) grantCardOn(row GrantCard, items []GrantItem, login, record, card string, chosen, now int64) {
	p.closeGrantCards(row.Role, row.Kind, row.Value)
	g := &Grant{Role: row.Role, Kind: row.Kind, Value: row.Value, GivenBy: login, GivenAt: now, Record: record, Card: card, TermSecs: chosen, Items: items}
	switch err := p.store.AddGrant(g); {
	case errors.Is(err, ErrGrantGiven):
		p.sayInThread(row.Channel, row.Thread, "Nothing was changed: the role "+row.Role+" has a grant for "+row.Kind+":"+row.Value+" already.")
		return
	case errors.Is(err, ErrRecordUsed):
		p.sayInThread(row.Channel, row.Thread, "Nothing was changed: that press gave an act already.")
		return
	case err != nil:
		p.logf("grant: not stored: %v", err)
		p.sayInThread(row.Channel, row.Thread, "The grant could not be stored.")
		return
	}
	ttl := maxCardTTL
	if g.TermSecs > 0 && int(g.TermSecs) < ttl {
		ttl = int(g.TermSecs)
	}
	wcard, bad := p.orderGrantWithdrawCard(*g, row.Thread, row.Channel, ttl)
	if bad != nil {
		p.logf("grant #%d: the withdraw card was not drawn: %s", g.ID, bad.msg)
		p.sayInThread(row.Channel, row.Thread, "The card that withdraws the grant could not be drawn: "+bad.msg)
	} else {
		if err := p.store.SetGrantWithdrawCard(g.ID, wcard); err != nil {
			p.logf("grant #%d: the withdraw card was not kept: %v", g.ID, err)
		}
		if err := p.store.AddGrantCard(GrantCard{Card: wcard, GrantID: g.ID, Role: g.Role, Kind: g.Kind, Value: g.Value, State: "off", TermSecs: g.TermSecs, Term: g.Term, Thread: row.Thread, Channel: row.Channel, At: now}); err != nil {
			p.logf("grant #%d: the withdraw card row was not kept: %v", g.ID, err)
		}
	}
	msg := fmt.Sprintf("The right of role %s to run playbooks %s:%s (#%d) is given by @%s", g.Role, row.Kind, row.Value, g.ID, login)
	if g.TermSecs > 0 {
		msg += fmt.Sprintf(" (term %s, until %s)", g.Term, time.Unix(g.Until, 0).UTC().Format("2006-01-02 15:04 UTC"))
	}
	msg += "."
	p.sayInThread(row.Channel, row.Thread, withLink(msg, p.grantLink(g.ID)))
}

// grantCardOff carries out a yes on a withdraw card: withdraws the grant, closes the selector's cards and says in the thread
// that it was withdrawn.
func (p *Plugin) grantCardOff(row GrantCard, login string, now int64) {
	p.closeGrantCards(row.Role, row.Kind, row.Value)
	g, err := p.store.GrantByID(row.GrantID)
	if err != nil {
		p.sayInThread(row.Channel, row.Thread, "Nothing was changed: the grant was not found.")
		return
	}
	if grantState(g, now) != "active" {
		p.sayInThread(row.Channel, row.Thread, fmt.Sprintf("Nothing was changed: the right #%d is not active.", g.ID))
		return
	}
	n, err := p.store.WithdrawGrant(g.ID, now, "withdrawn on the card of "+login)
	if err != nil || n == 0 {
		p.logf("grant #%d: not withdrawn: %v", g.ID, err)
		p.sayInThread(row.Channel, row.Thread, fmt.Sprintf("The grant #%d could not be withdrawn.", g.ID))
		return
	}
	p.sayInThread(row.Channel, row.Thread, fmt.Sprintf("The right of role %s to run playbooks %s:%s (#%d) was withdrawn by @%s.", g.Role, g.Kind, g.Value, g.ID, login))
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
	gs, err := p.store.Grants(role)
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
	g, err := p.store.GrantByID(id)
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
	out.Runs = []RunView{}
	for _, run := range runs {
		v := rr.detail(run, evs[run.ID]).RunView
		p.withQueue(&v)
		out.Runs = append(out.Runs, v)
	}
	writeJSON(w, http.StatusOK, out)
}
