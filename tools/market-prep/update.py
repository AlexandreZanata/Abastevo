"""Check Senatran and RENAVAM inputs and prepare a private edition via Rust."""

import argparse
import gzip
import json
import re
import signal
import subprocess
import sys
import tempfile
import traceback
import zlib
from contextlib import suppress
from datetime import datetime, timezone
from pathlib import Path

import models
import sources

import release

DRIFT = {
    "invalid_schema",
    "invalid_digest",
    "invalid_input",
    "invalid_location",
    "invalid_count",
    "invalid_archive",
    "duplicate",
    "mismatch",
    "missing_place",
    "unexpected_title",
    "repeated_month",
    "sudden_zero",
}
FIELDS = ("kind", "month", "sha256", "url", "id")


def identity(records):
    return sorted(tuple(item.get(k, "") for k in FIELDS) for item in records)


def native(binary, inputs, directory):
    path = directory / "inputs.json"
    allowed = (*FIELDS, "path", "obtainedAt")
    release.replace(
        path,
        release.encode(
            {
                **inputs,
                "sources": [
                    {k: s[k] for k in allowed if k in s} for s in inputs["sources"]
                ],
            }
        ),
    )
    result = subprocess.run(
        [binary, "--inputs", path, "--output", directory],
        check=False,
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.PIPE,
        timeout=900,
    )
    if result.returncode:
        try:
            problem = json.loads(result.stderr)
            reason, kind, period = problem["error"], problem["kind"], problem["month"]
            if reason in DRIFT and (
                kind == "inputs"
                or any(
                    (s["kind"], s["month"]) == (kind, period) for s in inputs["sources"]
                )
            ):
                raise sources.Failure(
                    reason, kind=kind, month=period if kind != "inputs" else ""
                )
        except (TypeError, ValueError, KeyError):
            pass
        raise sources.Failure("preparer-failed", 2)
    return tuple(
        json.loads((directory / name).read_bytes())
        for name in ("fleet.json", "models.json")
    )


def current_edition(current):
    if current is None:
        return {}
    try:
        manifest = json.loads(models.read_small(current / "manifest.json"))
        # Verify the content address and the canonical header, without inflating
        # 5,599 records into the idle scheduler just to check their version.
        sha = manifest["sha256"]
        release.require(
            manifest["version"] == 1 and re.fullmatch("[0-9a-f]{64}", sha),
            "bad manifest",
        )
        archive = current / (sha + ".json.gz")
        release.require(models.digest(archive) == sha, "damaged active edition")
        header = (
            b'{"metadata":'
            + release.encode({k: v for k, v in manifest.items() if k != "sha256"})
            + b',"places":'
        )
        with gzip.open(archive) as handle:
            release.require(handle.read(len(header)) == header, "wrong active metadata")
        return manifest
    except (OSError, EOFError, KeyError, TypeError, ValueError, zlib.error) as exc:
        raise sources.Failure("invalid-current", 2) from exc


def isolated(args):
    paths = [args.cache, args.current, args.candidate, args.health, args.report]
    paths = [p.resolve() for p in paths if p is not None]
    return not any(
        a.is_relative_to(b) or b.is_relative_to(a)
        for i, a in enumerate(paths)
        for b in paths[:i]
    )


def matches(edition, inputs):
    return edition.get("month") == inputs["month"] and identity(
        edition["sources"]
    ) == identity(inputs["sources"])


def run(args, health, today):
    current = current_edition(args.current)
    health["current"] = current.get("month")
    inputs = sources.collect(
        args.cache,
        health["sources"],
        today,
        current.get("month"),
        args.month,
        offline=args.offline,
        refresh=args.refresh,
    )
    # Before the candidate changes: a value that JSON cannot hold stops the run.
    accepted = release.encode(inputs)
    health["month"] = inputs["month"]
    if health["month"] < current.get("month", ""):
        raise sources.Failure("regression")
    same = matches(current, inputs)
    health["changed"] = not same
    pending = {}
    if not same and (args.candidate / "manifest.json").exists():
        try:
            pending = current_edition(args.candidate)
        except sources.Failure as exc:
            raise sources.Failure("invalid-candidate", 2) from exc
        if pending["month"] > inputs["month"]:
            raise sources.Failure("regression")
    reuse = matches(pending, inputs)
    if same and not args.force:
        health.update(status="unchanged", sha256=current["sha256"])
    elif reuse and not args.force:
        health.update(status="prepared", sha256=pending["sha256"], reused=True)
    else:
        with tempfile.TemporaryDirectory(dir=args.cache) as directory:
            fleet, models_data = native(args.binary, inputs, Path(directory))
        matched = current if same else pending if reuse else {}
        reviewed = matched.get("reviewed", today.isoformat())
        try:
            data, meta = release.assemble(fleet, models_data, reviewed)
            del fleet, models_data
            if meta["month"] != inputs["month"] or identity(
                meta["sources"]
            ) != identity(inputs["sources"]):
                raise sources.Failure("incomplete-output")
        except release.Coverage:
            raise  # `failure` has its own reason for it.
        except (KeyError, ValueError, TypeError, IndexError) as exc:
            raise sources.Failure("invalid-edition") from exc
        if same and release.content(data, meta) != release.unpack(
            args.current, current
        ):
            raise sources.Failure("different-edition", 2)
        release.publish(args.candidate, data, meta)
        sha = json.loads(models.read_small(args.candidate / "manifest.json"))["sha256"]
        health.update(status="prepared", sha256=sha)
    release.replace(args.cache / "inputs.json", accepted)


