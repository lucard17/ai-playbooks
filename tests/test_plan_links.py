"""playbook-plugin-run, slice 8 (links): every card, notice and message about a shared playbook or its run carries a link to its page,
built from the chat's site URL; with no site URL there is no link at all, and a link never sits inside a card's command block.
The two builders are checked against tests/vectors/links.json, which the plugin's Go tests run too (links_test.go)."""

import json
import os
import unittest
from unittest import mock

import ai_most_confirm_rules as rules
from aipb import bridge, config, plan_handover, plan_links, plan_runs, plan_share
from aipb import plan as cli
from aipb import plan_store as ps
import test_plan_request as tpr
import test_plan_runs_authority as tra
from test_plan import pb

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SITE = "https://chat.example.test"
PAGE = SITE + "/plug/ai-playbooks/delivery"
RUN = "run-0123456789ab"
HEALTH = "GET /plugins/ai-playbooks/api/v1/health"


class Builders(unittest.TestCase):
    def test_the_vectors_both_sides_run(self):
        with open(os.path.join(ROOT, "tests", "vectors", "links.json"), encoding="utf-8") as f:
            vs = json.load(f)
        self.assertGreaterEqual(len(vs["playbook"]), 20)
        self.assertGreaterEqual(len(vs["run"]), 10)
        for v in vs["playbook"]:
            self.assertEqual(plan_links.playbook_link(v["base"], v["name"]), v["link"], v)
        for v in vs["run"]:
            self.assertEqual(plan_links.run_link(v["base"], v["id"]), v["link"], v)

    def test_a_link_is_empty_or_absolute_never_relative(self):
        for base in ("", "/chat", "chat.example.test", "https://", "ftp://x"):
            self.assertEqual((plan_links.playbook_link(base, "x"), plan_links.run_link(base, "r")), ("", ""), base)

    def test_a_card_never_fails_for_the_length_of_the_site(self):
        from aipb import plan_cards
        spec = plan_cards.fit({"do": "d", "why": "w " * 400, "steps": ["s"], "keeps": "k", "rollback": "r"})
        for link in ("x" * 250, "x" * 299, "x" * 400, "x" * 5000):
            got = plan_links.card_why(spec, link)
            self.assertLessEqual(len(got["why"]), 300, len(link))
            self.assertTrue(got["why"].startswith("w w"), got["why"][:20])
        self.assertEqual(plan_links.playbook_link("https://" + "x" * 300, "roll"), "")  # a link too long for a card is no link

    def test_a_text_gets_the_link_on_its_own_last_line_and_never_twice(self):
        self.assertEqual(plan_links.add("text", "L"), "text\nL")
        self.assertEqual(plan_links.add("text\n", "L"), "text\nL")
        self.assertEqual(plan_links.add("text\nL", "L"), "text\nL")
        self.assertEqual(plan_links.add("text", ""), "text")
        self.assertEqual(plan_links.add("text ", ""), "text ")


class World(tra.World):
    """The playbook `delivery`, shared and agreed on a server (the stand-in of the authority tests), on a chat whose site URL the plugin
    tells: `self.url` (""/None: it tells none)."""

    def setUp(self):
        super().setUp()
        self.aimost(0)
        inner = bridge.api  # the stand-in the base class put in
        self.url = SITE

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            if (method, route) == ("GET", "/api/v1/health"):
                self.health_calls += 1
                return bridge.ApiResult("ok", json.dumps({"status": "ok", "site_url": self.url})) if self.url is not None else bridge.ApiResult("server")
            return inner(cfg, method, route, body, timeout, grace)

        self.health_calls = 0
        bridge.reset_notes()
        patch = mock.patch.object(bridge, "api", api)
        patch.start()
        self.addCleanup(patch.stop)

    def site(self, url):
        self.url = url
        bridge.reset_notes()

    def said(self):
        return self.sent()

    def unshare(self):
        os.unlink(ps.path("delivery", "shared.json"))


