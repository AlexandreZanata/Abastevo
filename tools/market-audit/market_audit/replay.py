"""BUC-MARKET-AUDIT-REPLAY: run the unchanged reader again on verified inputs."""

import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tempfile
from pathlib import Path
from statistics import median

from market_audit.edition import (
    MONTH,
    SHA,
    SUFFIX,
    WINDOW,
    Edition,
    bounded,
    calendar,
    digest,
    parse,
    stamp,
)
from market_audit.report import Problem, Report

OUTPUTS = ("fleet.json", "models.json")
LIMIT = 64 << 20
MEASURES = (
    "wallSeconds",
    "userSeconds",
    "systemSeconds",
    "peakRssKiB",
    "bytesRead",
    "bytesFromDisk",
    "bytesWritten",
)
# Its words for an input that it refuses. Any other end proves nothing.
REFUSALS = {
    *("invalid_input", "invalid_digest", "invalid_archive", "invalid_schema"),
    *("invalid_location", "invalid_count", "duplicate", "mismatch"),
    *("missing_place", "unexpected_title", "repeated_month", "sudden_zero"),
}
WORD = re.compile(r"[a-z_-]{1,40}")
ENVIRONMENT = {"PATH": "/usr/bin:/bin", "LC_ALL": "C.UTF-8"}
SIGNALS = (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)  # each one ends the work
ISOLATION = ["unshare", "--user", "--map-root-user", "--net", "--"]


class Reader:
    """The binary under test, started in a namespace without any network."""

    def __init__(self, path, *, cpu=None, limit=900, isolated=True):
        self.path = Path(path).resolve()
        if not self.path.is_file() or not os.access(self.path, os.X_OK):
            raise Problem("missing-reader", "reader")
        self.sha = digest(self.path)
        self.cpu, self.limit = cpu, limit
        self.prefix = ISOLATION if isolated else []
        if isolated and not self._isolates():
            raise Problem("no-isolation", "reader")
        if cpu is not None and cpu not in os.sched_getaffinity(0):
            raise Problem("no-such-cpu", "reader")

    @staticmethod
    def _isolates():
        try:
            done = subprocess.run(
                [*ISOLATION, "true"], capture_output=True, timeout=20, check=False
            )
        except (OSError, subprocess.TimeoutExpired):
            return False
        return done.returncode == 0

    def same(self):
        try:
            return digest(self.path) == self.sha
        except OSError:
            return False

    def compiler(self):
        found = re.search(rb"rustc version [ -~]{1,60}", self.path.read_bytes())
        return found[0].decode() if found else None

    def run(self, inputs, output, folder):
        """Start the reader once. Its diagnostic is reduced to known fields."""
        out, err = folder / "stdout", folder / "stderr"
        helper = Path(__file__).with_name("measure.py")
        command = [
            *(
                sys.executable,
                "-I",
                "-S",
                str(helper),
                str(self.limit),
                str(out),
                str(err),
            ),
            *self.prefix,
            *(str(self.path), "--inputs", str(inputs), "--output", str(output)),
        ]
        before = os.sched_getaffinity(0)
        child = None
        try:
            try:
                if self.cpu is not None:
                    os.sched_setaffinity(0, {self.cpu})
                child = subprocess.Popen(
                    command,
                    stdin=subprocess.PIPE,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.DEVNULL,
                    start_new_session=True,
                )
            finally:
                os.sched_setaffinity(0, before)
            text = child.stdout.read()
        finally:
            if child is not None:
                # A closed pipe stops the reader, also after an interruption here.
                child.stdin.close()
                child.wait()
                child.stdout.close()
        if child.returncode:
            raise Problem("reader-not-started", "reader")
        result = json.loads(text)
        result["diagnostic"] = diagnostic(err)
        result["load"] = [round(v, 1) for v in os.getloadavg()]
        result["outputs"] = {}
        for name in OUTPUTS:
            path = output / name
            if path.is_file():
                entry = {"bytes": path.stat().st_size, "sha256": digest(path)}
                result["outputs"][name] = entry
        if result["diagnostic"].get("error") == "io":
            raise Problem("reader-io", "reader")
        return result


def diagnostic(path):
    """Keep the documented words of the last line and nothing else."""
    try:
        lines = path.read_bytes()[:65536].decode("utf-8", "replace").splitlines()
        data = json.loads(lines[-1])
        found = {k: data[k] for k in ("error", "month", "kind") if k in data}
    except (OSError, ValueError, IndexError, TypeError):
        return {}
    return {
        k: v
        for k, v in found.items()
        if isinstance(v, str) and (WORD.fullmatch(v) or MONTH.fullmatch(v))
    }