def markdown(health):
    lines = [
        "## Mercado source check",
        "",
        f"Result **{health['status']}**",
        f"Checked at {health['checkedAt']}",
        f"Serving month {health.get('current') or 'none'}",
        f"Selected month {health.get('month') or 'none'}",
    ]
    if "reason" in health:
        lines.extend(["", f"Reason `{health['reason']}`"])
    lines.extend(["", "| Resource | Period | Result | Detail |", "|---|---|---|---|"])
    for row in health["sources"]:
        detail = row.get("reason") or row.get("latest") or row.get("action", "")
        if row.get("revision"):
            detail += " · changed"
        lines.append(f"| {row['kind']} | {row['month']} | {row['status']} | {detail} |")
    lines.extend(
        ["", "See `docs/product/market-health.md` for diagnosis and recovery.", ""]
    )
    return "\n".join(lines).encode()


def record(args, health):
    files = {args.health: release.encode(health)}
    if args.report:
        files[args.report] = markdown(health)
    problem = None
    for path, payload in files.items():
        try:
            path.parent.mkdir(parents=True, exist_ok=True)
            release.replace(path, payload)
        except OSError as exc:
            problem = exc
            # A full disk can still lose the result of an earlier run.
            with suppress(OSError):
                path.unlink(missing_ok=True)
    if problem:
        raise problem


def origin(exc):
    """The kind and place of an error. Its text can quote a source row or a path."""
    here = Path(__file__).parent
    frames = traceback.extract_tb(exc.__traceback__)
    own = [f for f in frames if Path(f.filename).parent == here]
    where = (own or frames)[-1]
    return f"{type(exc).__name__} at {Path(where.filename).name}:{where.lineno}"


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__)
    for name in ("cache", "current", "candidate", "binary", "health", "report"):
        cli.add_argument(
            "--" + name, type=Path, required=name not in ("current", "report")
        )
    cli.add_argument("--month")
    cli.add_argument(
        "--force",
        action="store_true",
        help="Run native validation even if all inputs match.",
    )
    modes = cli.add_mutually_exclusive_group()
    modes.add_argument("--offline", action="store_true")
    modes.add_argument(
        "--refresh", action="store_true", help="Bypass HTTP cache validators."
    )
    args = cli.parse_args(argv)
    if args.month and not re.fullmatch(r"20\d\d-(0[1-9]|1[0-2])", args.month):
        cli.error("expected YYYY-MM")
    now = datetime.now(timezone.utc)
    health = {
        "version": 1,
        "checkedAt": now.isoformat(),
        "status": "running",
        "sources": [],
    }
    code = 0
    try:
        if not isolated(args):
            print(
                "Use separate paths for each Mercado input and output", file=sys.stderr
            )
            return 2
        with release.exclusive(args.cache):
            # A run that is killed leaves this, never the result of an earlier one.
            record(args, health)
            try:
                run(args, health, now.date())
            except (Exception, KeyboardInterrupt) as exc:  # noqa: BLE001 - for the receipt
                issue = sources.failure(exc)
                if str(issue) == "internal-error":
                    print("Unexpected", origin(issue.__cause__), file=sys.stderr)
                code = issue.exit
                health.update(
                    status={1: "drift", 2: "failed", 3: "transient"}[code],
                    reason=str(issue),
                )
                if issue.kind:
                    target = next(
                        (
                            s
                            for s in health["sources"]
                            if (s["kind"], s["month"]) == (issue.kind, issue.month)
                        ),
                        None,
                    )
                    if target is None:
                        target = {"kind": issue.kind, "month": issue.month}
                        health["sources"].append(target)
                    target.update(status="error", reason=str(issue))
            record(args, health)
    except BlockingIOError:
        print("Mercado preparation already running", file=sys.stderr)
        return 2
    except OSError:
        # The cache or a receipt cannot be written. Say it in the other files.
        health.update(status="failed", reason="local-error")
        with suppress(OSError):
            record(args, health)
        print("Cannot write Mercado status", file=sys.stderr)
        return 2
    print(
        json.dumps({k: v for k, v in health.items() if k != "sources"}, sort_keys=True)
    )
    return code


def entry():
    # systemd stops a check that is late with SIGTERM. Treat it as Ctrl+C, so that
    # the reader and the temporary files go too and the receipt tells the reason.
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    sys.exit(main())


if __name__ == "__main__":
    entry()