class Bridge(World):
    def test_the_site_is_what_the_plugin_tells(self):
        self.assertEqual(bridge.site_url(config.load()), SITE)
        self.assertEqual(plan_links.site(config.load()), SITE)

    def test_asked_once_per_process(self):
        for _ in range(3):
            bridge.site_url(config.load())
        self.assertEqual(self.health_calls, 1)

    def test_no_answer_no_aimost_no_bridge_an_old_aimost_and_a_bad_answer_are_no_site(self):
        cfg = config.load()
        self.site(None)
        self.assertEqual(plan_links.site(cfg), "")
        for bad in ("chat.example.test", "/chat", "ftp://chat.example.test", "https://", "", 5, ["x"], None):
            self.site(bad)
            self.assertEqual(plan_links.site(cfg), "", bad)
        self.site(SITE)
        os.environ["AIPB_AIMOST"] = "-"
        bridge.reset_notes()
        self.assertEqual(bridge.site_url(cfg), "")
        self.aimost(0)
        with mock.patch.object(bridge, "api", return_value=bridge.ApiResult("old")):
            bridge.reset_notes()
            self.assertEqual(bridge.site_url(cfg), "")

    def test_a_refused_or_failed_answer_is_not_a_site_even_when_its_body_names_one(self):
        for kind in ("client", "server", "refused", "usage"):
            bridge.reset_notes()
            with mock.patch.object(bridge, "api", return_value=bridge.ApiResult(kind, json.dumps({"site_url": SITE}))):
                self.assertEqual(bridge.site_url(config.load()), "", kind)

    def test_a_playbook_that_was_never_shared_has_no_link_and_the_chat_is_not_asked(self):
        self.unshare()
        self.assertEqual(plan_links.of_playbook(config.load(), "delivery"), "")
        self.assertEqual(self.health_calls, 0)

    def test_a_run_the_plugin_does_not_know_yet_is_not_linked(self):
        cfg = config.load()
        with mock.patch.object(plan_runs, "run_id", return_value=RUN), mock.patch.object(plan_runs, "known_to_plugin", return_value=False):
            self.assertEqual(plan_links.of_run(cfg, "delivery"), "")
            self.assertEqual(plan_links.about(cfg, "delivery"), PAGE)  # the playbook is what it can show
        self.unshare()
        with mock.patch.object(plan_runs, "run_id", return_value=RUN), mock.patch.object(plan_runs, "known_to_plugin", return_value=True):
            self.assertEqual(plan_links.about(cfg, "delivery"), "")

    def test_known_to_the_plugin_means_adopted_or_a_line_taken(self):
        self.assertFalse(plan_runs.known_to_plugin("delivery"))  # no run yet
        plan_runs._write("delivery", {"run": RUN, "base": 0, "acked": 0, "failed_at": 0})
        self.assertFalse(plan_runs.known_to_plugin("delivery"))  # a run the plugin took nothing of (it was down)
        plan_runs._write("delivery", {"run": RUN, "base": 0, "acked": 2, "failed_at": 0})
        self.assertTrue(plan_runs.known_to_plugin("delivery"))
        plan_runs._write("delivery", {"run": RUN, "base": 0, "acked": 0, "failed_at": 0, "authority": "plugin"})
        self.assertTrue(plan_runs.known_to_plugin("delivery"))

    def test_a_shared_playbook_links_its_page_and_its_run_once_it_has_one(self):
        cfg = config.load()
        self.assertEqual(plan_links.of_playbook(cfg, "delivery"), PAGE)
        with mock.patch.object(plan_runs, "run_id", return_value=RUN), mock.patch.object(plan_runs, "known_to_plugin", return_value=True):
            self.assertEqual(plan_links.of_run(cfg, "delivery"), SITE + "/plug/ai-playbooks/run/" + RUN)
            self.assertEqual(plan_links.about(cfg, "delivery"), SITE + "/plug/ai-playbooks/run/" + RUN)
        with mock.patch.object(plan_runs, "run_id", return_value=None):
            self.assertEqual(plan_links.of_run(cfg, "delivery"), "")
            self.assertEqual(plan_links.about(cfg, "delivery"), PAGE)


def put_texts(sent, actor):
    """The texts of `inbox put <actor> <text> --from …` in the fake's log (a text may span lines)."""
    return [chunk.split(" --from ai-playbooks", 1)[0] for chunk in sent.split("inbox put %s " % actor)[1:]]


def run_page(name="delivery"):
    return SITE + "/plug/ai-playbooks/run/" + plan_runs.run_id(name)


