"""Command line of the audit. See tools/market-audit/README.md."""

import argparse
import json
import os
import platform
import resource
import sys
import time
from pathlib import Path

from market_audit import bundle, offline
from market_audit.compare import compare
from market_audit.edition import MONTH, SHA, Edition, Sources
from market_audit.matrix import NAMES, Bench
from market_audit.places import IBGE, Geography
from market_audit.replay import OUTPUTS, Battery, Inputs, Reader, host
from market_audit.report import EXIT, Problem, encode, grid
from market_audit.verify import verify

FIGURES = ("areas", "total")


def figure(text):
    name, _, value = text.partition("=")
    if name not in FIGURES or not value.isdecimal():
        raise argparse.ArgumentTypeError(f"use {' or '.join(FIGURES)}=NUMBER")
    return name, int(value)


def output_digest(text):
    place, _, value = text.partition("=")
    month, _, name = place.partition("/")
    if not (MONTH.fullmatch(month) and name in OUTPUTS and SHA.fullmatch(value)):
        raise argparse.ArgumentTypeError(f"use YYYY-MM/{{{','.join(OUTPUTS)}}}=SHA256")
    return (month, name), value


def positive(text):
    value = int(text)
    if value < 1:
        raise ValueError
    return value


def natural(text):
    value = int(text)
    if value < 0:
        raise ValueError
    return value


def parser():
    cli = argparse.ArgumentParser(
        prog="audit.py",
        description="Audit prepared Mercado editions offline.",
        epilog="Exit: 0 pass, 1 proven divergence, 2 operational error, "
        "3 incomplete evidence or items to review.",
    )
    commands = cli.add_subparsers(dest="command", required=True)

    def command(name, text, action):
        sub = commands.add_parser(name, help=text, description=text)
        sub.add_argument(
            "--output", type=Path, required=True, help="folder of the reports"
        )
        sub.set_defaults(action=action)
        return sub

    sub = command("verify", "Check one edition against the official files.", run_verify)
    sub.add_argument("--edition", type=Path, required=True)
    scope = sub.add_mutually_exclusive_group(required=True)
    scope.add_argument(
        "--sources", type=Path, action="append", help="cache folder, can be repeated"
    )
    scope.add_argument(
        "--edition-only", action="store_true", help="check internal arithmetic only"
    )
    sub.add_argument(
        "--deep", action="store_true", help="also read every original RENAVAM row"
    )
    sub.add_argument("--geography", type=Path, default=IBGE, help="IBGE table")
    sub.add_argument(
        "--expect", type=figure, action="append", default=[], metavar="NAME=NUMBER"
    )

    sub = command("compare", "Compare two editions, oldest first.", run_compare)
    sub.add_argument("--before", type=Path, required=True)
    sub.add_argument("--after", type=Path, required=True)
    sub.add_argument(
        "--sources", type=Path, action="append", help="cache folder, can be repeated"
    )
    sub.add_argument("--geography", type=Path, default=IBGE, help="IBGE table")

    sub = command("replay", "Run the reader again and measure it.", run_replay)
    sub.add_argument("--reader", type=Path, required=True, help="built prepare_market")
    sub.add_argument(
        "--edition", type=Path, action="append", default=[], help="can be repeated"
    )
    sub.add_argument(
        "--inputs",
        type=Path,
        action="append",
        default=[],
        help="JSON with a month and its sources, for a month without an edition",
    )
    sub.add_argument("--sources", type=Path, action="append", required=True)
    sub.add_argument("--runs", type=positive, default=3)
    sub.add_argument("--warmup", type=natural, default=1)
    sub.add_argument("--cpu", type=natural, help="run the reader on this one CPU")
    sub.add_argument(
        "--timeout", type=positive, default=900, help="seconds for each run"
    )
    sub.add_argument("--work", type=Path, help="existing folder for temporary files")
    sub.add_argument(
        "--no-isolation",
        action="store_true",
        help="accept a host without network namespaces and say so in the report",
    )
    sub.add_argument(
        "--expect-output",
        type=output_digest,
        action="append",
        default=[],
        metavar="YYYY-MM/FILE=SHA256",
    )

    sub = command("matrix", "Try known changes of format on the reader.", run_matrix)
    sub.add_argument("--reader", type=Path, required=True, help="built prepare_market")
    sub.add_argument(
        "--group",
        choices=NAMES,
        action="append",
        help="default: every group except defects, or the group of each --case",
    )
    sub.add_argument(
        "--case", action="append", default=[], help="only this case, of any group"
    )
    sub.add_argument(
        "--timeout", type=positive, default=60, help="seconds for each run"
    )
    sub.add_argument("--work", type=Path, help="existing folder for temporary files")
    sub.add_argument("--no-isolation", action="store_true")
    return cli


