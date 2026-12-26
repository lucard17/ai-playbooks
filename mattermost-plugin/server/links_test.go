package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

const siteForLinks = "https://chat.example.test/"

// The vectors of tests/vectors/links.json are run by the Python tests too (tests/test_plan_links.py).
func TestLinkVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/links.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs struct {
		Playbook []struct{ Base, Name, Link string }
		Run      []struct{ Base, ID, Link string }
	}
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs.Playbook) < 6 || len(vs.Run) < 6 {
		t.Fatalf("vectors: %v (%d, %d)", err, len(vs.Playbook), len(vs.Run))
	}
	for _, v := range vs.Playbook {
		if got := PlaybookLink(v.Base, v.Name); got != v.Link {
			t.Errorf("playbook %q on %q: %q, want %q", v.Name, v.Base, got, v.Link)
		}
	}
	for _, v := range vs.Run {
		if got := RunLink(v.Base, v.ID); got != v.Link {
			t.Errorf("run %q on %q: %q, want %q", v.ID, v.Base, got, v.Link)
		}
	}
}

func lastLine(msg string) string {
	i := strings.LastIndex(msg, "\n")
	return msg[i+1:]
}

// theBotsPosts are the posts the plugin's bot made to people (the card requests to the edge are not for people to read).
func theBotsPosts(c *clkEnv) []*model.Post {
	var out []*model.Post
	for _, p := range c.srv.sent {
		if p.Message != cardRequestText && p.UserId == "pbot" || p.Message != cardRequestText && strings.HasPrefix(p.ChannelId, "dm-") {
			out = append(out, p)
		}
	}
	return out
}

// linksScenario drives runs through the posts the plugin makes on its own: the request, the go card and its reminders and lapse, the
// announcement, the nudges and the stand with its card, a decline, the notices to people.
func linksScenario(t *testing.T, site string) (*clkEnv, []string) {
	c := newClkEnv(t)
	c.srv.siteURL = site
	c.shareTwo("", "  within:  1h\n", "")
	var ids []string
	lapsed := c.asked() // a go that nobody presses: reminders, then the lapse
	ids = append(ids, lapsed)
	c.tickAfter(time.Hour)
	c.tickAfter(2 * time.Hour)
	c.tickAfter(30 * time.Hour)
	if c.run(lapsed).Phase != PhaseLapsed {
		t.Fatalf("the run lapses: %s", c.run(lapsed).Phase)
	}
	stood := c.running() // announced, nudged, stood
	ids = append(ids, stood)
	c.untilStood(stood)
	if c.run(stood).Phase != PhaseStood {
		t.Fatalf("the run stands: %s", c.run(stood).Phase)
	}
	declined := c.asked()
	ids = append(ids, declined)
	c.pressGo(declined, "carol", "no")
	return c, ids
}

func TestLinksEveryPostOfTheBotEndsWithTheLinkOfItsRun(t *testing.T) {
	c, ids := linksScenario(t, siteForLinks)
	posts := theBotsPosts(c)
	if len(posts) < 10 {
		t.Fatalf("the scenario made %d posts", len(posts))
	}
	runs := map[string]string{} // thread root -> link
	for _, id := range ids {
		runs[c.run(id).Thread] = RunLink(siteForLinks, id)
	}
	links := map[string]bool{}
	for _, l := range runs {
		links[l] = true
	}
	for _, p := range posts {
		last := lastLine(p.Message)
		if want, ok := runs[p.RootId]; ok && p.ChannelId == c.run(ids[0]).Channel {
			if !strings.HasSuffix(last, want) {
				t.Errorf("a post of the thread ends %q, want the link %s: %q", last, want, p.Message)
			}
		} else if !links[last[strings.LastIndex(last, " ")+1:]] {
			t.Errorf("a post outside the thread does not end with a run's link: %q", p.Message)
		}
		if strings.Count(p.Message, "/plug/ai-playbooks/run/") != 1 {
			t.Errorf("one link, not %d: %q", strings.Count(p.Message, "/plug/ai-playbooks/run/"), p.Message)
		}
	}
}

func TestLinksTheRequestThreadStartsWithTheLinkAndTheWaitingPostLinksThePlaybookToo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = siteForLinks
	e.sharePlain("", "")
	e.agreeLatest()
	id := e.requested("alice", nil)
	var first string
	for _, p := range e.srv.sent {
		if p.RootId == e.run(id).Thread && strings.HasPrefix(p.Message, "▶ Run "+id) {
			first = p.Message
		}
	}
	if !strings.HasSuffix(first, RunLink(siteForLinks, id)) {
		t.Fatalf("the first post the plugin makes in the thread: %q", first)
	}
	e.sharePlain("Go: approvers", "") // version 2: nobody has agreed it, the run waits for the agreement
	id = e.requested("alice", nil)
	var said string
	for _, p := range e.srv.sent {
		if p.RootId == e.run(id).Thread && strings.Contains(p.Message, "waits for agreement") {
			said = p.Message
		}
	}
	want := PlaybookLink(siteForLinks, "roll") + " " + RunLink(siteForLinks, id)
	if !strings.HasSuffix(said, "\n"+want) {
		t.Fatalf("the playbook to agree to and the run, on the last line: %q", said)
	}
}

