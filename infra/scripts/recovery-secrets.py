#!/usr/bin/env python3
"""Seal a reviewed Kubernetes inventory; never print or stage cleartext."""
import argparse
import base64
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

MAX = 32 * 1024 * 1024
GPG = ["gpg", "--no-options", "--batch", "--no-tty", "--no-auto-key-retrieve",
       "--no-auto-key-locate", "--max-output", str(MAX)]


def inventory(path):
    required = {}
    for line in path.read_text(encoding="ascii").splitlines():
        fields = line.split()
        if len(fields) < 2:
            raise ValueError
        name, *keys = fields
        if (not re.fullmatch(r"[a-z0-9][a-z0-9.-]*", name) or name in required
                or len(keys) != len(set(keys))
                or not all(re.fullmatch(r"[a-zA-Z0-9_.-]+", key) for key in keys)):
            raise ValueError
        required[name] = set(keys)
    if not required:
        raise ValueError
    return required


def cleaned(raw, required):
    if len(raw) > MAX:
        raise ValueError
    data = json.loads(raw)
    items = data["items"] if data["kind"] in ("List", "SecretList") else [data]
    names = set()
    result = []
    for item in items:
        meta = item["metadata"]
        name = meta["name"]
        kind = item["type"]
        if (item["kind"] != "Secret" or meta["namespace"] != "abastevo-temp" or
                name in names or name not in required or kind not in
                ("Opaque", "kubernetes.io/tls", "kubernetes.io/dockerconfigjson")):
            raise ValueError
        names.add(name)
        values = item["data"]
        if not isinstance(values, dict) or not required[name].issubset(values):
            raise ValueError
        for key, value in values.items():
            if not re.fullmatch(r"[a-zA-Z0-9_.-]+", key) or not isinstance(value, str):
                raise ValueError
            decoded = base64.b64decode(value, validate=True)
            if key in required[name] and not decoded:
                raise ValueError
        result.append({"apiVersion": "v1", "kind": "Secret", "type": kind,
                       "metadata": {"namespace": "abastevo-temp", "name": name},
                       "data": values})
    if names != required.keys():
        raise ValueError
    return json.dumps({"apiVersion": "v1", "kind": "List", "items": result}).encode()


def gpg(args, body):
    return subprocess.run(GPG + args, input=body, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, check=True, timeout=180).stdout


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("seal", "verify"):
        cmd = commands.add_parser(name)
        cmd.add_argument("inventory", type=Path)
        if name == "seal":
            cmd.add_argument("fingerprint")
        cmd.add_argument("copy", type=Path)
    args = parser.parse_args()
    required = inventory(args.inventory)
    if args.command == "seal":
        if not re.fullmatch(r"[0-9a-fA-F]{40}", args.fingerprint) or sys.stdin.isatty():
            raise ValueError
        raw = cleaned(sys.stdin.buffer.read(MAX + 1), required)
        sealed = gpg(["--trust-model", "always", "--no-encrypt-to", "--recipient",
                      args.fingerprint, "--encrypt"], raw)
        if not sealed or len(sealed) > MAX:
            raise ValueError
        # Link only a complete private file. Refuse an existing path, even a symlink.
        with tempfile.NamedTemporaryFile(dir=args.copy.parent) as tmp:
            tmp.write(sealed)
            tmp.flush()
            os.fsync(tmp.fileno())
            os.link(tmp.name, args.copy)
    else:
        with args.copy.open("rb") as f:
            sealed = f.read(MAX + 1)
        if len(sealed) > MAX:
            raise ValueError
        cleaned(gpg(["--decrypt"], sealed), required)
    print(f"{args.command} succeeded for {len(required)} Secrets")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, TypeError, RecursionError, subprocess.SubprocessError):
        sys.exit("Recovery copy refused. Check inventory, recipient and archive.")
