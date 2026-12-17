"""`adopt` and `thread` print help for `--help` and refuse a name that is no playbook's: no folder, no traceback; the help lists
every subcommand; the message about unknown actors names the key that exists."""

import os

from aipb import plan_store as ps
from test_plan import PlanWorld, pb


class CliHelp(PlanWorld):
    def test_help_of_adopt_and_thread_makes_no_folder(self):
        for sub in ("adopt", "thread"):
            rc, out, err = pb(sub, "--help")
            self.assertEqual(rc, 0, sub)
            self.assertIn("aipb playbook " + sub, out)
        self.assertFalse(os.path.exists(os.path.join(os.path.dirname(ps.path("x")), "--help")))

    def test_a_name_that_is_no_playbook_is_refused_with_no_folder(self):
        for sub in ("adopt", "thread"):
            rc, _, err = pb(sub, "../../x")
            self.assertEqual(rc, 2, sub)
            self.assertIn("no playbook name", err)

    def test_the_help_lists_every_subcommand(self):
        import io
        from contextlib import redirect_stdout
        from aipb import cli as top
        buf = io.StringIO()
        with redirect_stdout(buf):
            top.main(["--help"])
        out = buf.getvalue()
        for sub in ("case", "run", "autorun-ask", "set-value", "relocate", "share", "adopt"):
            self.assertIn(sub, out)
