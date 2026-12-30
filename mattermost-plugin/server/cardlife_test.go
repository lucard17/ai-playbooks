package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// The life of a confirm card is one number: the edge reads it from the card request's life_s (D97), not from the description's ttl.
// The plugin sends life_s equal to the clamped spec ttl on every confirm request, none on an ask request, and refuses a stand press
// read after the life it ordered the card with.

// requestBody posts one order through the real orderer (ttlOrderer over edgeOrderer) with the fake slash command answering a card,
// and returns the card request body the edge receives.
func requestBody(t *testing.T, e *trigEnv, o CardOrder) map[string]any {
	t.Helper()
	e.p.cards = nil
	e.srv.slash = func(*model.CommandArgs) (*model.CommandResponse, error) {
		return &model.CommandResponse{Text: "card c1"}, nil
	}
	before := len(e.srv.sent)
	if _, err := e.p.orderer().Order(o); err != nil {
		t.Fatalf("order: %v", err)
	}
	if len(e.srv.sent) != before+1 {
		t.Fatalf("one card request post per order: got %d", len(e.srv.sent)-before)
	}
	return mapProp(e.srv.sent[before], "aimost_card_request")
}

func TestCardLifeTheConfirmRequestBodyCarriesLifeSEqualToTheTTL(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings map[string]any
		o        CardOrder
		want     int
	}{
		{"a stand card (its step's within)", nil, CardOrder{TTL: 3600, Spec: map[string]any{"do": "x"}}, 3600},
		{"a go card (GoWithin)", map[string]any{"GoWithin": "45m"}, CardOrder{TTL: 45 * 60, Spec: map[string]any{"do": "x"}}, 45 * 60},
		{"an agreement or grant card (CardTTLHours)", map[string]any{"CardTTLHours": "3"}, CardOrder{Agreement: true, Spec: map[string]any{"do": "x"}}, 3 * 3600},
		{"clamped at a week", nil, CardOrder{TTL: 8 * 86400, Spec: map[string]any{"do": "x"}}, maxCardTTL},
		{"down to a second", nil, CardOrder{TTL: 1, Spec: map[string]any{"do": "x"}}, 1},
	} {
		e := newTrigEnv(t)
		for k, v := range tc.settings {
			e.srv.settings[k] = v
		}
		o := tc.o
		o.Channel, o.ID, o.To, o.Mention = "c", "0123abcd", []string{"alice"}, []string{"alice"}
		body := requestBody(t, e, o)
		spec, _ := body["spec"].(map[string]any)
		if body["kind"] != "confirm" || spec["ttl"] != tc.want {
			t.Fatalf("%s: kind %v spec ttl %v, want %d", tc.name, body["kind"], spec["ttl"], tc.want)
		}
		if got, ok := body["life_s"].(int); !ok || got != tc.want || got != spec["ttl"] {
			t.Fatalf("%s: life_s %v (%T), want %d equal to spec ttl", tc.name, body["life_s"], body["life_s"], tc.want)
		}
	}
}

func TestCardLifeAnAskRequestCarriesNoLifeS(t *testing.T) {
	e := newTrigEnv(t)
	body := requestBody(t, e, CardOrder{Channel: "c", Kind: "ask", Q: "ask-abc", ID: "0123abcd", To: []string{"alice"}, Mention: []string{"alice"},
		TTL: 3600, Spec: map[string]any{"parts": []any{map[string]any{"title": "q", "text": "t"}}}})
	if body["kind"] != "ask" {
		t.Fatalf("kind: %v", body["kind"])
	}
	if v, has := body["life_s"]; has {
		t.Fatalf("an ask request carries no life_s: %v", v)
	}
}

func TestCardLifeTheEdgeOrdererClampsLifeSDefensively(t *testing.T) {
	for _, tc := range []struct {
		ttl  any
		want int
	}{
		{0, 1}, {-5, 1}, {3600, 3600}, {int64(1200), 1200}, {float64(7200), 7200}, {maxCardTTL + 1, maxCardTTL},
	} {
		e := newTrigEnv(t)
		e.p.cards = nil
		e.srv.slash = func(*model.CommandArgs) (*model.CommandResponse, error) {
			return &model.CommandResponse{Text: "card c1"}, nil
		}
		before := len(e.srv.sent)
		if _, err := (edgeOrderer{e.p}).Order(CardOrder{Channel: "c", ID: "0123abcd", To: []string{"alice"}, Mention: []string{"alice"},
			Spec: map[string]any{"do": "x", "ttl": tc.ttl}}); err != nil {
			t.Fatal(err)
		}
		body := mapProp(e.srv.sent[before], "aimost_card_request")
		if got, ok := body["life_s"].(int); !ok || got != tc.want {
			t.Fatalf("spec ttl %v (%T): life_s %v (%T), want %d", tc.ttl, tc.ttl, body["life_s"], body["life_s"], tc.want)
		}
	}
}

