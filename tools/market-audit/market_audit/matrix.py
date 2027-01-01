"""BUC-MARKET-AUDIT-MATRIX: known changes of format against the unchanged reader."""

import json
import os
import shutil
import signal
import subprocess
import tempfile
import time
from datetime import date
from pathlib import Path

from market_audit import admission, synthetic
from market_audit.cases import DEFECTS, GROUPS, Case, corpus
from market_audit.edition import Edition, Sources, digest
from market_audit.places import Geography
from market_audit.replay import ENVIRONMENT, OUTPUTS, SIGNALS, Battery, Inputs
from market_audit.report import Report
from market_audit.verify import verify

NAMES = (*GROUPS, "admission", "process", "defects")
# A death signal only covers the time after setpriv arms it. Check the
# expected parent in a fresh shell after that point, before starting work.
CHECK_PARENT = '[ "$PPID" = "$1" ] || exit 125; shift; exec "$@"'
FOLLOW = ["setpriv", "--pdeathsig", "KILL", "--"]


class Bench:
    def __init__(self, reader, work=None):
        self.reader = reader
        self.work = work
        self.report = Report(
            "matrix",
            {
                "reader": reader.sha,
                "network": "separate empty namespace"
                if reader.prefix
                else "not isolated",
                "evidence": "synthetic. It says nothing about an official edition",
            },
        )
        self.rows = {}
        self.geography = None

    def run(self, groups, only=()):
        chosen = [g for g in NAMES if g in groups]
        self.report.subject = {"groups": chosen}
        with tempfile.TemporaryDirectory(
            prefix="market-matrix-", dir=self.work
        ) as temp:
            self.root = Path(temp)
            self.geography = Geography(synthetic.geography(self.root))
            self.base = {}
            for group in chosen:
                for case in self.cases(group):
                    if not only or case.name in only:
                        self.one(group, case)
        for group in chosen:
            self.report.tables.append(
                {
                    "title": f"Group {group}",
                    "columns": [
                        "Case",
                        "Decision",
                        "Change",
                        "Reader",
                        "Audit",
                        "Result",
                    ],
                    "rows": self.rows.get(group, []),
                }
            )
        if "defects" in chosen:
            self.report.tables.append(self.proposals(only))
        return self.report

    @staticmethod
    def cases(group):
        if group in GROUPS:
            return GROUPS[group]
        return {
            "admission": admission.ADMISSION,
            "process": PROCESS,
            "defects": (*DEFECTS, *admission.DEFECTS),
        }[group]

    def one(self, group, case):
        self.report.check(group)
        folder = Path(tempfile.mkdtemp(prefix="case-", dir=self.root))
        try:
            if group == "defects":
                line, good, note = self.defect(case, folder)
            elif group == "admission":
                line, good, note = self.admission(case)
            elif group == "process":
                line, good, note = self.process(case, folder)
            else:
                line, good, note = self.format(case, folder)
        finally:
            shutil.rmtree(folder, ignore_errors=True)
        result = (
            "as expected"
            if good
            else "defect present"
            if group == "defects"
            else "DIFFERENT"
        )
        decision = getattr(case, "decision", getattr(case, "priority", ""))
        if "not run" in line[:1]:
            result = "not run"
            self.report.row(group, "case-not-run", "unverified", type=case.name)
        self.rows.setdefault(group, []).append(
            [case.name, decision, case.title, *line, result]
        )
        if not good and result != "not run":
            label = "known-defect" if group == "defects" else "unexpected-behaviour"
            self.report.row(group, label, type=case.name, note=note)

    # The reader and this audit on the same synthetic files.

    def read(self, made, folder):
        """Run the reader. An accepted output also becomes an edition to audit."""
        files = folder / "files"
        files.mkdir()
        manifest = folder / "inputs.json"
        manifest.write_text(json.dumps(made.inputs(files)), encoding="utf-8")
        output = folder / "output"
        result = self.reader.run(manifest, output, folder)
        if result["exit"]:
            words = result["diagnostic"]
            left = output.exists() and any((output / n).exists() for n in OUTPUTS)
            return (
                words.get("error", "no-diagnostic"),
                words.get("kind", ""),
                left,
                None,
            )
        if len(result["outputs"]) != len(OUTPUTS):
            return "no output", "", False, None
        data = [json.loads((output / name).read_bytes()) for name in OUTPUTS]
        return "accepted", "", False, data

    def baseline(self, month):
        if month not in self.base:
            folder = self.root / ("base-" + month)
            folder.mkdir()
            data = self.read(corpus(month), folder)[3]
            if data is None:
                raise RuntimeError("the baseline was refused")
            self.base[month] = [part["places"] for part in data]
        return self.base[month]

    def audit(self, data, folder):
        """Assemble the accepted numbers as update.py does, then verify them."""
        edition = folder / "edition"
        reviewed = date(2027, 3, 1).isoformat()
        try:
            content, manifest = synthetic.assembled(*data, reviewed)
        except (ValueError, KeyError, TypeError):
            return "not assembled", set()
        synthetic.importer("release").publish(edition, content, manifest)
        report = verify(
            Edition(edition), Sources([folder / "files"]), self.geography, deep=True
        )
        verdict = report.finish()[2]
        return verdict, {row["class"] for row in report.rows}

    def format(self, case, folder):
        made = case.make()
        state, kind, left, data = self.read(made, folder)
        line, good = [state + (f" · {kind}" if kind else ""), "—"], not left
        if case.reader in ("same", "accepted"):
            if data is None:
                return line, False, "refused"
            if case.reader == "same":
                same = [part["places"] for part in data] == self.baseline(made.month)
                line[0] = "same numbers" if same else "other numbers"
                good = good and same
            verdict, classes = self.audit(data, folder)
            line[1] = verdict + (
                f" · {case.finds}" if case.finds in classes and case.finds else ""
            )
            good = (
                good
                and verdict == case.audit
                and (not case.finds or case.finds in classes)
            )
        else:
            good = (
                good and state == case.reader and (not case.kind or kind == case.kind)
            )
        return line, good, " · ".join(line)

    def defect(self, case, folder):
        """`now` keeps the evidence honest: another behaviour is reported too."""
        if case in admission.DEFECTS:
            state, detail = admission.outcome(case)
            line = [f"{state} · {detail}" if detail else state, "—"]
            return line, state == case.wanted, self.wanted(case, state == case.now)
        made = case.make()
        state, kind, _, data = self.read(made, folder)
        line = [state + (f" · {kind}" if kind else ""), "—"]
        if data is None:
            fixed = case.wanted == "refused"
        else:
            same = [part["places"] for part in data] == self.baseline(made.month)
            fixed = case.wanted == "same" and same
            line[0] = "same numbers" if same else "other numbers"
            verdict, classes = self.audit(data, folder)
            line[1] = verdict + (f" · {case.finds}" if case.finds in classes else "")
        now = state == case.now and (not case.kind or kind == case.kind)
        return line, fixed, self.wanted(case, now)

    @staticmethod
    def wanted(case, now):
        note = "reproduced" if now else "another behaviour than the recorded one"
        return f"{note}. Wanted: {case.wanted}. {case.rule}. {case.impact}"

    def proposals(self, only=()):
        """What each defect costs and what its owner could change."""
        return {
            "title": "Proposed corrections",
            "note": "Another module owns each of them. Nothing here was changed there.",
            "columns": ["Priority", "Defect", "Impact", "Correction", "Rule"],
            "rows": sorted(
                [d.priority, d.name, d.impact, d.fix, d.rule]
                for d in self.cases("defects")
                if not only or d.name in only
            ),
        }

    def admission(self, case):
        state, detail = admission.outcome(case)
        good = state in case.reader.split("|")
        good = good and (not case.finds or detail == case.finds)
        return [f"{state} · {detail}" if detail else state, "—"], good, state

    def process(self, case, folder):
        state = case.make(self, folder)
        return [state, "—"], state == case.reader, state


