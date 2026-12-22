import json
from pathlib import Path
import struct
from tempfile import TemporaryDirectory
import unittest
import zlib

from scripts.ios_store_screens import collect, inspect_png


def block(kind, data):
    return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))


def png(width=1320, height=2868, mode=2, extra=b""):
    header = struct.pack(">2I5B", width, height, 8, mode, 0, 0, 0)
    rows = zlib.compress(bytes((1 + width * 3) * height))
    return (b"\x89PNG\r\n\x1a\n" + block(b"IHDR", header) + extra +
            block(b"IDAT", rows) + block(b"IEND", b""))


class StoreScreenTests(unittest.TestCase):
    def test_large_portrait_sizes_for_supported_devices(self):
        self.assertEqual(inspect_png(png(), "iphone"), (1320, 2868))
        self.assertEqual(inspect_png(png(2064, 2752), "ipad"), (2064, 2752))
        self.assertEqual(inspect_png(png(2048, 2732), "ipad"), (2048, 2732))

    def test_rejects_smaller_phone_transparency_and_corrupt_files(self):
        for data in [png(1206, 2622), png(mode=6), png(extra=block(b"tRNS", bytes(6))),
                     b"not a screenshot", png()[:-1], png().replace(b"IDAT", b"IDaa")]:
            with self.assertRaises(ValueError):
                inspect_png(data, "iphone")

    def test_only_collects_unique_successful_named_attachments_from_the_artifact(self):
        with TemporaryDirectory() as temp:
            root = Path(temp)
            manifest = root / "manifest.json"
            data = png()
            rows = []
            for name in ("01-explore", "02-stations", "03-history"):
                (root / (name + ".png")).write_bytes(data)
                rows.append({"exportedFileName": name + ".png", "isAssociatedWithFailure": False,
                             "suggestedHumanReadableName": "store-" + name + ".png_0_ID.png"})

            def write(items):
                manifest.write_text(json.dumps([{"attachments": items}]))

            write(rows + [{"suggestedHumanReadableName": "debug_0.png"}])
            self.assertEqual(len(collect(root, "iphone")), 3)
            for invalid in [rows[:-1], rows + rows[:1], rows + [dict(rows[0], isAssociatedWithFailure=True)],
                            [dict(rows[0], exportedFileName="../file.png")] + rows[1:],
                            [dict(rows[0], isAssociatedWithFailure=True)] + rows[1:]]:
                write(invalid)
                with self.assertRaises(ValueError):
                    collect(root, "iphone")
