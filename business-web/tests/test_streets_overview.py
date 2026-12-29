"""Check geometry selection, relative offsets and source preservation at every scale."""
import gzip
import json
import struct
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


SCRIPT = Path(__file__).resolve().parents[1] / 'scripts' / 'streets_overview.py'


class Overview(unittest.TestCase):
    def test_preserves_street_block_and_splits_on_both_sides_of_the_equator(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            source, major, target = (folder / name for name in ('country', 'roads', 'atlas'))
            head = json.dumps(dict(version=2, source="OpenStreetMap", sha256="f"*64,
                                   tiles={"-1:-3": [0, 5]})).encode()
            source.write_bytes(b"ABMAP2\n" + struct.pack("<I", len(head)) + head + b"prior")
            road = ["motorway", "BR-000", [-10000000, -22000000, 11000000, -20000000]]
            major.write_text(json.dumps(road) + "\n")
            command = [sys.executable, "-B", SCRIPT, source, major, target]
            subprocess.run(command, check=True)
            data = target.read_bytes()
            size, = struct.unpack_from("<I", data, 7)
            root = json.loads(data[11:11+size])
            payload = data[11+size:]
            self.assertEqual(payload[:5], b"prior")
            self.assertEqual(root["tiles"], {"-1:-3": [0, 5]})
            self.assertEqual(len(root["overview"]), 3)
            for level, pages in enumerate(root["overview"], 1):
                seen = set()
                for key, (start, count) in pages.items():
                    index = json.loads(payload[start:start+count])
                    for tile, (offset, length) in index.items():
                        lat, lon = map(int, tile.split(':'))
                        self.assertEqual(key, f"{lat//10}:{lon//10}")
                        seen.add(lat >= 0)
                        streets = json.loads(gzip.decompress(payload[offset:offset+length]))
                        self.assertEqual(streets[0][0], "motorway")
                        self.assertEqual(streets[0][2], road[2])
                self.assertEqual(seen, {True, False})
            self.assertNotEqual(subprocess.run(command, capture_output=True).returncode, 0)
            self.assertEqual(target.read_bytes(), data)


if __name__ == "__main__":
    unittest.main()
