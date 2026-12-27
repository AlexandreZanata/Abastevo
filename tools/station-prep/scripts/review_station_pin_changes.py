#!/usr/bin/env python3
"""Compare prepared batches offline. Never infer a live withdrawal from absence."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
from tempfile import NamedTemporaryFile

from audit_station_address_census import (
    HASH, MAX_LINE, MAX_MANIFEST, MAX_ROWS, UF, bounded_file, decode, require,
)

# Higher numbers replace lower ones in the directory. Only ANP-backed
# projections from this preparation process are in scope for review.
TIERS = {
    "L1_ADDRESS": (4, "reviewed", "registry-api"),
    "L1_CNPJ": (4, "reviewed", "registry-api"),
    "L2_ADDRESS": (3, "osm-mapped", "openstreetmap"),
    "L2_CNPJ": (3, "osm-mapped", "openstreetmap"),
    "L3_ANP": (2, "anp-reported", "anp-revendedores-api"),
    "L4_ADDRESS": (1, "address-point", "ibge-cnefe-2022"),
}


def manifest(path):
    with bounded_file(path, MAX_MANIFEST) as stream:
        raw = stream.read(MAX_MANIFEST + 1)
    require(len(raw) <= MAX_MANIFEST, "manifest exceeds limit")
    return decode(raw)


def rows(path, descriptor, limit, schema):
    digest = hashlib.sha256()
    seen = set()
    size = 0
    with bounded_file(path, limit) as stream:
        while line := stream.readline(MAX_LINE + 1):
            size += len(line)
            require(len(line) <= MAX_LINE and line.endswith(b"\n") and size <= limit
                    and len(seen) < MAX_ROWS, "invalid row or input budget exceeded")
            digest.update(line)
            row = decode(line)
            key = row["cnpj"]
            require(row["schema_version"] == schema and re.fullmatch(r"[0-9A-Z]{12}[0-9]{2}", key)
                    and key not in seen, "invalid or duplicate station key")
            seen.add(key)
            yield key, row
    require(size == descriptor["bytes"] and digest.hexdigest() == descriptor["sha256"],
            "stream differs from its manifest")


def locations(root):
    doc = manifest(root / "locations-manifest.json")
    require(doc["format"] == "abastevo.station-location-tiers-v1" and doc["generation"]
            and doc["schema_version"] == "station-location-tier-v1", "invalid location manifest")
    pins = {}
    for key, row in rows(root / "locations.ndjson", doc["files"]["locations.ndjson"],
                         64 << 20, doc["schema_version"]):
        tier = row["tier"]
        require(tier in TIERS, "invalid location tier")
        pins[key] = (tier, (row["quality"], row["provider"]))
    require(len(pins) == doc["counts"]["total"], "location count mismatch")
    return doc, pins


def compare(previous, current, a2, output):
    old, before = locations(previous)
    new, after = locations(current)
    summary = manifest(a2 / "summary.json")
    require(summary["format"] == "abastevo.national-match-summary-v1"
            and HASH.fullmatch(summary["inputs"].get("malha_sha256", ""))
            and summary["inputs"]["registry_sha256"] == new["inputs"]["registry_sha256"],
            "municipality evidence missing or different registry")
    decisions = summary["outputs"]["decisions_ndjson"]
    require(decisions["sha256"] == new["inputs"]["a2_decisions_sha256"],
            "decisions do not belong to the new batch")
    reasons = {}
    for key, row in rows(a2 / "decisions.ndjson", decisions, 256 << 20,
                         "abastevo.national-match-decision-v1"):
        require(row["uf"] in UF and re.fullmatch(r"[a-z0-9_]{1,80}", row["reason"]),
                "invalid decision")
        reasons[key] = (row["uf"], row["reason"])
    require(after.keys() <= reasons.keys(), "new pin without matching A2 decision")
    pending = []
    for key, (tier, evidence) in sorted(before.items()):
        rank, quality, provider = TIERS[tier]
        if rank not in (2, 4) or evidence != (quality, provider):
            continue
        replacement = None
        if key in after:
            replacement, source = after[key]
            require(source == TIERS[replacement][1:], "unexpected replacement source")
            if TIERS[replacement][0] >= rank:
                continue
        uf, reason = reasons.get(key, (None, "absent_from_new_registry"))
        pending.append(dict(cnpj=key, uf=uf, old_tier=tier, new_tier=replacement, reason=reason))
    report = {
        "format": "abastevo.station-pin-review-v1",
        "previous_sha256": old["files"]["locations.ndjson"]["sha256"],
        "current_sha256": new["files"]["locations.ndjson"]["sha256"],
        "malha_sha256": summary["inputs"]["malha_sha256"],
        "pending": pending,
    }
    # Link a complete, private report exactly once. Never replace an input.
    with NamedTemporaryFile(dir=output.parent, mode="w", encoding="utf-8") as temp:
        json.dump(report, temp, sort_keys=True, indent=2)
        temp.write("\n")
        temp.flush()
        os.fsync(temp.fileno())
        os.link(temp.name, output)
    return len(pending)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for flag in ("previous", "current", "a2", "output"):
        parser.add_argument("--" + flag, type=Path, required=True)
    try:
        count = compare(**vars(parser.parse_args()))
    except (ValueError, TypeError, KeyError, AttributeError, OSError, RecursionError):
        parser.error("check the two batches, new A2 evidence and unused private output path")
    print(f"pending={count}")


if __name__ == "__main__":
    main()