class Inputs:
    """A list of official files. An edition also brings the values to compare."""

    def __init__(self, path, edition=False):
        self.edition = Edition(path).usable() if edition else None
        if self.edition:
            data = self.edition.manifest
        else:
            raw = bounded(Path(path), 1 << 20, "missing-inputs", "inputs")
            try:
                data = parse(raw)
                good = MONTH.fullmatch(data["month"]) and data["sources"]
                pairs = [(s["month"], s["kind"]) for s in data["sources"]]
                good = good and len(set(pairs)) == len(pairs)
                for s in data["sources"]:
                    good = good and s["kind"] in SUFFIX and MONTH.fullmatch(s["month"])
                    good = (
                        good
                        and SHA.fullmatch(s["sha256"])
                        and isinstance(s["url"], str)
                        and isinstance(s.get("id") or "", str)
                    )
            except (ValueError, KeyError, TypeError) as exc:
                raise Problem("invalid-inputs", "inputs") from exc
            if not good:
                raise Problem("invalid-inputs", "inputs")
        self.month = data["month"]
        self.sources = data["sources"]

    def manifest(self, paths):
        """The reader input without retrieval times, so the output has one digest."""
        records = []
        for source in self.sources:
            item = {k: source[k] for k in ("kind", "month", "url", "sha256")}
            if source.get("id"):
                item["id"] = source["id"]
            path = str(paths[source["month"], source["kind"]].resolve())
            try:
                path.encode()
            except UnicodeEncodeError as exc:
                raise Problem("unusable-path", "sources") from exc
            records.append(item | {"path": path})
        records.sort(key=lambda r: (r["month"], r["kind"]))
        months = calendar(self.month, WINDOW)
        return {"version": 1, "month": self.month, "months": months, "sources": records}


def seen(path):
    try:
        return stamp(path)
    except OSError:
        return None


def names(folder):
    try:
        return sorted(os.listdir(folder))
    except OSError:
        return None