def run_matrix(args):
    if args.work and not args.work.is_dir():
        raise Problem("missing-folder", "work")
    bundle.separate(args.output, [args.reader])
    bundle.check(args.output)
    reader = Reader(args.reader, limit=args.timeout, isolated=not args.no_isolation)
    default = NAMES if args.case else [n for n in NAMES if n != "defects"]
    groups = args.group or default
    if args.case:
        names = {g: {c.name for c in Bench.cases(g)} for g in groups}
        if not set().union(*names.values()).issuperset(args.case):
            raise Problem("unknown-case", "arguments")
        groups = [g for g in groups if names[g].intersection(args.case)]
    return Bench(reader, args.work).run(groups, args.case), {}


def run_replay(args):
    if not args.edition and not args.inputs:
        raise Problem("nothing-to-replay", "arguments")
    if args.work and not args.work.is_dir():
        raise Problem("missing-folder", "work")
    inputs = [args.reader, *args.edition, *args.inputs, *args.sources]
    bundle.separate(args.output, inputs)
    if args.work:
        bundle.separate(args.work, inputs)
    bundle.check(args.output)
    reader = Reader(
        args.reader, cpu=args.cpu, limit=args.timeout, isolated=not args.no_isolation
    )
    items = [Inputs(p, edition=True) for p in args.edition]
    items += [Inputs(p) for p in args.inputs]
    battery = Battery(
        reader,
        Sources(args.sources),
        runs=args.runs,
        warmup=args.warmup,
        expected=args.expect_output,
        work=args.work,
    )
    before = host()
    report = battery.run(items)
    rows = battery.measurements()
    title = "# Reader measurements\n\nOne process at a time on this host. "
    title += "They do not predict another machine.\n\n"
    columns = ("month", "measure", "runs", "median", "least", "greatest")
    text = "\n".join(grid(columns, [[r[c] for c in columns] for r in rows]))
    extra = {
        "reader": {
            "sha256": reader.sha,
            "compiler": reader.compiler(),
            "cpu": args.cpu,
        },
        "hostBefore": before,
        "hostAfter": host(),
        "editions": battery.measured,
        "summary": rows,
    }
    return report, extra, {"measurements.md": (title + text + "\n").encode()}


def run_compare(args):
    inputs = [args.before, args.after, args.geography, *(args.sources or [])]
    bundle.separate(args.output, inputs)
    bundle.check(args.output)
    sources = Sources(args.sources) if args.sources else None
    editions = Edition(args.before), Edition(args.after)
    return compare(*editions, sources, Geography(args.geography)), {}


def run_verify(args):
    if args.deep and not args.sources:
        raise Problem("deep-needs-sources", "arguments")
    inputs = [args.edition, args.geography, *(args.sources or [])]
    bundle.separate(args.output, inputs)
    bundle.check(args.output)
    edition = Edition(args.edition)
    sources = Sources(args.sources) if args.sources else None
    report = verify(
        edition,
        sources,
        Geography(args.geography),
        deep=args.deep,
        expected=args.expect,
    )
    return report, {}


def usage(who):
    data = resource.getrusage(who)
    return {
        "cpuSeconds": round(data.ru_utime + data.ru_stime, 3),
        "peakRssKiB": data.ru_maxrss,
    }


def execute(args):
    started, clock = time.time(), time.monotonic()
    report, extra, *more = args.action(args)
    files, code, verdict = report.finish()
    volatile = {
        "startedAt": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(started)),
        "wallSeconds": round(time.monotonic() - clock, 3),
        "auditor": usage(resource.RUSAGE_SELF),
        "python": platform.python_version(),
        "host": {"machine": platform.machine(), "kernel": platform.release()},
        **extra,
    }
    aside = {"run.json": encode(volatile), **(more[0] if more else {})}
    folder = bundle.publish(args.output, files, aside)
    shown = {"verdict": verdict, "exit": code, "report": f"runs/{folder.name}"}
    print(json.dumps(shown | report.subject, sort_keys=True))
    return code


def main(argv=None):
    args = parser().parse_args(argv)
    os.umask(0o077)
    offline.enforce()
    try:
        return execute(args)
    except Problem as exc:
        print(json.dumps(exc.data, sort_keys=True), file=sys.stderr)
    except KeyboardInterrupt:
        print(
            json.dumps({"class": "interrupted", "stage": args.command}), file=sys.stderr
        )
        return 130
    except MemoryError:
        print(
            json.dumps({"class": "no-memory", "stage": args.command}), file=sys.stderr
        )
    except Exception as exc:  # The text could carry a path or an official row.
        problem = {
            "class": "internal",
            "stage": args.command,
            "type": type(exc).__name__,
        }
        if os.environ.get("MARKET_AUDIT_DEBUG"):
            raise
        print(json.dumps(problem, sort_keys=True), file=sys.stderr)
    return EXIT["operational"]
