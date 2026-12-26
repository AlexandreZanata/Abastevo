#!/usr/bin/env python3
"""Exercise the operator's S3 commands with synthetic objects on loopback."""

import argparse
import hashlib
import io
import os
from pathlib import Path
import re
import secrets
import signal
import subprocess
import sys
import tempfile
import time

from minio import Minio
from minio.commonconfig import ENABLED, Filter
from minio.error import S3Error
from minio.lifecycleconfig import Expiration, LifecycleConfig, Rule

MANIFEST = Path(__file__).resolve().parents[1] / "compose.photo-rehearsal.yml"
REGION = "us-east-1"
OWN = "abastevo-dev-photos"
NEW = "sandbox-photos"
TEMPORARY = ["q/", "f/", "org/", "claims/", "training/", "helpdesk-q/"]
PREFIXES = TEMPORARY + ["driver-photos/", "helpdesk/"]


class CheckFailed(Exception):
    pass


def require(ok, reason):
    if not ok:
        raise CheckFailed(reason)


def put(client, bucket, key, body):
    client.put_object(bucket, key, io.BytesIO(body), len(body), content_type="image/jpeg")


def read(client, bucket, key):
    response = client.get_object(bucket, key)
    try:
        return response.read()
    finally:
        response.close()
        response.release_conn()


def inventory(client, bucket):
    found = {}
    for item in client.list_objects(bucket, recursive=True):
        body = read(client, bucket, item.object_name)
        require(len(body) == item.size, "size mismatch")
        found[item.object_name] = (len(body), hashlib.sha256(body).digest())
    return found


def verify(client, bucket, expected):
    found = inventory(client, bucket)
    require(found == expected, "inventory or SHA-256 mismatch")
    digest = hashlib.sha256()
    for key in sorted(found):
        digest.update(key.encode())
        digest.update(found[key][1])
    print(len(found), "objects,", sum(v[0] for v in found.values()), "bytes, SHA-256", digest.hexdigest())


def client_at(host, access, secret, bucket):
    require(re.fullmatch(r"127\.0\.0\.1:\d+", host), "unexpected port binding")
    api = Minio(host, access, secret, secure=False, region=REGION)
    for attempt in range(40):
        try:
            api.bucket_exists(bucket)
            return api
        except Exception:
            if attempt == 39:
                raise
            time.sleep(0.5)


def run(ops, directory):
    require(os.getuid() != 0, "do not run the rehearsal as root")
    require(ops.is_file() and os.access(ops, os.X_OK), "operator binary required")
    context = subprocess.check_output(
        ["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"], text=True,
    )
    require(not os.environ.get("DOCKER_HOST") and context.startswith("unix://"), "local Docker required")
    project = "photo-test-" + secrets.token_hex(12)
    old_id, old_secret = secrets.token_hex(10), secrets.token_hex(24)
    key, secret = secrets.token_hex(10), secrets.token_hex(24)

    def compose(*args):
        result = subprocess.run(
            ["docker", "compose", "--env-file", os.devnull, "-f", str(MANIFEST),
             "-p", project, "--profile", "photo-rehearsal", *args],
            env=dict(os.environ, PHOTO_TEST_UID=str(os.getuid()), PHOTO_TEST_GID=str(os.getgid()),
                     PHOTO_TEST_ID=key, PHOTO_TEST_SECRET=secret, PHOTO_TEST_DIRECTORY=directory,
                     PHOTO_TEST_OLD_ID=old_id, PHOTO_TEST_OLD_SECRET=old_secret),
            capture_output=True, text=True, timeout=120,
        )
        require(result.returncode == 0, "Compose failed at " + args[0])
        return result.stdout.strip()

    compose("config", "--quiet")
    try:
        print("Check one writer, restart, key rotation and lifecycle rules", flush=True)
        compose("up", "-d", "candidate")
        initial = client_at(compose("port", "candidate", "9000"), key, secret, NEW)
        initial.make_bucket(NEW)
        put(initial, NEW, "driver-photos/rotation", b"synthetic")
        before = inventory(initial, NEW)
        require(len(before) == 1, "rotation fixture missing")
        rules = [Rule(ENABLED, rule_filter=Filter(prefix=p), rule_id="rule-" + str(i),
                      expiration=Expiration(days=1)) for i, p in enumerate(TEMPORARY)]
        initial.set_bucket_lifecycle(NEW, LifecycleConfig(rules))

        compose("stop", "candidate")
        prior_id, prior_secret = key, secret
        key, secret = secrets.token_hex(10), secrets.token_hex(24)
        compose("up", "-d", "--force-recreate", "candidate")
        address = compose("port", "candidate", "9000")
        candidate = client_at(address, key, secret, NEW)
        stale = Minio(address, prior_id, prior_secret, secure=False, region=REGION)
        try:
            inventory(stale, NEW)
        except S3Error as exc:
            require(exc.code in {"InvalidAccessKeyId", "AccessDenied", "SignatureDoesNotMatch"},
                    "unexpected result using the retired key")
        else:
            raise CheckFailed("prior key still works")
        verify(candidate, NEW, before)
        candidate.remove_object(NEW, "driver-photos/rotation")
        actual = candidate.get_bucket_lifecycle(NEW).rules
        require(sorted((r.rule_filter.prefix, r.expiration.days, r.status) for r in actual)
                == sorted((p, 1, ENABLED) for p in TEMPORARY), "lifecycle drift")

        compose("up", "-d", "original")
        original = compose("port", "original", "9000")
        own = client_at(original, old_id, old_secret, OWN)
        own.make_bucket(OWN)
        # The operator process inherits no application settings, proxies or provider credentials.
        settings = {"GOMAXPROCS": "2", "NO_PROXY": "127.0.0.1"}
        for block, endpoint, bucket, access, password in (
            ("R2", original, OWN, old_id, old_secret), ("STORAGE", address, NEW, key, secret),
        ):
            for name, value in (("ENDPOINT", "http://" + endpoint), ("BUCKET", bucket),
                                ("REGION", REGION), ("ACCESS_KEY_ID", access), ("SECRET_ACCESS_KEY", password)):
                settings["ANPFUEL_" + block + "_" + name] = value
        transfer(ops, settings, own, candidate)
    finally:
        compose("down", "--volumes", "--timeout", "15")


