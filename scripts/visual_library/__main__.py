"""Search, extract, synchronize or enforce the local Abastevo UI library."""
import argparse
from collections import Counter
from pathlib import Path
import subprocess
import sys

from catalog import active, read, reconcile, write, HEADER
from discover import inventory, discover, BINARY

ROOT = Path(__file__).resolve().parents[2]
BOOK = Path("docs/visual-library/catalog.tsv")
EXAMPLES = Path("build/visual-library")


def git(*args):
    return subprocess.run(["git", *args], cwd=ROOT, capture_output=True, text=True)


def history():
    """Protect every row that the base of this branch published.

    Rows added by this branch are its own until it is merged. After a merge gave their serials to other rows, sync
    registers them again after the rows of the base. When HEAD is part of origin/main, its rows are published and
    are compared with the previous commit as well. Without origin/main only the previous commit is known.
    """
    text = (ROOT / BOOK).read_text(encoding="utf-8") if (ROOT / BOOK).exists() else HEADER
    head = git("rev-parse", "HEAD").stdout.strip()
    base = git("merge-base", "HEAD", "origin/main")
    refs = [base.stdout.strip()] if base.returncode == 0 else []
    if refs in ([], [head]):
        refs.append("HEAD^")
    for ref in refs:
        if git("cat-file", "-e", f"{ref}:{BOOK}").returncode == 0:
            previous = git("show", f"{ref}:{BOOK}")
            previous.check_returncode()
            if not text.startswith(previous.stdout):
                raise ValueError(f"catalog history was rewritten since {ref}. Restore it before syncing")
    return read(text)


def example_path(serial, key, sample):
    return EXAMPLES / key.platform / key.kind / (serial + sample.suffix)


def extract(serial, key):
    source = ROOT / key.path
    if not source.resolve().is_relative_to(ROOT) or source.is_symlink():
        raise ValueError("unsafe example source")
    text = "" if source.suffix in BINARY or source.suffix == ".bin" else source.read_text(encoding="utf-8")
    sample = dict(discover(key.path, text)).get(key)
    if not sample:
        raise ValueError(f"{serial} source is missing. Run python3 scripts/visual_library pending")
    return sample


def export(serial, key, sample):
    path = ROOT / example_path(serial, key, sample)
    if path.resolve() != path:
        raise ValueError(f"unsafe example path {path}")
    path.parent.mkdir(parents=True, exist_ok=True)
    content = (sample.code.rstrip() + "\n").encode()
    path.write_bytes(content)
    if path.read_bytes() != content:
        raise ValueError(f"failed to export {serial}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    actions = parser.add_subparsers(dest="action", required=True)
    actions.add_parser("check", help="reject drift, invalid serials and missing examples")
    actions.add_parser("pending", help="list unregistered sources and removals")
    sync = actions.add_parser("sync", help="append new definitions, approved renames and retirements")
    sync.add_argument("--move", metavar="SERIAL=SOURCE::KIND::NAME", action="append", default=[])
    sync.add_argument("--retire", metavar="SERIAL", action="append", default=[])
    actions.add_parser("find", help="filter by serial, platform, type, name or path").add_argument("terms", nargs="*")
    actions.add_parser("show", help="write a live example to stdout").add_argument("serial")
    actions.add_parser("examples", help=f"materialize one or all examples in {EXAMPLES}").add_argument("serial", nargs="?")
    args = parser.parse_args()
    entries = history()
    current = active(entries)
    if args.action == "find":
        for serial, key in current.items():
            row = "\t".join([serial, key.platform, key.kind, key.name, key.path])
            if all(term.casefold() in row.casefold() for term in args.terms):
                print(row)
        return
    if args.action in {"show", "examples"} and args.serial:
        if args.serial not in current:
            raise ValueError(f"unknown or retired serial {args.serial}")
        key = current[args.serial]
        sample = extract(args.serial, key)
        if args.action == "show":
            print(f"{args.serial} {key.name} {key.path}:{sample.line}", file=sys.stderr)
            print(sample.code)
        else:
            export(args.serial, key, sample)
            print(example_path(args.serial, key, sample))
        return

    actual = inventory(ROOT)
    if args.action == "sync":
        by_key = {str(key): key for key in actual}
        moves = {}
        for move in args.move:
            serial, _, target = move.partition("=")
            if target not in by_key or serial in moves:
                raise ValueError(f"unknown or duplicate --move {move}")
            moves[serial] = by_key[target]
        result = reconcile(entries, actual, moves=moves, retire=args.retire)
        if result != entries:
            (ROOT / BOOK).write_text(write(result), encoding="utf-8")
        current = active(result)
        print(f"appended {len(result) - len(entries)} events")
    else:
        reconcile(entries, actual, check=True)
    paths = set()
    for serial, key in current.items():
        sample = actual[key]
        path = example_path(serial, key, sample)
        if path in paths or not sample.code.strip():
            raise ValueError(f"invalid example {serial}")
        paths.add(path)
        if args.action == "examples":
            export(serial, key, sample)
    print(f"{len(current)} components and examples")
    for name, count in sorted(Counter(key.platform for key in current.values()).items()):
        print(f"  {name} {count}")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError) as error:
        sys.exit(str(error))
