"""Round-trip the two-level nationwide road archive using synthetic OSM only."""
import gzip
import json
import os
import struct
import subprocess
import tempfile
import unittest
from pathlib import Path


SOURCE = Path(__file__).resolve().parents[1] / "scripts" / "streets_country.cpp"
XML = """<osm version="0.6">
<node id="8" lat="-1.021" lon="-2.003"/>
<node id="1024" lat="-1.012" lon="-2.002"/>
<node id="4294967304" lat="-0.998" lon="-2.001"/>
<way id="1"><nd ref="8"/><nd ref="1024"/><nd ref="4294967304"/>
<tag k="highway" v="primary_link"/><tag k="name" v="Rodovia &quot;A&quot; &amp; B"/></way>
<way id="2"><nd ref="8"/><nd ref="1024"/>
<tag k="highway" v="residential"/><tag k="ref" v="Teste"/><tag k="contact" v="ignored"/></way>
<way id="3"><nd ref="8"/><nd ref="1024"/><tag k="highway" v="footway"/></way>
</osm>"""


class Country(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        folder = tempfile.TemporaryDirectory()
        cls.addClassCleanup(folder.cleanup)
        cls.work = Path(folder.name)
        cls.exe = cls.work / "prepare"
        subprocess.run(["g++", "-std=c++17", "-Werror", "-Wall", "-Wextra", SOURCE,
                        "-lexpat", "-lz", "-o", cls.exe], check=True)

    def generate(self, xml, success=True, sha="a"*64):
        output = self.work / "out.abmap"
        major = self.work / "major.jsonl"
        result = subprocess.run([self.exe, sha, output], input=xml.encode(), capture_output=True,
                                env={**os.environ, "ABMAP_MAJOR_FILE": str(major)})
        if not success:
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(output.exists())
            self.assertFalse(major.exists())
            self.assertEqual(list(self.work.glob("out.abmap.tmp-*")), [])
            return
        self.assertEqual(result.returncode, 0, result.stderr)
        data, lines = output.read_bytes(), major.read_text().splitlines()
        output.unlink()
        major.unlink()
        return data, [json.loads(line) for line in lines]

    def test_complete_highways_separate_from_bounded_tiles(self):
        data, major = self.generate(XML)
        self.assertEqual((data, major), self.generate(XML))
        self.assertEqual(major, [["primary", 'Rodovia "A" & B',
                                 [-10210000, -20030000, -10120000, -20020000, -9980000, -20010000]]])
        self.assertEqual(data[:7], b"ABMAP2\n")
        end = 11 + struct.unpack_from("<I", data, 7)[0]
        header = json.loads(data[11:end])
        self.assertEqual(header["version"], 2)
        self.assertEqual(header["sha256"], "a"*64)
        self.assertEqual(header["source"], "OpenStreetMap")
        self.assertEqual(set(header["tiles"]), {"-2:-3", "-1:-3"})
        features = {}
        for degree, (start, size) in header["tiles"].items():
            self.assertLessEqual(size, 200*1024)
            index = json.loads(data[end+start:end+start+size])
            for key, (offset, length) in index.items():
                self.assertEqual(degree, ":".join(str(int(x)//50) for x in key.split(":")))
                features[key] = json.loads(gzip.decompress(data[end+offset:end+offset+length]))
        self.assertEqual(set(features), {"-52:-101", "-51:-101", "-50:-101"})
        self.assertIn(["street", "Teste", major[0][2][:4]], features["-52:-101"])
        self.assertEqual(features["-52:-101"][0][2][-2:], features["-50:-101"][0][2][:2])
        self.assertEqual(features["-50:-101"][0][2][-2:], major[0][2][-2:])
        self.assertNotIn("ignored", str(features))
        self.assertNotIn("footway", str(features))

    def test_malformed_data_and_metadata_never_publish(self):
        for xml in ["<!DOCTYPE osm>" + XML, XML.replace('<node ', '<node user="ignored" '),
                    XML.replace('id="1024"', 'id="8"'), XML.replace('-1.021', '92.0'),
                    XML.replace('ref="8"', 'ref="9"'), XML[:-5], "<osm/>"]:
            with self.subTest(xml=xml[:90]):
                self.generate(xml, False)
        self.generate(XML, False, "0"*63)

    def test_sparse_ids_preserve_complete_road_and_trim_utf16_label(self):
        first = 1024
        ids = [first + i for i in range(2050)] + [12_000_000_001]
        nodes = "".join(f'<node id="{n}" lat="-0.1" lon="0.{i:07}"/>' for i, n in enumerate(ids))
        route = [0, 2049, 1024, 2050, 1023, 1]
        refs = "".join(f'<nd ref="{ids[i]}"/>' for i in route)
        tags = '<tag k="highway" v="motorway"/><tag k="name" v="' + "á"*63 + '🚙"/>'
        _, roads = self.generate(f'<osm>{nodes}<way id="7">{refs}{tags}</way></osm>')
        self.assertEqual(roads, [["motorway", "á"*63, [v for i in route for v in [-1_000_000, i]]]])

    def test_checkpoint_build_preserves_bytes_and_can_repeat_assembly(self):
        data, roads = self.generate(XML)
        checkpoint = self.work / "checkpoint"
        major = self.work / "major-ready.jsonl"
        subprocess.run([self.exe, "--partition", "a"*64, checkpoint], input=XML.encode(),
                       env={**os.environ, "ABMAP_MAJOR_FILE": str(major)}, check=True, capture_output=True)
        self.assertEqual([json.loads(line) for line in major.read_text().splitlines()], roads)
        for name in ["first.abmap", "repeat.abmap"]:
            out = self.work / name
            subprocess.run([self.exe, "--assemble", checkpoint, out], check=True, capture_output=True)
            self.assertEqual(out.read_bytes(), data)

    def test_incomplete_or_corrupt_checkpoint_cannot_publish(self):
        folder = self.work / "incomplete"
        out = self.work / "invalid.abmap"
        subprocess.run([self.exe, "--partition", "e"*64, folder], input=XML.encode(),
                       env={k: v for k, v in os.environ.items() if k != "ABMAP_MAJOR_FILE"},
                       check=True, capture_output=True)

        def refused():
            result = subprocess.run([self.exe, "--assemble", folder, out], capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(out.exists())
            self.assertEqual(list(self.work.glob("invalid.abmap.tmp-*")), [])

        bucket = next(path for path in folder.iterdir() if path.name.isdigit() and path.stat().st_size)
        original = bucket.read_bytes()
        for path in [folder / "source.sha", bucket]:
            saved = path.read_bytes()
            path.unlink()
            refused()
            path.write_bytes(saved)
        bucket.write_bytes(original[:-1])
        refused()
        for offset, invalid in [(8, 0), (8, 1), (8, 250001), (12, 0), (12, (12 << 20)+1)]:
            with self.subTest(offset=offset, invalid=invalid):
                record = bytearray(original)
                struct.pack_into("=I", record, offset, invalid)
                bucket.write_bytes(record)
                refused()

    def test_long_single_segment_covers_each_cell_and_no_optional_file_is_required(self):
        xml = ('<osm><node id="13" lat="0" lon="-0.05"/><node id="14" lat="0" lon="0.05"/>'
               '<way id="5"><nd ref="13"/><nd ref="14"/><tag k="highway" v="trunk"/></way></osm>')
        file = self.work / "long.abmap"
        env = {key: value for key, value in os.environ.items() if key != "ABMAP_MAJOR_FILE"}
        subprocess.run([self.exe, "7"*64, file], check=True, input=xml.encode(), env=env, capture_output=True)
        data = file.read_bytes()
        end = 11 + struct.unpack_from("<I", data, 7)[0]
        keys = []
        for start, size in json.loads(data[11:end])["tiles"].values():
            keys.extend(json.loads(data[end+start:end+start+size]))
        self.assertCountEqual(keys, [f"0:{i}" for i in range(-3, 3)])

    def test_excessive_feature_density_does_not_publish_a_partial_archive(self):
        nodes = '<node id="1" lat="0" lon="0"/><node id="2" lat="0.01" lon="0"/>'
        way = '<way id="{}"><nd ref="1"/><nd ref="2"/><tag k="highway" v="primary"/></way>'
        self.generate("<osm>" + nodes + "".join(way.format(i+1) for i in range(20001)) + "</osm>", False)


if __name__ == "__main__":
    unittest.main()
