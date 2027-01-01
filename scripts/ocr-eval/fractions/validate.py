#!/usr/bin/env python3
"""Validate frozen files, answer values, scenario counts, and JPEG integrity."""
from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path

from PIL import Image

SCRIPT_DIR = Path(__file__).resolve().parent
ROOT = SCRIPT_DIR.parent / "corpus" / "fractions"
EXPECTED_GROUPS = {
    "raised-final-digit": 12,
    "two-decimal-control": 6,
    "normal-three-decimals": 4,
    "no-price": 2,
}


def visible_milli(text: str, group: str) -> int:
    clean = text.removeprefix("R$ ")
    if group == "raised-final-digit":
        match = re.fullmatch(r"([1-9]\d?),([0-9]{2})⁽([0-9])⁾", clean)
        if not match:
            raise ValueError("raised-digit text format mismatch")
        return int(match.group(1)) * 1000 + int(match.group(2)) * 10 + int(match.group(3))
    match = re.fullmatch(r"([1-9]\d?),([0-9]{2,3})", clean)
    if not match:
        raise ValueError("normal price text format mismatch")
    return int(match.group(1)) * 1000 + int(match.group(2).ljust(3, "0"))


def main() -> None:
    manifest = json.loads((ROOT / "manifest.json").read_text(encoding="utf-8"))
    samples = manifest["samples"]
    assert manifest["schema_version"] == 1
    assert len(samples) == 24 and manifest["summary"]["images"] == 24
    assert len({item["file"] for item in samples}) == 24
    assert len({item["sha256"] for item in samples}) == 24
    counts = {group: sum(item["scenario"] == group for item in samples) for group in EXPECTED_GROUPS}
    assert counts == EXPECTED_GROUPS
    actual_files = {path.name for path in (ROOT / "images").glob("*.jpg")}
    assert actual_files == {item["file"] for item in samples}

    last_digits = set()
    whole_digits = set()
    label_shifts = set()
    price_shifts = set()
    price_sizes = set()
    for sample in samples:
        path = ROOT / "images" / sample["file"]
        data = path.read_bytes()
        assert hashlib.sha256(data).hexdigest() == sample["sha256"]
        with Image.open(path) as image:
            assert image.format == "JPEG" and image.size == (1280, 960)
            image.verify()
        visible = {visible_milli(row["display"], sample["scenario"])
                   for row in sample["visual_rows"] if row["disposition"] == "offer"}
        expected = {row["milli_brl"] for row in sample["expected_rows"]}
        assert visible == expected
        assert sample["conditional_required"] is False and sample["payment_hint"] is None
        label_shifts.add(sample["image"]["label_shift"])
        price_shifts.add(sample["image"]["price_shift"])
        price_sizes.add(sample["image"]["price_size"])
        if sample["scenario"] == "raised-final-digit":
            assert len(sample["expected_rows"]) in {3, 4}
            last_digits.update(value % 10 for value in visible)
            whole_digits.update(value // 1000 for value in visible)
        elif sample["scenario"] == "two-decimal-control":
            assert all(value % 10 == 0 for value in visible)
            assert all(re.fullmatch(r"(?:R\$ )?[1-9]\d?,[0-9]{2}", row["display"])
                       for row in sample["visual_rows"] if row["disposition"] == "offer")
        elif sample["scenario"] == "normal-three-decimals":
            normal_rows = [row for row in sample["visual_rows"] if row["disposition"] == "offer"]
            assert all(re.fullmatch(r"(?:R\$ )?[1-9]\d?,[0-9]{3}", row["display"])
                       for row in normal_rows)
        else:
            assert not sample["expected_rows"]
    assert last_digits == set(range(10))
    assert any(len(sample["expected_rows"]) == 4 for sample in samples
               if sample["scenario"] == "raised-final-digit")
    assert {5, 6}.issubset(whole_digits)
    assert len(label_shifts) >= 4 and len(price_shifts) >= 4 and len(price_sizes) >= 3
    print("Validated 24 JPEGs and answer rows; all ten final digits, 5/6-leading prices, and no-price controls covered.")


if __name__ == "__main__":
    main()
