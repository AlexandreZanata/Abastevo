#!/usr/bin/env python3
"""sync.sh against two folders: real rsync over a fake ssh, no network, no root."""
import hashlib
import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "sync.sh"
REPLICA = SCRIPT.with_name("replica.sh")
SHA = "a" * 40
OLD, NEW = "1" * 64, "2" * 64
FAKE_SSH = """#!/bin/bash
# The key says what the command may do, as on the real primary.
while [ $# -gt 0 ]; do
  case $1 in -i) key=$2; shift 2;; -o|-l) shift 2;; -*) shift;; *) break;; esac
done
shift
[ ! -e "$PRIMARY.down" ] || exit 255
[ "$key" = release ] && exec cat "$PRIMARY.json"
echo "$*" >> "$PRIMARY.asked"
cd "$PRIMARY" && exec "$@"
"""


def write(path: Path, text: str):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)


def point(link: Path, target: str):
    link.unlink(missing_ok=True)
    link.symlink_to(target)


class Pair:
    def __init__(self, root: Path):
        self.primary, self.here, self.state = root / "primary", root / "here", root / "state"
        self.env, self.agent, self.deployed = root / "replica.env", root / "agent.env", root / "deployed.json"
        write(root / "bin/ssh", FAKE_SSH)
        (root / "bin/ssh").chmod(0o755)
        write(Path(f"{self.primary}.json"), json.dumps({"sha": SHA}))
        write(self.deployed, json.dumps({"sha": SHA}))
        write(self.agent, "ABASTEVO_ROLE=follower\n")
        self.settings()
        self.path = f"{root / 'bin'}:{os.environ['PATH']}"
        write(self.primary / "media/bucket/photo", "photo")
        for name in ("helpdesk/one.jpg", "helpdesk-q/file/0"):
            write(self.primary / "media/bucket" / name, "attachment")
        for part in ("map-dist/region", "enterprise/portal/map/v1", "enterprise/portal/map-dist/v1", "enterprise/export/state",
                     "registry-sync/state/one", "opencnpj/snapshots/s1/base", "backups/daily/d1/dump",
                     "web/landing/retained-assets/a.css"):
            write(self.primary / part, part)
        point(self.primary / "opencnpj/current", "snapshots/s1")
        portal = self.primary / "enterprise/portal"
        for name in (OLD, NEW):
            write(portal / f"releases/{name}/index.html", name)
        for name in ("gen-1", "gen-2"):
            write(portal / f"retained-generations/{name}/file", name)
        write(portal / "portal-refresh-state.json", "{}")
        self.promote(OLD, "", "gen-1")

    def settings(self, extra=""):
        write(self.env, f"""FILES_ROOT={self.here}
MEDIA=media
PEER=root@primary
SYNC_KEY=files
RELEASE_KEY=release
SYNC_STATE={self.state}
AGENT_ENV={self.agent}
SYNC_LOCK={self.env}.lock
DEPLOYED_STATE={self.deployed}
PORTAL_OWNER={os.getuid()}
{extra}
""")

    def promote(self, name, previous, retained):
        portal = self.primary / "enterprise/portal"
        point(portal / "current", f"releases/{name}")
        point(portal / "retained", f"retained-generations/{retained}")
        write(portal / "state.json", json.dumps({"current": f"sha256:{name}", "previous": previous and f"sha256:{previous}"}))

    def run(self, *args, ok=True):
        asked = Path(f"{self.primary}.asked")
        asked.unlink(missing_ok=True)
        done = subprocess.run(["bash", str(SCRIPT), *args], text=True, capture_output=True,
                              env={**os.environ, "PATH": self.path, "PRIMARY": str(self.primary), "ABASTEVO_REPLICA_ENV": str(self.env)})
        assert (done.returncode == 0) == ok, (args, done.returncode, done.stdout, done.stderr)
        self.asked = asked.read_text() if asked.exists() else ""
        assert not list(self.here.glob(".sync.*")), "a working folder stayed behind"
        return done.stdout

    def seed_attachments(self):
        """Copies that a script without the exclusion left on this server."""
        for name in ("helpdesk/old.jpg", "helpdesk-q/old/0"):
            write(self.here / "media/bucket" / name, "attachment")

    def attachments(self):
        return [str(f.relative_to(self.here / "media/bucket")) for f in (self.here / "media/bucket").rglob("*")
                if f.relative_to(self.here / "media/bucket").parts[0] in ("helpdesk", "helpdesk-q")]

    def media(self):
        done = subprocess.run(["bash", str(REPLICA), "media"], text=True, capture_output=True,
                              env={**os.environ, "PATH": self.path, "PRIMARY": str(self.primary), "ABASTEVO_REPLICA_ENV": str(self.env)})
        assert done.returncode == 0, (done.stdout, done.stderr)

    def report(self):
        return json.loads((self.state / "state.json").read_text())