def thread_posts(sent):
    """The texts of the posts into the plan's thread in the fake's log."""
    return [chunk.rsplit(" --plain", 1)[0].rstrip("\n") for chunk in sent.split("post --thread " + THREAD + " ")[1:]]


THREAD = "t" * 26


class Handover(World):
    def test_the_notice_to_the_next_actor_ends_with_the_link(self):
        plan_handover.notify(config.load(), "delivery")
        (text,) = put_texts(self.said(), "builder")
        self.assertEqual(text.splitlines()[-1], PAGE)
        self.assertEqual(text.count(SITE), 1)
        self.assertIn("playbook delivery, step 1", text.splitlines()[0])

    def test_without_a_site_the_notice_is_what_it_was(self):
        self.site(None)
        plan_handover.notify(config.load(), "delivery")
        (text,) = put_texts(self.said(), "builder")
        self.assertNotIn("chat.example.test", text)
        self.assertNotIn("/plug/", text)
        self.assertFalse(text.endswith("\n"))

    def test_a_playbook_that_was_never_shared_has_no_link_in_its_notices(self):
        # a local copy of the same plan: nothing to link to
        ps.write("local", ps.read("delivery")[0])
        ps.append("local", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("local", ps.read("local")[0])})
        plan_handover.notify(config.load(), "local")
        self.assertIn("inbox put builder playbook local, step 1", self.said())
        self.assertNotIn("chat.example.test", self.said())

    def test_the_run_is_what_the_notice_links_once_it_has_one(self):
        with mock.patch.object(plan_runs, "run_id", return_value=RUN), mock.patch.object(plan_runs, "known_to_plugin", return_value=True):
            plan_handover.notify(config.load(), "delivery")
        (text,) = put_texts(self.said(), "builder")
        self.assertEqual(text.splitlines()[-1], SITE + "/plug/ai-playbooks/run/" + RUN)

    def test_the_person_is_told_of_a_stop_with_the_link_last(self):
        ps.append("delivery", {"ev": "thread", "root": THREAD, "sha": ps.digest("delivery", ps.read("delivery")[0])})
        self.as_("builder")
        pb("start", "delivery", "1")
        pb("stop", "delivery", "1", "--why", "no")
        posts = [p for p in thread_posts(self.said()) if "stopped" in p]
        self.assertTrue(posts, self.said())
        self.assertEqual(posts[-1].splitlines()[-1], run_page())


class Curated(World):
    """A plan with a curator: it hears of every mark and of a take over, each with the link last."""

    def setUp(self):
        super().setUp()
        from test_plan_handover import CURATED
        self.config({"playbook": {"people": ["alice"], "actors": ["builder", "ai-most", "devops", "plan-cur"]}}, user=True)
        ps.write("delivery", CURATED)
        self.server.digest = ps.digest("delivery", CURATED)

    def test_the_curators_line_of_a_mark_ends_with_the_link(self):
        self.as_("builder")
        with mock.patch.object(plan_runs, "authority", return_value="mirror"):  # a run of the plugin is told by the plugin
            pb("start", "delivery", "1")
            plan_handover.notify(config.load(), "delivery")
        texts = [t for t in put_texts(self.said(), "plan-cur") if "step 1 «" in t and " start by builder" in t]
        self.assertEqual(len(texts), 1, self.said())
        self.assertEqual(texts[0].splitlines()[-1], run_page())

    def test_the_notice_of_a_given_go_ends_with_the_link(self):
        text, plan, sha, st = cli.load("delivery")
        step = plan["steps"][2]
        self.assertEqual(step.get("confirm"), "yes")
        with open(ps.path("delivery", "journal.jsonl"), "a", encoding="utf-8") as f:  # the go of the person, as the journal holds it
            f.write(json.dumps({"ev": "go", "step": step["num"], "sha": sha, "by": "alice", "ts": 1796000000.0, "t": "t"}) + "\n")
        self.assertIsNone(plan_runs.run_id("delivery"))  # no run yet: the notice links the playbook
        with mock.patch.object(cli, "ready", return_value=[step]), mock.patch.object(cli, "go_given", return_value=True):
            plan_handover.notify(config.load(), "delivery")
        texts = put_texts(self.said(), "devops")
        self.assertEqual(len(texts), 2, texts)  # the step is yours, then the go is given
        self.assertEqual([t.splitlines()[-1] for t in texts], [PAGE, PAGE])

    def test_a_take_over_is_told_to_the_curator_with_the_link_last(self):
        text, plan, sha, st = cli.load("delivery")
        plan_handover.taken(config.load(), "delivery", plan, plan["steps"][0], "builder", "ai-most", "it was stuck")
        (text,) = [t for t in put_texts(self.said(), "plan-cur")]
        self.assertTrue(text.startswith("[curator] "), text)
        self.assertEqual(text.splitlines()[-1], PAGE)
        self.assertEqual(text.count("/plug/"), 1)


