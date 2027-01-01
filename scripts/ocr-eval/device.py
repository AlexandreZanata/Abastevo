#!/usr/bin/env python3
"""Run one public OCR split on a selected disposable Android test emulator."""
import argparse
import hashlib
import io
import json
import os
import re
import runpy
import secrets
import subprocess
import tarfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PACKAGE = "com.anpfuel.data.test"
TEST = "com.anpfuel.data.ocr.RealImageOcrDeviceTest#privateCorpusPixels"
WIDTH = 54


SPLITS = {
    "development": ("ocr-eval/corpus", "development", 864),
    "held-out": ("ocr-eval/corpus", "held-out", 432),
    "challenge": ("ocr-scenes", "challenge", 13),
    "stress-development": ("ocr-eval/corpus/stress", "development", 80),
    "stress-held-out": ("ocr-eval/corpus/stress", "held-out", 80),
    "extended": ("ocr-scenes/extended", "challenge", 8),
    "reserve": ("ocr-eval/corpus/reserve", "held-out", 32),
    "fractions": ("ocr-eval/corpus/fractions", "held-out", 24),
    "fraction-check": ("ocr-eval/corpus/fraction-check", "held-out", 12),
    "currency": ("ocr-scenes/currency", "challenge", 3),
    "price-order": ("ocr-scenes/price-order", "challenge", 3),
}


def inputs(split):
    directory, partition, expected = SPLITS[split]
    root = ROOT / directory
    manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
    samples = [s for s in manifest["samples"] if s["split"] == partition]
    if len(samples) != expected or len({s["sha256"] for s in samples}) != expected:
        raise ValueError("Incomplete or duplicated split")
    return root / "images", samples


def device_name(index, sample):
    return f"{index:04}" + Path(sample["file"]).suffix


def archive(images, samples):
    # Do not send the manifest or answer-bearing filenames to the recognizer.
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w", format=tarfile.USTAR_FORMAT) as out:
        for index, sample in enumerate(samples):
            name = sample["file"]
            path = images / name
            if not re.fullmatch("[a-z0-9-]+[.](?:jpg|png)", name) or path.is_symlink():
                raise ValueError("Unsafe image path")
            data = path.read_bytes()
            if hashlib.sha256(data).hexdigest() != sample["sha256"]:
                raise ValueError("Image identity mismatch")
            item = tarfile.TarInfo(device_name(index, sample))
            item.size = len(data)
            item.mode = 0o600
            out.addfile(item, io.BytesIO(data))
    return buf.getvalue()


def match(samples, records):
    if len(records) != len(samples):
        raise ValueError("Missing device results")
    results = []
    for index, (sample, record) in enumerate(zip(samples, records)):
        if record["file"] != device_name(index, sample) or record["input_sha256"] != sample["sha256"]:
            raise ValueError("Unexpected device input")
        safe = {k: record[k] for k in (
            "input_sha256", "status", "rows", "orphans", "conditional", "unresolved", "elapsed_ms"
        ) if k in record}
        if safe["status"] == "recognized" and not all(k in safe for k in ("rows", "orphans", "conditional")):
            raise ValueError("Incomplete recognition")
        results.append(dict(safe, file=sample["file"]))
    return results


def measure(images, batch):
    def adb(*args, data=None, timeout=90):
        return subprocess.run(["adb", *args], input=data, stdout=subprocess.PIPE,
                              timeout=timeout, check=True).stdout

    if not os.environ.get("ANDROID_SERIAL") or adb("shell", "getprop", "ro.kernel.qemu").strip() != b"1":
        raise RuntimeError("Select a disposable emulator with ANDROID_SERIAL")
    run = "boards-" + secrets.token_hex(12)
    directory = "files/" + run
    private = ("run-as", PACKAGE)
    payload = archive(images, batch)
    adb("shell", *private, "mkdir", "-p", "files")
    adb("shell", *private, "mkdir", directory)
    try:
        adb("shell", "-T", *private, "tar", "-xf", "-", "-C", directory, data=payload)
        status = adb("shell", "am", "instrument", "-w", "-r", "-e", "class", TEST,
                     "-e", "publicOcrRun", run, PACKAGE + "/androidx.test.runner.AndroidJUnitRunner",
                     timeout=1800).splitlines()
        if b"INSTRUMENTATION_STATUS_CODE: 0" not in status or b"INSTRUMENTATION_CODE: -1" not in status:
            raise RuntimeError("Instrumentation failed. Check the APK and Latin model.")
        raw = adb("exec-out", *private, "cat", directory + "/results.json")
        return match(batch, json.loads(raw))
    finally:
        adb("shell", *private, "rm", "-r", directory)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("split", choices=sorted(SPLITS))
    parser.add_argument("out", type=Path, help="new local directory outside the repository")
    args = parser.parse_args()
    if args.out.resolve().is_relative_to(ROOT.parent):
        parser.error("Keep evaluation output outside the checkout")
    images, samples = inputs(args.split)
    args.out.mkdir(mode=0o700)
    results = []
    for offset in range(0, len(samples), WIDTH):
        results.extend(measure(images, samples[offset:offset + WIDTH]))
        print(f"Verified {len(results)}/{len(samples)} inputs", flush=True)
    score = runpy.run_path(str(ROOT / "score-ocr.py"))["score"]
    report = score({"samples": samples}, results, images, require_device_hash=True)
    for name, obj in (("predictions", results), ("report", report)):
        (args.out / (name + ".json")).write_text(json.dumps(obj, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(report["summary"]))
    if report["summary"]["failed"] or report["summary"]["condition_missed"]:
        raise SystemExit("Recognition failed or a required price condition was missed")


if __name__ == "__main__":
    main()
