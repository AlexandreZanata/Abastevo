#!/usr/bin/env python3
"""Append three highway scales to an ABMAP2 extract, keeping the detailed cells intact."""
import argparse
import gzip
import itertools
import json
import shutil
import sqlite3
import struct
import tempfile
from contextlib import closing
from pathlib import Path

from streets import STEP, MAX_HEADER, encode


def generalize(points, tolerance):
    """Keep real vertices. Never connect two ways, even those sharing a name."""
    path = points[:2]
    for i in range(2, len(points)-2, 2):
        if max(abs(points[i]-path[-2]), abs(points[i+1]-path[-1])) >= tolerance:
            path.extend(points[i:i+2])
    path.extend(points[-2:])
    return path


def add_road(db, kind, name, points):
    if kind not in ("primary", "motorway") or len(points) < 4 or len(points) % 2:
        raise ValueError("Expected an arterial road")
    lat, lon = points[::2], points[1::2]
    bottom, top, left, right = min(lat), max(lat), min(lon), max(lon)
    span = max(top-bottom, right-left)
    # Prefer long stretches of motorway when dense cities would otherwise
    # dominate the low-zoom view. The detailed street layer remains complete.
    weight = span * (2 if kind == "motorway" else 1)
    for level in range(1, 4):
        step = STEP * 10**level
        if span < step//500:
            break
        rows = range(bottom//step, top//step+1)
        cols = range(left//step, right//step+1)
        if len(rows)*len(cols) > 2000:
            raise ValueError("Unbounded highway geometry")
        path = generalize(points, step//800)
        feature = encode([kind, name if level == 1 else "", path])
        db.executemany("INSERT INTO roads VALUES (?,?,?,?,?,?)",
                       ((level, y, x, weight, len(path), feature) for y in rows for x in cols))


def scales(major, output, root):
    with tempfile.TemporaryDirectory(dir=root) as tmp, closing(sqlite3.connect(Path(tmp)/"temp.db")) as db:
        db.execute("CREATE TABLE roads (z INTEGER, y INTEGER, x INTEGER, weight INTEGER, coords INTEGER, feature BLOB)")
        with major.open("rb") as stream:
            for line in stream:
                add_road(db, *json.loads(line))
        db.execute("CREATE INDEX views ON roads(z,y,x,weight DESC)")
        rows = db.execute("SELECT z,y,x,coords,feature FROM roads ORDER BY z,y,x,weight DESC,rowid")
        directories = [{}, {}, {}]
        for (level, y, x), group in itertools.groupby(rows, key=lambda row: row[:3]):
            group_id = f"{y//10}:{x//10}"
            index = directories[level-1].setdefault(group_id, {})
            selected, coords = [], 0
            for _, _, _, count, drawing in group:
                if coords+count > 70000 or len(selected) >= 4500:
                    break
                selected.append(drawing)
                coords += count
            if not selected:
                raise ValueError("One road exceeds the overview budget")
            data = gzip.compress(b"[" + b",".join(selected) + b"]", compresslevel=4, mtime=0)
            if len(data) > 2 << 20:
                raise ValueError("Highway tile exceeds the byte budget")
            index[f"{y}:{x}"] = [output.tell(), len(data)]
            output.write(data)
        if not all(directories):
            raise ValueError("Missing nationwide highway coverage")
        return directories


def combine(source, overview, directories, target):
    with source.open("rb") as src, tempfile.TemporaryDirectory(dir=target.parent) as tmp:
        if src.read(7) != b"ABMAP2\n" or target.exists():
            raise ValueError("Expected ABMAP2 and an unused output path")
        size, = struct.unpack("<I", src.read(4))
        if not 0 < size <= MAX_HEADER:
            raise ValueError("Invalid source directory")
        header = json.loads(src.read(size))
        if header["version"] != 2 or header["source"] != "OpenStreetMap" or "overview" in header:
            raise ValueError("Expected an unextended OSM street archive")
        origin = source.stat().st_size - src.tell()
        header["overview"] = []
        for scale in directories:
            pages = {}
            for key, cells in scale.items():
                index = encode({cell: [origin+pos, length] for cell, (pos, length) in cells.items()})
                pages[key] = [origin+overview.tell(), len(index)]
                overview.write(index)
            header["overview"].append(pages)
        raw = encode(header)
        if len(raw) > MAX_HEADER:
            raise ValueError("Country directory exceeds the byte budget")
        stage = Path(tmp)/"atlas"
        with stage.open("wb") as out:
            out.write(b"ABMAP2\n" + struct.pack("<I",len(raw)) + raw)
            shutil.copyfileobj(src, out, 1 << 20)
            overview.seek(0)
            shutil.copyfileobj(overview, out, 1 << 20)
        target.hardlink_to(stage)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("source", "major", "target"):
        parser.add_argument(name, type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryFile(dir=args.target.parent) as overview:
        pages = scales(args.major, overview, args.target.parent)
        combine(args.source, overview, pages, args.target)


if __name__ == "__main__":
    main()