class Battery:
    def __init__(self, reader, sources, *, runs=3, warmup=1, expected=(), work=None):
        self.reader, self.sources = reader, sources
        self.runs, self.warmup = runs, warmup
        self.expected = dict(expected)
        self.work = work
        self.report = Report(
            "replay",
            {
                "reader": reader.sha,
                "network": "separate empty namespace"
                if reader.prefix
                else "not isolated",
                "runs": runs,
                "warmup": warmup,
            },
        )
        self.report.tables.append(
            {
                "title": "Editions",
                "note": "The output folder of a reader that was stopped or refused can "
                "hold a partial file. Only a run with exit 0 has a result.",
                "columns": ["Month", "Result", "Reader code", *OUTPUTS],
                "rows": [],
            }
        )
        self.measured = []
        self.answered = set()

    def run(self, items):
        self.report.subject = {"months": [i.month for i in items]}
        for item in items:
            self.one(item)
        self.report.check("reader-unchanged")
        if not self.reader.same():
            self.report.row("reader-unchanged", "reader-changed")
        for (month, name), wanted in sorted(self.expected.items()):
            if (month, name) not in self.answered:
                self.report.check("expected-output")
                self.report.row(
                    "expected-output",
                    "not-compared",
                    "unverified",
                    month=month,
                    type=name,
                    note=f"no accepted run to compare with {wanted[:12]}",
                )
        return self.report

    def one(self, item):
        report, month = self.report, item.month
        report.check("source-files", len(item.sources))
        paths = {}
        for source in item.sources:
            path, reason = self.sources.path(source)
            if path is None:
                report.row(
                    "source-files",
                    reason,
                    "unverified",
                    month=source["month"],
                    source=source["kind"],
                )
            else:
                paths[source["month"], source["kind"]] = path
        if len(paths) != len(item.sources):
            report.check("reader-exit")
            report.row("reader-exit", "reader-not-run", "unverified", month=month)
            self.line(month, "not run", None, {})
            return
        files = [*paths.values(), *(item.edition.files if item.edition else ())]
        folders = sorted({p.parent for p in files})
        before = [seen(p) for p in files], [names(p) for p in folders]
        results, first = [], None
        with tempfile.TemporaryDirectory(
            prefix="market-replay-", dir=self.work
        ) as temp:
            root = Path(temp)
            manifest = root / "inputs.json"
            manifest.write_text(json.dumps(item.manifest(paths)), encoding="utf-8")
            for number in range(self.warmup + self.runs):
                folder = root / str(number)
                folder.mkdir()
                output = folder / "output"
                result = self.reader.run(manifest, output, folder)
                results.append(result)
                if not self.accepted(result, month):
                    break
                if first is None:
                    first = output
                else:
                    shutil.rmtree(folder)
            measured = results[self.warmup :]
            self.measured.append(
                {"month": month, "warmup": results[: self.warmup], "runs": measured}
            )
            self.stable(results, month)
            if first and item.edition:
                Agreement(item.edition, first, report).run()
        report.check("inputs-unchanged", len(files))
        if [seen(p) for p in files] != before[0]:
            report.row("inputs-unchanged", "input-changed", month=month)
        if [names(p) for p in folders] != before[1]:
            # Another program can also add a file there, so a person decides.
            report.row(
                "inputs-unchanged", "input-folder-changed", "review", month=month
            )
        last = results[-1]
        ended = "accepted" if last["exit"] == 0 else "failed"
        if last["diagnostic"].get("error") in REFUSALS:
            ended = "refused"
        self.line(
            month,
            "stopped" if last["expired"] or last["exit"] < 0 else ended,
            last["diagnostic"].get("error"),
            last["outputs"],
        )

    def accepted(self, result, month):
        report = self.report
        report.check("reader-exit")
        if result["exit"] == 0:
            missing = [name for name in OUTPUTS if name not in result["outputs"]]
            for name in missing:
                report.row("reader-exit", "missing-output", month=month, type=name)
            return not missing
        words = result["diagnostic"]
        where = {"month": words.get("month") or month, "source": words.get("kind", "")}
        if result["expired"] or result["exit"] < 0:
            label = "reader-timeout" if result["expired"] else "reader-killed"
            report.row("reader-exit", label, "unverified", **where)
        elif words.get("error") in REFUSALS:
            report.row("reader-exit", "reader-refused", note=words["error"], **where)
        else:
            note = words.get("error", "no documented diagnostic")
            report.row("reader-exit", "reader-failed", "unverified", note=note, **where)
        return False

    def stable(self, results, month):
        """Every accepted run of one input must write the same bytes."""
        report = self.report
        good = [
            r["outputs"]
            for r in results
            if r["exit"] == 0 and len(r["outputs"]) == len(OUTPUTS)
        ]
        if not good:
            return
        if len(good) == 1:
            report.check("same-output")
            report.row("same-output", "one-run", "unverified", month=month)
        for name in OUTPUTS:
            report.check("same-output", len(good))
            found = {o[name]["sha256"] for o in good}
            if len(found) > 1:
                report.row("same-output", "output-changes", month=month, type=name)
            wanted = self.expected.get((month, name))
            if wanted:
                self.answered.add((month, name))
                report.check("expected-output")
                if found != {wanted}:
                    report.row(
                        "expected-output", "unexpected-output", month=month, type=name
                    )

    def line(self, month, state, code, outputs):
        found = [outputs.get(name, {}).get("sha256") for name in OUTPUTS]
        self.report.tables[0]["rows"].append([month, state, code, *found])

    def measurements(self):
        """Medians and ranges of the complete runs, never in the comparable report."""
        rows = []
        for item in self.measured:
            for name in MEASURES:
                values = [
                    r[name]
                    for r in item["runs"]
                    if r["exit"] == 0 and r[name] is not None
                ]
                if values:
                    rows.append(
                        {
                            "month": item["month"],
                            "measure": name,
                            "runs": len(values),
                            "median": median(values),
                            "least": min(values),
                            "greatest": max(values),
                        }
                    )
        return rows


