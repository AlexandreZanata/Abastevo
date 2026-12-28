#!/usr/bin/env python3
"""Build a public ABMAP1 street archive from a local, node-first OSM XML extract.

Use osmconvert --drop-author --drop-version --drop-relations before filtering.
Only drawing geometry and public cartographic labels enter the archive. A way
with a missing boundary node is omitted, never joined across the gap.
"""
import argparse
import gzip
import hashlib
import itertools
import json
import re
import shutil
import sqlite3
import struct
import tempfile
from contextlib import closing
from pathlib import Path
from xml.parsers import expat


STEP = 200_000  # 0.02 degrees in E7
MAX_HEADER = 4 << 20
MAX_COMPRESSED = 2 << 20
MAX_RAW = 12 << 20
MAX_TILES = 100_000
MAX_FEATURES = 20_000
MAX_POINTS = 250_000
COORD = re.compile(r"(-?)([0-9]{1,3})(?:\.([0-9]{1,7}))?")
ROAD = {
    "motorway": "motorway", "trunk": "motorway", "primary": "primary",
    "secondary": "secondary", "tertiary": "secondary", "residential": "street",
    "unclassified": "street", "living_street": "street", "road": "street",
    "service": "service", "track": "service",
}
TAGS = {"highway", "name", "ref", "leisure", "natural", "building", "area"}


def coordinate(value, limit):
    match = COORD.fullmatch(value)
    if not match:
        raise ValueError("Invalid OSM coordinate")
    sign, whole, fraction = match.groups()
    e7 = int(whole) * 10_000_000 + int((fraction or "").ljust(7, "0"))
    if e7 > limit * 10_000_000:
        raise ValueError("OSM coordinate out of range")
    return -e7 if sign else e7


def identifier(value):
    if not re.fullmatch(r"[1-9][0-9]{0,18}", value) or int(value) >= 1 << 63:
        raise ValueError("Invalid OSM node identifier")
    return int(value)


def encode(value):
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False).encode("utf-8")


def classify(tags):
    if tags.get("building", "no") != "no":
        return "building"
    if tags.get("natural") == "water":
        return "water"
    if tags.get("leisure") == "park":
        return "park"
    if tags.get("area") != "yes":
        return ROAD.get(tags.get("highway", "").removesuffix("_link"))