def test_cold_archive():
    with tempfile.TemporaryDirectory() as folder:
        pair = Pair(Path(folder))
        pair.settings("COPY_PORTAL_ARCHIVE=yes")
        source = pair.primary / "enterprise/portal"
        portal = pair.here / "enterprise/portal"
        cache = portal / "follower"
        body = "test bytes"
        entry = {"deployment": SHA, "content_sha256": f"sha256:{OLD}",
                 "state_sha256": "sha256:" + hashlib.sha256((source / "state.json").read_bytes()).hexdigest(),
                 "archive_sha256": "sha256:" + hashlib.sha256(body.encode()).hexdigest(), "bytes": len(body)}
        write(source / "follower/receipt.json", json.dumps(entry))
        write(source / "follower/release.tar.gz", body)
        pair.run()
        assert (cache / "release.tar.gz").read_text() == body
        assert json.loads((cache / "receipt.json").read_text()) == entry
        assert not (portal / "current").is_symlink() and not (portal / "releases").exists()
        assert "releases/" not in pair.asked
        pair.run()
        assert "release.tar.gz" not in pair.asked, "a timer run copied an unchanged archive"
        write(pair.deployed, json.dumps({"sha": "c" * 40}))
        pair.run()
        assert not (cache / "receipt.json").exists()
        write(pair.deployed, json.dumps({"sha": SHA}))
        write(source / "follower/release.tar.gz", "bad")
        pair.run(ok=False)
        assert not (cache / "receipt.json").exists()
        write(source / "follower/release.tar.gz", body)
        pair.run()
        pair.promote(NEW, OLD, "gen-2")
        pair.run(ok=False)
        assert not (cache / "receipt.json").exists() and not (portal / "current").is_symlink()
        print("PASS: a cold archive stays private, is copied once and loses its receipt after a release change")


def main():
    test_cold_archive()
    with tempfile.TemporaryDirectory() as folder:
        pair = Pair(Path(folder))
        portal = pair.here / "enterprise/portal"

        pair.seed_attachments()
        pair.run()
        assert pair.report()["ok"] is True and pair.report()["primary_sha"] == SHA, pair.report()
        assert json.loads((pair.state / "primary-current.json").read_text())["sha"] == SHA
        assert (pair.here / "media/bucket/photo").read_text() == "photo"
        assert not pair.attachments(), ("a help report attachment was copied or stayed", pair.attachments())
        assert (pair.here / "opencnpj/current/base").is_file() and (pair.here / "backups/daily/d1/dump").is_file()
        assert "releases/" not in pair.asked.replace("registry-sync/releases", ""), "a timer run read the portal"
        assert not (portal / "current").exists()
        print("PASS: a timer run brings the release state, the photos and the daily files, never the portal")

        pair.seed_attachments()
        pair.media()
        assert not pair.attachments() and (pair.here / "media/bucket/photo").read_text() == "photo", pair.attachments()
        print("PASS: the last copy of a planned change takes no attachment and leaves none")

        write(pair.primary / "media/bucket/second", "second")
        (pair.primary / "media/bucket/photo").unlink()
        write(pair.primary / "map-dist/other", "x")
        pair.run()
        assert [f.name for f in (pair.here / "media/bucket").iterdir()] == ["second"], "an erased photo stayed"
        assert not (pair.here / "map-dist/other").exists(), "the daily files were read again"
        print("PASS: a photo that was erased leaves the copy too; the daily files wait for their day")

        pair.run("--all")
        assert (portal / "current/index.html").read_text() == OLD and (portal / "retained/file").read_text() == "gen-1"
        assert (pair.here / "map-dist/other").exists()
        print("PASS: --all brings everything with the portal")

        pair.promote(NEW, OLD, "gen-2")
        pair.run()
        assert not (portal / "current").is_symlink() and not (portal / "releases").exists(), "a withdrawn release can still be served"
        assert not list(portal.glob("*state.json")), "a state without its release would read as a withdrawal"
        write(portal / "state.json", "{}")
        pair.run()
        assert not (portal / "state.json").exists(), "a state left by an older run stayed"
        assert "left" not in pair.run(), "a server without a copy has nothing to say"
        assert (portal / "map").is_dir() and (portal / "map-dist").is_dir(), "the map files left with the pages"
        pair.run("--all")
        assert (portal / "current/index.html").read_text() == NEW and (portal / "retained/file").read_text() == "gen-2"
        assert (portal / f"releases/{OLD}/index.html").is_file(), "the release before the current one is missing"
        print("PASS: a release that is no longer current leaves, and --all brings the new one and the one before")

        pair.settings("COPY_PORTAL=yes")
        pair.promote(OLD, "", "gen-1")
        write(pair.deployed, json.dumps({"sha": "b" * 40}))
        assert "waits for release" in pair.run()
        assert (portal / "current/index.html").read_text() == NEW
        assert "waits for release" in pair.run("--all", ok=False), "--all must not pass without the portal"
        write(pair.deployed, json.dumps({"sha": SHA}))
        pair.run()
        assert (portal / "current/index.html").read_text() == OLD
        assert [f.name for f in (portal / "releases").iterdir()] == [OLD]
        print("PASS: the portal waits for the release of the landing files that its pages name")

        point(pair.primary / "enterprise/portal/current", "../../../outside")
        pair.run(ok=False)
        assert pair.report()["ok"] is False and (portal / "current/index.html").read_text() == OLD
        pair.promote(OLD, "", "gen-1")
        write(Path(f"{pair.primary}.json"), "not a release")
        pair.run(ok=False)
        assert json.loads((pair.state / "primary-current.json").read_text())["sha"] == SHA
        write(Path(f"{pair.primary}.json"), json.dumps({"sha": SHA}))
        Path(f"{pair.primary}.down").touch()
        pair.run(ok=False)
        assert pair.report()["ok"] is False and (pair.here / "media/bucket/second").is_file(), "a dead primary emptied the copy"
        Path(f"{pair.primary}.down").unlink()
        print("PASS: a strange answer or a dead primary is reported and changes nothing here")

        write(pair.agent, "ABASTEVO_ROLE=primary\n")
        shutil.rmtree(pair.primary / "media")
        (pair.primary / "media").mkdir()
        assert "not the follower" in pair.run()
        assert (pair.here / "media/bucket/second").is_file()
        print("PASS: on the primary it does nothing")


if __name__ == "__main__":
    main()
