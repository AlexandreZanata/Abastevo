"""One version of the repository: a revision, or the files on the disk with what is not committed yet."""
import functools
import subprocess
from pathlib import Path


class Tree:
    def __init__(self, root, revision=None):
        self.root, self.revision = Path(root), revision
        self.loaded = {}

    def git(self, *arguments):
        done = subprocess.run(["git", *arguments], cwd=self.root, capture_output=True)
        if done.returncode:
            raise ValueError(done.stderr.decode(errors="replace").strip() or f"git {arguments[0]} failed")
        return done.stdout.decode("utf-8", errors="replace")

    @functools.cached_property
    def paths(self):
        if self.revision:
            return self.git("ls-tree", "-r", "-z", "--name-only", self.revision).split("\0")[:-1]
        listed = self.git("ls-files", "-z", "--cached", "--others", "--exclude-standard").split("\0")[:-1]
        return sorted({path for path in listed if (self.root / path).is_file()})

    @functools.cached_property
    def known(self):
        return set(self.paths)

    @functools.lru_cache(maxsize=None)
    def files(self, prefix):
        return [path for path in self.paths if path.startswith(prefix)]

    def exists(self, path):
        return path in self.known

    def load(self, paths):
        """Read many files of a revision with one process."""
        wanted = [path for path in paths if self.revision and path in self.known and path not in self.loaded]
        if not wanted:
            return
        asked = "".join(f"{self.revision}:{path}\n" for path in wanted).encode()
        done = subprocess.run(["git", "cat-file", "--batch"], cwd=self.root, input=asked, capture_output=True, check=True)
        at = 0
        for path in wanted:
            end = done.stdout.index(b"\n", at)
            size = int(done.stdout[at:end].split()[2])
            self.loaded[path] = done.stdout[end + 1:end + 1 + size].decode("utf-8", errors="replace")
            at = end + size + 2

    def read(self, path):
        if self.revision:
            self.load([path])
            return self.loaded[path]
        return (self.root / path).read_text(encoding="utf-8")


def changed(before, after):
    """Paths whose content differs. Renames are a deletion and an addition: the units compare content, not names."""
    revisions = [before.revision] + ([after.revision] if after.revision else [])
    found = set(before.git("diff", "--name-only", "--no-renames", "-z", *revisions).split("\0")[:-1])
    if not after.revision:
        found |= {path for path in after.git("ls-files", "-z", "--others", "--exclude-standard").split("\0")[:-1]}
    return sorted(found)
