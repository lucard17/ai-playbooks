"""The playbook as a readable markdown post before the agreement card, and the permanent link to the plan file at a commit
(change md-card, Decision 32): the person agrees to what they read, with no plugin needed."""

import json
import os
import re
import subprocess
import unittest
from unittest import mock

import ai_most_confirm_rules as rules
from aipb import config, form, plan_md
from aipb import plan_store as ps
from helpers import Isolated
from test_plan import PlanWorld, pb
from test_plan_blocks_run import CONCEPT, VALUES
from test_plan_shared_agree import RECORD, Shared

SHA = re.compile(r"^[0-9a-f]{40}$")


def git(repo, *args):
    return subprocess.run(["git", "-C", repo, "-c", "user.name=alice", "-c", "user.email=alice@example.org", "-c", "commit.gpgsign=false"]
                          + list(args), check=True, capture_output=True, text=True).stdout.strip()


class Repo(Isolated):
    """A git repository in the temp dir with a plan file in it."""

    def make(self, remote="", rel="docs/work-plans/rollout/plan.md", commit=True, sub="repo"):
        self.repo = os.path.join(self.tmp, sub)
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        if remote:
            git(self.repo, "remote", "add", "origin", remote)
        self.plan = os.path.join(self.repo, rel)
        self.write(self.plan, "# Plan: x\n")
        self.write(os.path.join(self.repo, "docs", "notes.md"), "not a plan\n")
        self.write(os.path.join(self.repo, "docs", "work-plans", "rollout", "runs", "case-1", "values.env"), "A=1\n")
        if commit:
            git(self.repo, "add", "-A")
            git(self.repo, "commit", "-q", "-m", "init")
        return self.plan

    def link(self, path=None, **cfg):
        return plan_md.web_link({"playbook": cfg}, path or self.plan)

    def sha(self):
        return git(self.repo, "log", "-1", "--format=%H", "--", self.plan)


