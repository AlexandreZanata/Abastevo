#!/usr/bin/env python3
"""Inspect an Android map distribution from local files. No network requests."""
import argparse
import base64
import hashlib
import json
import re
import sys
from pathlib import Path
from urllib.parse import urlsplit

from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

ROOT = Path(__file__).resolve().parents[2]
SCHEMA = json.loads((ROOT / "contracts/map/native-map-manifest-v1.schema.json").read_text())
PACKAGE = SCHEMA["properties"]["packages"]["items"]["properties"]
SLUG = re.compile(PACKAGE["id"]["pattern"])
MAX_ENVELOPE = 1 << 20  # MapDistribution.kt


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate entry")
        result[key] = value
    return result


def decode(value):
    if not re.fullmatch(r"[A-Za-z0-9_-]+", value):
        raise ValueError("expected unpadded base64url")
    raw = base64.urlsafe_b64decode(value + "=" * (-len(value) % 4))
    if base64.urlsafe_b64encode(raw).decode().rstrip("=") != value:
        raise ValueError("non-canonical base64url")
    return raw


def configuration(path):
    # Use only the two public settings used by the Android app. Do not
    # evaluate Gradle, resolve hosts, or accept keys supplied by an envelope.
    settings = unique(re.findall(r"^(mapDistBaseUrl|mapDistKeys)=(.*)$", path.read_text(), re.M))
    origin = settings["mapDistBaseUrl"].rstrip("/")
    parsed = urlsplit(origin)
    if not (re.fullmatch(r"https://[a-zA-Z0-9.-]+(?::[0-9]+)?", origin)
            or re.fullmatch(r"http://127\.0\.0\.1(?::[0-9]+)?", origin)) or parsed.port == 0:
        raise ValueError("expected HTTPS origin or local fixture")
    keys = {}
    for pair in settings["mapDistKeys"].split(","):
        name, encoded = pair.strip().split(":")
        if not re.fullmatch(r"[A-Za-z0-9._-]{1,64}", name) or name in keys:
            raise ValueError("invalid or duplicate public key id")
        keys[name] = Ed25519PublicKey.from_public_bytes(decode(encoded))
    return origin, keys


def region_urls(origin):
    # MapRegions.slugOf converts each run of spaces and underscores to one dash.
    text = (ROOT / "data/src/main/assets/map_regions_brazil.txt").read_text()
    leaves = re.findall(r"^R\t(Brazil_.+)$", text, re.M)
    slugs = [re.sub(r"[ _]+", "-", leaf.lower()) for leaf in leaves]
    if not slugs or not all(map(SLUG.fullmatch, slugs)):
        raise ValueError("invalid region inventory")
    return unique((slug, f"{origin}/dados/mapa-dist/regions/{slug}/manifest") for slug in slugs)


