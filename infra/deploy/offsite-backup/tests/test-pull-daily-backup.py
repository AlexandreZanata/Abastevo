#!/usr/bin/env python3
"""Run pull-daily-backup.sh against a fake ssh that executes on a temp tree."""
import datetime
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "pull-daily-backup.sh"
FAKE_SSH = """#!/bin/sh
# Drop options and the host, run the remote command locally.
[ -n "$FAKE_SSH_FAIL" ] && exit 255
while [ $# -gt 1 ]; do
  case "$1" in -o) shift 2 ;; *) shift ;; esac
done
exec sh -c "$1"
"""


def day_name(age_days, clock="063700"):
    day = datetime.datetime.now(datetime.timezone.utc).date() - datetime.timedelta(days=age_days)
    return f"daily-{day.strftime('%Y%m%d')}T{clock}Z"


class PullDailyBackup(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.remote = self.tmp / "remote"
        self.local = self.tmp / "local"
        self.bin = self.tmp / "bin"
        for path in (self.remote, self.bin):
            path.mkdir()
        (self.bin / "ssh").write_text(FAKE_SSH)
        (self.bin / "ssh").chmod(0o755)
        self.env = {**os.environ, "PATH": f"{self.bin}:{os.environ['PATH']}",
                    "ABASTEVO_BACKUP_REMOTE": str(self.remote), "ABASTEVO_BACKUP_LOCAL": str(self.local)}

    def remote_copy(self, name, verified=True, files=("db.dump.gpg", "media.tar.gpg")):
        directory = self.remote / name
        directory.mkdir()
        for file in files:
            (directory / file).write_bytes(f"{file} of {name}".encode())
        if verified:
            sums = "".join(f"{hashlib.sha256((directory / f).read_bytes()).hexdigest()}  {f}\n" for f in files)
            (directory / "SHA256SUMS").write_text(sums)
        return directory

    def run_pull(self, **extra):
        return subprocess.run(["bash", str(SCRIPT)], env={**self.env, **extra}, text=True, capture_output=True)

    def local_copies(self):
        return sorted(p.name for p in self.local.iterdir() if p.name.startswith("daily-"))

    def test_pulls_the_newest_verified_copy_and_marks_the_vps(self):
        self.remote_copy(day_name(2))
        newest = day_name(1)
        self.remote_copy(newest)
        self.remote_copy(day_name(0), verified=False)  # still being written
        result = self.run_pull()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.local_copies(), [newest])
        check = subprocess.run(["sha256sum", "--check", "--quiet", "SHA256SUMS"], cwd=self.local / newest)
        self.assertEqual(check.returncode, 0)
        self.assertTrue((self.remote / ".offsite-pulled").is_file())
        self.assertEqual(oct(self.local.stat().st_mode & 0o777), "0o700")

    def test_corrupted_copy_is_never_published_and_the_vps_is_not_marked(self):
        directory = self.remote_copy(day_name(1))
        (directory / "db.dump.gpg").write_bytes(b"altered after hashing")
        result = self.run_pull()
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(self.local_copies(), [])
        self.assertFalse((self.remote / ".offsite-pulled").exists())

    def test_a_copy_of_before_the_encryption_stays_valid_beside_a_new_one(self):
        clear, encrypted = day_name(2), day_name(1)
        self.remote_copy(clear, files=("db.dump", "media.tar"))
        self.assertEqual(self.run_pull().returncode, 0)
        self.remote_copy(encrypted)
        self.assertEqual(self.run_pull().returncode, 0)
        self.assertEqual(self.local_copies(), [clear, encrypted])
        for name in (clear, encrypted):
            check = subprocess.run(["sha256sum", "--check", "--quiet", "SHA256SUMS"], cwd=self.local / name)
            self.assertEqual(check.returncode, 0)

    def test_existing_copy_is_kept_and_the_marker_refreshed(self):
        newest = day_name(1)
        self.remote_copy(newest)
        self.assertEqual(self.run_pull().returncode, 0)
        marker = self.remote / ".offsite-pulled"
        os.utime(marker, (0, 0))
        result = self.run_pull()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("already here", result.stdout)
        self.assertGreater(marker.stat().st_mtime, 0)

    def test_retention_keeps_7_daily_4_sundays_and_35_days(self):
        self.local.mkdir()
        seeded = {}
        for age in list(range(1, 41)) + [50]:
            name = day_name(age, "010000")
            (self.local / name).mkdir()
            seeded[age] = name
        (self.local / "notes").mkdir()
        newest = day_name(0)
        self.remote_copy(newest)
        result = self.run_pull()
        self.assertEqual(result.returncode, 0, result.stderr)
        expected, daily, weekly = {newest}, 1, 0
        for age in sorted(seeded):
            name = seeded[age]
            if age > 35:
                continue
            if daily < 7:
                daily += 1
                expected.add(name)
            elif datetime.datetime.strptime(name[6:14], "%Y%m%d").isoweekday() == 7 and weekly < 4:
                weekly += 1
                expected.add(name)
        self.assertEqual((daily, weekly), (7, 4))
        self.assertEqual(set(self.local_copies()), expected)
        self.assertTrue((self.local / "notes").is_dir())

    def test_copies_past_35_days_go_even_when_the_daily_count_is_short(self):
        self.local.mkdir()
        names = {age: day_name(age, "010000") for age in (1, 2, 35, 40, 50)}
        for name in names.values():
            (self.local / name).mkdir()
        newest = day_name(0)
        self.remote_copy(newest)
        self.assertEqual(self.run_pull().returncode, 0)
        self.assertEqual(set(self.local_copies()), {newest, names[1], names[2], names[35]})

    def test_no_verified_copy_or_unreachable_vps_fails_without_changes(self):
        self.remote_copy(day_name(0), verified=False)
        self.assertEqual(self.run_pull().returncode, 1)
        self.remote_copy(day_name(1))
        self.assertNotEqual(self.run_pull(FAKE_SSH_FAIL="1").returncode, 0)
        self.assertFalse(self.local.exists() and self.local_copies())
        self.assertFalse((self.remote / ".offsite-pulled").exists())

    def test_unsafe_remote_path_is_refused(self):
        result = self.run_pull(ABASTEVO_BACKUP_REMOTE="/opt/x;echo injected")
        self.assertEqual(result.returncode, 2)
        self.assertIn("unsafe remote path", result.stderr)
        self.assertNotIn("injected", result.stdout)


if __name__ == "__main__":
    unittest.main()
