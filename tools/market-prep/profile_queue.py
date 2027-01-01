"""Offline vehicle profile assignments. No downloads, API keys or site writes."""

import argparse
import csv
import hashlib
import json
import re
from collections import Counter
from pathlib import Path
from urllib.parse import urlsplit

from release import DATA, read


def assignments(places, workers, limit, skip, powered_only=False):
    if (
        not workers
        or len(set(workers)) != len(workers)
        or any(not re.fullmatch(r"[a-zA-Z0-9_-]+", worker) for worker in workers)
    ):
        raise ValueError("Use distinct worker names")
    if limit < 1:
        raise ValueError("Use a positive batch size")
    counts = Counter()
    for place in places.values():
        counts.update({row["name"] for row in place["models"]["top"]})
    models = [
        name
        for name in counts
        if name not in skip and not (powered_only and name.startswith(("R/", "SR/")))
    ]
    models.sort(key=lambda name: (-counts[name], name))
    return [
        (f"{n + 1:03}", name, counts[name], workers[n % len(workers)])
        for n, name in enumerate(models[:limit])
    ]


def dispatch(path, rows):
    path.mkdir()
    for directory in ("agentes", "registros", "png"):
        (path / directory).mkdir()
    for worker in [None, *sorted({row[3] for row in rows})]:
        target = path / (f"agentes/{worker}.csv" if worker else "lista.csv")
        with target.open("x", encoding="utf-8", newline="") as out:
            writer = csv.writer(out)
            writer.writerow(["id", "modelo", "ocorrencias", "agente"])
            writer.writerows(row for row in rows if not worker or worker == row[3])


def source_url(value):
    if not isinstance(value, str):
        return False
    try:
        url = urlsplit(value)
        return (
            url.scheme in ("https", "http") and bool(url.hostname) and not url.username
        )
    except ValueError:
        return False


def inspect_batch(path):
    issues = []
    seen = set()
    models = set()
    with (path / "lista.csv").open(encoding="utf-8-sig", newline="") as f:
        jobs = list(csv.DictReader(f))
    if not jobs:
        return ["empty batch"]
    for position, job in enumerate(jobs, 1):
        key = job["id"]
        if key != f"{position:03}" or job["modelo"] in models:
            issues.append(f"{key} invalid assignment")
            continue
        models.add(job["modelo"])
        image = path / "png" / f"{key}.png"
        record = path / "registros" / f"{key}.json"
        if not image.is_file() or not record.is_file():
            issues.append(f"{key} incomplete")
            continue
        try:
            data = json.loads(record.read_text(encoding="utf-8"))
        except (ValueError, UnicodeError):
            issues.append(f"{key} invalid record")
            continue
        if not isinstance(data, dict) or any(
            data.get(name) != job[name] for name in ("id", "modelo", "agente")
        ):
            issues.append(f"{key} assignment mismatch")
            continue
        sources = data.get("fontes")
        if (
            not isinstance(sources, list)
            or not sources
            or not all(map(source_url, sources))
        ):
            issues.append(f"{key} missing sources")
        if not all(
            isinstance(data.get(k), str) and data[k].strip()
            for k in ("cor", "nota", "prompt", "status")
        ):
            issues.append(f"{key} missing details")
        elif re.match(r"(?:pret[ao]|black)\b", data["cor"].strip(), re.IGNORECASE):
            issues.append(f"{key} black body")
        content = image.read_bytes()
        if (
            len(content) < 33
            or content[:8] != b"\x89PNG\r\n\x1a\n"
            or content[12:16] != b"IHDR"
            or content[25] != 6
        ):
            issues.append(f"{key} expected RGBA PNG")
        signature = hashlib.sha256(content).digest()
        if signature in seen:
            issues.append(f"{key} duplicate file")
        seen.add(signature)
    return issues


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--workers", nargs="+")
    parser.add_argument("--limit", type=int, default=100)
    parser.add_argument("--skip", nargs="*", default=[])
    parser.add_argument("--powered-only", action="store_true")
    args = parser.parse_args()
    if args.check:
        issues = inspect_batch(args.directory)
        if issues:
            raise SystemExit("\n".join(issues))
        print("Batch ready for visual review")
        return
    if not args.workers:
        parser.error("Supply --workers for a new batch")
    edition = read(DATA)
    rows = assignments(
        edition["places"], args.workers, args.limit, set(args.skip), args.powered_only
    )
    if not rows:
        parser.error("No new models")
    dispatch(args.directory, rows)
    print(edition["metadata"]["month"], len(rows), "models assigned")


if __name__ == "__main__":
    main()
