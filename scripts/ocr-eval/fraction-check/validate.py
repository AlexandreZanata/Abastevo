#!/usr/bin/env python3
"""Check hashes, scorer fields, price encodings, and the compact size budget."""
from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path

from PIL import Image

SCRIPT_DIR = Path(__file__).resolve().parent
ROOT = SCRIPT_DIR.parent / "corpus" / "fraction-check"
EXPECTED_GROUPS = {
    "raised-final-digit": 6,
    "two-decimal-control": 4,
    "normal-three-decimals": 2,
}
MAX_BYTES = 4 * 1024 * 1024


def visible_milli(display: str, scenario: str) -> int:
    value = display.removeprefix("R$ ")
    if scenario == "raised-final-digit":
        match = re.fullmatch(r"([1-9]\d?),([0-9]{2})⁽([0-9])⁾", value)
        if not match:
            raise ValueError("raised final digit is not visible in the annotation")
        return int(match.group(1)) * 1000 + int(match.group(2)) * 10 + int(match.group(3))
    decimals = 2 if scenario == "two-decimal-control" else 3
    match = re.fullmatch(rf"([1-9]\d?),([0-9]{{{decimals}}})", value)
    if not match:
        raise ValueError("control price precision does not match its scenario")
    fraction = match.group(2)
    return int(match.group(1)) * 1000 + int(fraction.ljust(3, "0"))


def main() -> None:
    manifest = json.loads((ROOT / "manifest.json").read_text(encoding="utf-8"))
    samples = manifest["samples"]
    assert manifest["schema_version"] == 1
    assert manifest["corpus"] == "extra-fraction-holdout-v1"
    assert len(samples) == 12 and manifest["summary"]["images"] == 12
    assert len({sample["id"] for sample in samples}) == 12
    assert len({sample["file"] for sample in samples}) == 12
    assert len({sample["sha256"] for sample in samples}) == 12
    counts = {scenario: sum(sample["scenario"] == scenario for sample in samples)
              for scenario in EXPECTED_GROUPS}
    assert counts == EXPECTED_GROUPS
    files = {path.name for path in (ROOT / "images").glob("*.jpg")}
    assert files == {sample["file"] for sample in samples}
    total_bytes = 0
    order_signatures = set()
    exact_values = set()
    for sample in samples:
        path = ROOT / "images" / sample["file"]
        data = path.read_bytes()
        total_bytes += len(data)
        assert hashlib.sha256(data).hexdigest() == sample["sha256"]
        assert sample["conditional_required"] is False and sample["payment_hint"] is None
        with Image.open(path) as image:
            assert image.format == "JPEG"
            assert image.size == (sample["image"]["width"], sample["image"]["height"])
            image.verify()
        expected = {row["milli_brl"] for row in sample["expected_rows"]}
        order_signatures.add(tuple(row["fuel"] for row in sample["expected_rows"]))
        exact_values.update(expected)
        visible = {visible_milli(row["display"], sample["scenario"])
                   for row in sample["visual_rows"]}
        assert visible == expected
        assert 3 <= len(expected) <= 4
    assert len(order_signatures) == 12 and len(exact_values) >= 30
    assert total_bytes <= MAX_BYTES
    assert manifest["summary"]["image_bytes"] == total_bytes
    print(f"Validated {len(samples)} images and scorer annotations within the 4 MiB budget.")


if __name__ == "__main__":
    main()
