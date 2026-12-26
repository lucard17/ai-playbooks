package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Stale runs and the card that cancels a batch of them (design.md, Decision 75). A run that is not over and has had no line for the StaleAfter
// setting is stale: that is a view of the lists and nothing more, no run ends by itself. A person may ask, from the Stale tab, for ONE card that
// cancels the runs shown; the press on it is the act, checked like the press on the card of a single cancel.

const (
	defaultStaleAfter = 7 * 24 * 3600
	minStaleAfter     = 3600
	maxStaleAfter     = 90 * 24 * 3600
	maxCancelBatch    = 50   // runs on one card
	maxBatchTarget    = 2000 // bytes of the run ids of one order: the order is found by them, and an index row stays small
	batchSteps        = 5    // lines of the card that name the runs (ai-most allows seven steps; two say what happens)
	batchStepWidth    = 190  // characters of such a line (ai-most allows 200)
)

var staleAfterRe = regexp.MustCompile(`^([0-9]+)([hd])$`)

// parseStaleAfter reads the StaleAfter setting in seconds: whole hours or days (`12h`, `7d`), from 1h to 90d. ok is false for anything else, and for the
// empty setting (which is the default without a word).
func parseStaleAfter(s string) (secs int64, ok bool) {
	m := staleAfterRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil || len(m[1]) > 6 {
		return 0, false
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	unit := int64(3600)
	if m[2] == "d" {
		unit = 86400
	}
	if secs = n * unit; secs < minStaleAfter || secs > maxStaleAfter {
		return 0, false
	}
	return secs, true
}

// staleAfter is how many seconds without a line make a run that is not over stale: the StaleAfter setting, else seven days; a value that is not one of
// the allowed gives seven days and one line in the log for each distinct bad value.
func (p *Plugin) staleAfter() int64 {
	raw := strings.TrimSpace(p.settings().StaleAfter)
	if raw == "" {
		return defaultStaleAfter
	}
	if secs, ok := parseStaleAfter(raw); ok {
		return secs
	}
	if _, seen := p.staleSaid.LoadOrStore(raw, true); !seen {
		p.logf("ai-playbooks: the setting StaleAfter %q is not a whole number of hours or days from 1h to 90d (for example 12h or 7d): 7d is used", clip(raw, 40))
	}
	return defaultStaleAfter
}

// batchDigest is the part of the command line of a batch card that binds the press to exactly these runs and this reason: the sha256 of the sorted ids
// and the reason, 12 hex digits. The body of the press cannot name other runs or another reason than the card did.
func batchDigest(ids []string, why string) string {
	sum := sha256.Sum256([]byte(strings.Join(ids, ",") + "\n" + why))
	return hex.EncodeToString(sum[:])[:12]
}

// cancelBatchLine is the one line the card of a batch carries and the press is read against.
func cancelBatchLine(ids []string, why string) string {
	return "cancel runs " + strings.Join(ids, ",") + " batch " + batchDigest(ids, why)
}

func cancelBatchDoLang(lang string, ids []string, why string) string {
	return trIn(lang, "order.cancel_batch_do", len(ids), batchDigest(ids, why))
}

func cancelBatchTitled(rest string, ids []string, why string) bool {
	return confirmTitled(rest, cancelBatchDoLang("en", ids, why), cancelBatchDoLang("ru", ids, why))
}

// batchIDs reads the run ids of a batch: 1 to maxCancelBatch ids, each a run id, none twice; sorted. A text says what is wrong.
func batchIDs(in []string) ([]string, string) {
	if len(in) < 1 || len(in) > maxCancelBatch {
		return nil, fmt.Sprintf("a batch is 1 to %d runs", maxCancelBatch)
	}
	ids := append([]string(nil), in...)
	sort.Strings(ids)
	for i, id := range ids {
		if !validRunID(id) {
			return nil, "bad run id"
		}
		if i > 0 && ids[i-1] == id {
			return nil, "a run is named twice: " + id
		}
	}
	if len(strings.Join(ids, ",")) > maxBatchTarget {
		return nil, "the run ids of a batch are too long: ask for fewer runs"
	}
	return ids, ""
}

type cancelBatchAsk struct {
	Runs   []string `json:"runs"`
	Why    string   `json:"why"`
	Thread string   `json:"thread"`
}

// runCancelBatchAsk orders the one card that cancels a batch of runs, for a person who may order the card of each of them. The plugin's own bot draws it in
// the thread the page names; it is addressed to the people who may confirm a cancel of every run of the batch. The cancelling happens on the press.
func (p *Plugin) runCancelBatchAsk(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var req cancelBatchAsk
	if !strictBody(w, r, &req) {
		fail(w, http.StatusBadRequest, "asking for the card that cancels a batch of runs names only the runs, the reason (one line) and the thread")
		return
	}
	ids, bad := batchIDs(req.Runs)
	if bad != "" {
		fail(w, http.StatusBadRequest, bad)
		return
	}
	why, ok := cleanWhy(req.Why)
	if !ok {
		fail(w, http.StatusBadRequest, fmt.Sprintf("the reason is a line of 1 to %d characters", maxCancelWhy))
		return
	}
	thread := strings.TrimSpace(req.Thread)
	if thread == "" {
		fail(w, http.StatusBadRequest, "a batch card needs a thread: pass the id of the post the thread starts at")
		return
	}
	if !postIDRe.MatchString(thread) {
		fail(w, http.StatusBadRequest, "the thread is not a post id: pass the id of the post the thread starts at or the link to it")
		return
	}
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil || u.IsBot || p.botOwner(uid) != "" {
		fail(w, http.StatusForbidden, "a card to cancel runs is asked for by a person")
		return
	}
	login := u.Username
	if bad := p.confirmed(uid, login); bad != nil {
		bad.write(w)
		return
	}
	runs := make([]Run, 0, len(ids))
	people := p.newCancelPeople()
	var to map[string]bool
	for _, id := range ids {
		run, err := p.store.Run(id)
		if err != nil {
			storeErr(w, err)
			return
		}
		if run.Authority != AuthorityPlugin {
			fail(w, http.StatusConflict, "run "+id+" is kept by the tool on the machine that made it: stop it there (aipb playbook stop); the plugin only mirrors it")
			return
		}
		if runOver(run.Phase) {
			fail(w, http.StatusConflict, "run "+id+" is over already ("+run.Phase+"): nothing is left to cancel")
			return
		}
		if run.Channel == "" || run.Thread == "" {
			fail(w, http.StatusConflict, "run "+id+" has no thread to draw the card in")
			return
		}
		if !people.may(login, run) {
			fail(w, http.StatusForbidden, login+" may not ask for a card that cancels run "+id+" ("+run.Playbook+"): a card from this account would be refused when pressed")
			return
		}
		owner, err := p.store.Owner(run.Playbook)
		if err != nil {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		v, err := p.store.Version(run.Playbook, run.Version)
		if err != nil {
			storeErr(w, err)
			return
		}
		list, ref := p.cancelAddressees(v, owner, run, login)
		if ref != nil {
			fail(w, ref.code, ref.msg)
			return
		}
		have := map[string]bool{}
		for _, l := range list {
			if to == nil || to[strings.ToLower(l)] { // the people who may confirm a cancel of every run so far
				have[strings.ToLower(l)] = true
			}
		}
		to = have
		runs = append(runs, run)
	}
	if len(to) == 0 {
		fail(w, http.StatusConflict, "no one may confirm a cancel of every one of these runs: ask for them in smaller batches")
		return
	}
	logins := make([]string, 0, len(to))
	for l := range to {
		logins = append(logins, l)
	}
	sortStrings(logins)
	for i, l := range logins { // the asker in her own spelling
		if strings.EqualFold(l, login) {
			logins[i] = login
		}
	}
	root, channel, _, bad2 := p.runThread(thread)
	if bad2 != nil {
		fail(w, bad2.code, bad2.msg)
		return
	}
	if m, appErr := p.API.GetChannelMember(channel, uid); appErr != nil || m == nil {
		fail(w, http.StatusForbidden, login+" is not a member of the channel of that thread: ask from a thread you can read")
		return
	}
	now := p.now().Unix()
	target := strings.Join(ids, ",")
	if o, err := p.store.OpenOrder(OrderCancelBatch, target, now); err == nil {
		w.Header().Set("Retry-After", fmt.Sprint(o.ExpiresAt-now))
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a card to cancel these runs was asked for already: press it, or wait for it to lapse", "card": o.Card, "link": p.permalink(o.Card)})
		return
	}
	life := p.cardTTL()
	card, err := p.orderer().Order(CardOrder{Channel: channel, Root: root, TeamID: p.teamOf(channel), ID: newConfirmID(),
		Spec: cancelBatchSpecLang(p.lang(), runs, login, why, now), To: logins, Mention: logins, TTL: life})
	if err != nil {
		fail(w, http.StatusBadGateway, "the card could not be drawn: "+err.Error())
		return
	}
	p.keepOrder(w, Order{Card: card, Kind: OrderCancelBatch, Target: target, Why: why, By: login, At: now, ExpiresAt: now + int64(life)})
}

// cancelAddressees are the logins a cancel card of one run is addressed to, as the card of a single cancel has them: the approvers the server's
// Confirmers allow, the person the name belongs to, the one who asked for the run by a button (each of them a Confirmer when the server names any), and
// the asker, who has been checked to be allowed to press it. A batch card goes to the people who are in all such lists.
func (p *Plugin) cancelAddressees(v Version, owner string, run Run, asker string) ([]string, *refusal) {
	list, bad := p.goAddressees(v, owner)
	if bad != nil {
		return nil, bad
	}
	ids, set, why := p.confirmerIDs()
	if why != nil {
		return nil, why
	}
	allowed := func(login string) bool {
		if !set {
			return true
		}
		u, appErr := p.API.GetUserByUsername(login)
		return appErr == nil && u != nil && ids[u.Id]
	}
	for _, l := range []string{p.ownerLogin(owner), map[bool]string{true: run.RequestedBy}[run.Trigger == "button"]} {
		if l != "" && allowed(l) {
			list = append(list, l)
		}
	}
	return append(list, asker), nil
}

// ageWord is how long ago a run's last line was, in the one unit that reads best: days, else hours.
func ageWord(secs int64) string {
	if secs >= 86400 {
		return fmt.Sprintf("%dd", secs/86400)
	}
	return fmt.Sprintf("%dh", max(secs, 0)/3600)
}

// cancelBatchSpecLang is the description of the batch card (ai-most's confirm_spec): what is asked, in a line each the runs it names with their playbook and
// the age of their last line (as many as the card has room for; all ids are in the command line).
func cancelBatchSpecLang(lang string, runs []Run, login, why string, now int64) map[string]any {
	ids := make([]string, len(runs))
	for i, r := range runs {
		ids[i] = r.ID
	}
	var lines []string
	cur := ""
	left := len(runs)
	for _, r := range runs {
		item := fmt.Sprintf("%s (%s, %s)", r.ID, r.Playbook, ageWord(now-max(r.LastAt, r.StartedAt)))
		switch {
		case cur == "":
			cur = item
		case len([]rune(cur))+2+len([]rune(item)) <= batchStepWidth:
			cur += "; " + item
		default:
			lines = append(lines, cur)
			cur = item
		}
		if len(lines) == batchSteps {
			break
		}
		left--
	}
	if len(lines) < batchSteps && cur != "" {
		lines = append(lines, cur)
		left = 0
	}
	if len(lines) == batchSteps && left > 0 {
		tail := trIn(lang, "order.cancel_batch_more", left)
		if len([]rune(lines[batchSteps-1]))+1+len([]rune(tail)) > batchStepWidth {
			lines[batchSteps-1] = clipRunes(lines[batchSteps-1], batchStepWidth-1-len([]rune(tail)))
		}
		lines[batchSteps-1] += " " + tail
	}
	steps := []string{trIn(lang, "order.cancel_batch_step1"), trIn(lang, "order.cancel_batch_step2")}
	for _, l := range lines {
		steps = append(steps, clipRunes(trIn(lang, "order.cancel_batch_runs", l), batchStepWidth+12))
	}
	return map[string]any{
		"do":       cancelBatchDoLang(lang, ids, why),
		"why":      clipRunes(trIn(lang, "order.cancel_batch_why", login, len(runs), why), maxConfirmWhy),
		"steps":    steps,
		"keeps":    trIn(lang, "order.cancel_batch_keeps"),
		"rollback": trIn(lang, "order.cancel_batch_rollback"),
		"commands": []string{cancelBatchLine(ids, why)},
	}
}

type cancelBatchRequest struct {
	Record string   `json:"record"`
	Why    string   `json:"why"`
	Runs   []string `json:"runs"`
}

// runCancelBatch takes the cancelling of a batch of runs from the plugin's own bot, on the proof of an edge press record of the batch card: a person who may
// cancel every run of the batch pressed a card that names exactly these runs and this reason. Each run that is not over is cancelled, as the card of a
// single cancel does; a run that ended meanwhile is skipped and named in the answer.
func (p *Plugin) runCancelBatch(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	var req cancelBatchRequest
	if err := decodeBody(w, r, &req); err != nil || req.Record == "" || len(req.Record) > 64 {
		fail(w, http.StatusBadRequest, "cancelling a batch names the runs, the reason and the id of the edge's press record")
		return
	}
	ids, bad := batchIDs(req.Runs)
	if bad != "" {
		fail(w, http.StatusBadRequest, bad)
		return
	}
	why, ok := cleanWhy(req.Why)
	if !ok {
		fail(w, http.StatusBadRequest, fmt.Sprintf("the reason is a line of 1 to %d characters", maxCancelWhy))
		return
	}
	if p.API == nil || !p.ownBot(uid) {
		fail(w, http.StatusForbidden, "cancelling a batch comes only from the plugin's own bot, on a press; the page has no button that decides")
		return
	}
	runs := make([]Run, 0, len(ids))
	for _, id := range ids {
		run, err := p.store.Run(id)
		if err != nil {
			storeErr(w, err)
			return
		}
		if run.Authority != AuthorityPlugin {
			fail(w, http.StatusConflict, "run "+id+" is kept by the tool on the machine that made it: the plugin only mirrors it")
			return
		}
		runs = append(runs, run)
	}
	people := p.newCancelPeople()
	eligible := func(_, login string) bool {
		for _, run := range runs {
			if !people.may(login, run) {
				return false
			}
		}
		return true
	}
	pid, login, _, bad2 := p.checkEdgeRecord(edgeCheck{record: req.Record, line: cancelBatchLine(ids, why), answer: "yes",
		titled:      func(rest string) bool { return cancelBatchTitled(rest, ids, why) },
		titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+cancelBatchDoLang("en", ids, why)+"**"),
		requesterOK: p.ownBot,
		eligible:    eligible, denied: "the cancelling"})
	if bad2 == nil && !eligible(pid, login) {
		bad2 = refuseMark(http.StatusForbidden, "record", "", "%s may not cancel every one of these runs: an approver of its playbook, the person it belongs to, or the person who asked for it", login)
	}
	if bad2 == nil {
		bad2 = p.confirmed(pid, login)
	}
	if bad2 != nil {
		bad2.write(w)
		return
	}
	cancelled, skipped := []string{}, []string{}
	after, now := p.staleAfter(), p.now().Unix()
	for _, run := range runs {
		if !p.stillStale(run.ID, now, after) { // a line came in since the card was ordered: the run lives again
			skipped = append(skipped, run.ID)
			continue
		}
		actors := p.cancelActors(run)
		got, err := p.cancelNow(run, login, why, req.Record, uid)
		switch {
		case errors.Is(err, errCancelOver):
			skipped = append(skipped, run.ID)
		case err != nil:
			p.logf("ai-playbooks: run %s of a batch was not cancelled: %v", run.ID, err)
			msg := "storage error"
			if len(cancelled) > 0 { // what was done before the error stays done, and the card says so
				msg += " after cancelling " + strings.Join(cancelled, ", ")
			}
			fail(w, http.StatusInternalServerError, msg)
			return
		default:
			cancelled = append(cancelled, got.ID)
			p.tell(got, got.StartedBy, p.cancelledPost(got, login, why, actors))
			p.promote(got.Lock) // the lock it held, or waited for, is free for the run behind it
		}
	}
	if len(cancelled) == 0 {
		fail(w, http.StatusConflict, "none of these runs is left to cancel: they are over already or have had a line since the card was ordered")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": cancelled, "skipped": skipped, "by": login, "why": why})
}

// batchDone is the one post that sums a pressed batch card up: who cancelled which runs, and which were skipped because they ended before the press.
func (p *Plugin) batchDone(out map[string]any, by string) string {
	list := func(k string) []string {
		var ids []string
		if xs, ok := out[k].([]any); ok {
			for _, x := range xs {
				if s, ok := x.(string); ok {
					ids = append(ids, s)
				}
			}
		}
		return ids
	}
	cancelled, skipped := list("cancelled"), list("skipped")
	msg := p.tr("order.done_cancel_batch", by, len(cancelled), strings.Join(cancelled, ", "))
	if len(skipped) > 0 {
		msg += p.tr("order.done_cancel_batch_skipped", strings.Join(skipped, ", "))
	}
	return msg
}

// stillStale says the run is not over and has still had no line for `after` seconds, read now (a run the store cannot read is not cancelled).
func (p *Plugin) stillStale(id string, now, after int64) bool {
	run, err := p.store.Run(id)
	if err != nil {
		return false
	}
	if runOver(run.Phase) {
		return true // cancelNow finds it over and says so
	}
	evs, err := p.store.RunEvents(id)
	if err != nil {
		return false
	}
	return runStale(run, p.newRunReader().detail(run, evs).State, now, after)
}
