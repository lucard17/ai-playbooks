package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// The agreement card of a version read from git (design.md, Decision 27): no bot of a person asks for it, so the plugin's own bot
// orders it, in the channel of the runs' threads, to the playbook's approvers. The press is read from the edge's record as a press on a
// go card is, and gives the same agreement a press on a card a person's bot asked for gives.

func agreeDo(name string, n int) string {
	return fmt.Sprintf("agree to playbook %s, version %d", name, n)
}

func agreeTitled(rest, name string, n int) bool {
	title, _, _ := strings.Cut(rest, "\n")
	return title == "🛡 **Confirm: "+agreeDo(name, n)+"**"
}

// agreeSpec is the description of the action the card asks for (ai-most's confirm_spec): the command block is the one line the press is
// read against.
func agreeSpec(name string, n int, sha, goal, line string) map[string]any {
	why := fmt.Sprintf("Version %d of %s was read from git, commit %s. Read the playbook first: %s", n, name, short(sha), page(name))
	if goal != "" {
		why = clip(why+" — "+goal, 300)
	}
	return map[string]any{
		"do":  agreeDo(name, n),
		"why": why,
		"steps": []string{"Read the playbook on its page: every step with who does it, and every script in full.",
			"Press ✅ if this version may run, ❌ if not.",
			"The plugin checks your press on the server and records the agreement."},
		"keeps":    "A run under way stays on the version it began on, and its marks are refused until the owner decides, because this version ends the agreement of the one before; nothing starts without a go card of its own.",
		"rollback": "Merge a change that undoes this version in the repository: it becomes the next version and asks again.",
		"commands": []string{line},
	}
}

// cardSettingError is a reason no card can be ordered that lies in the settings or the plan, not in a try that may be made again.
type cardSettingError struct{ msg string }

func (e *cardSettingError) Error() string { return e.msg }

const needConfirmers = "set Confirmers to let this source's versions be agreed: the approvers of a playbook come from the repository, so the server must say who may agree"

// orderAgreement orders the agreement card of version n of a playbook the import made. A version of an earlier card that nobody pressed is
// closed. An error says why no card was ordered; the import stays.
func (p *Plugin) orderAgreement(name string, n int, sha string) error {
	vs, err := p.store.Versions(name)
	if err != nil || n < 1 || n > len(vs) {
		return errors.New("the version is not stored")
	}
	v := vs[n-1]
	owner, err := p.store.Owner(name)
	if err != nil {
		return err
	}
	if len(p.confirmerLogins()) == 0 { // whoever may merge to the repository chooses the approvers: the server's own list bounds them
		return &cardSettingError{needConfirmers}
	}
	to, bad := p.goAddressees(v, owner)
	if bad != nil {
		return &cardSettingError{bad.msg}
	}
	if len(to) == 0 {
		return &cardSettingError{"nobody can press it: the playbook has no Approvers line, or none of its approvers is among the confirmers of this server"}
	}
	ch, why := p.runChannel()
	if why != nil {
		return &cardSettingError{why.msg}
	}
	bot, err := p.botUserID()
	if err != nil {
		return err
	}
	digest, err := p.VersionDigest(v)
	if err != nil {
		return err
	}
	goal, life := "", 0
	if plan, _ := ParsePlan(v.Text); plan != nil {
		goal, life = plan.Goal, int(plan.AgreeLife()/time.Second) // the plan's own `Agree within:`; 0 — the CardTTLHours setting
	}
	head, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: ch.Id,
		Message: fmt.Sprintf("Playbook **%s**, version %d, was read from git (commit %s). Its page: %s", name, n, short(sha), page(name))})
	if appErr != nil {
		return errors.New(appErr.Error())
	}
	card, err := p.orderer().Order(CardOrder{Channel: ch.Id, Root: head.Id, TeamID: ch.TeamId, ID: newConfirmID(),
		Spec: agreeSpec(name, n, sha, goal, agreementLine(name, n, digest)), To: to, Mention: to, TTL: life, Agreement: true})
	if err != nil {
		return err
	}
	if err := p.store.SetVersionCard(name, n, card); err != nil {
		_ = p.orderer().Close(card)
		return err
	}
	if n > 1 && vs[n-2].SourceCard != "" { // the card of the version before is of no use any more
		_ = p.orderer().Close(vs[n-2].SourceCard)
	}
	return nil
}