class Link(Repo):
    def test_https_remote_is_a_github_style_link_at_the_commit(self):
        self.make("https://git.example.org/team/workspace.git")
        self.assertRegex(self.sha(), SHA)
        self.assertEqual(self.link(), "https://git.example.org/team/workspace/blob/%s/docs/work-plans/rollout/plan.md" % self.sha())

    def test_the_link_names_a_commit_that_still_holds_when_other_files_move_on(self):
        self.make("https://git.example.org/team/workspace.git")
        was = self.sha()
        self.write(os.path.join(self.repo, "docs", "notes.md"), "changed\n")
        git(self.repo, "commit", "-q", "-am", "other file")
        self.assertNotEqual(git(self.repo, "rev-parse", "HEAD"), was)
        self.assertIn("/blob/%s/" % was, self.link())  # the file's own commit: what the person read is what the link shows
        self.assertNotIn("HEAD", self.link())
        self.assertNotIn("main", self.link())
        self.assertNotIn("master", self.link())

    def test_scp_like_remote(self):
        self.make("git@git.example.org:team/workspace.git")
        self.assertEqual(self.link(), "https://git.example.org/team/workspace/blob/%s/docs/work-plans/rollout/plan.md" % self.sha())

    def test_ssh_url_with_a_port_never_puts_the_port_in_the_web_address(self):
        self.make("ssh://git.example.org:2222/team/workspace.git")
        self.assertEqual(self.link(web_url_style="gitlab"),
                         "https://git.example.org/team/workspace/-/blob/%s/docs/work-plans/rollout/plan.md" % self.sha())
        self.assertNotIn("2222", self.link())

    def test_ssh_url_with_user_and_port(self):
        self.make("ssh://git@git.example.org:2222/team/workspace")
        self.assertEqual(self.link(), "https://git.example.org/team/workspace/blob/%s/docs/work-plans/rollout/plan.md" % self.sha())

    def test_a_host_without_the_word_gitlab_defaults_to_github_style_and_the_key_overrides_it_both_ways(self):
        self.make("https://git.example.org/team/workspace.git")
        self.assertIn("/blob/", self.link())
        self.assertNotIn("/-/blob/", self.link())
        self.assertIn("/team/workspace/-/blob/", self.link(web_url_style="gitlab"))
        self.assertIn("/team/workspace/-/blob/", self.link(web_url_style="GitLab"))
        self.assertNotIn("/-/", self.link(web_url_style="github"))

    def test_a_host_with_the_word_gitlab_is_gitlab_style_unless_the_key_says_otherwise(self):
        self.make("https://gitlab.example.org/group/sub/project.git")
        self.assertEqual(self.link(), "https://gitlab.example.org/group/sub/project/-/blob/%s/docs/work-plans/rollout/plan.md" % self.sha())
        self.assertNotIn("/-/", self.link(web_url_style="github"))
        self.assertIn("/-/blob/", self.link(web_url_style="nonsense"))  # an unknown value is no override

    def test_credentials_of_the_remote_never_reach_the_link(self):
        for remote in ("https://bob:s3cr3t-token@git.example.org/team/workspace.git", "https://oauth2:glpat-abc@git.example.org/team/workspace.git",
                       "https://tokenonly@git.example.org/team/workspace.git"):
            self.make(remote, sub="r%d" % abs(hash(remote)))
            link = self.link()
            self.assertTrue(link.startswith("https://git.example.org/team/workspace/blob/"), link)
            for bad in ("bob", "s3cr3t", "glpat", "tokenonly", "@", "oauth2"):
                self.assertNotIn(bad, link, remote)

    def test_an_https_remote_with_a_port_keeps_it_the_web_server_is_there(self):
        self.make("https://git.example.org:8443/team/workspace.git")
        self.assertTrue(self.link().startswith("https://git.example.org:8443/team/workspace/blob/"))

    def test_a_dirty_file_has_no_link(self):
        self.make("https://git.example.org/team/workspace.git")
        self.write(self.plan, "# Plan: changed\n")
        self.assertEqual(self.link(), "")
        git(self.repo, "add", "-A")  # staged and not committed is dirty too
        self.assertEqual(self.link(), "")
        git(self.repo, "commit", "-q", "-m", "now")
        self.assertNotEqual(self.link(), "")

    def test_another_file_being_dirty_does_not_matter(self):
        self.make("https://git.example.org/team/workspace.git")
        self.write(os.path.join(self.repo, "docs", "notes.md"), "edited\n")
        self.write(os.path.join(self.repo, "untracked.md"), "new\n")
        self.assertNotEqual(self.link(), "")

    def test_a_file_not_committed_yet_or_ignored_has_no_link(self):
        self.make("https://git.example.org/team/workspace.git", commit=False)
        self.assertEqual(self.link(), "")
        git(self.repo, "add", "-A")
        self.assertEqual(self.link(), "")
        git(self.repo, "commit", "-q", "-m", "x")
        self.assertNotEqual(self.link(), "")
        self.write(os.path.join(self.repo, ".gitignore"), "ignored.md\n")
        self.write(os.path.join(self.repo, "ignored.md"), "# Plan: i\n")
        self.assertEqual(self.link(os.path.join(self.repo, "ignored.md")), "")

    def test_a_file_taken_out_of_the_index_and_ignored_has_no_link_to_an_older_commit(self):
        self.make("https://git.example.org/team/workspace.git")
        git(self.repo, "rm", "-q", "--cached", self.plan)
        git(self.repo, "commit", "-q", "-m", "untrack")
        self.write(os.path.join(self.repo, ".gitignore"), "plan.md\n")
        self.assertTrue(os.path.isfile(self.plan))
        self.assertEqual(self.link(), "")

    def test_a_repository_without_a_remote_has_no_link(self):
        self.make("")
        self.assertEqual(self.link(), "")

    def test_a_remote_that_is_not_a_web_host_has_no_link(self):
        for remote in ("/srv/git/workspace.git", "file:///srv/git/workspace.git", "../workspace.git", "https://git.example.org/onlyone",
                       "C:/work/workspace.git", "https://git.example.org/team/../../etc", "https://git.example.org/team//workspace"):
            self.make(remote, sub="r%d" % abs(hash(remote)))
            self.assertEqual(self.link(), "", remote)

    def test_a_remote_other_than_origin_is_not_used(self):
        self.make("")
        git(self.repo, "remote", "add", "upstream", "https://git.example.org/team/workspace.git")
        self.assertEqual(self.link(), "")

    def test_a_file_outside_any_repository_or_missing_has_no_link(self):
        self.write(os.path.join(self.tmp, "plain", "plan.md"), "x")
        self.assertEqual(plan_md.web_link({}, os.path.join(self.tmp, "plain", "plan.md")), "")
        self.assertEqual(plan_md.web_link({}, os.path.join(self.tmp, "plain", "nope.md")), "")
        self.assertEqual(plan_md.web_link({}, ""), "")

    def test_a_path_with_spaces_and_unicode_is_escaped(self):
        self.make("git@git.example.org:team/workspace.git", rel="docs/my plans/Ünï plan #1/plan.md")
        link = self.link()
        self.assertTrue(link.endswith("/docs/my%20plans/%C3%9Cn%C3%AF%20plan%20%231/plan.md"), link)
        self.assertNotIn(" ", link)

    def test_the_path_is_from_the_root_of_the_repository_whatever_the_folder(self):
        self.make("git@git.example.org:team/workspace.git")
        self.assertTrue(self.link().endswith("/docs/work-plans/rollout/plan.md"))
        # the files beside the plan, and a plan.md that is the folder of a case of another concept, are linked the same way
        other = os.path.join(self.repo, "docs", "work-plans", "rollout", "runs", "case-1", "plan.md")
        self.write(other, "# Plan: a case\n")
        git(self.repo, "add", "-A")
        git(self.repo, "commit", "-q", "-m", "case")
        self.assertTrue(self.link(other).endswith("/docs/work-plans/rollout/runs/case-1/plan.md"))
        self.assertTrue(self.link().endswith("/docs/work-plans/rollout/plan.md"))
        self.assertIn("/blob/%s/" % self.sha(), self.link())

    def test_a_symlinked_location_gives_the_same_link(self):
        self.make("git@git.example.org:team/workspace.git")
        alias = os.path.join(self.tmp, "alias")
        os.symlink(self.repo, alias)
        self.assertEqual(self.link(os.path.join(alias, "docs", "work-plans", "rollout", "plan.md")), self.link())

    def test_a_failing_git_is_never_an_error(self):
        self.make("git@git.example.org:team/workspace.git")
        for boom in (OSError("no git"), subprocess.TimeoutExpired("git", 5), subprocess.SubprocessError("x")):
            with mock.patch("aipb.plan_md.subprocess.run", side_effect=boom):
                self.assertEqual(self.link(), "")
        with mock.patch("aipb.plan_md.subprocess.run", return_value=subprocess.CompletedProcess([], 128, "", "fatal")):
            self.assertEqual(self.link(), "")

    def test_git_is_run_with_a_timeout(self):
        self.make("git@git.example.org:team/workspace.git")
        real = subprocess.run
        seen = []

        def spy(*a, **k):
            seen.append(k.get("timeout"))
            return real(*a, **k)
        with mock.patch("aipb.plan_md.subprocess.run", side_effect=spy):
            self.assertNotEqual(self.link(), "")
        self.assertTrue(seen and all(t and t <= 10 for t in seen), seen)

    def test_link_lines_is_the_one_place_for_the_lines_under_a_card_and_a_post(self):
        self.make("git@git.example.org:team/workspace.git")
        lines = plan_md.link_lines({}, self.plan)
        self.assertEqual(len(lines), 1)
        self.assertIn(self.link(), lines[0])
        self.assertEqual(plan_md.link_lines({}, os.path.join(self.tmp, "nowhere.md")), [])