def packages(manifest, region, origin):
    """Check addressing and rights before emitting the first package URL."""
    generation = manifest["generation"]
    if (set(manifest) != set(SCHEMA["required"]) or manifest["format"] != SCHEMA["properties"]["format"]["const"]
            or type(manifest["version"]) is not int or manifest["version"] != 1
            or not SLUG.fullmatch(region) or manifest["region"]["id"] != region
            or not re.fullmatch(r"[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,127}", generation) or ".." in generation):
        raise ValueError("unexpected format, region or generation")
    engine = manifest["engine"]
    if (engine["name"] != "comaps" or not re.fullmatch(r"[0-9]{1,6}", engine["format_version"])
            or not all(re.fullmatch(r"[a-f0-9]{40}", engine[k]) for k in ("upstream_sha", "generator_sha"))):
        raise ValueError("unsupported engine metadata")
    rights = manifest["rights"]
    sources = manifest["sources"]
    licenses = SCHEMA["properties"]["rights"]["properties"]["license"]["enum"]
    if (not isinstance(sources, list) or not 1 <= len(sources) <= 50
            or not all(s["license"] in licenses and s["id"].strip() and s["attribution"].strip()
                       and re.fullmatch(PACKAGE["sha256"]["pattern"], s["sha256"]) for s in sources)
            or rights["license"] not in {s["license"] for s in sources} or not rights["attribution"].strip()
            or not all(rights[k] is True for k in ("commercial", "offline", "redistribution"))):
        raise ValueError("incomplete source or rights metadata")
    entries = manifest["packages"]
    if not isinstance(entries, list) or not 1 <= len(entries) <= 200:
        raise ValueError("invalid package count")
    ids, paths = set(), set()
    result = []
    for p in entries:
        name, path = p["id"], p["path"]
        if (set(p) != set(PACKAGE) or name in ids or path in paths or not SLUG.fullmatch(name)
                or p["role"] not in PACKAGE["role"]["enum"] or len(path) > PACKAGE["path"]["maxLength"]
                or not re.fullmatch(PACKAGE["path"]["pattern"], path)
                or any(part in ("", ".") for part in path.split("/"))
                or type(p["bytes"]) is not int or not 1 <= p["bytes"] <= PACKAGE["bytes"]["maximum"]
                or not re.fullmatch(PACKAGE["sha256"]["pattern"], p["sha256"])):
            raise ValueError("invalid package")
        ids.add(name)
        paths.add(path)
        result.append(dict(p, url=f"{origin}/dados/mapa-dist/{generation}/{name}"))
    deps = manifest["dependencies"]
    if (not isinstance(deps, list) or len(set(deps)) != len(deps) or not ids.issuperset(deps)
            or manifest["region"]["overview"] not in ids):
        raise ValueError("invalid dependencies")
    return result


def inspect(path, region, origin, keys):
    with path.open("rb") as source:
        data = source.read(MAX_ENVELOPE + 1)
    if len(data) > MAX_ENVELOPE:
        raise ValueError("oversized envelope")
    envelope = json.loads(data.decode(), object_pairs_hook=unique)
    if (set(envelope) != {"format", "version", "algorithm", "key_id", "manifest", "manifest_sha256", "signature"}
            or envelope["format"] != "abastevo.map-distribution-v1" or type(envelope["version"]) is not int
            or envelope["version"] != 1 or envelope["algorithm"] != "Ed25519"):
        raise ValueError("unknown distribution")
    raw = decode(envelope["manifest"])
    digest = hashlib.sha256(raw).hexdigest()
    if digest != envelope["manifest_sha256"]:
        raise ValueError("manifest hash mismatch")
    key_id = envelope["key_id"]
    keys[key_id].verify(decode(envelope["signature"]), raw)
    manifest = json.loads(raw.decode(), object_pairs_hook=unique)
    items = packages(manifest, region, origin)
    # Keep the signed bytes separate from the human report with derived URLs.
    fields = ("generation", "generated_at", "region", "engine", "dependencies", "sources", "rights")
    report = {k: manifest[k] for k in fields}
    report.update(manifest_url=f"{origin}/dados/mapa-dist/regions/{region}/manifest",
                  key_id=key_id, manifest_sha256=digest, packages=items)
    return raw, report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_mutually_exclusive_group(required=True)
    modes.add_argument("--regions", action="store_true", help="list manifest URLs for the Brazil leaf regions")
    modes.add_argument("--region", help="expected region slug of the saved envelope")
    parser.add_argument("envelope", type=Path, nargs="?")
    parser.add_argument("--properties", type=Path, default=ROOT / "gradle.properties", help="trusted build settings")
    parser.add_argument("--manifest-only", action="store_true", help="write the exact verified manifest for mapverify")
    args = parser.parse_args()
    if (args.regions and (args.envelope or args.manifest_only)) or (args.region is not None and not args.envelope):
        parser.error("use --regions alone or --region SLUG ENVELOPE")
    try:
        origin, keys = configuration(args.properties)
        if args.regions:
            result = region_urls(origin)
        else:
            raw, result = inspect(args.envelope, args.region, origin, keys)
            if args.manifest_only:
                sys.stdout.buffer.write(raw)
                return
        print(json.dumps(result, indent=2, allow_nan=False))
    except (InvalidSignature, ValueError, TypeError, KeyError, AttributeError, OSError, RecursionError):
        parser.error("cannot verify the map data. Check trusted settings, region and signed envelope.")


if __name__ == "__main__":
    main()
