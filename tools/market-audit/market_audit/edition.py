"""Read one prepared edition and its content-addressed sources, never writing."""

import gzip
import hashlib
import json
import re
import zlib
from pathlib import Path

from market_audit.report import Problem

MANIFEST_LIMIT = 256 << 10
ARCHIVE_LIMIT = 32 << 20
CONTENT_LIMIT = 64 << 20
MONTH = re.compile(r"20\d\d-(0[1-9]|1[0-2])")
SHA = re.compile(r"[0-9a-f]{64}")
WINDOW = 13
SUFFIX = {
    "city": ".xlsx",
    "state": ".xlsx",
    "models-control": ".xlsx",
    "models": ".zip",
}


def calendar(month, size=WINDOW):
    last = int(month[:4]) * 12 + int(month[5:])
    return [f"{n // 12:04d}-{n % 12 + 1:02d}" for n in range(last - size, last)]


def bounded(path, limit, label, stage):
    try:
        with path.open("rb") as handle:
            raw = handle.read(limit + 1)
    except OSError as exc:
        raise Problem(label, stage) from exc
    if len(raw) > limit:
        raise Problem(label, stage)
    return raw


class Edition:
    """The manifest, the archive and the places. Problems of content stay visible."""

    def __init__(self, folder):
        self.folder = Path(folder)
        raw = bounded(
            self.folder / "manifest.json", MANIFEST_LIMIT, "missing-manifest", "edition"
        )
        try:
            self.manifest = manifest = json.loads(raw)
            shape = (
                manifest["version"] == 1
                and MONTH.fullmatch(manifest["month"])
                and SHA.fullmatch(manifest["sha256"])
                and isinstance(manifest["sources"], list)
                and all(
                    s["kind"] in SUFFIX
                    and MONTH.fullmatch(s["month"])
                    and isinstance(s["url"], str)
                    and isinstance(s["sha256"], str)
                    for s in manifest["sources"]
                )
            )
        except (ValueError, TypeError, KeyError, AttributeError) as exc:
            raise Problem("invalid-manifest", "edition") from exc
        if not shape:
            raise Problem("invalid-manifest", "edition")
        self.month = manifest["month"]
        self.sha = manifest["sha256"]
        self.months = calendar(self.month)
        self.sources = manifest["sources"]
        archive = bounded(
            self.folder / (self.sha + ".json.gz"),
            ARCHIVE_LIMIT,
            "missing-archive",
            "edition",
        )
        self.digest = hashlib.sha256(archive).hexdigest()
        self.places, self.metadata = {}, None
        if self.intact:
            self._open(archive)

    @property
    def intact(self):
        return self.digest == self.sha

    def _open(self, archive):
        try:
            engine = zlib.decompressobj(31)
            raw = engine.decompress(archive, CONTENT_LIMIT)
            if engine.unconsumed_tail or not engine.eof:
                raise ValueError("size")
            data = json.loads(raw)
            self.places, self.metadata = data["places"], data["metadata"]
            if not isinstance(self.places, dict) or not self.places:
                raise ValueError("places")
        except (ValueError, KeyError, TypeError, zlib.error, gzip.BadGzipFile) as exc:
            raise Problem("invalid-archive", "edition", month=self.month) from exc

    def usable(self):
        """For commands that need a sound edition instead of judging it."""
        ours = {k: v for k, v in self.manifest.items() if k != "sha256"}
        if not self.intact or self.metadata != ours:
            raise Problem("invalid-edition", "edition", month=self.month)
        return self

    def source(self, month, kind):
        return next(
            (s for s in self.sources if (s["month"], s["kind"]) == (month, kind)), None
        )

    def subject(self):
        return {"month": self.month, "sha256": self.sha}


class Sources:
    """Find raw files by digest in one or more cache folders."""

    def __init__(self, folders):
        self.folders = [Path(f) for f in folders]
        for folder in self.folders:
            if not folder.is_dir():
                raise Problem("missing-folder", "sources")
        self.index = {}
        for folder in self.folders:
            for path in sorted(folder.rglob("*")):
                if SHA.fullmatch(path.stem) and path.suffix in (".xlsx", ".zip"):
                    self.index.setdefault(path.name, []).append(path)

    def path(self, source):
        """A file whose bytes match, or the reason why there is none."""
        found = self.index.get(source["sha256"] + SUFFIX[source["kind"]], [])
        for path in found:
            try:
                with path.open("rb") as handle:
                    digest = hashlib.file_digest(handle, "sha256").hexdigest()
            except OSError:
                continue
            if digest == source["sha256"]:
                return path, ""
        return None, "source-digest" if found else "source-missing"

    def read(self, source, path):
        """The bytes to interpret, hashed again: the file could have changed."""
        try:
            raw = path.read_bytes()
        except OSError:
            return None
        return raw if hashlib.sha256(raw).hexdigest() == source["sha256"] else None


def stamp(path):
    """Identity of a large file, to notice a change during a streaming read."""
    stat = path.stat()
    return stat.st_size, stat.st_mtime_ns, stat.st_ctime_ns, stat.st_ino