def save_way(db, refs, tags):
    kind = classify(tags)
    if not kind or len(refs) < 2:
        return
    if kind in ("building", "park", "water") and (refs[0] != refs[-1] or len(set(refs)) < 3):
        return
    points = []
    for ref in refs:
        point = db.execute("SELECT lat, lon FROM nodes WHERE id=?", (ref,)).fetchone()
        if point is None:
            return
        points.append(point)
    label = "" if kind == "building" else tags.get("name") or tags.get("ref", "")
    # The browser's limit counts UTF-16 code units. Never split a surrogate pair.
    label = "".join(c for c in label if c.isprintable()).strip()
    label = label.encode("utf-16-le")[:128].decode("utf-16-le", errors="ignore")
    feature = encode([kind, label, list(itertools.chain.from_iterable(points))])
    # Duplicate the complete feature in each cell it may touch. The viewer
    # deduplicates identical features without needing OSM identifiers.
    lat, lon = zip(*points)
    rows = range(min(lat) // STEP, max(lat) // STEP + 1)
    cols = range(min(lon) // STEP, max(lon) // STEP + 1)
    if len(rows) * len(cols) > MAX_TILES:
        raise ValueError("Feature spans too many tiles")
    db.executemany("INSERT INTO drawings VALUES (?, ?, ?)",
                   ((f"{i}:{j}", len(points), feature) for i in rows for j in cols))


def ingest(db, source):
    db.execute("CREATE TABLE nodes (id INTEGER PRIMARY KEY, lat INTEGER, lon INTEGER)")
    db.execute("CREATE TABLE drawings (tile TEXT, points INTEGER, feature BLOB)")
    digest = hashlib.sha256()
    refs, tags, stack = [], {}, []

    def start(name, attrs):
        if "user" in attrs or "uid" in attrs or "changeset" in attrs:
            raise ValueError("Remove OSM author metadata before preparing the archive")
        if not stack and name != "osm" or len(stack) >= 3:
            raise ValueError("Expected a flat OSM XML extract")
        if len(stack) == 1 and name == "node":
            db.execute("INSERT INTO nodes VALUES (?, ?, ?)",
                       (identifier(attrs.get("id", "")), coordinate(attrs.get("lat", ""), 90),
                        coordinate(attrs.get("lon", ""), 180)))
        elif stack == ["osm", "way"]:
            if name == "nd":
                if len(refs) >= MAX_POINTS:
                    raise ValueError("Way exceeds the tile point limit")
                refs.append(identifier(attrs.get("ref", "")))
            elif name == "tag" and attrs.get("k") in TAGS:
                tags[attrs["k"]] = attrs.get("v", "")
        stack.append(name)

    def end(name):
        stack.pop()
        if name == "way" and len(stack) == 1:
            save_way(db, refs, tags)
            refs.clear()
            tags.clear()

    def reject_dtd(*args):
        raise ValueError("DTD declarations are not supported")

    parser = expat.ParserCreate()
    parser.StartDoctypeDeclHandler = reject_dtd
    parser.StartElementHandler = start
    parser.EndElementHandler = end
    with source.open("rb") as stream:
        while chunk := stream.read(256 << 10):
            digest.update(chunk)
            parser.Parse(chunk, False)
        parser.Parse(b"", True)
    return digest.hexdigest()


def write_tiles(db, body):
    db.execute("CREATE INDEX by_tile ON drawings(tile)")
    rows = db.execute("SELECT tile, points, feature FROM drawings ORDER BY tile, rowid")
    index = {}
    for key, records in itertools.groupby(rows, key=lambda row: row[0]):
        if len(index) >= MAX_TILES:
            raise ValueError("Too many tiles in this extract")
        start = body.tell()
        vertices, size = 0, 2  # array brackets
        with gzip.GzipFile(filename="", fileobj=body, mode="wb", mtime=0, compresslevel=6) as tile:
            tile.write(b"[")
            for i, (_, count, feature) in enumerate(records):
                size += len(feature) + (i > 0)
                vertices += count
                if i >= MAX_FEATURES or vertices > MAX_POINTS or size > MAX_RAW:
                    raise ValueError(f"Tile {key} exceeds the drawing limits")
                if i:
                    tile.write(b",")
                tile.write(feature)
            tile.write(b"]")
        length = body.tell() - start
        if length > MAX_COMPRESSED:
            raise ValueError(f"Compressed tile {key} is too large")
        index[key] = [start, length]
    if not index:
        raise ValueError("No complete streets or areas found")
    return index


def build(source, target):
    if source.resolve() == target.resolve():
        raise ValueError("The input and output must be distinct files")
    # Bound memory to the parser, SQLite page cache and index. Publish only
    # the complete archive by renaming a file on the same filesystem.
    with tempfile.TemporaryDirectory(dir=target.parent) as stage:
        root = Path(stage)
        with closing(sqlite3.connect(root / "scratch.db")) as db, (root / "body").open("w+b") as body:
            digest = ingest(db, source)
            index = write_tiles(db, body)
            header = encode({"version": 1, "source": "OpenStreetMap", "sha256": digest, "tiles": index})
            if len(header) > MAX_HEADER:
                raise ValueError("Street archive index is too large")
            with (root / "archive").open("wb") as output:
                output.write(b"ABMAP1\n" + struct.pack("<I", len(header)) + header)
                body.seek(0)
                shutil.copyfileobj(body, output)
        (root / "archive").replace(target)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("source", type=Path, metavar="input.osm")
    cli.add_argument("target", type=Path, metavar="output.abmap")
    args = cli.parse_args()
    try:
        build(args.source, args.target)
    except (ValueError, OSError, expat.ExpatError, sqlite3.Error) as exc:
        cli.error(str(exc))


if __name__ == "__main__":
    main()