func TestLinksTheGoCardCarriesTheLinkOutsideItsCommandBlock(t *testing.T) {
	with := newClkEnv(t)
	with.srv.siteURL = siteForLinks
	with.shareTwo("", "", "")
	idA := with.asked()
	without := newClkEnv(t)
	without.shareTwo("", "", "")
	idB := without.asked()
	_, a := with.lastCard()
	_, b := without.lastCard()
	why := a.Spec["why"].(string)
	if !strings.HasSuffix(why, RunLink(siteForLinks, idA)) || len(why) > 300 {
		t.Fatalf("the card's text ends with the link: %q", why)
	}
	if strings.Contains(b.Spec["why"].(string), "http") || strings.Contains(b.Spec["why"].(string), "/plug/") {
		t.Fatalf("no site, no link: %q", b.Spec["why"])
	}
	la, lb := a.Spec["commands"].([]string), b.Spec["commands"].([]string)
	if strings.ReplaceAll(la[0], idA, "X") != strings.ReplaceAll(lb[0], idB, "X") || len(la) != 1 {
		t.Fatalf("the command block is the same with and without the link: %q / %q", la, lb)
	}
	if strings.Contains(la[0], "http") {
		t.Fatalf("the link is not in the command block: %q", la)
	}
	if a.Spec["do"] != strings.ReplaceAll(b.Spec["do"].(string), idB, idA) {
		t.Fatalf("the title is the same: %q / %q", a.Spec["do"], b.Spec["do"])
	}
}

func TestLinksALongGoalIsCutBeforeTheLinkNeverTheLink(t *testing.T) {
	spec := goSpec(Run{ID: "run-0123456789ab", Trigger: "autorun"}, "roll", "alice", strings.Repeat("goal ", 100), "line", RunLink(siteForLinks, "run-0123456789ab"))
	why := spec["why"].(string)
	if !strings.HasSuffix(why, "/plug/ai-playbooks/run/run-0123456789ab") || len(why) > 300 {
		t.Fatalf("%d: %q", len(why), why)
	}
}

func TestLinksTheStandCardAndItsNoticeCarryTheLink(t *testing.T) {
	c, ids := linksScenario(t, siteForLinks)
	run := c.run(ids[1])
	_, o := func() (string, CardOrder) {
		for _, id := range c.cards.order {
			if o := c.cards.orders[id]; o.Kind == "ask" {
				continue // an ask card (the watchdog's) is no stand card
			}
			if o := c.cards.orders[id]; strings.Contains(o.Spec["do"].(string), run.ID) && strings.Contains(o.Spec["do"].(string), "continue") || strings.Contains(o.Spec["commands"].([]string)[0], "continue run "+run.ID) {
				return id, o
			}
		}
		t.Fatal("no stand card")
		return "", CardOrder{}
	}()
	if why := o.Spec["why"].(string); !strings.HasSuffix(why, RunLink(siteForLinks, run.ID)) {
		t.Fatalf("%q", why)
	}
}

func TestLinksNoSiteNoLinkAtAll(t *testing.T) {
	c, _ := linksScenario(t, "")
	for _, p := range c.srv.sent {
		if strings.Contains(p.Message, "/plug/") || strings.Contains(p.Message, "http") {
			t.Errorf("a link without a known site: %q", p.Message)
		}
		if strings.HasSuffix(p.Message, " ") || strings.HasSuffix(p.Message, "\n") {
			t.Errorf("the text ends with what the link left: %q", p.Message)
		}
	}
	for _, id := range c.cards.order {
		why, _ := c.cards.orders[id].Spec["why"].(string) // an ask card (the watchdog's) keeps its words in its part
		if strings.Contains(why, "/plug/") || strings.HasSuffix(why, ":") {
			t.Errorf("a card's text names a page without a site: %q", why)
		}
	}
}

func TestLinksTheAnswerOfTheRequestKeepsItsPageForTheTool(t *testing.T) {
	c := newClkEnv(t)
	c.srv.siteURL = siteForLinks
	c.shareTwo("", "", "")
	w := c.request("alice", nil)
	got := decode(t, w)
	if got["page"] != "/plug/ai-playbooks/run/"+got["run"].(string) {
		t.Fatalf("the page of the answer stays what it was, the tool builds its own link: %v", got)
	}
}