class Person(World):
    """Step 4 of the plan is alice's and ready: steps 1 to 3 are done, the plan has its thread."""

    def setUp(self):
        super().setUp()
        ps.append("delivery", {"ev": "thread", "root": THREAD, "sha": ps.digest("delivery", ps.read("delivery")[0])})
        for who, n in (("builder", "1"), ("ai-most", "2"), ("worker-7", "3")):
            self.as_(who)
            pb("start", "delivery", n)
            pb("done", "delivery", n, "--proof", "ok")
        self.as_("builder")

    def page(self):
        """What a text about this playbook links now: it has a run, so that."""
        return run_page()

    def test_the_plain_notice_of_a_persons_step_ends_with_the_link(self):
        rc, out, err = pb("watch")
        self.assertEqual(rc, 0, err)
        posts = [p for p in thread_posts(self.said()) if "type /playbook agree delivery 4" in p]
        self.assertEqual(len(posts), 1, self.said())
        self.assertEqual(posts[0].splitlines()[-1], self.page())

    def test_a_reminder_ends_with_the_link(self):
        from aipb import plan_cards, state
        sha = cli.load("delivery")[2]
        key = plan_cards.open_card("delivery", "step:4", sha, state.now() + 1e6, ["alice"])
        data = plan_cards._read("delivery")
        data[key]["asked"] = state.now() - 2 * 3600
        plan_cards._write("delivery", data)
        with mock.patch.object(plan_runs, "authority", return_value="mirror"):  # the plugin keeps the clocks of its own runs
            pb("watch")
        reminders = [p for p in thread_posts(self.said()) if "reminder:" in p]
        self.assertEqual(len(reminders), 1, self.said())
        self.assertEqual(reminders[0].splitlines()[-1], self.page())

    def spec(self):
        rc, out, err = pb("show", "delivery", "--card", "4")
        self.assertEqual(rc, 0, err + out)
        return json.loads(out.split("--- card ---\n", 1)[1].split("\n--- check", 1)[0])

    def test_a_persons_step_card_ends_its_why_with_the_link(self):
        spec = self.spec()
        self.assertTrue(spec["why"].endswith(" " + self.page()), spec["why"])
        self.assertLessEqual(len(spec["why"]), 300)
        self.assertEqual(rules.check(spec), [])

    def test_without_a_site_the_card_has_no_link(self):
        self.site(None)
        self.assertNotIn("/plug/", self.spec()["why"])

    def test_the_command_block_of_an_edge_card_is_the_same_with_and_without_the_link(self):
        out = {}
        with mock.patch.object(plan_runs, "authority", return_value="plugin"), mock.patch.object(plan_runs, "run_id", return_value=RUN), \
                mock.patch.object(plan_runs, "known_to_plugin", return_value=True):
            for label, url in (("with", SITE), ("without", None)):
                self.site(url)
                out[label] = self.spec()
        self.assertEqual(json.dumps(out["with"]["commands"]), json.dumps(out["without"]["commands"]))
        self.assertTrue(out["with"]["commands"][0].startswith("mark run " + RUN))
        self.assertEqual(out["with"]["do"], out["without"]["do"])
        self.assertTrue(out["with"]["why"].endswith(" " + SITE + "/plug/ai-playbooks/run/" + RUN), out["with"]["why"])
        self.assertNotIn("http", json.dumps(out["with"]["commands"]))
        self.assertNotIn("/plug/", out["without"]["why"])

    def test_a_long_why_is_cut_before_the_link_never_the_link(self):
        from aipb import plan_cards
        spec = plan_cards.fit({"do": "d", "why": "w " * 400, "steps": ["s"], "keeps": "k", "rollback": "r"})
        spec = plan_links.card_why(spec, self.page())
        self.assertTrue(spec["why"].endswith(" " + self.page()))
        self.assertLessEqual(len(spec["why"]), 300)
        self.assertEqual(plan_links.card_why(spec, "")["why"], spec["why"])

    def test_show_has_one_link_line(self):
        rc, out, err = pb("show", "delivery")
        self.assertEqual(rc, 0, err)
        self.assertEqual([l for l in out.splitlines() if l.startswith("link:")], ["link: " + run_page()])

    def test_show_has_no_link_line_without_a_site_or_for_a_playbook_that_is_not_shared(self):
        self.site(None)
        self.assertNotIn("link:", pb("show", "delivery")[1])
        self.site(SITE)
        ps.write("local", ps.read("delivery")[0])
        self.assertNotIn("link:", pb("show", "local")[1])


