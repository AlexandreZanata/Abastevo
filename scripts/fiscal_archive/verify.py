#!/usr/bin/env python3
"""Check a monthly Fiscal archive without a network or an account.

usage: verify.py PACKAGE.zip [--package-sha256 HEX]

The manifest is not signed: whoever can change a document can also write its
new digest there. Give the digest that the product shows for the file to know
that the package is the one it delivered. This tool says nothing about the
fiscal validity of a document, which needs its signature and its authority.
"""

import argparse
import hashlib
import json
import re
import sys
import zipfile
from datetime import date

SCHEMA = "abastevo.fiscal_archive.v1"
MANIFEST = "manifest.json"
MAX_DOCUMENT = 1 << 20
MAX_MANIFEST = 4 << 20
MAX_PACKAGE = 16 << 20
MAX_DOCUMENTS = 5000
NAME = re.compile(r"(55|65|nfse)-\d{3,5}-\d{9,15}-[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\.xml")
DIGEST = re.compile(r"[0-9a-f]{64}")
FIELDS = {"name", "document_id", "model", "series", "number", "starts_on", "bytes", "sha256"}


class Refused(Exception):
    """The package is not what its manifest says."""


def unique(pairs):
    names = [name for name, _ in pairs]
    if len(names) != len(set(names)):
        raise Refused("the manifest repeats a field")
    return dict(pairs)


def content(package, info, limit):
    # Never trust the declared size: read one byte more than the limit.
    with package.open(info) as source:
        raw = source.read(limit + 1)
    if len(raw) > limit:
        raise Refused(f"{info.filename} is larger than allowed")
    return raw


def described(item, month, day):
    """Every fact of one line agrees with its own file name and period."""
    if not isinstance(item, dict) or set(item) != FIELDS:
        raise Refused("the manifest has a line with other fields")
    name, size, digest = item["name"], item["bytes"], item["sha256"]
    if not isinstance(name, str) or not NAME.fullmatch(name):
        raise Refused("the manifest names a file outside of the package")
    if type(size) is not int or not 0 < size <= MAX_DOCUMENT or not isinstance(digest, str) or not DIGEST.fullmatch(digest):
        raise Refused(f"{name} has no valid size or digest")
    if type(item["series"]) is not int or type(item["number"]) is not int or name != (
        f"{str(item['model']).lower()}-{item['series']:03d}-{item['number']:09d}-{item['document_id']}.xml"
    ):
        raise Refused(f"{name} does not match its description")
    try:
        starts = date.fromisoformat(item["starts_on"]).isoformat()
    except (TypeError, ValueError):
        raise Refused(f"{name} has no valid date") from None
    if starts != item["starts_on"] or not starts.startswith(month + "-") or day and starts != day:
        raise Refused(f"{name} is outside of the period")
    return name, size, digest


def verify(path, package_sha256=None):
    """Return the manifest of a good package, or raise Refused."""
    with open(path, "rb") as source:
        raw = source.read(MAX_PACKAGE + 1)
        if len(raw) > MAX_PACKAGE:
            raise Refused("the package is larger than the product makes")
        if package_sha256 and hashlib.sha256(raw).hexdigest() != package_sha256.lower():
            raise Refused("this is not the file that the product delivered")
        source.seek(0)
        try:
            with zipfile.ZipFile(source) as package:
                return check(package)
        except (zipfile.BadZipFile, EOFError, NotImplementedError, RuntimeError, OSError) as failure:
            raise Refused(f"damaged package: {failure}") from failure
        except (UnicodeDecodeError, json.JSONDecodeError, RecursionError) as failure:
            raise Refused("the manifest is not readable") from failure


def check(package):
    entries = package.infolist()
    names = [entry.filename for entry in entries]
    if len(names) != len(set(names)):
        raise Refused("a file appears twice")
    if MANIFEST not in names or len(names) > MAX_DOCUMENTS + 1:
        raise Refused("there is no manifest, or there are too many files")
    manifest = json.loads(content(package, package.getinfo(MANIFEST), MAX_MANIFEST).decode("utf-8"), object_pairs_hook=unique)
    if not isinstance(manifest, dict) or manifest.get("schema") != SCHEMA or not isinstance(manifest.get("files"), list):
        raise Refused("this is not a manifest of the Fiscal archive")
    month, day = manifest.get("month"), manifest.get("day")
    if not isinstance(month, str) or not re.fullmatch(r"20\d\d-(0[1-9]|1[0-2])", month) or day is not None and not isinstance(day, str):
        raise Refused("the manifest has no valid period")
    lines = [described(item, month, day) for item in manifest["files"]]
    listed = [name for name, _, _ in lines]
    if manifest.get("document_count") != len(lines) or len(listed) != len(set(listed)):
        raise Refused("the number of documents does not match")
    absent, extra = set(listed) - set(names), set(names) - set(listed) - {MANIFEST}
    if absent or extra:
        raise Refused(f"missing: {sorted(absent)}, not in the manifest: {sorted(extra)}")
    for name, size, digest in lines:
        raw = content(package, package.getinfo(name), MAX_DOCUMENT)
        if len(raw) != size or hashlib.sha256(raw).hexdigest() != digest:
            raise Refused(f"{name} was changed")
    return manifest


def main(argv=None):
    parser = argparse.ArgumentParser(description="Check a monthly Fiscal archive offline.")
    parser.add_argument("package")
    parser.add_argument("--package-sha256", help="digest that the product shows for the file")
    options = parser.parse_args(argv)
    if options.package_sha256 and not DIGEST.fullmatch(options.package_sha256.lower()):
        parser.error("--package-sha256 needs 64 hexadecimal characters")
    try:
        manifest = verify(options.package, options.package_sha256)
    except (Refused, OSError) as failure:
        print(f"REFUSED: {failure}", file=sys.stderr)
        return 1
    print(f"OK: {manifest['document_count']} documents of {manifest.get('day') or manifest['month']} match the manifest.")
    if not options.package_sha256:
        print("The manifest is not signed. Compare the digest of the package with the one in the product.")
    print("This does not prove fiscal validity.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