# a plan in a repository, as a case of a concept: a secret value, an expanded value, a person's step, a long text
PLAN = """# Plan: move the app
Goal: the app runs on ${NEW}
Curator: ai-most

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```plan
step 0100-preflight
  who:     builder
  say:     checks host ${NEW}
  within:  10m
  do       run `mover verify ${NEW}` with the token ${API_TOKEN} and read the answer
  ensure   `mover verify` exits 0
  else     stop

step 0200-signoff
  who:     alice
  say:     looks at the dashboard
  after:   0100-preflight
  ensure   "ok" from alice that the error rate is flat
  else     run 0900-undo

recovery 0900-undo
  who:     builder
  say:     puts the old host back
  ensure   `mover verify` exits 0
  else     stop
```
"""
VALS = "NEW=host-b\nAPI_TOKEN=tok-9f8e7d6c5b4a\n"


class Post(PlanWorld):
    """The post of `ask` of a local playbook made of a concept and the values of a case, in a git repository."""

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice"], "actors": ["builder", "ai-most"]}}, user=True)
        os.environ["AIPB_AIMOST"] = self.aimost_path
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        git(self.repo, "remote", "add", "origin", "git@git.example.org:team/workspace.git")
        self.concept = os.path.join(self.repo, "plans", "move", "plan.md")
        self.values = os.path.join(self.repo, "plans", "move", "runs", "c1", "values.env")

    def build(self, concept=PLAN, values=VALS, commit=True, name="move"):
        self.write(self.concept, concept)
        self.write(self.values, values)
        if commit:
            git(self.repo, "add", "-A")
            git(self.repo, "commit", "-q", "-m", "plan")
        rc, out, err = pb("new", name, "--concept", self.concept, "--values", self.values)
        self.assertEqual(rc, 0, out + err)
        ps.append(name, {"ev": "thread", "root": "t" * 26, "sha": "x"})
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known={"builder": {"inbox": True, "wakes_closed": True},
                                                                     "ai-most": {"inbox": True, "wakes_closed": True}})

    def shown(self, name="move"):
        rc, out, err = pb("show", name, "--card")
        self.assertEqual(rc, 0, out + err)
        posts = [x for x in out.split("--- card ---")[0].split("--- post in the thread ---\n")[1:]]
        spec = json.loads(out.split("--- card ---\n")[1].split("\n--- check")[0])
        return [x.rstrip("\n") for x in posts], spec

    def md(self, name="move"):
        posts, spec = self.shown(name)
        (post,) = [p for p in posts if p.startswith("**Playbook")]
        return post, spec

    def test_the_playbook_is_one_markdown_post_before_the_card(self):
        self.build()
        rc, out, err = pb("ask", "move")
        self.assertEqual(rc, 0, out + err)
        sent = self.sent()
        post, spec = self.md()
        self.assertIn(post.splitlines()[0], sent)
        self.assertLess(sent.index(post.splitlines()[0]), sent.index("confirm --spec"))
        self.assertEqual(sent.count(post.splitlines()[0]), 1)

    def test_the_first_line_is_short_and_the_post_is_in_the_form_ai_most_accepts(self):
        self.build(PLAN.replace("# Plan: move the app", "# Plan: " + "move the app and " * 30))
        post, _ = self.md()
        self.assertLessEqual(len(post.splitlines()[0]), 200)
        self.assertIsNone(form.problem(post), form.problem(post))
        self.assertTrue(post.startswith("**Playbook"))
        self.assertIn("`move`", post.splitlines()[0])

    def test_every_step_with_who_done_when_and_if_not_in_order(self):
        self.build()
        post, _ = self.md()
        a, b, c = (post.index(x) for x in ("`0100-preflight`", "`0200-signoff`", "`0900-undo`"))
        self.assertLess(a, b)
        self.assertLess(b, c)
        self.assertIn("builder", post)
        self.assertIn("alice", post)
        self.assertIn("exits 0", post)  # done when
        self.assertIn("**Done when:**", post)
        self.assertIn("**If not:**", post)
        self.assertRegex(post, r"\*\*If not:\*\* run `?0900-undo")
        self.assertIn("stop", post)
        self.assertIn("**Do:**", post)
        self.assertIn("mover verify host-b", post)  # the expanded text, not the placeholder
        self.assertNotIn("${NEW}", post)

    def test_the_values_of_the_case_are_listed_and_a_secret_shows_as_secret_everywhere(self):
        self.build()
        post, spec = self.md()
        self.assertIn("**Values", post)
        self.assertRegex(post, r"`NEW` — `host-b`")
        self.assertRegex(post, r"`API_TOKEN` — \(secret\)")
        self.assertNotIn("tok-9f8e7d6c5b4a", post)  # not in the values, and not in the step that the value was put into
        self.assertIn("(secret)", post.split("**Do:**", 1)[1].splitlines()[0] + post)
        self.assertNotIn("tok-9f8e7d6c5b4a", json.dumps(spec))
        self.assertNotIn("tok-9f8e7d6c5b4a", self.sent())

    def test_a_secret_is_masked_when_the_step_text_is_a_fenced_block_too(self):
        self.build(PLAN.replace("with the token ${API_TOKEN} and read", "with the token ${API_TOKEN}\n           and *read* it"))
        post, _ = self.md()
        self.assertNotIn("tok-9f8e7d6c5b4a", post)
        self.assertIn("(secret)", post)

    def test_the_link_is_the_last_line_of_the_post_and_of_the_card(self):
        self.build()
        post, spec = self.md()
        link = plan_md.web_link(config.load(), self.concept)
        self.assertRegex(link, r"^https://git\.example\.org/team/workspace/blob/[0-9a-f]{40}/plans/move/plan\.md$")
        self.assertEqual(post.splitlines()[-1].split(" ")[-1], link)
        self.assertTrue(spec["why"].endswith(link), spec["why"])
        self.assertEqual(rules.check(spec), [])

    def test_a_plan_file_with_an_uncommitted_change_has_no_link_in_the_post_or_on_the_card(self):
        self.build()
        self.write(self.concept, PLAN + "\n")
        post, spec = self.md()
        self.assertNotIn("http", post)
        self.assertNotIn("http", spec["why"])
        self.assertNotIn("/blob/", post)

    def test_a_plan_in_no_repository_has_the_post_and_no_link(self):
        ps.write("delivery", __import__("test_plan").EXAMPLE)
        ps.append("delivery", {"ev": "thread", "root": "t" * 26, "sha": "x"})
        self.aimost(0, known={})
        rc, out, err = pb("show", "delivery", "--card")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("**Playbook", out)
        self.assertNotIn("/blob/", out)
        self.assertNotIn("The plan at this version", out)

    def test_a_secret_in_the_goal_or_the_title_never_reaches_the_card_or_the_post(self):
        self.build(PLAN.replace("Goal: the app runs on ${NEW}", "Goal: the app runs on ${NEW} with ${API_TOKEN}")
                   .replace("# Plan: move the app", "# Plan: move the app ${API_TOKEN}"))
        post, spec = self.md()
        for text in (post, json.dumps(spec), self.sent()):
            self.assertNotIn("tok-9f8e7d6c5b4a", text)
        self.assertIn("(secret)", spec["do"])
        self.assertIn("(secret)", spec["why"])

    def test_a_link_too_long_for_the_card_is_left_off_the_card_and_stays_in_the_post(self):
        deep = "/".join(["segment-%d-of-a-long-folder-name" % i for i in range(5)])
        self.concept = os.path.join(self.repo, deep, "plan.md")
        self.values = os.path.join(self.repo, deep, "runs", "c1", "values.env")
        self.build()
        post, spec = self.md()
        link = plan_md.web_link(config.load(), self.concept)
        self.assertTrue(250 < len(plan_md.link_lines(config.load(), self.concept)[0]) < 300)  # too long to leave the words room
        self.assertNotIn("/blob/", spec["why"])
        self.assertTrue(spec["why"].startswith("the app runs on host-b Approvers: alice"), spec["why"])  # the words stay whole
        self.assertLessEqual(len(spec["why"]), 300)
        self.assertEqual(rules.check(spec), [])
        self.assertTrue(post.endswith(link))

    def test_the_card_is_short_and_its_words_say_where_the_steps_are(self):
        self.build()
        _, spec = self.md()
        self.assertEqual(rules.check(spec), [])
        self.assertTrue(spec["do"].startswith("agree to playbook move @"), spec["do"])
        self.assertEqual(len(spec["steps"]), 1, spec["steps"])
        self.assertIn("post above", spec["steps"][0])
        self.assertNotIn("0100-preflight", json.dumps(spec))
        self.assertLessEqual(len(json.dumps(spec)), 1200)

    def test_a_long_plan_is_cut_at_a_step_boundary_with_the_link(self):
        steps = "\n".join("step %04d-s%d\n  who:     builder\n  say:     step number %d\n  do       %s\n  ensure   `mover verify %d` exits 0\n  else     stop\n"
                          % (100 + i, i, i, "work " * 150, i) for i in range(60))
        text = PLAN.split("```plan\n")[0] + "```plan\n" + steps + "```\n"
        self.build(text.replace("${API_TOKEN}", "x"), VALS.replace("API_TOKEN=tok-9f8e7d6c5b4a\n", ""), name="long")
        posts, _ = self.shown("long")
        (post,) = [p for p in posts if p.startswith("**Playbook")]
        link = plan_md.web_link(config.load(), self.concept)
        self.assertTrue(link)
        self.assertLessEqual(len(post), 15000)
        self.assertIsNone(form.problem(post), form.problem(post))
        last = post.splitlines()[-1]
        self.assertTrue(last.startswith("… the rest is in the full plan"), last)
        self.assertTrue(last.endswith(link), last)
        shown = re.findall(r"^\*\*Step `(\d{4}-s\d+)`", post, re.M)
        self.assertTrue(0 < len(shown) < 60, len(shown))
        self.assertEqual(shown, ["%04d-s%d" % (100 + i, i) for i in range(len(shown))])  # whole steps, in order, no half step
        for n in shown:  # every step shown is shown to its end: its if-not line is there
            body = post.split("`%s`" % n, 1)[1].split("**Step `", 1)[0]
            self.assertIn("**If not:**", body, n)
        self.assertEqual(post.count("**If not:**"), len(shown))

    def test_a_cut_without_a_link_says_the_path_is_not_shown_and_names_no_path(self):
        steps = "\n".join("step %04d-s%d\n  who:     builder\n  say:     step number %d\n  do       %s\n  ensure   `mover verify %d` exits 0\n  else     stop\n"
                          % (100 + i, i, i, "work " * 150, i) for i in range(60))
        text = PLAN.split("```plan\n")[0] + "```plan\n" + steps + "```\n"
        self.build(text.replace("${API_TOKEN}", "x"), VALS.replace("API_TOKEN=tok-9f8e7d6c5b4a\n", ""), name="long", commit=False)
        posts, _ = self.shown("long")
        (post,) = [p for p in posts if p.startswith("**Playbook")]
        last = post.splitlines()[-1]
        self.assertTrue(last.startswith("… the rest is in the full plan"), last)
        self.assertIn("path", last)
        self.assertNotIn("http", last)
        self.assertNotIn(self.repo, post)
        self.assertNotIn("plans/move", post)

    def test_the_post_is_sent_again_only_when_it_changed(self):
        self.build()
        self.assertEqual(pb("ask", "move")[0], 0)
        first = self.sent().count("**Playbook")
        self.assertEqual(pb("ask", "move")[0], 0)
        self.assertEqual(self.sent().count("**Playbook"), first)

    def test_the_post_of_a_plan_whose_step_has_a_command_keeps_its_words(self):
        self.build(PLAN.replace("and read the answer", "and read the answer; then run `rm -rf /tmp/x` && echo *.log"))
        post, spec = self.md()
        self.assertIn("rm -rf /tmp/x", post)
        self.assertIn("*.log", post)
        self.assertEqual(rules.check(spec), [])