// agreePress reads a press on the agreement card of a version from git. It says whether the post is such a card.
func (p *Plugin) agreePress(card, record string) bool {
	name, n, err := p.store.VersionOfCard(card)
	if err != nil {
		return false
	}
	edge := p.edgeID()
	if edge == "" {
		return true
	}
	if len(p.confirmerLogins()) == 0 {
		return true // no one may agree a version from git while the server names no confirmers
	}
	press, _, _, why := p.pressRecord(record, edge, p.settings().PropsPrefix)
	answer := strProp(press, "answer")
	if why != nil || strProp(press, "post") != card || (answer != "yes" && answer != "no") {
		return true
	}
	vs, err := p.store.Versions(name)
	if err != nil || len(vs) != n {
		return true // a newer version has its own card
	}
	v := vs[n-1]
	owner, err := p.store.Owner(name)
	if err != nil {
		return true
	}
	bot, err := p.botUserID()
	if err != nil {
		return true
	}
	digest, err := p.VersionDigest(v)
	if err != nil {
		return true
	}
	approvers := p.approvers(v, owner)
	pid, login, _, bad := p.checkEdgeRecord(edgeCheck{record: record, answer: answer, owner: owner, denied: "the agreement",
		line:        agreementLine(name, n, digest),
		titled:      func(rest string) bool { return agreeTitled(rest, name, n) },
		titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+agreeDo(name, n)+"**"),
		requesterOK: func(id string) bool { return id == bot },
		eligible:    func(id, l string) bool { return approvers[strings.ToLower(l)] && p.mayGive(approvers, id, l) == nil }})
	if bad == nil {
		bad = p.mayGive(approvers, pid, login)
	}
	if bad != nil {
		if _, seen := p.pressSaid.LoadOrStore(record, true); !seen {
			p.sayOn(card, "That press was not taken: "+bad.msg)
		}
		return true
	}
	if answer == "no" { // the first valid press decides a card, as on a go card: a version that an approver declined asks again with its next commit
		if _, seen := p.pressSaid.LoadOrStore(record, true); !seen {
			p.sayOn(card, fmt.Sprintf("Version %d of %s was declined by @%s. A later commit asks again.", n, name, login))
		}
		return true
	}
	entries := make([]FileRef, len(v.Files))
	copy(entries, v.Files)
	err = p.store.AddAgreement(Agreement{Playbook: name, Version: n, Digest: digest, Entries: entries, TextSHA: v.TextSHA, AgreedBy: pid, AgreedByName: login,
		AgreedAt: p.now().Unix(), Via: via, Record: record, Card: card, Requester: bot})
	switch {
	case err == nil:
		p.sayOn(card, fmt.Sprintf("Version %d of %s is agreed by @%s.", n, name, login))
		p.resumeWaiting(name) // a run that waited for this agreement asks for its go now
	case errors.Is(err, ErrStale), errors.Is(err, ErrRecordUsed), errors.Is(err, ErrAlreadyAgreed):
		// read before, or no longer the latest: nothing to add
	default:
		p.logf("%s version %d: the agreement could not be stored: %v", name, n, err)
	}
	return true
}

// sayOn answers in the thread of a card as the plugin's bot.
func (p *Plugin) sayOn(card, msg string) {
	post, appErr := p.API.GetPost(card)
	if appErr != nil || post == nil {
		return
	}
	root := post.RootId
	if root == "" {
		root = post.Id
	}
	if bot, err := p.botUserID(); err == nil {
		_, _ = p.API.CreatePost(&model.Post{UserId: bot, ChannelId: post.ChannelId, RootId: root, Message: msg})
	}
}
