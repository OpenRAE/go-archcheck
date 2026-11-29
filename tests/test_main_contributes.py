"""Check the back-merge decision against local Git histories."""

import io
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from scripts import main_contributes


class HistoryTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.repo = Path(directory.name)
        self.git("init", "--quiet", "--initial-branch=dev")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.invalid")
        self.git("config", "commit.gpgsign", "false")
        (self.repo / "README.md").write_text("start\n")
        self.git("add", "README.md")
        self.git("commit", "--quiet", "-m", "start")
        self.git("branch", "main")

    def git(self, *args):
        return subprocess.run(
            ["git", "-C", str(self.repo), *args], capture_output=True, text=True, check=True
        ).stdout.strip()

    def commit(self, name, content, branch="dev"):
        self.git("switch", "--quiet", branch)
        (self.repo / name).write_text(content)
        self.git("add", name)
        self.git("commit", "--quiet", "-m", f"change {name}")

    def decide(self):
        return main_contributes.main(["--repo", str(self.repo), "dev", "main"])

    def test_identical_tips_contribute_nothing(self):
        self.assertEqual(self.decide(), main_contributes.NO_CHANGE)

    def test_a_change_only_on_dev_contributes_nothing(self):
        self.commit("feature.txt", "new\n")
        self.assertNotEqual(self.git("rev-parse", "dev^{tree}"), self.git("rev-parse", "main^{tree}"))
        self.assertEqual(self.decide(), main_contributes.NO_CHANGE)

    def test_a_promotion_then_more_dev_work_contributes_nothing(self):
        self.commit("feature.txt", "new\n")
        self.git("switch", "--quiet", "main")
        self.git("merge", "--quiet", "--no-ff", "-m", "promote", "dev")
        self.commit("next.txt", "later\n")
        self.assertEqual(self.decide(), main_contributes.NO_CHANGE)

    def test_a_release_change_on_main_contributes(self):
        self.commit("feature.txt", "new\n")
        self.commit("CHANGELOG.md", "1.0.0\n", branch="main")
        self.assertEqual(self.decide(), main_contributes.CONTRIBUTES)

    def test_a_conflicting_change_on_main_contributes(self):
        self.commit("README.md", "dev\n")
        self.commit("README.md", "main\n", branch="main")
        self.assertEqual(self.decide(), main_contributes.CONTRIBUTES)

    def test_an_unknown_ref_fails(self):
        with patch.object(sys, "stderr", io.StringIO()) as error:
            status = main_contributes.main(["--repo", str(self.repo), "dev", "missing"])
        self.assertEqual(status, main_contributes.FAILED)
        self.assertTrue(error.getvalue())

    def test_an_option_or_range_as_a_ref_fails(self):
        for ref in ("--output=x", "-p", "dev..main", ""):
            with self.subTest(ref=ref), self.assertRaises(ValueError):
                main_contributes.contributes(self.repo, ref, "main")
        with patch.object(sys, "stderr", io.StringIO()):
            status = main_contributes.main(["--repo", str(self.repo), "dev..main", "main"])
        self.assertEqual(status, main_contributes.FAILED)

    def test_an_unexpected_object_id_fails(self):
        real = main_contributes.git

        def fake(repo, *args, check=True):
            if args[0] == "rev-parse":
                return subprocess.CompletedProcess(["git"], 0, "not-an-oid\n", "")
            return real(repo, *args, check=check)

        with patch.object(main_contributes, "git", side_effect=fake), \
                patch.object(sys, "stderr", io.StringIO()):
            self.assertEqual(self.decide(), main_contributes.FAILED)

    def test_a_merge_tree_failure_fails(self):
        failed = subprocess.CompletedProcess(["git"], 128, "", "fatal")
        real = main_contributes.git

        def fake(repo, *args, check=True):
            if args[0] == "merge-tree":
                return failed
            return real(repo, *args, check=check)

        with patch.object(main_contributes, "git", side_effect=fake), \
                patch.object(sys, "stderr", io.StringIO()):
            self.assertEqual(self.decide(), main_contributes.FAILED)

    def test_the_command_line_reports_the_exit_status(self):
        script = Path(main_contributes.__file__)
        result = subprocess.run(
            [sys.executable, str(script), "--repo", str(self.repo), "dev", "main"],
            capture_output=True, text=True, check=False,
        )
        self.assertEqual(result.returncode, main_contributes.NO_CHANGE)


if __name__ == "__main__":
    unittest.main()