func TestLinksTheSiteIsReadFromTheServersSetting(t *testing.T) {
	p := newPlugin("postgres")
	srv := p.API.(fakeAPI).srv
	for _, v := range []struct{ set, want string }{{"", ""}, {"https://chat.example.test", "https://chat.example.test"}, {"https://chat.example.test/chat/", "https://chat.example.test/chat"}, {" notaurl", ""}} {
		srv.siteURL = v.set
		if got := p.siteURL(); got != v.want {
			t.Errorf("setting %q: %q, want %q", v.set, got, v.want)
		}
	}
	srv.siteURL = "https://chat.example.test"
	if got, want := p.runLink("run-1"), "https://chat.example.test/plug/ai-playbooks/run/run-1"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got, want := p.playbookLink("roll"), "https://chat.example.test/plug/ai-playbooks/roll"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if !reflect.DeepEqual(withLink("text", ""), "text") || withLink("text", "L") != "text\nL" || withLink("text\nL", "L") != "text\nL" {
		t.Error("withLink: nothing added without a link, the link on a last line, and never twice")
	}
}

func TestLinksTheHealthRouteTellsTheToolTheSite(t *testing.T) {
	p := newPlugin("postgres")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	srv := p.API.(fakeAPI).srv
	for _, v := range []struct{ set, want string }{{"https://chat.example.test/", "https://chat.example.test"}, {"", ""}} {
		srv.siteURL = v.set
		r := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
		r.Header.Set("Mattermost-User-Id", "u1")
		w := httptest.NewRecorder()
		p.ServeHTTP(nil, w, r)
		if got := decode(t, w)["site_url"]; w.Code != http.StatusOK || got != v.want {
			t.Fatalf("setting %q: %d %v", v.set, w.Code, got)
		}
	}
}

func TestLinksTheNoticeOfAStandNobodyCanPressEndsWithTheLink(t *testing.T) {
	c := newClkEnv(t)
	c.srv.siteURL = siteForLinks
	c.shareTwo("", "", "")
	id := c.running()
	c.srv.users["mallory"] = "mallory"
	c.srv.settings["Confirmers"] = "mallory" // after the go: nobody of the approvers may press a card now
	c.untilStood(id)
	if c.run(id).Phase != PhaseStood {
		t.Fatalf("the run stands: %s", c.run(id).Phase)
	}
	n := 0
	for _, p := range c.srv.sent {
		if strings.Contains(p.Message, "nobody can press its card") {
			n++
			if lastLine(p.Message) != RunLink(siteForLinks, id) {
				t.Errorf("%q", p.Message)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d such messages", n)
	}
}

func TestLinksACardNeverFailsForTheLengthOfTheSite(t *testing.T) {
	if got := clip("abcdef", -5); got != "" {
		t.Fatalf("a negative limit cuts to nothing, not to a panic: %q", got)
	}
	for _, n := range []int{250, 299, 300, 400, 5000} {
		link := "https://" + strings.Repeat("x", n)
		for _, why := range []string{whyWithLink("the words", link), whyWithLink("the words", link, "Read what it does first:"),
			goSpec(Run{ID: "run-1", Trigger: "autorun"}, "roll", "alice", strings.Repeat("goal ", 80), "line", link)["why"].(string),
			standSpec(Run{ID: "run-1", Playbook: "roll"}, "0100-pre", CauseReady, "line", link, nil)["why"].(string)} {
			if len(why) > 300 || why == "" {
				t.Errorf("link of %d: %d characters %q", n, len(why), why)
			}
		}
	}
	for n := 270; n <= 290; n++ { // the link leaves the words fewer than twenty characters: it is dropped, not the words
		link := "https://" + strings.Repeat("x", n)
		if why := whyWithLink(strings.Repeat("word ", 60), link); strings.Contains(why, link) && strings.Index(why, link) < 20 {
			t.Errorf("link of %d: %d characters of words before it", len(link), strings.Index(why, link))
		}
	}
	if RunLink("https://"+strings.Repeat("x", 300), "run-1") != "" {
		t.Fatal("a link too long for a card is no link")
	}
}

func TestLinksAServerWithAVeryLongSiteStillOrdersEveryCard(t *testing.T) {
	c, ids := linksScenario(t, "https://"+strings.Repeat("x", 300)+"/")
	if c.run(ids[1]).Phase != PhaseStood || len(c.cards.order) < 3 {
		t.Fatalf("the cards were ordered: %d, the run is %s", len(c.cards.order), c.run(ids[1]).Phase)
	}
	for _, p := range c.srv.sent {
		if strings.Contains(p.Message, "http") {
			t.Errorf("no link, not a half one: %q", p.Message)
		}
	}
}
