"""Build simplified IBGE thematic SVG geometry offline. Requires Shapely 2."""

import hashlib
import json
import math
import struct
import sys
import zipfile
from collections import defaultdict
from itertools import pairwise
from pathlib import Path

from shapely import LineString

ROOT = Path(__file__).resolve().parents[2]
EXPECTED = {
    "BR": "840bbe6f73726ef9d1460ce49fdfe01a278935c41180d3c893e25ca21db083bd",
    "UF": "cdbbf05f79153802cbfa74d0c29814cd76a9c0b925aea910c9f04dffc28e6167",
}


def records(archive, stem):
    table = archive.read(stem + ".dbf")
    n, start, size = struct.unpack_from("<IHH", table, 4)
    fields = {}
    offset = 1
    for pos in range(32, start - 1, 32):
        width = table[pos + 16]
        fields[table[pos : pos + 11].rstrip(b"\0").decode()] = slice(
            offset, offset + width
        )
        offset += width
    with archive.open(stem + ".shp") as stream:
        stream.read(100)
        for i in range(n):
            row = table[start + i * size : start + (i + 1) * size]
            num, words = struct.unpack(">II", stream.read(8))
            shape = stream.read(words * 2)
            if num != i + 1 or struct.unpack_from("<I", shape)[0] != 5:
                raise ValueError("unexpected IBGE shape")
            parts, count = struct.unpack_from("<II", shape, 36)
            indices = (*struct.unpack_from(f"<{parts}I", shape, 44), count)
            coords = memoryview(shape)[44 + parts * 4 :]
            rings = [
                struct.iter_unpack("<dd", coords[a * 16 : b * 16])
                for a, b in pairwise(indices)
            ]
            yield (
                {
                    k: row[s].decode().strip()
                    for k, s in fields.items()
                    if k in ("SIGLA_UF", "CD_MUN")
                },
                rings,
            )


def simplify(areas):
    points = [p for rings in areas.values() for ring in rings for p in ring]
    x, y = zip(*points)
    left, top = min(x), max(y)
    ratio = math.cos(math.radians((top + min(y)) / 2))
    scale = 1800 / max((max(x) - left) * ratio, top - min(y))
    paths = {}
    for code, rings in sorted(areas.items()):
        path = ""
        for ring in rings:
            data = []
            for a, b in ring:
                pt = (round((a - left) * scale * ratio), round((top - b) * scale))
                if not data or pt != data[-1]:
                    data.append(pt)
            if len(set(data)) >= 3:
                path += "M" + " ".join(f"{a},{b}" for a, b in data[:-1]) + "Z"
        if not path:
            raise ValueError("missing polygon " + code)
        paths[code] = path
    return {
        "box": [
            -8,
            -8,
            16 + round((max(x) - left) * scale * ratio),
            16 + round((top - min(y)) * scale),
        ],
        "paths": paths,
    }


def build(directory):
    places = json.loads(
        (
            ROOT / "backend/internal/platform/municipalities/ibge-municipalities.json"
        ).read_text()
    )
    states = {e["u"] for e in places.values()}
    groups = defaultdict(dict)
    for name, digest in EXPECTED.items():
        path = directory / (name + ".zip")
        with path.open("rb") as stream:
            if hashlib.file_digest(stream, "sha256").hexdigest() != digest:
                raise ValueError("verify the 2025 mesh version before use")
        with zipfile.ZipFile(path) as archive:
            national = name == "UF"
            for row, rings in records(
                archive, "BR_UF_2025" if national else "BR_Municipios_2025"
            ):
                uf = row["SIGLA_UF"]
                code, key = (uf, "BR") if national else (row["CD_MUN"], uf)
                if not national and code not in places:
                    continue
                if (
                    code in groups[key]
                    or uf not in states
                    or (not national and places[code]["u"] != uf)
                ):
                    raise ValueError(code)
                tolerance = 0.029 if national else 0.005
                groups[key][code] = [
                    list(
                        LineString(r)
                        .simplify(tolerance, preserve_topology=False)
                        .coords
                    )
                    for r in rings
                ]
    if groups["BR"].keys() != states or set(places) != {
        c for s in states for c in groups[s]
    }:
        raise ValueError("incomplete coverage")
    out = ROOT / "landing/content/market-geometry"
    out.mkdir(exist_ok=True)
    for key, areas in groups.items():
        (out / (key + ".json")).write_text(
            json.dumps(simplify(areas), separators=(",", ":")) + "\n"
        )


if __name__ == "__main__":
    build(Path(sys.argv[1]))