class SharedCard(Shared):
    """The card of a shared playbook: the post before it, the command block as it was, the file link beside the page link."""

    def commit(self, remote="git@git.example.org:team/workspace.git"):
        git(self.repo, "remote", "add", "origin", remote)
        git(self.repo, "add", "-A")
        git(self.repo, "commit", "-q", "-m", "plan")

    def ask(self):
        state, digest, line = self.server()
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "version": 1, "digest": digest, "agreed_by": "alice", "agreed_at": 1})}
        self.aimost(**self.routes(state, ok, confirm_stdout=self.pressed()))
        rc, out, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        sent = self.sent()
        spec = json.loads(sent.split("confirm --spec -", 1)[1].split("\n", 2)[1])
        return sent, spec, line

    def test_the_post_comes_before_the_card_and_the_command_block_is_the_servers_line_byte_for_byte(self):
        self.commit()
        sent, spec, line = self.ask()
        self.assertEqual(spec["commands"], [line])
        self.assertLess(sent.index("**Playbook `app-to-b`"), sent.index("confirm --spec"))
        self.assertIn("post --thread abcdefghijklmnopqrstuvwxyz", sent)
        self.assertEqual(rules.check(spec), [])
        self.assertEqual(spec["do"], "agree to playbook app-to-b, version 1")

    def test_the_file_link_is_beside_the_page_link_and_ends_the_card(self):
        self.commit()
        sent, spec, _ = self.ask()
        link = plan_md.web_link(config.load(), self.concept_file())
        self.assertRegex(link, r"^https://git\.example\.org/team/workspace/blob/[0-9a-f]{40}/work-plans/move/plan\.md$")
        self.assertIn("/plug/ai-playbooks/app-to-b", spec["why"])
        self.assertTrue(spec["why"].endswith(link), spec["why"])
        post = sent.split("confirm --spec")[0]
        self.assertTrue(post.rstrip().endswith(link), post[-200:])

    def test_without_a_committed_plan_there_is_no_link_and_the_page_stays(self):
        sent, spec, _ = self.ask()
        self.assertNotIn("/blob/", spec["why"])
        self.assertIn("/plug/ai-playbooks/app-to-b", spec["why"])
        self.assertIn("**Playbook `app-to-b`", sent)

    def concept_file(self):
        return os.path.join(self.dir, "plan.md")

    def test_a_failed_post_does_not_stop_the_card(self):
        self.commit()
        state, digest, line = self.server()
        self.aimost(rc=1, **self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice", "user_id": "u1"})))
        rc, out, err = pb("ask", "app-to-b")
        self.assertIn("post did not reach", err)
        self.assertIn("confirm --spec", self.sent())


class Escape(unittest.TestCase):
    def test_markdown_marks_outside_code_are_escaped_and_code_stays(self):
        self.assertEqual(plan_md.escape("a_b *c* `d_e *f*` <g> [h](i) | #"), "a\\_b \\*c\\* `d_e *f*` \\<g\\> \\[h\\](i) \\| \\#")

    def test_an_unbalanced_back_tick_is_escaped(self):
        self.assertEqual(plan_md.escape("a ` b"), "a \\` b")


if __name__ == "__main__":
    unittest.main()