class Overdue(World):
    def test_an_overdue_step_is_told_with_the_link(self):
        ps.append("delivery", {"ev": "thread", "root": THREAD, "sha": ps.digest("delivery", ps.read("delivery")[0])})
        self.as_("builder")
        pb("start", "delivery", "1")
        os.environ["AIPB_NOW"] = str(int(os.environ["AIPB_NOW"]) + 5 * 3600)  # the default within is 4 hours
        with mock.patch.object(plan_runs, "authority", return_value="mirror"):  # the plugin keeps the clocks of its own runs
            pb("watch")
        posts = [p for p in thread_posts(self.said()) if "step 1" in p and "inbox" not in p]
        self.assertTrue(posts, self.said())
        self.assertEqual(posts[-1].splitlines()[-1], run_page())
        self.assertEqual(posts[-1].count("/plug/"), 1)


class Start(World):
    def test_start_prints_the_link_as_its_last_line(self):
        self.as_("builder")
        rc, out, err = pb("start", "delivery", "1")
        self.assertEqual(rc, 0, err)
        self.assertEqual(out.rstrip().splitlines()[-1], "link: " + run_page())

    def test_start_without_a_site_says_what_it_said(self):
        self.site(None)
        self.as_("builder")
        rc, out, err = pb("start", "delivery", "1")
        self.assertEqual(rc, 0, err)
        self.assertNotIn("link:", out)


class Requested(tpr.Request):
    """`new --case` of a shared concept: the run the plugin made is linked by an address the tool builds, not by the relative page."""

    def setUp(self):
        super().setUp()
        self.share()
        self.aimost(0)
        inner = bridge.api
        self.url = SITE

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            if (method, route) == ("GET", "/api/v1/health"):
                return bridge.ApiResult("ok", json.dumps({"site_url": self.url})) if self.url else bridge.ApiResult("server")
            return inner(cfg, method, route, body, timeout, grace)

        bridge.reset_notes()
        patch = mock.patch.object(bridge, "api", api)
        patch.start()
        self.addCleanup(patch.stop)

    def test_the_line_ends_with_the_link_of_the_run(self):
        rc, out, err = self.new(self.case())
        self.assertEqual(rc, 0, err)
        self.assertTrue(out.strip().splitlines()[0].endswith(SITE + "/plug/ai-playbooks/run/run-0123456789ab"), out)
        self.assertNotIn(" /plug/", out)

    def test_without_a_site_the_line_has_no_page_at_all(self):
        self.url = ""
        rc, out, err = self.new(self.case())
        self.assertEqual(rc, 0, err)
        self.assertNotIn("/plug/", out)
        self.assertIn("waiting for go", out)
        self.assertFalse(out.rstrip().endswith("\u2014"), out)

    def test_json_carries_the_link(self):
        got = json.loads(self.new(self.case(), "--json")[1])
        self.assertEqual(got["link"], SITE + "/plug/ai-playbooks/run/run-0123456789ab")
        self.url = ""
        bridge.reset_notes()
        self.assertNotIn("link", json.loads(self.new(self.case(), "--json")[1]))


for _name in [n for n in dir(tpr.Request) if n.startswith("test_") and n not in vars(Requested)]:
    setattr(Requested, _name, None)  # the tests of the base class ran in their own module: here only the ones above


