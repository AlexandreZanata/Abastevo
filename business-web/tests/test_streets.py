"""Offline street archive contract. The coordinates and labels are synthetic."""
import gzip
import hashlib
import importlib.util
import json
import struct
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


SCRIPT = Path(__file__).resolve().parents[1] / "scripts" / "streets.py"
NODES = """
<node id="1" lat="-0.0200001" lon="-0.0399999"><tag k="name" v="ignored"/></node>
<node id="2" lat="-0.02" lon="-0.039"/>
<node id="3" lat="-0.0201" lon="-0.037"/>
"""
ROAD = """
<way id="4"><nd ref="1"/><nd ref="2"/><tag k="highway" v="residential"/>
<tag k="name" v="Rua A &amp; B"/><tag k="phone" v="ignored"/></way>
"""


def osm(content):
    return f'<osm version="0.6">{content}</osm>'.encode()


def decode(archive):
    assert archive[:7] == b"ABMAP1\n"
    end = 11 + struct.unpack_from("<I", archive, 7)[0]
    header = json.loads(archive[11:end])
    result = {}
    cursor = 0
    for key, (offset, length) in sorted(header["tiles"].items(), key=lambda item: item[1][0]):
        assert offset == cursor
        payload = archive[end + offset:end + offset + length]
        assert payload[4:8] == bytes(4)  # gzip carries no wall clock
        result[key] = json.loads(gzip.decompress(payload))
        cursor += length
    assert end + cursor == len(archive)
    return header, result


class Streets(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.source = Path(directory.name) / "input.osm"
        self.target = self.source.with_suffix(".abmap")

    def run_cli(self, body, success=True):
        self.source.write_bytes(body)
        result = subprocess.run([sys.executable, "-B", SCRIPT, self.source, self.target],
                                text=True, capture_output=True, check=False)
        if success:
            self.assertEqual(result.returncode, 0, result.stderr)
            return self.target.read_bytes()
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("Traceback", result.stderr)
        self.assertFalse(self.target.exists())

    def test_reproducible_little_endian_index_and_floor_of_negative_e7(self):
        raw = osm(NODES + ROAD)
        first = self.run_cli(raw)
        self.target.unlink()
        self.assertEqual(first, self.run_cli(raw))
        header, tiles = decode(first)
        self.assertEqual(header["source"], "OpenStreetMap")
        self.assertEqual(header["version"], 1)
        self.assertEqual(header["sha256"], hashlib.sha256(raw).hexdigest())
        self.assertEqual(set(tiles), {"-2:-2", "-1:-2"})
        for tile in tiles.values():
            self.assertEqual(tile, [["street", "Rua A & B", [-200001, -399999, -200000, -390000]]])

    def test_only_map_features_and_safe_labels_survive(self):
        tags = [
            ("highway", "motorway", "motorway"), ("highway", "primary_link", "primary"),
            ("highway", "tertiary", "secondary"), ("highway", "service", "service"),
            ("leisure", "park", "park"), ("natural", "water", "water"),
            ("building", "house", "building"), ("highway", "footway", None),
            ("highway", "construction", None), ("amenity", "school", None),
        ]
        ways = ""
        for i, (key, value, kind) in enumerate(tags):
            label = "ignored" if kind == "building" else "ç" * 63 + "🚗"
            ways += (f'<way id="{i+10}"><nd ref="1"/><nd ref="2"/><nd ref="3"/><nd ref="1"/>'
                     f'<tag k="{key}" v="{value}"/><tag k="name" v="{label}"/></way>')
        ways += ('<way id="23"><nd ref="1"/><nd ref="2"/><tag k="leisure" v="park"/></way>'
                 '<way id="24"><nd ref="1"/><nd ref="2"/><tag k="highway" v="unclassified"/>'
                 '<tag k="ref" v="BR-000"/></way>')
        _, tiles = decode(self.run_cli(osm(NODES + ways)))
        rows = tiles["-2:-2"]
        self.assertCountEqual([row[0] for row in rows], [kind for _, _, kind in tags if kind] + ["street"])
        for kind, label, points in rows:
            self.assertEqual(label, {"building": "", "street": "BR-000"}.get(kind, "ç" * 63))
            if kind in ("water", "park", "building"):
                self.assertEqual(points[:2], points[-2:])

    def test_never_connects_across_missing_nodes_at_extract_boundaries(self):
        partial = ROAD.replace('ref="2"', 'ref="23"/><nd ref="2"').replace('id="4"', 'id="5"')
        _, tiles = decode(self.run_cli(osm(NODES + ROAD + partial)))
        self.assertEqual(len(tiles["-2:-2"]), 1)

    def test_refuses_dtd_contributor_attributes_bad_coordinates_and_duplicates(self):
        xml = osm(NODES + ROAD)
        for body in [
            b'<!DOCTYPE osm [<!ENTITY word "unsafe">]>' + xml,
            ('<!DOCTYPE osm>' + xml.decode()).encode("utf-16"),
            xml.replace(b'<node ', b'<node user="ignored" '),
            xml.replace(b'<way ', b'<way uid="77" '),
            xml.replace(b'-0.0200001', b'90.0000001'), xml.replace(b'-0.0399999', b'NaN'),
            xml.replace(b'ref="2"', b'ref="a"'), xml[:-2], osm(NODES), osm(NODES + NODES + ROAD),
        ]:
            with self.subTest(body=body[:65]):
                self.run_cli(body, success=False)

    def test_each_size_limit_fails_before_replacing_an_archive(self):
        spec = importlib.util.spec_from_file_location("streets", SCRIPT)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        self.source.write_bytes(osm(NODES + ROAD))
        self.target.write_bytes(b"previous")
        for limit in ["MAX_HEADER", "MAX_COMPRESSED", "MAX_RAW", "MAX_FEATURES", "MAX_TILES", "MAX_POINTS"]:
            with self.subTest(limit=limit), patch.object(module, limit, 0):
                with self.assertRaises(ValueError):
                    module.build(self.source, self.target)
                self.assertEqual(self.target.read_bytes(), b"previous")


if __name__ == "__main__":
    unittest.main()
