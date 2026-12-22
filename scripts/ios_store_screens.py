#!/usr/bin/env python3
"""Collect unmodified, opaque portrait PNGs from the two XCTest artifacts for human review."""

import argparse
import json
from pathlib import Path
import struct
from zipfile import ZipFile
import zlib

SIZES = {
    "iphone": {(1320, 2868), (1290, 2796), (1260, 2736)},
    "ipad": {(2064, 2752), (2048, 2732)},
}
SCREENS = ("01-explore", "02-stations", "03-history")


def inspect_png(data, device):
    """Check the expected screenshot format and integrity without altering any pixels."""
    if not data.startswith(b"\x89PNG\r\n\x1a\n"):
        raise ValueError("Expected a PNG screenshot")
    offset = 8
    size = None
    payload = bytearray()
    while offset + 12 <= len(data):
        length, kind = struct.unpack_from(">I4s", data, offset)
        offset += 8
        end = offset + length
        if end + 4 > len(data) or zlib.crc32(data[offset - 4:end]) != struct.unpack_from(">I", data, end)[0]:
            raise ValueError("Corrupt PNG chunk")
        if kind == b"IHDR":
            if size is not None or offset != 16 or length != 13:
                raise ValueError("Invalid PNG header")
            size = struct.unpack_from(">II", data, offset)
            if size not in SIZES[device] or data[offset + 8:end] != bytes([8, 2, 0, 0, 0]):
                raise ValueError(f"Expected a large opaque 8-bit RGB portrait screenshot for {device}, got {size}")
        elif kind in (b"tRNS", b"acTL"):
            raise ValueError("Transparent or animated image")
        elif kind == b"IDAT":
            payload.extend(data[offset:end])
        elif kind == b"IEND":
            if length or end + 4 != len(data) or not size:
                break
            expected = (1 + size[0] * 3) * size[1]
            reader = zlib.decompressobj()
            try:
                raw = reader.decompress(payload, expected + 1)
            except zlib.error as error:
                raise ValueError("Invalid compressed image") from error
            if len(raw) != expected or not reader.eof or reader.unused_data:
                raise ValueError("Invalid PNG payload length")
            return size
        offset = end + 4
    raise ValueError("Incomplete screenshot")


def collect(root, device):
    result = {}
    rows = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
    for row in rows:
        for item in row["attachments"]:
            name = item["suggestedHumanReadableName"].split("_")[0].removesuffix(".png")
            if not name.startswith("store-") or name[6:] not in SCREENS:
                continue
            file = item["exportedFileName"]
            path = root / file
            if item.get("isAssociatedWithFailure") is not False or name in result:
                raise ValueError(f"Failed or duplicate attachment for {name}")
            if not file.endswith(".png") or Path(file).name != file or path.is_symlink() or not path.is_file():
                raise ValueError("Expected a local attachment inside the artifact")
            if path.stat().st_size > 32 * 1024 * 1024:
                raise ValueError("Unexpected screenshot size")
            data = path.read_bytes()
            inspect_png(data, device)
            result[name] = data
    if len(result) != len(SCREENS):
        raise ValueError(f"Missing listing screenshots for {device}")
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--iphone", required=True, type=Path)
    parser.add_argument("--ipad", required=True, type=Path)
    parser.add_argument("--zip", type=Path, help="Create a new private review archive")
    args = parser.parse_args()
    images = {}
    for device in SIZES:
        for name, data in sorted(collect(getattr(args, device), device).items()):
            key = f"{device}/{name[6:]}.png"
            images[key] = data
            print(key, *inspect_png(data, device))
    if args.zip:
        with ZipFile(args.zip, "x") as output:
            for key, data in images.items():
                output.writestr(key, data)


if __name__ == "__main__":
    main()