# Failures of the process, on private copies of the synthetic files.


def prepared(bench, folder):
    files = folder / "files"
    files.mkdir()
    manifest = folder / "inputs.json"
    manifest.write_text(json.dumps(corpus().inputs(files)), encoding="utf-8")
    return manifest


def words(result):
    return result["diagnostic"].get("error") or (
        "accepted" if not result["exit"] else "none"
    )


def output_exists(bench, folder):
    manifest, output = prepared(bench, folder), folder / "output"
    output.mkdir()
    (output / "fleet.json").write_text("the last good result")
    result = bench.reader.run(manifest, output, folder)
    kept = (output / "fleet.json").read_text() == "the last good result"
    alone = [p.name for p in output.iterdir()] == ["fleet.json"]
    return words(result) + (" · kept" if kept and alone else " · CHANGED")


def same_bytes(bench, folder):
    manifest, found = prepared(bench, folder), set()
    before = {p.name: digest(p) for p in (folder / "files").iterdir()}
    for number in range(3):
        place = folder / str(number)
        place.mkdir()
        result = bench.reader.run(manifest, place / "output", place)
        found.add(tuple(result["outputs"].get(n, {}).get("sha256") for n in OUTPUTS))
    after = {p.name: digest(p) for p in (folder / "files").iterdir()}
    count = 0 if None in {sha for shas in found for sha in shas} else len(found)
    return f"{count} result · inputs {'kept' if after == before else 'CHANGED'}"


