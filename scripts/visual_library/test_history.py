"""B-BR-VISUAL-01. Published rows never change, and a branch can take new serials after a parallel registration."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

LIBRARY = Path(__file__).resolve().parent
BOOK = "docs/visual-library/catalog.tsv"
ENVIRONMENT = {**os.environ, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1"}


class History(unittest.TestCase):
    """A repository of its own, where origin/main is only a name that the test moves."""

    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name).resolve()
        shutil.copytree(LIBRARY, self.root / "scripts/visual_library", ignore=shutil.ignore_patterns("__pycache__", "test_*"))
        (self.root / BOOK).parent.mkdir(parents=True)
        self.git("init", "--quiet", "--initial-branch=main")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.invalid")
        self.add("Card")
        self.commit()
        self.publish()

    def git(self, *args):
        return subprocess.run(["git", *args], cwd=self.root, env=ENVIRONMENT, check=True, capture_output=True, text=True).stdout

    def library(self, action):
        return subprocess.run([sys.executable, "-B", "scripts/visual_library", action], cwd=self.root, env=ENVIRONMENT,
                              capture_output=True, text=True)

    def accepted(self, action):
        result = self.library(action)
        self.assertEqual(result.returncode, 0, result.stderr)

    def refused(self, action="check"):
        result = self.library(action)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("catalog history was rewritten", result.stderr)

    def add(self, name):
        source = self.root / f"app/src/main/kotlin/{name}.kt"
        source.parent.mkdir(parents=True, exist_ok=True)
        source.write_text(f"@Composable\nfun {name}() {{ Text(\"{name}\") }}\n")
        self.accepted("sync")

    def commit(self):
        self.git("add", "--all")
        self.git("commit", "--quiet", "--message", "Change")

    def publish(self):
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")

    def rows(self):
        return [tuple(line.split("\t")[0:5:4]) for line in (self.root / BOOK).read_text().splitlines()[1:]]

    def rewrite(self, old, new):
        book = self.root / BOOK
        text = book.read_text()
        self.assertIn(old, text)
        book.write_text(text.replace(old, new))
        source = self.root / f"app/src/main/kotlin/{old}.kt"
        source.write_text(source.read_text().replace(old, new))
        source.rename(source.with_stem(new))

    def two_branches(self):
        self.git("switch", "--quiet", "--create", "work")
        for name in ("Chip", "Dialog"):
            self.add(name)
            self.commit()
        self.assertEqual(self.rows()[1:], [("AV-000002", "Chip"), ("AV-000003", "Dialog")])
        self.git("switch", "--quiet", "main")
        self.add("Badge")
        self.commit()
        self.publish()
        self.git("switch", "--quiet", "work")

    def test_a_branch_takes_new_serials_after_a_parallel_registration(self):
        self.two_branches()
        # The recipe of the README: the register of the base, then the local additions after it.
        merge = subprocess.run(["git", "merge", "--quiet", "--no-commit", "origin/main"], cwd=self.root, env=ENVIRONMENT,
                               capture_output=True, text=True)
        self.assertIn("CONFLICT", merge.stdout + merge.stderr)
        self.git("checkout", "origin/main", "--", BOOK)
        self.accepted("sync")
        self.accepted("check")
        self.commit()
        self.accepted("check")
        self.assertEqual(self.rows(), [("AV-000001", "Card"), ("AV-000002", "Badge"),
                                       ("AV-000003", "Chip"), ("AV-000004", "Dialog")])
        # The rows of the other branch are published now.
        self.rewrite("Badge", "Label")
        self.refused()
        self.refused("sync")

    def test_a_branch_cannot_keep_its_own_register_over_the_published_one(self):
        self.two_branches()
        self.git("merge", "--quiet", "--strategy-option=ours", "origin/main")
        self.assertIn(("AV-000002", "Chip"), self.rows())
        self.refused()
        self.refused("find")

    def test_a_branch_cannot_change_a_published_row_in_any_of_its_commits(self):
        self.git("switch", "--quiet", "--create", "work")
        self.rewrite("Card", "Tile")
        self.refused()
        self.commit()
        self.refused()
        self.git("commit", "--quiet", "--allow-empty", "--message", "Later")
        self.refused("sync")

    def test_main_itself_is_compared_with_its_previous_commit(self):
        self.add("Badge")
        self.commit()
        self.publish()
        self.accepted("check")
        self.rewrite("Badge", "Label")
        self.refused()
        self.git("checkout", "--", ".")
        self.git("clean", "--quiet", "--force")
        self.rewrite("Card", "Tile")
        self.commit()
        self.publish()
        self.refused()

    def test_without_origin_main_the_previous_commit_is_the_base(self):
        self.git("update-ref", "-d", "refs/remotes/origin/main")
        self.accepted("check")
        self.add("Badge")
        self.commit()
        self.accepted("check")
        self.rewrite("Card", "Tile")
        self.refused()
        self.commit()
        self.refused()


if __name__ == "__main__":
    unittest.main()