class Standing(tpr.AskStanding):
    def test_a_site_so_long_that_the_link_cannot_fit_gives_a_card_without_the_link(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active"})}
        conf = self.routes_for(self.view(), ok, confirm_stdout=self.pressed())
        conf["api"]["routes"][HEALTH_OF_TESTS] = {"stdout": json.dumps({"site_url": "https://" + "x" * 500})}
        self.aimost(**conf)
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertIn("Read the concept first: the plugin's page.", spec["why"])

    """The card of the standing agreement names the concept's page by the address the tool builds."""

    def test_the_card_links_the_concept_by_the_site_the_plugin_tells(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active", "digest": tpr.DIGEST})}
        conf = self.routes_for(self.view(), ok, confirm_stdout=self.pressed())
        conf["api"]["routes"][HEALTH_OF_TESTS] = {"stdout": json.dumps({"site_url": SITE})}
        self.aimost(**conf)
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertIn("Read the concept first: " + SITE + "/plug/ai-playbooks/app-to-b.", spec["why"])
        self.assertEqual(spec["commands"], ["standing playbook app-to-b on digest " + tpr.DIGEST])

    def test_without_a_site_it_says_the_plugins_page_and_names_no_address(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active"})}
        conf = self.routes_for(self.view(), ok, confirm_stdout=self.pressed())
        conf["api"]["routes"][HEALTH_OF_TESTS] = {"stdout": json.dumps({"site_url": ""})}
        self.aimost(**conf)
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertIn("Read the concept first: the plugin's page.", spec["why"])
        self.assertNotIn("/plug/", spec["why"])


for _name in [n for n in dir(tpr.AskStanding) if n.startswith("test_") and n not in vars(Standing)]:
    setattr(Standing, _name, None)


HEALTH_OF_TESTS = "GET /plugins/ai-playbooks/api/v1/health"


class AgreementCard(tpr.Shared):
    """The agreement card of a shared playbook (`aipb playbook ask`) names the page by the address the tool builds."""

    def card(self, site):
        state, digest, line = self.server()
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "version": 1, "digest": digest, "agreed_by": "alice", "agreed_at": 1})}
        conf = self.routes(state, ok, confirm_stdout=self.pressed())
        conf["api"]["routes"][HEALTH_OF_TESTS] = {"stdout": json.dumps({"site_url": site})}
        self.aimost(**conf)
        self.assertEqual(pb("ask", "app-to-b")[0], 0)
        return json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0]), line

    def test_the_card_ends_its_page_with_the_link_and_the_command_block_is_the_same(self):
        with_site, line = self.card(SITE + "/")
        self.assertIn("Read the playbook first: " + SITE + "/plug/ai-playbooks/app-to-b.", with_site["why"])
        self.assertEqual(with_site["commands"], [line])
        self.assertEqual(rules.check(with_site), [])

    def test_without_a_site_the_card_names_no_page_address(self):
        card, line = self.card("")
        self.assertIn("Read the playbook first: the plugin's page.", card["why"])
        self.assertNotIn("/plug/", card["why"])
        self.assertEqual(card["commands"], [line])

    def test_a_site_so_long_that_the_link_cannot_fit_gives_a_card_without_the_link(self):
        card, line = self.card("https://" + "x" * 500)
        self.assertIn("Read the playbook first: the plugin's page.", card["why"])
        self.assertEqual(card["commands"], [line])
        self.assertLessEqual(len(card["why"]), 300)

    def test_a_press_of_someone_who_is_not_an_approver_is_told_to_the_thread_with_the_link(self):
        state, _, _ = self.server()
        conf = self.routes(state, confirm_stdout=self.pressed(by="mallory"))
        self.aimost(**conf)
        self.assertEqual(pb("ask", "app-to-b")[0], 1)
        post = self.sent().split("post --thread abcdefghijklmnopqrstuvwxyz ", 1)[1]
        self.assertEqual(post.rstrip().splitlines()[-1].split(" --")[0], SITE + "/plug/ai-playbooks/app-to-b")


for _name in [n for n in dir(tpr.Shared) if n.startswith("test_") and n not in vars(AgreementCard)]:
    setattr(AgreementCard, _name, None)