def full_disk(bench, folder):
    """A 16 KiB filesystem in a private mount namespace. The reader needs more."""
    manifest = prepared(bench, folder)
    small = folder / "small"
    small.mkdir()
    script = (
        'mount -t tmpfs -o size=16k none "$1" || exit 90; '
        'setpriv --pdeathsig KILL -- sh -c "$4" sh "$$" "$2" '
        '--inputs "$3" --output "$1/output"; code=$?; '
        'ls -A "$1/output" 2>/dev/null | sed "s/^/left:/" >&2; exit $code'
    )
    if not bench.reader.prefix:
        return "not run"
    command = ["unshare", "-Urnm", "sh", "-c", script, "sh"]
    command += [str(small), str(bench.reader.path), str(manifest), CHECK_PARENT]
    with started(bench, command, stderr=subprocess.PIPE, text=True) as child:
        try:
            _, err = child.communicate(timeout=bench.reader.limit)
        except subprocess.TimeoutExpired:
            return "timeout"
    if child.returncode == 90:
        return "not run"
    lines = err.splitlines()
    left = sorted(v for v in lines if v.startswith("left:"))
    code = next((json.loads(v)["error"] for v in lines if v.startswith("{")), "none")
    return code + (" · nothing left" if not left else " · " + " ".join(left))


def killed(bench, folder):
    """Stop the reader at 20 moments over its whole duration, then repeat it.

    The first moment is the start, so at least one run is always stopped. What a
    stopped run leaves depends on the moment, so it is not part of the answer.
    """
    manifest, codes = prepared(bench, folder), []
    before = {p.name: digest(p) for p in (folder / "files").iterdir()}
    begun = time.monotonic()
    command = reading(bench, manifest)
    with started(bench, [*command, str(folder / "timed")]) as child:
        if ended(bench, child) != 0:
            return "not run"
    wall = time.monotonic() - begun
    for number in range(20):
        with started(bench, [*command, str(folder / f"killed-{number}")]) as child:
            time.sleep(wall * number / 20)
            child.kill()
            codes.append(child.wait())
    place = folder / "again"
    place.mkdir()
    again = bench.reader.run(manifest, place / "output", place)
    after = {p.name: digest(p) for p in (folder / "files").iterdir()}
    return " · ".join(
        (
            "stopped" if -signal.SIGKILL in codes else "never stopped",
            f"inputs {'kept' if after == before else 'CHANGED'}",
            f"repeat {words(again)}",
        )
    )


def killed_while_writing(bench, folder):
    """The system stops the reader with a signal at its first 4096 bytes."""
    manifest, output = prepared(bench, folder), folder / "output"
    limits = ["prlimit", "--fsize=4096:4096", "--core=1:1", "--"]
    command = [*limits, *reading(bench, manifest), str(output)]
    with started(bench, command) as child:
        code = ended(bench, child)
    left = [n for n in OUTPUTS if (output / n).exists()]
    return " · ".join(
        (
            "stopped by a signal" if code == -signal.SIGXFSZ else f"exit {code}",
            "partial files stay" if left else "nothing left",
        )
    )


