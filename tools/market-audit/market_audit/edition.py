"""Read one prepared edition and its content-addressed sources, never writing."""

import errno
import gzip
import hashlib
import json
import os
import re
import stat
import zlib
from collections import Counter, defaultdict
from pathlib import Path
from urllib.parse import unquote

from market_audit.report import Problem
from market_audit.workbook import MONTHS, fold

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


OFFICIAL = {
    "models": "https://dados.transportes.gov.br/dataset/",
    "city": "https://www.gov.br/transportes/",
    "state": "https://www.gov.br/transportes/",
    "models-control": "https://www.gov.br/transportes/",
}
COUNTS = ("rows", "rejected", "total", "assigned", "unassigned", "differingPlaces")
TYPES = (
    "Automóvel",
    "Bonde",
    "Caminhonete",
    "Caminhão",
    "Caminhão-trator",
    "Camioneta",
    "Chassi plataforma",
    "Ciclomotor",
    "Micro-ônibus",
    "Motocicleta",
    "Motoneta",
    "Outros",
    "Quadriciclo",
    "Reboque",
    "Semi-reboque",
    "Side-car",
    "Trator esteira",
    "Trator rodas",
    "Triciclo",
    "Utilitário",
    "Ônibus",
)


def natural(value):
    return type(value) is int and 0 <= value < 2**53


def calendar(month, size=WINDOW):
    last = int(month[:4]) * 12 + int(month[5:])
    return [f"{n // 12:04d}-{n % 12 + 1:02d}" for n in range(last - size, last)]


def regular(path):
    """Open a regular file. A pipe or a device could block or never end."""
    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | os.O_CLOEXEC)
    if not stat.S_ISREG(os.fstat(fd).st_mode):
        os.close(fd)
        raise OSError(errno.EINVAL, "not a regular file")
    return os.fdopen(fd, "rb")


def _refuse(_):
    raise ValueError("not a number")


def parse(raw):
    """JSON that can be written again as text. Anything else is a ValueError."""
    try:
        data = json.loads(raw, parse_constant=_refuse)
    except RecursionError as exc:
        raise ValueError("depth") from exc
    if re.search(rb"\\u[dD]", raw):  # Half of a character has no UTF-8 form.
        json.dumps(data, ensure_ascii=False).encode()
    return data


def digest(path):
    with regular(path) as handle:
        return hashlib.file_digest(handle, "sha256").hexdigest()


def names_period(url, month):
    """A file name carries its month and then its year. Some drop the cedilla."""
    path = url.partition("/@@")[0] if "/@@" in url else url
    name = fold(unquote(path.rpartition("/")[2]))
    word = MONTHS[int(month[5:]) - 1]
    words = "MARCO|MARO" if word == "MARCO" else word
    return bool(re.search(f"({words})(DE)?{month[:4]}", name))


def sound(place, code, month, months):
    """Whether every field of a place has the kind of value that others read."""
    try:
        return bool(
            place["id"] == code
            and place["month"] == month
            and isinstance(place["uf"], str)
            and isinstance(place["name"], str)
            and list(place["history"]) == months
            and all(n is None or natural(n) for n in place["history"].values())
            and all(
                natural(place[k])
                for k in ("total", "unassigned", "modelTotal", "modelUnassigned")
            )
            and len(place["types"]) == len(TYPES)
            and len({t["name"] for t in place["types"]}) == len(TYPES)
            and all(
                isinstance(t["name"], str)
                and natural(t["count"])
                and natural(t.get("previous", 0))
                and "percent" in t
                for t in place["types"]
            )
            and all(
                natural(place[r]["unknown"])
                and natural(place[r]["other"])
                and all(
                    isinstance(t["name"], str)
                    and natural(t["count"])
                    and "percent" in t
                    for t in place[r]["top"]
                )
                for r in ("brands", "models")
            )
            and {"annual", "monthly", "parentShare"} <= place.keys()
        )
    except (KeyError, TypeError, AttributeError):
        return False


def bounded(path, limit, label, stage, month=""):
    try:
        with regular(path) as handle:
            raw = handle.read(limit + 1)
    except OSError as exc:
        raise Problem(label, stage, month=month) from exc
    if len(raw) > limit:
        raise Problem(label, stage, month=month)
    return raw


