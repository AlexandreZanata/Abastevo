"""BUC-MARKET-AUDIT-REPLAY: run the unchanged reader again on verified inputs."""

import hashlib
import json
import os
import re
import shutil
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
WORD = re.compile(r"[a-z_-]{1,40}")
ISOLATION = ["unshare", "--user", "--map-root-user", "--net", "--"]


def digest(path):
    with path.open("rb") as handle:
        return hashlib.file_digest(handle, "sha256").hexdigest()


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
        try:
            if self.cpu is not None:
                os.sched_setaffinity(0, {self.cpu})
            done = subprocess.run(command, capture_output=True, text=True, check=False)
        finally:
            os.sched_setaffinity(0, before)
        if done.returncode:
            raise Problem("reader-not-started", "reader")
        result = json.loads(done.stdout)
        result["diagnostic"] = diagnostic(err)
        result["load"] = [round(v, 1) for v in os.getloadavg()]
        result["outputs"] = {}
        for name in OUTPUTS:
            path = output / name
            if path.is_file():
                entry = {"bytes": path.stat().st_size, "sha256": digest(path)}
                result["outputs"][name] = entry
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
                data = json.loads(raw)
                good = MONTH.fullmatch(data["month"]) and data["sources"]
                for s in data["sources"]:
                    good = good and s["kind"] in SUFFIX and MONTH.fullmatch(s["month"])
                    good = (
                        good
                        and SHA.fullmatch(s["sha256"])
                        and isinstance(s["url"], str)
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
            path = paths[source["month"], source["kind"]].resolve()
            records.append(item | {"path": str(path)})
        records.sort(key=lambda r: (r["month"], r["kind"]))
        months = calendar(self.month, WINDOW)
        return {"version": 1, "month": self.month, "months": months, "sources": records}


def stamps(paths):
    return {key: stamp(path) for key, path in paths.items()}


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
                "columns": ["Month", "Result", "Reader code", *OUTPUTS],
                "rows": [],
            }
        )
        self.measured = []

    def run(self, items):
        self.report.subject = {"months": [i.month for i in items]}
        for item in items:
            self.one(item)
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
            self.line(month, "not run", None, {})
            return
        before = stamps(paths)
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
            if first and item.edition and results[0]["exit"] == 0:
                Agreement(item.edition, first, report).run()
        report.check("inputs-unchanged", len(paths))
        if stamps(paths) != before:
            report.row("inputs-unchanged", "input-changed", month=month)
        last = results[-1]
        self.line(
            month,
            "accepted" if last["exit"] == 0 else "refused",
            last["diagnostic"].get("error"),
            last["outputs"],
        )

    def accepted(self, result, month):
        report = self.report
        report.check("reader-exit")
        if result["exit"] == 0:
            return True
        words = result["diagnostic"]
        where = {"month": words.get("month") or month, "source": words.get("kind", "")}
        if result["expired"] or result["exit"] < 0:
            label = "reader-timeout" if result["expired"] else "reader-killed"
            report.row("reader-exit", label, "unverified", **where)
        else:
            note = words.get("error", "no documented diagnostic")
            report.row("reader-exit", "reader-refused", note=note, **where)
        return False

    def stable(self, results, month):
        """Every accepted run of one input must write the same bytes."""
        report = self.report
        good = [r["outputs"] for r in results if r["exit"] == 0]
        if not good:
            return
        for name in OUTPUTS:
            report.check("same-output", len(good))
            found = {o.get(name, {}).get("sha256") for o in good}
            if len(found) > 1 or None in found:
                report.row("same-output", "output-changes", month=month, type=name)
            wanted = self.expected.get((month, name))
            if wanted:
                report.check("expected-output")
                if found != {wanted}:
                    report.row(
                        "expected-output", "unexpected-output", month=month, type=name
                    )

    def line(self, month, state, code, outputs):
        found = [outputs.get(name, {}).get("sha256") for name in OUTPUTS]
        self.report.tables[0]["rows"].append([month, state, code, *found])

    def measurements(self):
        """Medians and ranges. They never enter the comparable report."""
        rows = []
        for item in self.measured:
            for name in MEASURES:
                values = [r[name] for r in item["runs"] if r[name] is not None]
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
        self.edition, self.report = edition, report
        try:
            self.fleet, self.models = (
                json.loads(bounded(folder / name, LIMIT, "missing-output", "replay"))
                for name in OUTPUTS
            )
        except ValueError as exc:
            raise Problem("invalid-output", "replay", month=edition.month) from exc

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

    def run(self):
        ours, fleet, models = (
            self.edition.places,
            self.fleet["places"],
            self.models["places"],
        )
        self.report.check("edition-agreement", len(ours))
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

    def place(self, code, ours, fleet, models):
        self.differ("total-differs", fleet["total"], ours["total"], code)
        for month, n in zip(self.fleet["months"], fleet["history"], strict=True):
            self.differ(
                "history-differs", n, ours["history"].get(month), code, month=month
            )
        base = fleet.get("annualTypes") or {}
        for item in ours["types"]:
            name = item["name"]
            self.differ(
                "types-differ", fleet["types"].get(name), item["count"], code, type=name
            )
            self.differ(
                "types-differ",
                base.get(name),
                item.get("previous"),
                code,
                type=name,
                month=self.edition.months[0],
            )
        self.differ("renavam-differs", models["total"], ours["modelTotal"], code)
        for name in ("brands", "models"):
            found = [[t["name"], t["count"]] for t in ours[name]["top"]]
            unknown = models["unknown" + name.title()]
            if [list(v) for v in models[name]] != found or unknown != ours[name][
                "unknown"
            ]:
                self.report.row(
                    "edition-agreement",
                    "ranking-differs",
                    month=self.edition.month,
                    code=code,
                    type=name,
                )

    def records(self):
        source = dict(self.models["source"])
        control = source.pop("crosscheck")
        found = {
            (s["month"], s["kind"]): s
            for s in (*self.fleet["sources"], source, control)
        }
        for ours in self.edition.sources:
            other = found.pop((ours["month"], ours["kind"]), {})
            if {k: other.get(k) for k in ours} != ours:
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
