"""The plugin tarball (mattermost-plugin/pack.sh) has an entry for every directory: Mattermost extracts a plugin without
creating missing parent directories, so a tarball of file entries only fails to install. Go is not needed here — the
test packs a staged tree with placeholder binaries."""
import hashlib
import json
import os
import subprocess
import tarfile
import tempfile
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
PLUGIN = os.path.join(ROOT, "mattermost-plugin")


class PluginPack(unittest.TestCase):
    def test_tarball_lists_every_directory(self):
        with tempfile.TemporaryDirectory() as tmp:
            stage = os.path.join(tmp, "stage")
            os.makedirs(os.path.join(stage, "server", "dist"))
            os.makedirs(os.path.join(stage, "webapp"))
            with open(os.path.join(PLUGIN, "plugin.json"), "rb") as src, open(os.path.join(stage, "plugin.json"), "wb") as dst:
                dst.write(src.read())
            for rel in ("webapp/main.js", "server/dist/plugin-linux-amd64", "server/dist/plugin-linux-arm64"):
                with open(os.path.join(stage, rel), "w") as f:
                    f.write("x")
                os.chmod(os.path.join(stage, rel), 0o755 if rel.startswith("server/") else 0o600)
            out = os.path.join(tmp, "out", "p.tar.gz")
            subprocess.run([os.path.join(PLUGIN, "pack.sh"), stage, out], check=True)
            with tarfile.open(out) as tar:
                members = {m.name.rstrip("/"): m for m in tar.getmembers()}
            with open(os.path.join(PLUGIN, "plugin.json")) as f:
                manifest = json.load(f)
            pid = manifest["id"]
            self.assertEqual(pid, "ai-playbooks")
            for d in (pid, f"{pid}/server", f"{pid}/server/dist", f"{pid}/webapp"):
                self.assertIn(d, members, f"no entry for directory {d}")
                self.assertTrue(members[d].isdir(), d)
            for rel in manifest["server"]["executables"].values():
                self.assertIn(f"{pid}/{rel}", members)
                self.assertEqual(members[f"{pid}/{rel}"].mode, 0o755, rel)
            self.assertEqual(members[f"{pid}/plugin.json"].mode, 0o644)
            self.assertEqual(members[pid].mode, 0o755)
            self.assertIn(f"{pid}/{manifest['webapp']['bundle_path']}", members)
            # every parent of every entry is itself an entry
            for name in members:
                parent = os.path.dirname(name)
                while parent:
                    self.assertIn(parent, members, f"{name}: parent {parent} has no entry")
                    parent = os.path.dirname(parent)

    def test_two_packs_are_identical(self):
        with tempfile.TemporaryDirectory() as tmp:
            stage = os.path.join(tmp, "stage")
            os.makedirs(os.path.join(stage, "server", "dist"))
            for rel in ("plugin.json", "server/dist/plugin-linux-amd64"):
                with open(os.path.join(stage, rel), "w") as f:
                    f.write("{\"id\": \"ai-playbooks\"}")
            digests = []
            for i in (1, 2):
                out = os.path.join(tmp, f"o{i}.tar.gz")
                subprocess.run([os.path.join(PLUGIN, "pack.sh"), stage, out], check=True)
                if i == 1:
                    os.utime(os.path.join(stage, "plugin.json"), (1, 1))
                with open(out, "rb") as f:
                    digests.append(hashlib.sha256(f.read()).hexdigest())
            self.assertEqual(digests[0], digests[1])


if __name__ == "__main__":
    unittest.main()