class Agreement:
    """The reader's two files against the values that the edition publishes."""

    def __init__(self, edition, folder, report):
        self.edition, self.report, self.folder = edition, report, folder

    def run(self):
        """A result that cannot be interpreted is a finding about the reader."""
        self.report.check("edition-agreement", len(self.edition.places))
        try:
            self.fleet, self.models = (
                parse(bounded(self.folder / name, LIMIT, "missing-output", "replay"))
                for name in OUTPUTS
            )
            self.compare()
        except (ArithmeticError, AttributeError, LookupError, TypeError, ValueError):
            self.report.row(
                "edition-agreement", "invalid-output", month=self.edition.month
            )

    def differ(self, label, expected, observed, code, **fields):
        if expected != observed:
            fields.setdefault("month", self.edition.month)
            self.report.row(
                "edition-agreement",
                label,
                code=code,
                expected=expected,
                observed=observed,
                **fields,
            )

    def compare(self):
        ours, fleet, models = (
            self.edition.places,
            self.fleet["places"],
            self.models["places"],
        )
        for code in sorted(ours.keys() ^ fleet.keys() | ours.keys() ^ models.keys()):
            self.report.row(
                "edition-agreement",
                "place-missing",
                month=self.edition.month,
                code=code,
            )
        for code in sorted(ours.keys() & fleet.keys() & models.keys()):
            self.place(code, ours[code], fleet[code], models[code])
        self.records()
        month, months = self.edition.month, self.edition.months
        if (fleet_months := self.fleet["months"]) != months or not (
            self.fleet["month"] == self.models["month"] == month
        ):
            self.report.row(
                "edition-agreement",
                "months-differ",
                month=month,
                note=f"{len(fleet_months)} months",
            )

    def place(self, code, ours, fleet, models):
        self.differ("total-differs", fleet["total"], ours["total"], code)
        self.differ("residual-differs", fleet["unassigned"], ours["unassigned"], code)
        if (fleet["name"], fleet["uf"]) != (ours["name"], ours["uf"]):
            self.report.row(
                "edition-agreement", "name-differs", month=self.edition.month, code=code
            )
        for month, n in zip(self.fleet["months"], fleet["history"], strict=True):
            self.differ(
                "history-differs", n, ours["history"].get(month), code, month=month
            )
        for key, field, month in (
            ("types", "count", self.edition.month),
            ("annualTypes", "previous", self.edition.months[0]),
        ):
            found = fleet.get(key) or {}
            stated = {t["name"]: t[field] for t in ours["types"] if field in t}
            for name in sorted(found.keys() | stated.keys()):
                self.differ(
                    "types-differ",
                    found.get(name),
                    stated.get(name),
                    code,
                    type=name,
                    month=month,
                )
        self.differ("renavam-differs", models["total"], ours["modelTotal"], code)
        for name in ("brands", "models"):
            found = [[t["name"], t["count"]] for t in ours[name]["top"]]
            unknown = models["unknown" + name.title()]
            rest = models["total"] - unknown - sum(n for _, n in models[name])
            stated = ours[name]["unknown"], ours[name]["other"]
            if [list(v) for v in models[name]] != found or stated != (unknown, rest):
                self.report.row(
                    "edition-agreement",
                    "ranking-differs",
                    month=self.edition.month,
                    code=code,
                    type=name,
                )

    def records(self):
        for key, expected in (
            ("total", self.fleet["places"]["BR"]["total"]),
            ("areas", len(self.fleet["places"])),
        ):
            stated = self.edition.manifest[key]
            self.differ("total-differs", expected, stated, "BR", type=f"manifest {key}")
        source = dict(self.models["source"])
        control = source.pop("crosscheck")
        self.differ(
            "renavam-differs",
            source["unassigned"],
            self.edition.places["BR"]["modelUnassigned"],
            "BR",
            type="unassigned",
        )
        found = {
            (s["month"], s["kind"]): s
            for s in (*self.fleet["sources"], source, control)
        }
        extra = found.keys() - {(s["month"], s["kind"]) for s in self.edition.sources}
        for month, kind in sorted(extra):
            self.report.row(
                "edition-agreement", "source-record-differs", month=month, source=kind
            )
        for ours in self.edition.sources:
            other = found.pop((ours["month"], ours["kind"]), {})
            keys = {*ours, "rows", "total", "rejected"}
            if any(k not in ours or other.get(k) != ours[k] for k in keys):
                self.report.row(
                    "edition-agreement",
                    "source-record-differs",
                    month=ours["month"],
                    source=ours["kind"],
                )


def host():
    """Facts that change how a measurement must be read. No name or address."""
    model = ""
    with open("/proc/cpuinfo", encoding="utf-8") as handle:
        for line in handle:
            if line.startswith("model name"):
                model = line.partition(":")[2].strip()
                break
    with open("/proc/meminfo", encoding="ascii") as handle:
        memory = dict(line.split(":") for line in handle)
    governor = Path("/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor")
    return {
        "cpu": model,
        "threads": os.cpu_count(),
        "memoryKiB": int(memory["MemTotal"].split()[0]),
        "availableKiB": int(memory["MemAvailable"].split()[0]),
        "governor": governor.read_text().strip() if governor.is_file() else None,
        "load": [round(v, 1) for v in os.getloadavg()],
    }