# ── the texts that name a playbook in the paths of a press that was not the right one ────────────────────────────────────────────────
# These paths belong to a playbook kept on this machine as much as to a shared one; `plan_links.about` says whether there is a page, and
# the tests give it one, so that what they check is that every such text asks it and ends with its answer.

import test_plan_approvers as tpa  # noqa: E402
import test_plan_person_press as tpp  # noqa: E402
import test_plan_step_card as tsc  # noqa: E402

LINK = "https://chat.example.test/plug/ai-playbooks/delivery"


def only_mine(cls):
    """The tests the base classes brought ran in their own modules: here only the ones written in `cls`."""
    for n in [n for n in dir(cls) if n.startswith("test_") and n not in vars(cls)]:
        setattr(cls, n, None)
    return cls


def thread_text(sent, root, needle):
    import re
    posts = [re.split(r"\n(?=confirm |post |inbox |\{)", c)[0] for c in sent.split("post --thread " + root + " ")[1:] if needle in c]
    assert posts, sent
    return posts[-1].rstrip("\n")


@only_mine
class WrongPressTexts(tpa.World):
    def setUp(self):
        super().setUp()
        patch = mock.patch.object(plan_links, "about", return_value=LINK)
        patch.start()
        self.addCleanup(patch.stop)
        self.thread()

    def test_the_no_of_someone_who_may_not_agree_is_told_with_the_link(self):
        self.aimost(1, confirm_json={"id": "c1", "by": "carol"})
        self.assertEqual(pb("ask", "delivery")[0], 1)
        self.assertEqual(thread_text(self.sent(), tpa.ROOT, "not an approver").splitlines()[-1], LINK)

    def test_the_yes_of_someone_who_may_not_agree_is_told_with_the_link(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "carol"})
        self.assertEqual(pb("ask", "delivery")[0], 1)
        self.assertEqual(self.sent().count(LINK), 1, self.sent())
        self.assertEqual(self.sent().rstrip("\n").splitlines()[-1].split(" --")[0], LINK)


@only_mine
class WrongPressOnAGoCard(tpp.GoCardInTheThread):
    def test_a_wrong_press_on_a_go_card_is_told_with_the_link(self):
        with mock.patch.object(plan_links, "about", return_value=LINK):
            self.aimost(0, confirm_seq=[{"id": "c1", "by": "mallory"}, {"id": "c2", "by": "bob"}])
            self.assertEqual(pb("start", "gated", "0100-first")[0], 0)
        self.assertEqual(thread_text(self.sent(), tpp.ROOT, "mallory").splitlines()[-1], LINK)


@only_mine
class WrongPressOnAStepCard(tsc.WrongPress):
    def test_a_wrong_press_on_a_step_card_is_told_with_the_link(self):
        self.two_people()
        with mock.patch.object(plan_links, "about", return_value=LINK):
            self.aimost(0, confirm_seq=[{"id": "c1", "by": "bob"}, {"id": "c2", "by": "alice"}])
            self.assertEqual(self.ask()[0], 0)
        self.assertEqual(thread_text(self.sent(), tsc.ROOT, "pressed by bob").splitlines()[-1], LINK)


class LateRefusal(tra.World):
    def test_the_curator_is_told_of_a_late_refusal_with_the_link(self):
        from test_plan_handover import CURATED
        self.config({"playbook": {"people": ["alice"], "actors": ["builder", "ai-most", "devops", "plan-cur"]}}, user=True)
        ps.write("delivery", CURATED)
        self.server.digest = ps.digest("delivery", CURATED)
        self.aimost(0)
        self.plugin_run()
        self.as_("builder")
        pb("start", "delivery", "1")
        self.server.down = True
        pb("done", "delivery", "1", "--proof", "ci/1")
        self.server.down = False
        self.server.answer = ("client", {"error": "step 1 is now ops's", "reason": "taken", "step": "1", "recorded": True})
        with mock.patch.object(plan_links, "about", return_value=LINK):
            plan_runs.flush(plan_runs.remembered() or {}, "delivery", "plan-cur")
        (text,) = [t for t in put_texts(self.sent(), "plan-cur") if "late" in t.lower() or "refused" in t.lower()]
        self.assertEqual(text.splitlines()[-1], LINK)


if __name__ == "__main__":
    unittest.main()