def concurrent(bench, folder):
    """Four readers with one output folder. Only one may own it."""
    manifest, mixed = prepared(bench, folder), 0
    place = folder / "alone"
    place.mkdir()
    alone = bench.reader.run(manifest, place / "output", place)["outputs"]
    wanted = {name: found["sha256"] for name, found in alone.items()}
    for number in range(5):
        output = folder / f"shared-{number}"
        command = [*reading(bench, manifest), str(output)]
        children = []
        try:
            for _ in range(4):
                children.append(started(bench, command))
                children[-1].listen()
            codes = [ended(bench, child) for child in children]
        finally:
            for child in children:
                child.kill()
                child.wait()
        found = {n: digest(output / n) for n in OUTPUTS if (output / n).exists()}
        mixed += found != wanted or codes.count(0) != 1
    return f"{mixed} mixed results"


def reading(bench, manifest):
    return [str(bench.reader.path), "--inputs", str(manifest), "--output"]


class started(subprocess.Popen):
    """The reader as `replay` starts it, and stopped when the block ends.

    A signal waits until somebody can stop the reader. Before that, the reader
    would write again into a folder that the interruption already removed.
    """

    def __init__(self, bench, command, **options):
        options.setdefault("stderr", subprocess.DEVNULL)
        guard = ["sh", "-c", CHECK_PARENT, "sh", str(os.getpid())]
        self.mask = signal.pthread_sigmask(signal.SIG_BLOCK, SIGNALS)
        try:
            super().__init__(
                [*bench.reader.prefix, *FOLLOW, *guard, *command],
                env=ENVIRONMENT,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.DEVNULL,
                preexec_fn=self.listen,
                **options,
            )
        except BaseException:
            self.listen()
            raise

    def listen(self):
        signal.pthread_sigmask(signal.SIG_SETMASK, self.mask)

    def __enter__(self):
        try:
            self.listen()
            return self
        except BaseException:
            self.__exit__(None, None, None)
            raise

    def __exit__(self, *details):
        self.kill()
        return super().__exit__(*details)


def ended(bench, child):
    try:
        return child.wait(timeout=bench.reader.limit)
    except subprocess.TimeoutExpired:
        return "timeout"


def one_input_fails(bench, folder):
    """A battery goes on after an edition without all its files."""
    items = []
    for month in ("2026-09", "2026-10"):
        files = folder / month
        files.mkdir()
        made = corpus(month)
        records = made.sources(files)
        path = folder / (month + ".json")
        path.write_text(json.dumps({"month": month, "sources": records}))
        if month == "2026-09":
            os.unlink(records[0]["path"])
        items.append((files, Inputs(path)))
    battery = Battery(bench.reader, Sources([f for f, _ in items]), runs=1)
    report = battery.run([i for _, i in items])
    return " · ".join(r[1] for r in report.tables[0]["rows"])


def process_case(name, title, make, reader):
    return Case(name, "contained", title, make, reader)


PROCESS = (
    process_case(
        "output-exists",
        "The output folder already has a result",
        output_exists,
        "output_exists · kept",
    ),
    process_case(
        "repeat",
        "Three runs on the same files",
        same_bytes,
        "1 result · inputs kept",
    ),
    process_case(
        "disk-full",
        "No space for the output",
        full_disk,
        "io · nothing left",
    ),
    process_case(
        "killed",
        "SIGKILL at 20 moments of one run",
        killed,
        "stopped · inputs kept · repeat accepted",
    ),
    process_case(
        "killed-while-writing",
        "A signal while the reader writes. Only its exit status is proof",
        killed_while_writing,
        "stopped by a signal · partial files stay",
    ),
    process_case(
        "concurrent",
        "Four readers on one output folder, five times",
        concurrent,
        "0 mixed results",
    ),
    process_case(
        "one-input-fails",
        "A battery with one incomplete edition",
        one_input_fails,
        "not run · accepted",
    ),
)