def backup_probe(source, empty_target, expected):
    """Synthetic in-memory copy. The live restore allowlist must come from current records."""
    print("Check logical backup and refusal to restore a withdrawn photo")
    removed = "driver-photos/withdrawn"
    put(source, NEW, removed, b"withdrawn fixture")
    saved = {
        row.object_name: read(source, NEW, row.object_name)
        for row in source.list_objects(NEW, prefix="driver-photos/", recursive=True)
    }
    source.remove_object(NEW, removed)
    verify(source, NEW, expected)
    # Model the approved database keys after withdrawal, independently of the backup.
    active = {key: value for key, value in expected.items() if key.startswith("driver-photos/")}
    require(len(active) == 1 and set(saved) == set(active) | {removed}, "backup scope mismatch")

    def restore(objects):
        verify(empty_target, OWN, {})
        # Validate all approved objects before writing any. Never trust the old inventory.
        for key, (size, digest) in active.items():
            body = objects.get(key)
            require(body is not None and len(body) == size and hashlib.sha256(body).digest() == digest,
                    "recovery digest mismatch")
        for key in active:
            put(empty_target, OWN, key, objects[key])

    damaged = saved.copy()
    live = next(iter(active))
    damaged[live] = bytes(len(saved[live]))
    try:
        restore(damaged)
    except CheckFailed as exc:
        require(str(exc) == "recovery digest mismatch", "unexpected recovery failure")
    else:
        raise CheckFailed("corrupt backup was accepted")
    restore(saved)
    verify(empty_target, OWN, active)
    empty_target.remove_object(OWN, live)
    verify(empty_target, OWN, {})


def transfer(ops, settings, own, candidate):
    def storage(*args, negative=None):
        result = subprocess.run(
            [ops, "storage", *args], env=settings, capture_output=True, text=True, timeout=120,
        )
        if negative:
            require(result.returncode != 0 and re.search(negative, result.stdout), "missing negative result")
        else:
            expected = "the storage can be used" if args[0] == "check" else "0 missing, 0 different, 0 extra"
            require(result.returncode == 0 and expected in result.stdout, "operator rejected " + args[0])
        for line in result.stdout.splitlines():
            if line.startswith(("total ", "look ", "ok ")):
                print(line, flush=True)
        return result.stdout

    print("Check signed reads, conditional writes, privacy and deletion")
    storage("check")
    verify(candidate, NEW, {})
    expected = {}
    for n, prefix in enumerate(PREFIXES):
        body = hashlib.sha256(prefix.encode()).digest() * (32 + n)
        key = prefix + "fixture/body-" + str(n)
        put(own, OWN, key, body)
        expected[key] = (len(body), hashlib.sha256(body).digest())
    verify(own, OWN, expected)
    storage("copy", "--dry-run", negative=r"total\s+0\s+0\s+8\s+0\s+0\b")
    verify(candidate, NEW, {})
    print("Check copy, second pass and mismatched content of equal length")
    storage("copy")
    verify(candidate, NEW, expected)
    require(re.search(r"total\s+0\s+8\s+0\s+0\s+0\b", storage("copy")), "copy repeated")
    key = next(iter(expected))
    bad = b"x" * expected[key][0]
    put(candidate, NEW, key, bad)
    storage("copy", negative=r"total\s+0\s+7\s+0\s+1\s+0\b")
    require(read(candidate, NEW, key) == bad, "existing object overwritten")
    candidate.remove_object(NEW, key)
    storage("copy")
    verify(candidate, NEW, expected)
    for key in expected:
        own.remove_object(OWN, key)
    verify(own, OWN, {})
    backup_probe(candidate, own, expected)
    print("Check reverse copy, SHA-256 and refusal to bring back a deleted object")
    storage("copy", "--reverse")
    verify(own, OWN, expected)
    key = next(iter(expected))
    candidate.remove_object(NEW, key)
    del expected[key]
    storage("copy", "--reverse", "--dry-run", negative=r"total\s+0\s+7\s+0\s+0\s+1\b")
    own.remove_object(OWN, key)
    storage("copy", "--reverse")
    verify(own, OWN, expected)
    for key in expected:
        own.remove_object(OWN, key)
        candidate.remove_object(NEW, key)
    verify(own, OWN, {})
    verify(candidate, NEW, {})


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--ops", required=True, type=Path, help="trusted binary with storage check and copy")
    args = parser.parse_args()
    started = time.monotonic()
    os.umask(0o077)
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    try:
        with tempfile.TemporaryDirectory(prefix="photo-rehearsal-") as work:
            run(args.ops.resolve(strict=True), work)
    except CheckFailed as error:
        sys.exit(str(error))
    except Exception as error:
        # An exception from the SDK may contain a signed URL.
        sys.exit("Stopped on " + type(error).__name__)
    print("PASS in %.2f s" % (time.monotonic() - started))
