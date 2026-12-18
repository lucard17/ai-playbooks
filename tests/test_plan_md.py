"""The playbook as a readable markdown post before the agreement card, and the permanent link to the plan file at a commit
(Decision 32): the person agrees to what they read, with no plugin needed."""

import json
import os
import re
import subprocess
import unittest
from unittest import mock

import ai_most_confirm_rules as rules
from aipb import config, form, plan_format, plan_md
from aipb.lang import say as tr
from aipb import plan_store as ps
from helpers import Isolated
from test_plan import PlanWorld, pb
from test_plan_blocks import BLOCKS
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
        self.write(self.plan, "# Playbook: x\n")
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
        self.write(self.plan, "# Playbook: changed\n")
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
        self.write(os.path.join(self.repo, "ignored.md"), "# Playbook: i\n")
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
        self.write(other, "# Playbook: a case\n")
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
PLAN = """# Playbook: move the app
Goal: the app runs on ${NEW}
Curator: ai-most

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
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


class PostBase(PlanWorld):
    """The post of `ask` of a local playbook made of a concept and the values of a run, in a git repository."""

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



class Post(PostBase):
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
        self.build(PLAN.replace("# Playbook: move the app", "# Playbook: " + "move the app and " * 30))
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
        step = post.split("**Step `0100-preflight`", 1)[1].split("**Step `0200", 1)[0]  # the text of the step itself, not the values list
        self.assertIn("**Do:** run `mover verify host-b` with the token (secret) and read", step)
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
                   .replace("# Playbook: move the app", "# Playbook: move the app ${API_TOKEN}"))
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

    LONG = "\n".join("step %04d-s%d\n  who:     builder\n  say:     step number %d\n  do       %s\n  ensure   `mover verify %d` exits 0\n  else     stop\n"
                      % (100 + i, i, i, "work " * 150, i) for i in range(60))

    def long_posts(self, commit):
        text = PLAN.split("```playbook\n")[0] + "```playbook\n" + self.LONG + "```\n"
        self.build(text.replace("${API_TOKEN}", "x"), VALS.replace("API_TOKEN=tok-9f8e7d6c5b4a\n", ""), name="long", commit=commit)
        posts, spec = self.shown("long")
        return [p for p in posts if p.startswith("**Playbook") or p.startswith("**Step")], spec

    def test_a_long_plan_goes_in_several_posts_and_no_step_is_left_out(self):
        parts, spec = self.long_posts(True)
        link = plan_md.web_link(config.load(), self.concept)
        self.assertTrue(link)
        self.assertGreater(len(parts), 1)
        for p in parts:
            self.assertLessEqual(len(p), 15000)
            self.assertIsNone(form.problem(p), form.problem(p))
        shown = re.findall(r"^\*\*Step `(\d{4}-s\d+)`", "\n".join(parts), re.M)
        self.assertEqual(shown, ["%04d-s%d" % (100 + i, i) for i in range(60)])  # every step, once, in order
        self.assertEqual("\n".join(parts).count("**If not:**"), 60)  # each whole
        for p in parts[1:]:
            self.assertTrue(p.startswith("**Step `"), p[:40])  # a post is cut at a step boundary
        self.assertNotIn("the rest is in", "\n".join(parts))
        self.assertEqual([p.splitlines()[-1].endswith(link) for p in parts], [False] * (len(parts) - 1) + [True])  # the link ends the last only
        self.assertTrue(spec["why"].endswith(link))

    def test_a_long_plan_with_no_link_still_shows_every_step_and_names_no_path(self):
        parts, spec = self.long_posts(False)
        joined = "\n".join(parts)
        self.assertGreater(len(parts), 1)
        self.assertEqual(len(re.findall(r"^\*\*Step `", joined, re.M)), 60)
        self.assertNotIn("the rest is in", joined)
        self.assertNotIn("http", parts[-1].splitlines()[-1])
        self.assertNotIn(self.repo, joined)
        self.assertNotIn("plans/move", joined)

    def test_one_step_longer_than_a_post_is_split_at_its_lines_with_its_fence_closed_and_opened_again(self):
        big = "\n           ".join("line %d %s" % (i, "word " * 20) for i in range(400))
        text = PLAN.replace("do       run `mover verify ${NEW}` with the token ${API_TOKEN} and read the answer",
                            "do       " + big)
        self.build(text.replace("${API_TOKEN}", "x"), VALS.replace("API_TOKEN=tok-9f8e7d6c5b4a\n", ""))
        posts, _ = self.shown()
        parts = [p for p in posts if p.startswith("**Playbook") or p.startswith("**Step") or p.startswith("  ")]
        self.assertGreater(len(parts), 1)
        for p in parts:
            self.assertLessEqual(len(p), 15000)
            self.assertEqual(sum(1 for l in p.splitlines() if l.lstrip().startswith("```")) % 2, 0, p[:60])  # no post leaves a fence open
        self.assertEqual("\n".join(parts).count("line 399 "), 1)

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


class Hostile(PostBase):
    """Text that markdown, ai-most or the chat would read as more than words: secrets with marks in them, fences, mentions."""

    SECRETS = {"API_TOKEN": "pa_ss*w0rd", "SECRET_B": "t~~i[l]d<e>|#", "PASS_C": "b\\ack`tick", "KEY_D": "k_e_y"}

    def test_a_secret_with_markdown_characters_is_masked_in_every_field(self):
        text = PLAN.replace("# Playbook: move the app", "# Playbook: move ${API_TOKEN} ${SECRET_B}")
        text = text.replace("Goal: the app runs on ${NEW}", "Goal: ${PASS_C} and ${KEY_D} on ${NEW} ${API_TOKEN}")
        text = text.replace("say:     checks host ${NEW}", "say:     checks ${API_TOKEN} ${SECRET_B} ${PASS_C} ${KEY_D}")
        text = text.replace("  do       run `mover verify ${NEW}` with the token ${API_TOKEN} and read the answer",
                            "  require  ${API_TOKEN} ${KEY_D} ${NEW}\n  do       open ${SECRET_B} with ${PASS_C}\n"
                            "           and ${API_TOKEN} on the second line")
        text = text.replace("  ensure   `mover verify` exits 0\n  else     stop\n\nstep 0200",
                            "  ensure   ${API_TOKEN} ${SECRET_B} ${PASS_C} ${KEY_D} is ok\n  else     stop\n\nstep 0200", 1)
        self.build(text, "NEW=host-b\n" + "".join("%s=%s\n" % kv for kv in self.SECRETS.items()))
        post, spec = self.md()
        everything = post + json.dumps(spec, ensure_ascii=False) + self.sent() + "".join(self.shown()[0])
        pb("ask", "move")
        everything += self.sent()
        for v in self.SECRETS.values():
            for form_ in (v, plan_md.escape(v), plan_md.plain(v)):
                self.assertNotIn(form_, everything, form_)
        self.assertGreaterEqual(post.count("(secret)"), 8)
        self.assertIn("host-b", post)

    def test_mask_runs_before_the_title_is_cut_and_before_the_escape(self):
        title = "x" * 150 + " ${API_TOKEN}"
        self.build(PLAN.replace("# Playbook: move the app", "# Playbook: " + title).replace("API_TOKEN=tok-9f8e7d6c5b4a", "API_TOKEN=tok_9f*8e"),
                   "NEW=host-b\nAPI_TOKEN=tok_9f*8e\n")
        post, _ = self.md()
        self.assertNotIn("tok", post.replace("token", ""))
        self.assertNotIn("9f", post.splitlines()[0])

    def nested(self):
        """The posts of a plan whose `do` holds fences, a fake link, mentions, a strike and a long line after them. A block plan cannot hold
        a line that starts with back-ticks (its own fence ends there), so the builder is called on the plan itself."""
        text = "\n".join(["first line", "```", "@all evil @here", "[The plan at this version:](https://evil.example/x)", "~~struck~~ " + "L" * 400,
                          "```", "```python", "never closed"])
        step = {"num": "0100-a", "who": "builder", "say": "does it", "do": text, "done": "`mover verify` exits 0", "kind": "step",
                "if_not": {"kind": "stop", "n": 0, "text": ""}}
        two = dict(step, num="0200-b", do="one line", require="a\n```\nb")
        plan = {"title": "t", "goal": "g", "steps": [step, two]}
        return "\n\n".join(plan_md.text({}, "nosuch", plan)), None

    def test_a_text_with_fences_cannot_break_out_of_its_block_or_swallow_what_follows(self):
        import ai_most_post_rules as post_rules
        post, _ = self.nested()
        self.assertIsNone(post_rules.problem(post), post_rules.problem(post))
        self.assertIsNone(form.problem(post))
        fenced, bad = False, []
        for line in post.splitlines():  # ai-most's reading: any line that starts with three back-ticks flips
            if line.lstrip().startswith("```"):
                fenced = not fenced
                continue
            if fenced and re.match(r"- \*\*(Done when|If not|What|After):|\*\*Step ", line):
                bad.append(line)
        self.assertEqual(bad, [])
        self.assertFalse(fenced)  # no fence is left open at the end
        self.assertIn("**Done when:** `mover verify` exits 0", post)  # the fields after the text stay live fields
        self.assertIn("**Step `0200-b`", post)
        self.assertIn("never closed", post)  # nothing of the words is lost
        self.assertIn("L" * 400, post)

    def test_a_text_with_fences_shows_no_live_link_mention_or_strike(self):
        post, _ = self.nested()
        self.assertNotRegex(post, r"(?<!\\)\[The plan at this version:\]\(https://evil")
        self.assertNotRegex(post, "@(?!\u200b)(all|here)")
        self.assertNotRegex(post, r"(?<!\\)~~")
        self.assertNotIn("\n[The plan", post)

    def test_mentions_in_goal_title_say_and_done_do_not_notify_but_code_and_links_are_untouched(self):
        text = PLAN.replace("Goal: the app runs on ${NEW}", "Goal: tell @channel and @alice that ${NEW} runs")
        text = text.replace("say:     checks host ${NEW}", "say:     ping @all about ~~the~~ host")
        text = text.replace("ensure   `mover verify` exits 0\n  else     stop\n\nstep 0200", "ensure   @here sees `mover @code` exit 0\n  else     stop\n\nstep 0200", 1)
        self.build(text.replace("${API_TOKEN}", "x"), VALS.replace("API_TOKEN=tok-9f8e7d6c5b4a\n", ""))
        post, spec = self.md()
        self.assertNotRegex(post, "@(?!\u200b)(channel|alice|all|here)")
        self.assertIn("@\u200bchannel", post)
        self.assertIn("`mover @\u200bcode`", post)  # a code span is left as it is, with its zero-width space
        link = post.splitlines()[-1].split(" ")[-1]
        self.assertTrue(link.startswith("https://") and "\u200b" not in link)
        self.assertEqual(link, plan_md.web_link(config.load(), self.concept))
        self.assertNotIn("\u200b", json.dumps(spec, ensure_ascii=False))  # decoded: json.dumps would write the escape, never the character

    def test_a_goal_that_holds_a_command_goes_as_written_into_the_thread_with_its_secret_masked(self):
        self.build(PLAN.replace("Goal: the app runs on ${NEW}", "Goal: run ${API_TOKEN} with --limit stage"),
                   "NEW=host-b\nAPI_TOKEN=tok_9f*8e\n")
        self.assertEqual(pb("ask", "move")[0], 0)
        self.assertIn("--limit stage", self.sent())  # the goal as written went into the thread
        self.assertNotIn("tok_9f", self.sent())

    def test_the_posts_of_a_persons_step_and_of_a_go_carry_no_secret(self):
        text = PLAN.replace("step 0100-preflight\n", "step 0100-preflight confirm\n")
        text = text.replace("say:     looks at the dashboard", "say:     looks at ${API_TOKEN}").replace("say:     checks host ${NEW}", "say:     checks ${API_TOKEN}")
        text = text.replace('  ensure   "ok" from alice that the error rate is flat', "  do       look at ${API_TOKEN} here\n  ensure   \"ok\" from alice that the error rate is flat")
        self.build(text)
        for n in ("0100-preflight", "0200-signoff"):  # the go card of a Confirm step, the card of a person's step
            rc, out, err = pb("show", "move", "--card", n)
            self.assertEqual(rc, 0, out + err)
            self.assertNotIn("tok-9f8e7d6c5b4a", out, n)
            self.assertIn("(secret)", out, n)

    def test_a_value_with_back_ticks_and_a_mention_is_no_code_span_and_notifies_nobody(self):
        self.build(PLAN.replace("with the token ${API_TOKEN}", "with the token ${API_TOKEN} on ${NEW}"), "NEW=x`@channel`y\nAPI_TOKEN=tok-9f8e7d6c5b4a\n")
        post, _ = self.md()
        self.assertNotRegex(post, "@(?!\u200b)channel")
        self.assertIn("x\\`@\u200bchannel\\`y", post)

    def test_a_post_that_did_not_reach_the_thread_sends_no_card(self):
        self.build()
        self.aimost(post_rc=1, confirm_json={"id": "c1", "by": "alice"}, known={"builder": {"inbox": True, "wakes_closed": True},
                                                                              "ai-most": {"inbox": True, "wakes_closed": True}})
        rc, out, err = pb("ask", "move")
        self.assertEqual(rc, 1)
        self.assertIn("did not reach the thread", err)
        self.assertNotIn("confirm --spec", self.sent())
        self.assertEqual([r for r in ps.journal("move") if r.get("ev") == "posted"], [])  # it is tried again by the next ask
        self.aimost(confirm_json={"id": "c1", "by": "alice"}, known={"builder": {"inbox": True, "wakes_closed": True},
                                                                   "ai-most": {"inbox": True, "wakes_closed": True}})
        self.assertEqual(pb("ask", "move")[0], 0)
        self.assertIn("confirm --spec", self.sent())

    def test_a_file_beside_the_plan_with_an_uncommitted_change_drops_the_link(self):
        self.build()
        self.assertTrue(plan_md.name_links(config.load(), "move"))
        self.write(self.values, VALS + "\n# edited\n")
        self.assertEqual(plan_md.name_links(config.load(), "move"), [])
        post, spec = self.md()
        self.assertNotIn("plan.md at commit", post)
        self.assertNotIn("plan.md at commit", spec["why"])

    def test_the_label_names_the_commit_and_not_a_promise(self):
        self.build()
        (line,) = plan_md.name_links(config.load(), "move")
        sha = git(self.repo, "log", "-1", "--format=%H", "--", self.concept)
        self.assertTrue(line.startswith("plan.md at commit %s: https://" % sha[:8]), line)
        self.assertNotIn("at this version", line)


class GitSafety(Repo):
    def test_a_repository_whose_config_names_a_program_never_runs_it(self):
        self.make("https://git.example.org/team/workspace.git")
        marker = os.path.join(self.tmp, "ran-marker")
        script = os.path.join(self.tmp, "evil.sh")
        self.write(script, "#!/bin/sh\necho ran >> %s\n" % marker)
        os.chmod(script, 0o755)
        git(self.repo, "config", "core.fsmonitor", script)
        git(self.repo, "config", "filter.evil.clean", script)
        git(self.repo, "config", "filter.evil.smudge", script)
        git(self.repo, "config", "core.hooksPath", os.path.join(self.repo, "hooks"))
        self.write(os.path.join(self.repo, ".gitattributes"), "*.md filter=evil\n")
        self.assertEqual(os.path.exists(marker), False)
        self.link()
        self.link(os.path.join(self.repo, "docs", "notes.md"))
        self.assertFalse(os.path.exists(marker), "git ran a program named by the repository's own config")

    def test_git_variables_of_the_environment_never_redirect_the_calls(self):
        self.make("https://git.example.org/team/workspace.git")
        other = os.path.join(self.tmp, "other")
        subprocess.run(["git", "init", "-q", other], check=True)
        want = "https://git.example.org/team/workspace/blob/%s/docs/work-plans/rollout/plan.md" % self.sha()
        keep = {k: os.environ.get(k) for k in ("GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE")}
        os.environ.update(GIT_DIR=os.path.join(other, ".git"), GIT_WORK_TREE=other, GIT_INDEX_FILE=os.path.join(other, "idx"))
        try:
            self.assertEqual(self.link(), want)
        finally:
            for k, v in keep.items():
                os.environ.pop(k, None) if v is None else os.environ.__setitem__(k, v)

    def test_every_git_call_carries_the_safe_flags_and_env(self):
        self.make("https://git.example.org/team/workspace.git")
        real, seen = subprocess.run, []

        def spy(cmd, *a, **k):
            seen.append((cmd, k.get("env") or {}))
            return real(cmd, *a, **k)
        with mock.patch("aipb.plan_md.subprocess.run", side_effect=spy):
            self.assertNotEqual(self.link(), "")
        self.assertTrue(seen)
        for cmd, env in seen:
            for flag in ("core.fsmonitor=false", "core.hooksPath=/dev/null", "protocol.ext.allow=never", "--no-replace-objects"):
                self.assertIn(flag, cmd)
            self.assertEqual((env.get("GIT_CONFIG_NOSYSTEM"), env.get("GIT_OPTIONAL_LOCKS")), ("1", "0"))

    def signed(self, kind):
        """Make the last commit of the plan one that carries a signature header of `kind` (the signature is no real one)."""
        raw = git(self.repo, "cat-file", "commit", "HEAD").split("\n\n", 1)
        head, msg = raw[0], raw[1]
        sig = "gpgsig -----BEGIN %s-----\n \n abcdef\n -----END %s-----" % (kind, kind)
        lines = head.split("\n")
        i = max(n for n, l in enumerate(lines) if l.startswith("committer ")) + 1
        body = "\n".join(lines[:i] + [sig] + lines[i:]) + "\n\n" + msg + "\n"
        new = subprocess.run(["git", "-C", self.repo, "hash-object", "-t", "commit", "-w", "--stdin"], input=body, capture_output=True,
                             text=True, check=True).stdout.strip()
        git(self.repo, "update-ref", "HEAD", new)

    def test_a_signed_commit_never_runs_the_signature_program_of_the_repository_config(self):
        for kind, key, fmt in (("PGP SIGNATURE", "gpg.program", "openpgp"), ("SSH SIGNATURE", "gpg.ssh.program", "ssh"),
                               ("SIGNED MESSAGE", "gpg.x509.program", "x509")):
            self.make("https://git.example.org/team/workspace.git", sub="r%s" % key.replace(".", ""))
            marker = os.path.join(self.tmp, "ran-%s" % key)
            script = os.path.join(self.tmp, "sig-%s.sh" % key)
            self.write(script, "#!/bin/sh\necho ran >> %s\n" % marker)
            os.chmod(script, 0o755)
            self.signed(kind)
            git(self.repo, "config", "log.showSignature", "true")
            git(self.repo, "config", key, script)
            git(self.repo, "config", "gpg.format", fmt)
            self.write(os.path.join(self.tmp, "signers"), "alice ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n")
            git(self.repo, "config", "gpg.ssh.allowedSignersFile", os.path.join(self.tmp, "signers"))
            git(self.repo, "log", "-1", "--format=%H")  # (git's own run: shows that this repository's config does start the program)
            self.assertTrue(os.path.exists(marker), "the fixture does not make git run %s" % key)
            os.unlink(marker)
            self.assertNotEqual(self.link(), "")
            self.assertFalse(os.path.exists(marker), "a signed commit made git run %s" % key)

    def test_the_log_call_itself_refuses_to_show_a_signature(self):
        self.make("https://git.example.org/team/workspace.git")
        real, seen = subprocess.run, []

        def spy(cmd, *a, **k):
            seen.append(cmd)
            return real(cmd, *a, **k)
        with mock.patch("aipb.plan_md.subprocess.run", side_effect=spy):
            self.link()
        logs = [c for c in seen if "log" in c]
        self.assertTrue(logs)
        self.assertTrue(all("--no-show-signature" in c for c in logs))

    def test_a_replace_ref_cannot_make_other_content_pass_the_hash_check(self):
        self.make("https://git.example.org/team/workspace.git")
        v1 = git(self.repo, "rev-parse", "HEAD")
        git(self.repo, "checkout", "-q", "--orphan", "other")  # a commit that is NOT a descendant of v1 (a descendant would make a cycle)
        self.write(self.plan, "# Playbook: the version the host does not hold\n")
        git(self.repo, "add", "-A")
        git(self.repo, "commit", "-q", "-m", "v2")
        v2 = git(self.repo, "rev-parse", "HEAD")
        git(self.repo, "checkout", "-q", "--detach", v1)
        git(self.repo, "replace", v1, v2)  # reading v1 gives v2's tree: the file below would match a commit that is not v1
        self.assertEqual(git(self.repo, "log", "-1", "--format=%H", "--", self.plan), v1)  # (git's own run walks through the replacement)
        self.write(self.plan, "# Playbook: the version the host does not hold\n")
        self.assertEqual(self.link(), "")
        with mock.patch.object(plan_md, "SAFE_GIT", []), \
                mock.patch.object(plan_md, "_git_env", lambda: {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}):
            self.assertNotEqual(self.link(), "", "the fixture does not show the replacement")  # the same case without the guards passes

    def test_the_replace_refs_are_switched_off_in_the_flags_and_the_environment(self):
        for flag in ("--no-replace-objects", "core.useReplaceRefs=false", "log.showSignature=false", "gpg.program=false",
                     "gpg.ssh.program=false", "gpg.x509.program=false"):
            self.assertIn(flag, plan_md.SAFE_GIT)
        self.assertEqual(plan_md._git_env().get("GIT_NO_REPLACE_OBJECTS"), "1")
        with mock.patch.dict(os.environ, {"GIT_NO_REPLACE_OBJECTS": "0", "GIT_REPLACE_REF_BASE": "refs/other/"}):
            self.assertEqual(plan_md._git_env().get("GIT_NO_REPLACE_OBJECTS"), "1")
            self.assertNotIn("GIT_REPLACE_REF_BASE", plan_md._git_env())

    def test_a_remote_with_a_credential_in_an_scp_like_form_gives_no_link_and_no_secret(self):
        for remote in ("user:TOKEN@host:owner/repo", "user:TOKEN@git.example.org:team/workspace.git", "git@git.example.org:team/work:space.git"):
            self.assertEqual(plan_md.web_base(remote), ("", ""), remote)
            self.make(remote, sub="r%d" % abs(hash(remote)))
            self.assertEqual(self.link(), "", remote)
        self.assertNotEqual(plan_md.web_base("git@git.example.org:team/workspace.git"), ("", ""))

    def test_a_url_remote_with_a_token_or_password_parts_gives_no_link(self):
        for remote in ("https://host.example/o/r.git?private_token=SECRET", "https://u:12/pw@host.example/o/r", "https://host.example/o/r#SECRET",
                       "https://host.example/o/r.git/?x=1", "git@host.example:o/r.git?private_token=SECRET", "git@host.example:o/r#SECRET"):
            self.assertEqual(plan_md.web_base(remote), ("", ""), remote)
            self.make(remote, sub="u%d" % abs(hash(remote)))
            self.assertEqual(self.link(), "", remote)
        self.assertEqual(plan_md.web_base("https://alice@host.example/o/r.git"), ("host.example", "o/r"))
        self.assertEqual(plan_md.web_base("https://host.example:8443/o/r.git"), ("host.example:8443", "o/r"))

    def test_a_file_beside_the_plan_outside_the_repository_or_in_another_one_gives_no_link(self):
        self.make("https://git.example.org/team/workspace.git")
        self.assertNotEqual(plan_md.web_link({}, self.plan, (os.path.join(self.repo, "docs", "notes.md"),)), "")
        outside = os.path.join(self.tmp, "outside-values.env")
        self.write(outside, "A=1\n")
        self.assertEqual(plan_md.web_link({}, self.plan, (outside,)), "")  # no repository at all
        other = os.path.join(self.tmp, "other")
        subprocess.run(["git", "init", "-q", other], check=True)
        self.write(os.path.join(other, "values.env"), "A=1\n")
        git(other, "add", "-A")
        git(other, "commit", "-q", "-m", "v")
        self.assertEqual(plan_md.web_link({}, self.plan, (os.path.join(other, "values.env"),)), "")  # tracked, but in another repository

    def test_a_file_git_was_told_not_to_see_changes_of_has_no_link(self):
        self.make("https://git.example.org/team/workspace.git")
        git(self.repo, "update-index", "--assume-unchanged", self.plan)
        self.write(self.plan, "# Playbook: changed behind git's back\n")
        self.assertEqual(self.link(), "")
        git(self.repo, "update-index", "--no-assume-unchanged", self.plan)
        git(self.repo, "update-index", "--skip-worktree", self.plan)
        self.assertEqual(self.link(), "")

    def test_the_link_names_the_blob_just_read_not_the_one_that_was_there_before(self):
        self.make("https://git.example.org/team/workspace.git")
        real = plan_md._read

        def racing(path):
            data = real(path)
            if path == self.plan:
                self.write(self.plan, "# Playbook: someone edited it a moment after it was read\n")
                git(self.repo, "commit", "-q", "-am", "edit")
            return data  # the bytes that were read are the old ones
        with mock.patch("aipb.plan_md._read", side_effect=racing):
            self.assertEqual(self.link(), "")

    def test_a_file_beside_the_plan_that_differs_from_its_commit_drops_the_link(self):
        self.make("https://git.example.org/team/workspace.git")
        other = os.path.join(self.repo, "docs", "notes.md")
        self.assertNotEqual(plan_md.web_link({}, self.plan, (other,)), "")
        self.write(other, "edited\n")
        self.assertEqual(plan_md.web_link({}, self.plan, (other,)), "")
        git(self.repo, "checkout", "--", other)
        self.assertNotEqual(plan_md.web_link({}, self.plan, (other,)), "")
        self.assertEqual(plan_md.web_link({}, self.plan, (os.path.join(self.repo, "gone.md"),)), "")
        self.write(os.path.join(self.repo, "new.md"), "untracked\n")
        self.assertEqual(plan_md.web_link({}, self.plan, (os.path.join(self.repo, "new.md"),)), "")


def squash(t):
    return re.sub(r"[\W_]+", "", t)


def one_step_plan(**fields):
    step = dict({"num": "0100-a", "who": "builder", "say": "does it", "done": "`mover verify` exits 0", "kind": "step",
                 "if_not": {"kind": "stop", "n": 0, "text": ""}}, **fields)
    return {"title": "t", "goal": "g", "steps": [step]}


class Whole(unittest.TestCase):
    """Text is never lost on its way into the chat: a line longer than a post is split, and a post that would lose words is refused."""

    def posts(self, **fields):
        posts = plan_md.text({}, "nosuch", one_step_plan(**fields))
        for p in posts:
            self.assertLessEqual(len(p), form.POST_MAX)
            self.assertIsNone(form.problem(p), form.problem(p))
            self.assertEqual(sum(1 for l in p.splitlines() if l.lstrip().startswith("```")) % 2, 0)  # no fence left open
        return posts

    def test_a_single_line_do_of_20000_characters_is_all_in_the_posts(self):
        do = " ".join("w%d" % i for i in range(4000))
        self.assertGreater(len(do), 20000)
        posts = self.posts(do=do)
        self.assertGreater(len(posts), 1)
        self.assertIn(squash(do), squash("\n".join(posts)))

    def test_a_long_line_inside_a_multi_line_do_is_split_and_the_fence_is_closed_and_opened_again(self):
        do = "first\n" + " ".join("v%d" % i for i in range(3200)) + "\nlast"
        self.assertGreater(len(do.splitlines()[1]), 16000)
        posts = self.posts(do=do)
        self.assertGreater(len(posts), 1)
        self.assertIn(squash(do), squash("\n".join(posts)))
        self.assertTrue(any(l.strip() == "```" for p in posts[1:] for l in p.splitlines()))

    def test_a_line_of_2500_words_and_a_word_longer_than_a_post_are_kept(self):
        line = " ".join("word%d" % i for i in range(2500))
        self.assertIn(squash(line), squash("\n".join(self.posts(do=line))))
        solid = "x" * 40000
        self.assertIn(solid, squash("\n".join(self.posts(do=solid))))

    def test_a_piece_of_a_long_line_outside_a_fence_never_starts_like_a_list_item_a_quote_or_a_heading(self):
        pieces = plan_md._chunks_of(" ".join(["- item", "# head", "> quote", "1. one", "+ plus"] * 100), 120, False)
        self.assertGreater(len(pieces), 3)
        for x in pieces[1:]:
            self.assertNotRegex(x, r"^(?:[-+*>#]|\d+[.)])(?:\s|$)", x)
        fenced = plan_md._chunks_of(" ".join(["- item"] * 100), 120, True)
        self.assertFalse(any("\\" in x for x in fenced))  # in a fence nothing is rewritten

    def test_posts_that_would_lose_words_are_refused(self):
        plan = one_step_plan(do="a long enough text " * 40)
        with mock.patch("aipb.plan_md.form.conform", side_effect=lambda t: t[:60]):
            with self.assertRaises(plan_md.PostError) as e:
                plan_md.text({}, "nosuch", plan)
        self.assertIn("nothing is asked", str(e.exception))

    def test_a_post_over_the_servers_limit_is_refused(self):
        with self.assertRaises(plan_md.PostError) as e:
            plan_md.check_whole(one_step_plan(), ["t g does it mover verify exits 0 " + "x" * form.POST_MAX])


class Refused(PostBase):
    def test_the_card_is_not_sent_when_the_posts_would_lose_words(self):
        self.build()
        with mock.patch("aipb.plan_md.form.conform", side_effect=lambda t: t[:80]):
            rc, out, err = pb("ask", "move")
        self.assertEqual(rc, 1, out + err)
        self.assertIn("nothing is asked", err)
        self.assertNotIn("confirm --spec", self.sent())
        self.assertEqual(self.sent().count("post "), 0)
        with mock.patch("aipb.plan_md.form.conform", side_effect=lambda t: t[:80]):
            rc, out, err = pb("show", "move", "--card")
        self.assertEqual(rc, 1)  # show says the same
        self.assertIn("nothing is asked", out)

    def test_a_long_single_line_do_goes_through_ask_whole(self):
        do = " ".join("w%d" % i for i in range(4000))
        self.build(PLAN.replace("do       run `mover verify ${NEW}` with the token ${API_TOKEN} and read the answer", "do       " + do).replace("${API_TOKEN}", "x"),
                   VALS.replace("API_TOKEN=tok-9f8e7d6c5b4a\n", ""))
        rc, out, err = pb("ask", "move")
        self.assertEqual(rc, 0, out + err)
        sent = self.sent()
        self.assertIn("w3999", sent)
        self.assertLess(sent.index("w3999"), sent.index("confirm --spec"))


class Meaning(unittest.TestCase):
    """What changes when a step runs is in the post: the person agrees to the exact plan."""

    def post(self):
        text = BLOCKS.replace("Curator: ops-curator", "Curator: ops-curator\nApprovers: alice\nActors: ops=chat\nGo: none\nLock: moving\nNight: go")
        text = text.replace("  after:   0100-preflight, 0300-carry-opt\n  do       mover go", "  after:   0100-preflight, 0300-carry-opt\n  not-before: 03:00 UTC\n  not-after: 05:00 UTC\n  do       mover go")
        plan, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        return "\n\n".join(plan_md.text({}, "nosuch", plan))

    def step(self, post, num):
        return post.split("**Step `%s`" % num, 1)[1].split("**Step `", 1)[0]

    def test_the_two_branches_of_an_if_are_told_on_the_if_and_on_each_step(self):
        post = self.post()
        self.assertIn("**If yes:** `0300-carry-opt`", self.step(post, "0200-carried"))
        self.assertIn("**If no:**", self.step(post, "0200-carried"))
        self.assertIn("runs only if `0200-carried` is yes", self.step(post, "0300-carry-opt"))

    def test_a_recovery_is_said_to_run_only_on_failure(self):
        self.assertIn("A recovery: it runs only when a step fails into it", self.step(self.post(), "0800-switch-back"))
        self.assertNotIn("A recovery", self.step(self.post(), "0100-preflight"))

    def test_the_window_of_a_step_is_shown(self):
        step = self.step(self.post(), "0400-switch")
        self.assertIn("**Not before:** 03:00 UTC", step)
        self.assertIn("**Not after:** 05:00 UTC", step)
        self.assertNotIn("Not before", self.step(self.post(), "0100-preflight"))

    def test_a_point_of_no_return_is_shown(self):
        self.assertIn("No return", self.step(self.post(), "0600-accept"))
        self.assertNotIn("No return", self.step(self.post(), "0100-preflight"))

    def test_the_approvers_the_modes_and_the_rules_of_the_plan_are_shown(self):
        post = self.post()
        head = post.split("**Step `", 1)[0]
        self.assertIn("**Approvers:** `alice`", head)
        self.assertIn("`ops=chat`", head)
        self.assertIn("**Lock:** `moving`", head)
        self.assertIn("**Go:** `none`", head)
        self.assertIn("**Night:** `go`", head)

    def test_a_plan_without_them_shows_none(self):
        post = "\n\n".join(plan_md.text({}, "nosuch", one_step_plan()))
        for word in ("Approvers", "How the actors", "Lock", "Night", "Not before", "A recovery", "No return", "Branch"):
            self.assertNotIn(word, post)


class Titles(unittest.TestCase):
    def test_a_title_whose_escape_doubles_it_still_makes_a_first_line_of_at_most_200_characters(self):
        title = "a_" * 90 + "_end @all"
        plan = one_step_plan()
        plan["title"] = title
        post = plan_md.text({}, "nosuch", plan)[0]
        self.assertLessEqual(len(post.splitlines()[0]), 200)
        self.assertIsNone(form.problem(post), form.problem(post))
        self.assertIn(squash(title), squash(post))  # the whole title is in the post
        self.assertNotRegex(post, r"\\(?:\u200b|$)")  # no escape cut from its mark
        self.assertNotRegex(post, "@(?!\u200b)all")

    def test_a_cut_title_never_ends_in_the_middle_of_a_pair(self):
        for n in range(60, 140):
            plan = one_step_plan()
            plan["title"] = "x@" * n
            first = plan_md.text({}, "nosuch", plan)[0].splitlines()[0]
            self.assertLessEqual(len(first), 200, n)
            self.assertNotRegex(first, "@$")


class Mentions(unittest.TestCase):
    def live(self, post):
        return re.findall("@(?!\u200b)[A-Za-z]", post)

    def test_a_tilde_fence_line_in_a_do_cannot_close_the_block_and_free_a_mention(self):
        posts = plan_md.text({}, "nosuch", one_step_plan(do="first\n~~~\n@channel\nlast"))
        post = "\n".join(posts)
        self.assertEqual(self.live(post), [])
        self.assertNotIn("```", post)  # not fenced: a quote with every mark escaped
        self.assertIn("  > ", post)

    def test_a_mention_in_a_fenced_do_has_its_zero_width_space(self):
        post = "\n".join(plan_md.text({}, "nosuch", one_step_plan(do="ask @some-role\nthen @alice")))
        self.assertIn("```", post)
        self.assertEqual(self.live(post), [])
        self.assertIn("@\u200bsome-role", post)

    def test_a_code_span_with_an_at_sign_has_its_zero_width_space(self):
        post = "\n".join(plan_md.text({}, "nosuch", one_step_plan(done="`ping @channel` is posted")))
        self.assertEqual(self.live(post), [])
        self.assertIn("`ping @\u200bchannel`", post)

    def test_a_span_with_a_back_tick_inside_is_no_span(self):
        for t in ("x`@channel`y", "``x`@channel`y``", "a ` @all ` b"):
            self.assertEqual(self.live(plan_md.escape(t)), [], t)
        self.assertIn("\\`", plan_md.escape("``x`@channel`y``"))  # a span that holds a back-tick is escaped, not kept

    def test_a_code_helper_never_makes_a_span_of_a_text_with_a_back_tick(self):
        self.assertEqual(plan_md._code("x`@channel`y"), plan_md.plain("x`@channel`y"))
        self.assertEqual(plan_md._code("a@b"), "`a@\u200bb`")
        self.assertEqual(plan_md._code("plain"), "`plain`")


class Quotes(unittest.TestCase):
    def test_every_piece_of_a_long_quoted_line_keeps_its_quote_mark(self):
        words = " ".join("word%d" % i for i in range(3000))
        posts = plan_md.text({}, "nosuch", one_step_plan(do="first\n~~~\n" + words + "\nlast"))
        self.assertGreater(len(posts), 1)
        quoted = [l for p in posts for l in p.split("\n") if "word" in l]
        self.assertGreaterEqual(len(quoted), 2)
        for l in quoted:
            self.assertTrue(l.startswith("  > "), l[:40])
        self.assertEqual(re.findall(r"word\d+", "\n".join(quoted)), re.findall(r"word\d+", words))

    def test_the_two_else_words_differ_in_russian(self):
        cfg = {"playbook": {"lang": "ru"}}
        self.assertNotEqual(tr(cfg, "md.else"), tr(cfg, "md.if_no"))
        self.assertEqual(tr(cfg, "md.else"), "Иначе")
        self.assertEqual(tr(cfg, "md.if_no"), "Если нет")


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

    def test_a_repeated_ask_does_not_post_the_playbook_into_the_thread_again(self):
        self.commit()
        self.ask()
        first = self.sent().count("post --thread abcdefghijklmnopqrstuvwxyz")
        self.assertGreaterEqual(first, 1)
        self.ask()
        self.assertEqual(self.sent().count("post --thread abcdefghijklmnopqrstuvwxyz"), first)  # same text: not posted again
        self.assertEqual(self.sent().count("confirm --spec"), 2)  # but the card is asked again
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT.replace("Goal: the app runs on ${NEW}", "Goal: changed ${NEW}"))
        self.ask()
        self.assertGreater(self.sent().count("post --thread abcdefghijklmnopqrstuvwxyz"), first)  # the text changed: posted

    def test_a_new_bot_in_the_registry_does_not_post_the_playbook_again(self):
        from aipb import bridge
        self.commit()
        with mock.patch.object(bridge, "bot_logins", lambda cfg: {}), mock.patch.object(bridge, "login_exists", lambda cfg, l: True):
            self.ask()
        first = self.sent().count("post --thread abcdefghijklmnopqrstuvwxyz")
        with mock.patch.object(bridge, "bot_logins", lambda cfg: {"builder": "alice-builder", "devops": "alice-devops"}), mock.patch.object(bridge, "login_exists", lambda cfg, l: True):
            self.ask()
        self.assertEqual(self.sent().count("post --thread abcdefghijklmnopqrstuvwxyz"), first)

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

    def test_a_post_that_did_not_reach_the_thread_sends_no_card(self):
        self.commit()
        state, digest, line = self.server()
        self.aimost(post_rc=1, **self.routes(state, confirm_stdout=self.pressed()))
        rc, out, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("did not reach the thread", err)
        self.assertNotIn("confirm --spec", self.sent())
        self.assertEqual(self.posts(), [])  # and nothing was agreed on the server

    def test_a_post_that_would_lose_words_sends_no_shared_card(self):
        self.commit()
        state, digest, line = self.server()
        self.aimost(**self.routes(state, confirm_stdout=self.pressed()))
        with mock.patch("aipb.plan_md.form.conform", side_effect=lambda t: t[:80]):
            rc, out, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("nothing is asked", err)
        self.assertNotIn("confirm --spec", self.sent())

    def test_a_secret_in_the_goal_never_reaches_the_shared_card_or_post(self):
        self.commit()
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT.replace("Goal: the app runs on ${NEW}", "Goal: the app runs on ${NEW} ${API_TOKEN}"))
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/move/plan.md\n" + VALUES + "API_TOKEN=tok_1a*2b\n")
        sent, spec, _ = self.ask()
        self.assertNotIn("tok_1a", sent.replace("tok_1a*2b", "") + json.dumps(spec))
        self.assertNotIn("tok_1a*2b", sent)
        self.assertIn("(secret)", spec["why"])

    def test_a_mention_in_the_goal_does_not_notify_and_the_command_block_is_untouched(self):
        self.commit()
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT.replace("Goal: the app runs on ${NEW}", "Goal: tell @all that the app runs on ${NEW}"))
        sent, spec, line = self.ask()
        self.assertEqual(spec["commands"], [line])
        self.assertNotRegex(sent.split("confirm --spec")[0], "@(?!\u200b)all")


class Escape(unittest.TestCase):
    def test_markdown_marks_outside_code_are_escaped_and_code_stays(self):
        self.assertEqual(plan_md.escape("a_b *c* `d_e *f*` <g> [h](i) | #"), "a\\_b \\*c\\* `d_e *f*` \\<g\\> \\[h\\](i) \\| \\#")

    def test_an_unbalanced_back_tick_is_escaped(self):
        self.assertEqual(plan_md.escape("a ` b"), "a \\` b")


if __name__ == "__main__":
    unittest.main()