// rollResult is a single-step playbook whose step 1500-result has a window of 03:00..05:00 UTC and a within of an hour.
const rollResult = `# Playbook: check the result
Goal: the result is checked
Approvers: alice, carol
%s
## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

` + "```playbook" + `
step 1500-result
  who:     alice-builder
  say:     Check the result
%s  do       check the result
  ensure   ` + "`check`" + ` exits 0
  else     stop
` + "```" + `
`

// stoodAtResult returns the env with a run that stands at step 1500-result at 08:10 UTC; its stand card was ordered then.
func stoodAtResult(t *testing.T) (*clkEnv, string) {
	t.Helper()
	c := newClkEnv(t)
	c.shareTwoOf(fmt.Sprintf(rollResult, "", window3to5+"  within: 1h\n"))
	c.at("2026-12-20T08:00:00Z")
	id := c.asked()
	c.at("2026-12-20T08:10:00Z")
	c.pressGo(id, "carol", "yes")
	r := c.run(id)
	if r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("the run stands at 1500-result with its card: %+v", r)
	}
	o := c.cards.orders[r.StandCard]
	if o.Spec["ttl"] != 3600 {
		t.Fatalf("the stand card lives the step's within, one hour: %v", o.Spec["ttl"])
	}
	if life := cardLifeS(o.Spec); life != 3600 {
		t.Fatalf("the card request's life_s for it: %d, want 3600", life)
	}
	if st := lastStood(c, id); st.Step != "1500-result" || st.Value != CauseWindow {
		t.Fatalf("the reason the run stood: %+v", st)
	}
	return c, id
}

func TestCardLifeThe1500ResultStandCardAcceptsAPressAt16Minutes(t *testing.T) {
	c, id := stoodAtResult(t)
	c.advance(16 * time.Minute)
	c.pressStand(id, "alice", "yes")
	r := c.run(id)
	if r.Phase != PhaseRunning || r.StandCard != "" || r.StoodAt != 0 {
		t.Fatalf("a press within the hour is carried out: %+v", r)
	}
	got := strings.Join(c.evs(id), ",")
	if !strings.Contains(got, "stand-pressed") || !strings.Contains(got, "window-override") {
		t.Fatalf("the decision is in the run: %s", got)
	}
	if c.threadPosts(id, "goes on by the decision of @alice") != 1 {
		t.Fatalf("the thread tells the decision: %q", c.lastPost(id))
	}
}

func TestCardLifeThe1500ResultStandCardRefusesALatePressAt3600s(t *testing.T) {
	c, id := stoodAtResult(t)
	card := c.run(id).StandCard
	stoodAt := c.run(id).StoodAt
	before, _ := c.p.store.RunEvents(id)
	beforeEvs := strings.Join(c.evs(id), ",")
	posts := len(c.srv.sent)
	c.advance(3600 * time.Second)
	c.pressStand(id, "alice", "yes")
	r := c.run(id)
	if r.Phase != PhaseStood || r.StandCard != card || r.StoodAt != stoodAt {
		t.Fatalf("a press at the end of the life changes nothing: %+v", r)
	}
	after, _ := c.p.store.RunEvents(id)
	if len(after) != len(before) || strings.Join(c.evs(id), ",") != beforeEvs {
		t.Fatalf("the late press adds no event: %s", c.evs(id))
	}
	if contains(c.cards.closed, card) {
		t.Fatalf("the card is left as it was: %v", c.cards.closed)
	}
	if len(c.srv.sent) != posts+1 {
		t.Fatalf("the refusal is one separate post, not an edit of the card: %d new posts", len(c.srv.sent)-posts)
	}
	last := c.srv.sent[len(c.srv.sent)-1]
	if last.RootId != r.Thread || !strings.Contains(last.Message, "not taken") || !strings.Contains(last.Message, "expired") ||
		!strings.Contains(last.Message, "1h") {
		t.Fatalf("the refusal appears separately in the thread: %q", last.Message)
	}
}