class Edition:
    """The manifest, the archive and the places. Problems of content stay visible."""

    def __init__(self, folder):
        self.folder = Path(folder)
        raw = bounded(
            self.folder / "manifest.json", MANIFEST_LIMIT, "missing-manifest", "edition"
        )
        try:
            self.manifest = manifest = parse(raw)
            shape = (
                type(manifest["version"]) is int
                and manifest["version"] == 1
                and MONTH.fullmatch(manifest["month"])
                and SHA.fullmatch(manifest["sha256"])
                and isinstance(manifest["sources"], list)
                and all(
                    s["kind"] in SUFFIX
                    and MONTH.fullmatch(s["month"])
                    and isinstance(s["url"], str)
                    and isinstance(s["sha256"], str)
                    and isinstance(s.get("id", ""), str)
                    and all(natural(s[k]) for k in COUNTS if k in s)
                    and all(map(natural, s.get("unassignedByLabel", {}).values()))
                    for s in manifest["sources"]
                )
                and natural(manifest["total"])
                and natural(manifest["areas"])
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
            self.month,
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
            if engine.unconsumed_tail or engine.unused_data or not engine.eof:
                raise ValueError("size")
            data = parse(raw)
            self.places, self.metadata = data["places"], data["metadata"]
            if not isinstance(self.places, dict) or not self.places:
                raise ValueError("places")
        except (ValueError, KeyError, TypeError, zlib.error, gzip.BadGzipFile) as exc:
            raise Problem("invalid-archive", "edition", month=self.month) from exc

    @property
    def files(self):
        name = self.manifest["sha256"] + ".json.gz"
        return self.folder / "manifest.json", self.folder / name

    def faults(self):
        """Broken identity rules, as (class, status, month and source)."""
        seen = Counter((s["month"], s["kind"]) for s in self.sources)
        for (month, kind), n in seen.items():
            where = {"month": month, "source": kind}
            if n > 1:
                yield "repeated-source", "divergence", where
            past = kind in ("models", "models-control") and month != self.month
            if month not in self.months or past:
                yield "source-outside-window", "divergence", where
        digests, addresses = defaultdict(list), defaultdict(list)
        for s in self.sources:
            where = {"month": s["month"], "source": s["kind"]}
            digests[s["sha256"]].append(where)
            addresses[s["url"]].append(where)
            if not SHA.fullmatch(s["sha256"]):
                yield "invalid-digest", "divergence", where
            if not s["url"].startswith(OFFICIAL[s["kind"]]) or re.search(
                r"[?#\\\s]|\.\.", s["url"]
            ):
                yield "unofficial-address", "divergence", where
            elif not names_period(s["url"], s["month"]):
                yield "address-names-no-period", "review", where
            ident = s.get("id", "")
            if ident not in s["url"] or not (ident or s["kind"] == "models-control"):
                yield "id-not-in-address", "divergence", where
            if s.get("rejected") != 0:
                yield "rejected-rows", "divergence", where
        for label, groups in (
            ("one-file-two-periods", digests),
            ("one-address-two-files", addresses),
        ):
            for uses in groups.values():
                for where in uses[1:]:
                    yield label, "divergence", where

    def usable(self):
        """For commands that need a sound edition instead of judging it."""
        ours = {k: v for k, v in self.manifest.items() if k != "sha256"}
        if (
            not self.intact
            or self.metadata != ours
            or any(status == "divergence" for _, status, _ in self.faults())
            or "BR" not in self.places
            or not all(
                sound(place, code, self.month, self.months)
                for code, place in self.places.items()
            )
        ):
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
                if digest(path) == source["sha256"]:
                    return path, ""
            except OSError:
                continue
        return None, "source-digest" if found else "source-missing"

    def read(self, source, path):
        """The bytes to interpret, hashed again: the file could have changed."""
        try:
            with regular(path) as handle:
                raw = handle.read()
        except OSError:
            return None
        return raw if hashlib.sha256(raw).hexdigest() == source["sha256"] else None


def stamp(path):
    """Identity of a large file, to notice a change during a streaming read."""
    stat = path.stat()
    return stat.st_size, stat.st_mtime_ns, stat.st_ctime_ns, stat.st_ino
