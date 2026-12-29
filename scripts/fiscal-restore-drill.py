#!/usr/bin/env python3
"""Rehearse the loss of the Fiscal server with synthetic data (B-BR-FIS-197).

Two throwaway PostGIS containers play the lost server and the new one. The
first is destroyed before the second starts, so nothing can come from it. The
copy travels encrypted to a public key; the private half and the keys of the
document journals come from a separate place. The drill measures the time and
the lost window, and runs the steps of docs/enterprise/fiscal/operations.md.

It reads no configuration of any real server, publishes ports on the loopback
only and downloads nothing: the image must already be here. Everything it
creates is removed at the end, also after a failure.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parent.parent
IMAGE = "postgis/postgis:18-3.6"
PACKAGE = "./internal/modules/organization/adapters"
LABEL = "abastevo.fiscal-drill"


class Failed(Exception):
    pass


def run(args, *, step, env=None, **options):
    """Run one command. Its output may hold a secret, so only the step is told."""
    done = subprocess.run(args, env=env, stdout=options.pop("stdout", subprocess.PIPE),
                          stderr=subprocess.PIPE, **options)
    if done.returncode:
        raise Failed(f"{step} (exit {done.returncode})")
    return done.stdout


def excluded():
    """The transient tables, exactly as the backup of the servers names them."""
    names = re.findall(r"--exclude-table-data=public\.([a-z_]+)", (ROOT / "infra/scripts/backup.sh").read_text())
    if "fiscal_journal_permits" not in names:
        raise Failed("infra/scripts/backup.sh no longer excludes the journal permits")
    return names


class Server:
    """One disposable database server."""

    def __init__(self, role):
        self.name = f"fiscal-drill-{role}-{secrets.token_hex(4)}"
        self.password = secrets.token_hex(24)
        self.id = ""

    def start(self):
        env = os.environ | {"POSTGRES_PASSWORD": self.password}
        self.id = run(["docker", "run", "-d", "--rm", "--pull=never", "--name", self.name, "--label", LABEL,
                       "-e", "POSTGRES_PASSWORD", "-p", "127.0.0.1::5432", IMAGE],
                      step="start a disposable database; is the image here?", env=env, text=True).strip()
        for _ in range(240):
            # The image restarts once after its setup; only TCP is final.
            ready = subprocess.run(["docker", "exec", self.name, "pg_isready", "-q", "-h", "127.0.0.1", "-U", "postgres"],
                                   capture_output=True)
            if ready.returncode == 0:
                break
            time.sleep(0.25)
        else:
            raise Failed("the disposable database did not start")
        port = run(["docker", "port", self.name, "5432/tcp"], step="read the port", text=True).split()[0]
        if not port.startswith("127.0.0.1:"):
            raise Failed("the database is not on the loopback only")
        self.port = port.rsplit(":", 1)[1]

    def url(self, database):
        return f"postgres://postgres:{self.password}@127.0.0.1:{self.port}/{database}?sslmode=disable"

    def execute(self, args, *, step, **options):
        return run(["docker", "exec", "-i", self.name, *args], step=step, **options)

    def destroy(self):
        if self.id:
            subprocess.run(["docker", "rm", "-f", "-v", self.id], capture_output=True)
            self.id = ""


class Owner:
    """Holds the private half and its password, away from both servers."""

    def __init__(self, home):
        self.home = home
        self.password = secrets.token_hex(24)
        home.mkdir(mode=0o700)
        self.gpg("--quick-gen-key", "fiscal-drill (throwaway)", "default", "default", "1d", step="make the throwaway key pair")
        listing = self.gpg("--with-colons", "--fingerprint", step="read the fingerprint").decode()
        self.fingerprint = re.search(r"^fpr:+([0-9A-F]{40}):", listing, re.M).group(1)

    def gpg(self, *args, step, **options):
        read, write = os.pipe()
        os.write(write, self.password.encode())
        os.close(write)
        try:
            return run(["gpg", "--no-options", "--batch", "--quiet", "--homedir", str(self.home), "--pinentry-mode", "loopback",
                        "--passphrase-fd", str(read), *args], step=step, pass_fds=[read], **options)
        finally:
            os.close(read)


def seal(home, fingerprint, source, target):
    """Encrypt with the public half only, as the server does."""
    run(["gpg", "--no-options", "--batch", "--quiet", "--homedir", str(home), "--trust-model", "always",
         "--recipient", fingerprint, "--output", str(target), "--encrypt", str(source)], step=f"encrypt {target.name}")


def digest(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def refused(action, what):
    try:
        action()
    except Failed:
        return
    raise Failed(what)


def drill(work, report):
    clock = time.monotonic
    owner = Owner(work / "owner")
    host, offsite, new, integration = (work / name for name in ("source-host", "offsite", "new-host", "integration"))
    for path in (host, offsite, new, integration, host / "gnupg", work / "stranger"):
        path.mkdir(mode=0o700)
    public = owner.gpg("--export", owner.fingerprint, step="export the public half")
    for home in (host / "gnupg", work / "stranger"):
        run(["gpg", "--no-options", "--batch", "--quiet", "--homedir", str(home), "--import"], step="install the public half", input=public)

    # Compile before the clock runs: a release has its binaries ready.
    binary = work / "drill.test"
    run(["go", "test", "-tags=integration,fiscalrestore", "-c", "-o", str(binary), PACKAGE], step="compile the checks", cwd=ROOT / "backend")
    transient = excluded()

    def test(name, folder, env):
        out = subprocess.run([str(binary), "-test.count=1", "-test.timeout=5m", "-test.v", f"-test.run=^{name}$"],
                             cwd=ROOT / "backend/internal/modules/organization/adapters",
                             env=os.environ | env | {"FISCAL_DRILL_DIR": str(folder), "FISCAL_DRILL_TRANSIENT": json.dumps(transient)},
                             capture_output=True, text=True)
        check(name, out.returncode, out.stdout)

    def check(name, code, output):
        if code or f"--- PASS: {name}" not in output or "--- SKIP" in output:
            lines = [line for line in output.splitlines() if "_test.go:" in line or line.startswith("--- FAIL")]
            raise Failed("\n".join([f"{name} failed", *lines[-12:]]))

    source, target = Server("source"), Server("target")
    try:
        # 1. A server works, is copied, and keeps working.
        source.start()
        log = (work / "source.log").open("w+")
        worker = subprocess.Popen([str(binary), "-test.count=1", "-test.timeout=5m", "-test.v", "-test.run=^TestFiscalOffHostSource$"],
                                  cwd=ROOT / "backend/internal/modules/organization/adapters", stdout=log, stderr=log,
                                  env=os.environ | {"ANPFUEL_TEST_DATABASE_URL": source.url("postgres"), "ANPFUEL_TEST_RUNTIME_GRANTS": "",
                                                    "FISCAL_DRILL_DIR": str(host), "FISCAL_DRILL_TRANSIENT": json.dumps(transient)})
        try:
            while not (host / "ready").exists():
                if worker.poll() is not None:
                    log.seek(0)
                    check("TestFiscalOffHostSource", worker.returncode or 1, log.read())
                time.sleep(0.02)
            database = json.loads((host / "manifest.json").read_text())["database"]
            snapshot, began = time.time(), clock()
            dump = host / "db.dump"
            with dump.open("wb") as file:
                source.execute(["pg_dump", "-U", "postgres", "-Fc", *(f"--exclude-table-data=public.{name}" for name in transient), database],
                               step="dump the database", stdout=file)
            roles = source.execute(["pg_dumpall", "-U", "postgres", "--roles-only", "--no-role-passwords"], step="dump the roles")
            (host / "roles.sql").write_bytes(roles)
            report["backup_seconds"], report["dump_bytes"] = clock() - began, dump.stat().st_size
            began = clock()
            for name in ("db.dump", "roles.sql", "manifest.json"):
                seal(host / "gnupg", owner.fingerprint, host / name, offsite / f"{name}.gpg")
            report["encrypt_seconds"] = clock() - began
            (offsite / "SHA256SUMS").write_text("".join(f"{digest(path)}  {path.name}\n" for path in sorted(offsite.glob("*.gpg"))))
            # The keys of the journals never travel with the copy.
            separate = work / "separate-keys"
            separate.mkdir(mode=0o700)
            seal(host / "gnupg", owner.fingerprint, host / "vault.json", separate / "vault.json.gpg")
            vault = (host / "vault.json").read_bytes()
            (host / "vault.json").unlink()
            (host / "copied").touch()
            worker.wait(timeout=300)
        finally:
            if worker.poll() is None:
                worker.kill()
                worker.wait()
        log.seek(0)
        check("TestFiscalOffHostSource", worker.returncode, log.read())
        log.close()
        shutil.copy(host / "integration.json", integration)
        report["lost_window_seconds"] = json.loads((host / "last-write").read_text()) - snapshot

        # 2. The server is gone, with its disk.
        source.destroy()
        shutil.rmtree(host)
        lost = clock()

        # 3. The copy reaches another machine whole, and stays closed without the owner.
        for line in (offsite / "SHA256SUMS").read_text().splitlines():
            want, name = line.split("  ")
            shutil.copy(offsite / name, new / name)
            if digest(new / name) != want:
                raise Failed(f"{name} changed on the way")
        for path in [*offsite.iterdir()]:
            raw = path.read_bytes()
            if b"PGDMP" in raw[:8] or any(key.encode() in raw for key in json.loads(vault).values()):
                raise Failed("the off-site copy holds clear data")
        copy = new / "db.dump.gpg"
        refused(lambda: run(["gpg", "--no-options", "--batch", "--quiet", "--homedir", str(work / "stranger"), "--decrypt", str(copy)],
                            step="open without the owner"), "the copy opened without the private half")
        damaged = bytearray(copy.read_bytes())
        damaged[len(damaged) // 2] ^= 1
        refused(lambda: owner.gpg("--decrypt", step="open a damaged copy", input=bytes(damaged)), "a damaged copy was accepted")
        began = clock()
        for name in ("db.dump", "roles.sql", "manifest.json"):
            (new / name).write_bytes(owner.gpg("--decrypt", str(new / f"{name}.gpg"), step=f"open {name}"))
        (new / "vault.json").write_bytes(owner.gpg("--decrypt", str(separate / "vault.json.gpg"), step="open the journal keys"))
        report["open_seconds"] = clock() - began

        # 4. A new server, with the original roles and grants but no password.
        began = clock()
        target.start()
        report["new_server_seconds"] = clock() - began
        began = clock()
        roles = b"".join(line for line in (new / "roles.sql").read_bytes().splitlines(True)
                         if not re.match(rb"(CREATE|ALTER) ROLE postgres\b", line) and not line.startswith(b"\\"))
        target.execute(["psql", "-XqU", "postgres", "-v", "ON_ERROR_STOP=1"], step="restore the roles", input=roles)
        target.execute(["createdb", "-U", "postgres", "--template=template0", "fiscal_restored"], step="create the empty database")
        target.execute(["pg_restore", "-U", "postgres", "--no-owner", "--exit-on-error", "--single-transaction", "-d", "fiscal_restored"],
                       step="restore the copy", input=(new / "db.dump").read_bytes())
        report["restore_seconds"] = clock() - began

        # 5. Check the evidence, then what a stale copy gets wrong.
        env = {"FISCAL_DRILL_TARGET_URL": target.url("fiscal_restored"), "FISCAL_DRILL_API_KEY": secrets.token_hex(32)}
        began = clock()
        test("TestFiscalOffHostEvidence", new, env)
        report["evidence_seconds"] = clock() - began
        (new / "vault.json").unlink()
        test("TestFiscalOffHostStale", integration, env)

        # 6. The runbook: end every grant, twice, and open again.
        script = (ROOT / "infra/db/fiscal-revoke-clients.sql").read_bytes()
        psql = ["psql", "-XqU", "postgres", "-d", "fiscal_restored", "-v", "operator_id=7b0e2a54-0000-4000-8000-0000000000aa"]
        refused(lambda: target.execute([*psql, "-f", "-"], step="revoke while open", input=script), "the grants ended without the confirmation")
        for want in (2, 0):
            done = subprocess.run(["docker", "exec", "-i", target.name, *psql, "-v", "fiscal_closed=confirmed", "-f", "-"], input=script, capture_output=True)
            if done.returncode or f"fiscal clients revoked: {want}".encode() not in done.stderr:
                raise Failed(f"the revocation did not end {want} grants")
        told = target.execute([*psql, "-Atc", "SELECT count(*) FROM org_audit_events WHERE action='fiscal.client.revoked' AND reason_code='restore.revoked'"], step="read the reason")
        if told.strip() != b"2":
            raise Failed("the ended grants do not say that the platform ended them")
        test("TestFiscalOffHostReopened", integration, env)
        report["recovery_seconds"] = clock() - lost
    finally:
        source.destroy()
        target.destroy()
        for home in (owner.home, host / "gnupg", work / "stranger"):
            subprocess.run(["gpgconf", "--homedir", str(home), "--kill", "all"], capture_output=True)


def main():
    argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter).parse_args()
    missing = [name for name in ("docker", "go", "gpg", "gpgconf") if not shutil.which(name)]
    if missing:
        print("fiscal drill: missing " + ", ".join(missing), file=sys.stderr)
        return 1
    os.umask(0o077)
    report = {}
    with tempfile.TemporaryDirectory(prefix="fiscal-drill-") as folder:
        try:
            drill(Path(folder), report)
        except Failed as error:
            print(f"fiscal drill FAILED: {error}", file=sys.stderr)
            return 1
    print(json.dumps({name: round(value, 2) for name, value in report.items()}, indent=2))
    print("fiscal drill passed: synthetic data, two servers on one computer")
    return 0


if __name__ == "__main__":
    sys.exit(main())
