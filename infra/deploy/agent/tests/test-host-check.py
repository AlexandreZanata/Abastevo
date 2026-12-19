#!/usr/bin/env python3
"""Host check rules and notification ledger, against fixture host files."""
from datetime import datetime, timedelta, timezone
from fnmatch import fnmatch
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock


SCRIPT = Path(__file__).resolve().parents[1] / "host-check.py"
SPEC = importlib.util.spec_from_file_location("host_check", SCRIPT)
host_check = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(host_check)

NOW = datetime(2026, 12, 19, 18, 0, 0, tzinfo=timezone.utc)
HEALTHY_TIMER = "ActiveState=active\nSubState=waiting\n"


def stamp(delta):
    return (NOW - delta).strftime("%Y-%m-%dT%H:%M:%SZ")


def cronjob(name, last=None, created=timedelta(days=30), suspend=False):
    item = {"metadata": {"name": name, "creationTimestamp": stamp(created)},
            "spec": {"suspend": suspend}, "status": {}}
    if last is not None:
        item["status"]["lastSuccessfulTime"] = stamp(last)
    return item


class FakeHost:
    """Answers the commands the checker runs, with a healthy host by default."""

    def __init__(self):
        self.timer_files = {"abastevo-deploy-agent.timer": "enabled", "abastevo-rfb-refresh.timer": "disabled"}
        self.timer_props = {"abastevo-deploy-agent.timer": HEALTHY_TIMER}
        self.services = {"abastevo-rfb-refresh.service": "disabled"}
        self.failed = ""
        self.fstrim = "UnitFileState=enabled\nActiveState=active\n"
        self.getent = 0
        self.cronjobs = [cronjob("abastevo-registry-sync", timedelta(hours=3)),
                         cronjob("abastevo-monitoring"),  # exits 1 while an alert fires: never "successful"
                         cronjob("abastevo-daily-backup", timedelta(hours=10))]
        self.kubectl_code = 0
        self.calls = []

    def __call__(self, argv):
        self.calls.append(argv)
        if argv[:2] == ["systemctl", "show"]:
            unit = argv[2]
            if unit == "fstrim.timer":
                return 0, self.fstrim
            return 0, self.timer_props.get(unit, "ActiveState=inactive\n")
        if argv[:2] == ["systemctl", "list-unit-files"]:
            pattern = argv[-1]
            files = self.timer_files if pattern.endswith(".timer") else self.services
            rows = [f"{name} {state} enabled" for name, state in files.items() if fnmatch(name, pattern)]
            return (0 if rows else 1), "\n".join(rows) + "\n"
        if argv[:2] == ["systemctl", "list-units"]:
            return 0, self.failed
        if argv[0] == "getent":
            return self.getent, "abastevo-sync:x:1000:1000::/nonexistent:/usr/sbin/nologin\n" if self.getent == 0 else ""
        if argv[:2] == ["k3s", "kubectl"]:
            return self.kubectl_code, json.dumps({"items": self.cronjobs})
        raise AssertionError(f"unexpected command {argv}")


class Base(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        (self.tmp / "proc" / "pressure").mkdir(parents=True)
        self.write("proc/mounts", "/dev/sda1 / ext4 rw,relatime,errors=remount-ro 0 0\nproc /proc proc rw 0 0\n")
        self.write("proc/meminfo", "MemTotal:       16381000 kB\nMemFree: 1 kB\nMemAvailable:   14000000 kB\n")
        self.write("proc/pressure/io", "some avg10=0.00 avg60=0.00 avg300=0.10 total=1\n"
                                       "full avg10=0.00 avg60=0.00 avg300=0.05 total=1\n")
        self.write("fstab", "# / was on /dev/sda1 with discard once\nPARTUUID=x / ext4 rw,errors=remount-ro 0 1\n")
        self.backups = self.tmp / "backups"
        self.backups.mkdir()
        self.add_backup(timedelta(hours=10))
        self.topic = self.write("topic", "abastevo-fixture-topic\n")
        self.ledger = self.write("alerts-ledger.json", "{}\n")
        self.touch_ledger(timedelta(minutes=4))
        self.env = mock.patch.dict(os.environ, {
            "HOST_CHECK_PROC": str(self.tmp / "proc"), "HOST_CHECK_FSTAB": str(self.tmp / "fstab"),
            "HOST_CHECK_ROOT": str(self.tmp), "HOST_CHECK_STATE": str(self.tmp / "state" / "ledger.json"),
            "HOST_CHECK_TOPIC_FILE": str(self.topic), "HOST_CHECK_BACKUP_DIR": str(self.backups),
            "HOST_CHECK_MONITORING_LEDGER": str(self.ledger), "HOST_CHECK_MIN_FREE_GIB": "0"})
        self.env.start()
        self.addCleanup(self.env.stop)
        self.host = FakeHost()

    def write(self, relative, text):
        path = self.tmp / relative
        path.write_text(text)
        return path

    def touch_ledger(self, age):
        moment = (NOW - age).timestamp()
        os.utime(self.ledger, (moment, moment))

    def add_backup(self, age, verified=True):
        directory = self.backups / ("daily-" + (NOW - age).strftime("%Y%m%dT%H%M%SZ"))
        directory.mkdir()
        if verified:
            (directory / "SHA256SUMS").write_text("x  db.dump\n")

    def rules(self):
        findings = host_check.Checker(host_check.Settings(), run=self.host, now=NOW).evaluate()
        return {f["rule"]: f for f in findings}


class Rules(Base):
    def test_healthy_host_has_no_findings(self):
        self.assertEqual(self.rules(), {})

    def test_online_discard_in_mount_or_fstab_is_critical(self):
        self.write("proc/mounts", "/dev/sda1 / ext4 rw,relatime,discard 0 0\n")
        self.write("fstab", "PARTUUID=x / ext4 rw,discard,errors=remount-ro 0 1\n")
        finding = self.rules()["root_discard"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", "mounted,fstab"))

    def test_nodiscard_and_other_mounts_are_not_discard(self):
        self.write("proc/mounts", "/dev/sda1 / ext4 rw,nodiscard 0 0\n/dev/sdb /data ext4 rw,discard 0 0\n")
        self.write("fstab", "#PARTUUID=x / ext4 rw,discard 0 1\n/dev/sdb /data ext4 discard 0 2\n")
        self.assertNotIn("root_discard", self.rules())

    def test_fstrim_timer_must_stay_on(self):
        self.host.fstrim = "UnitFileState=disabled\nActiveState=inactive\n"
        self.assertEqual(self.rules()["fstrim_off"]["severity"], "warning")

    def test_elapsed_timer_is_stalled(self):
        # "active (elapsed)": the state left by a drop-in that reset
        # OnUnitActiveSec= (and with it OnBootSec=) after a reboot.
        self.host.timer_props["abastevo-deploy-agent.timer"] = (
            "ActiveState=active\nSubState=elapsed\nNextElapseUSecMonotonic=infinity\n")
        finding = self.rules()["timer_stalled"]
        self.assertEqual(finding["key"], "abastevo-deploy-agent.timer")

    def test_timer_whose_unit_is_running_is_not_stalled(self):
        # While its service runs (the host check under its own timer, a long
        # deploy) a timer has no next elapse yet; that is not a stall.
        self.host.timer_files["abastevo-host-check.timer"] = "enabled"
        self.host.timer_props["abastevo-host-check.timer"] = (
            "ActiveState=active\nSubState=running\nNextElapseUSecRealtime=\nNextElapseUSecMonotonic=infinity\n")
        self.assertNotIn("timer_stalled", self.rules())

    def test_calendar_timer_and_disabled_timer_are_not_stalled(self):
        self.host.timer_files["abastevo-indexnow.timer"] = "enabled"
        self.host.timer_props["abastevo-indexnow.timer"] = "ActiveState=active\nSubState=waiting\n"
        self.assertNotIn("timer_stalled", self.rules())

    def test_inactive_enabled_timer_is_stalled(self):
        self.host.timer_props["abastevo-deploy-agent.timer"] = "ActiveState=inactive\n"
        self.assertIn("timer_stalled", self.rules())

    def test_failed_units_watch_only_abastevo_and_k3s(self):
        self.host.failed = ("abastevo-rfb-refresh.service loaded failed failed Refresh\n"
                            "tbg-origins-a.service loaded failed failed Other project\n"
                            "k3s.service loaded failed failed Lightweight Kubernetes\n")
        finding = self.rules()["units_failed"]
        self.assertEqual(finding["key"], "abastevo-rfb-refresh.service,k3s.service")

    def test_sync_user_is_required_only_with_the_updater_installed(self):
        self.host.getent = 2
        self.assertEqual(self.rules()["sync_user_missing"]["severity"], "critical")
        self.host.services = {}
        self.assertNotIn("sync_user_missing", self.rules())

    def test_low_memory_and_io_pressure_warn(self):
        self.write("proc/meminfo", "MemTotal: 16000000 kB\nMemAvailable: 2000000 kB\n")
        self.write("proc/pressure/io", "some avg10=60 avg60=60 avg300=60 total=9\nfull avg10=50 avg60=50 avg300=53.2 total=9\n")
        rules = self.rules()
        self.assertEqual(rules["memory_low"]["severity"], "warning")
        self.assertIn("53.2", rules["io_pressure"]["detail"])

    def test_disk_below_floor_warns(self):
        with mock.patch.dict(os.environ, {"HOST_CHECK_MIN_FREE_GIB": "1000000000"}):
            self.assertEqual(self.rules()["disk_low"]["severity"], "warning")

    def test_stale_missing_and_suspended_cronjobs(self):
        self.host.cronjobs = [cronjob("abastevo-registry-sync", timedelta(hours=31)),
                              cronjob("abastevo-daily-backup", suspend=True)]
        rules = self.rules()
        self.assertEqual(rules["registry_sync_stale"]["key"], "stale")
        self.assertEqual(rules["monitoring_stale"]["key"], "missing")
        self.assertEqual(rules["monitoring_stale"]["severity"], "critical")
        self.assertEqual(rules["backup_job_stale"]["key"], "suspended")

    def test_monitoring_freshness_is_its_ledger_not_job_success(self):
        # The evaluator exits 1 whenever an alert fires, so its CronJob has no
        # lastSuccessfulTime; every completed run rewrites the ledger.
        self.assertNotIn("monitoring_stale", self.rules())
        self.touch_ledger(timedelta(minutes=30))
        finding = self.rules()["monitoring_stale"]
        self.assertEqual(finding["key"], "stale")
        self.assertIn("last completed evaluation 30 min ago", finding["detail"])

    def test_new_cronjob_gets_a_grace_period_then_fires(self):
        self.ledger.unlink()
        self.host.cronjobs[1] = cronjob("abastevo-monitoring", created=timedelta(minutes=5))
        self.assertNotIn("monitoring_stale", self.rules())
        self.host.cronjobs[1] = cronjob("abastevo-monitoring", created=timedelta(minutes=30))
        self.assertIn("never completed", self.rules()["monitoring_stale"]["detail"])
        self.host.cronjobs[0] = cronjob("abastevo-registry-sync", created=timedelta(hours=40))
        self.assertIn("never succeeded", self.rules()["registry_sync_stale"]["detail"])

    def test_backup_freshness_counts_only_verified_copies(self):
        for entry in self.backups.iterdir():
            (entry / "SHA256SUMS").unlink()
        self.add_backup(timedelta(hours=1), verified=False)
        self.assertEqual(self.rules()["backup_stale"]["key"], "none")
        self.add_backup(timedelta(hours=30))
        self.assertEqual(self.rules()["backup_stale"]["key"], "stale")
        self.add_backup(timedelta(hours=2))
        self.assertNotIn("backup_stale", self.rules())

    def test_missing_backup_directory_is_a_stale_backup_not_an_unknown(self):
        for entry in self.backups.iterdir():
            (entry / "SHA256SUMS").unlink()
            entry.rmdir()
        self.backups.rmdir()
        rules = self.rules()
        self.assertEqual(rules["backup_stale"]["key"], "missing")
        self.assertNotIn("check_failed", rules)

    def test_off_host_pull_age_pages_only_once_set_up(self):
        self.assertNotIn("offsite_stale", self.rules())  # no marker: not set up
        marker = self.backups / ".offsite-pulled"
        marker.write_text("")
        moment = (NOW - timedelta(hours=20)).timestamp()
        os.utime(marker, (moment, moment))
        self.assertNotIn("offsite_stale", self.rules())
        moment = (NOW - timedelta(hours=80)).timestamp()
        os.utime(marker, (moment, moment))
        finding = self.rules()["offsite_stale"]
        self.assertEqual((finding["severity"], finding["key"]), ("warning", "stale"))
        self.assertIn("80.0 h", finding["detail"])

    def test_a_check_that_cannot_run_is_reported_and_others_still_run(self):
        self.host.kubectl_code = 1
        self.write("proc/mounts", "/dev/sda1 / ext4 rw,discard 0 0\n")
        rules = self.rules()
        self.assertEqual(rules["check_failed"]["key"], "cronjobs")
        self.assertIn("root_discard", rules)


class Notifications(Base):
    def setUp(self):
        super().setUp()
        self.sent = []
        self.fail = False

    def send(self, title, body, priority, tags):
        if self.fail:
            raise OSError("ntfy down")
        self.sent.append((title, priority))

    def finding(self, rule="timer_stalled", key="a.timer", severity="critical"):
        return {"rule": rule, "severity": severity, "key": key, "detail": f"{rule} {key}"}

    def test_new_change_repeat_and_resolved(self):
        ledger, failures = host_check.notify({}, [self.finding()], self.send, NOW, 4)
        self.assertEqual((failures, self.sent), (0, [("abastevo host: timer_stalled (critical)", "high")]))
        ledger, _ = host_check.notify(ledger, [self.finding()], self.send, NOW + timedelta(hours=1), 4)
        self.assertEqual(len(self.sent), 1)
        ledger, _ = host_check.notify(ledger, [self.finding(key="a.timer,b.timer")], self.send, NOW + timedelta(hours=2), 4)
        self.assertEqual(len(self.sent), 2)
        ledger, _ = host_check.notify(ledger, [self.finding(key="a.timer,b.timer")], self.send, NOW + timedelta(hours=6), 4)
        self.assertEqual(len(self.sent), 3)
        ledger, _ = host_check.notify(ledger, [], self.send, NOW + timedelta(hours=7), 4)
        self.assertEqual(self.sent[-1], ("abastevo host: timer_stalled resolved", "low"))
        self.assertEqual(ledger, {})

    def test_warning_uses_default_priority(self):
        host_check.notify({}, [self.finding("disk_low", "", "warning")], self.send, NOW, 4)
        self.assertEqual(self.sent, [("abastevo host: disk_low (warning)", "default")])

    def test_failed_sends_are_retried(self):
        self.fail = True
        ledger, failures = host_check.notify({}, [self.finding()], self.send, NOW, 4)
        self.assertEqual((ledger, failures), ({}, 1))
        self.fail = False
        ledger, _ = host_check.notify({}, [self.finding()], self.send, NOW, 4)
        self.fail = True
        kept, failures = host_check.notify(ledger, [], self.send, NOW + timedelta(hours=1), 4)
        self.assertEqual((kept, failures), (ledger, 1))

    def test_main_persists_ledger_and_fails_only_on_lost_notices(self):
        self.write("proc/mounts", "/dev/sda1 / ext4 rw,discard 0 0\n")
        self.assertEqual(host_check.main(run=self.host, send=self.send, now=NOW), 0)
        state = json.loads((self.tmp / "state" / "ledger.json").read_text())
        self.assertEqual(list(state["rules"]), ["root_discard"])
        self.assertEqual(host_check.main(run=self.host, send=self.send, now=NOW + timedelta(minutes=10)), 0)
        self.assertEqual(len(self.sent), 1)
        self.fail = True
        self.write("proc/mounts", "/dev/sda1 / ext4 rw 0 0\n")
        self.assertEqual(host_check.main(run=self.host, send=self.send, now=NOW + timedelta(minutes=15)), 1)
        state = json.loads((self.tmp / "state" / "ledger.json").read_text())
        self.assertEqual(list(state["rules"]), ["root_discard"])

    def test_malformed_topic_or_ledger_fails_closed(self):
        self.topic.write_text("https://example.invalid/steal\n")
        with self.assertRaises(ValueError):
            host_check.ntfy_sender(host_check.Settings())
        (self.tmp / "state").mkdir()
        (self.tmp / "state" / "ledger.json").write_text('{"rules": []}')
        with self.assertRaises(ValueError):
            host_check.main(run=self.host, send=self.send, now=NOW)

    def test_ntfy_request_names_its_client_and_topic(self):
        captured = {}

        class Response:
            status = 200

            def __enter__(self):
                return self

            def __exit__(self, *args):
                return False

        def fake_urlopen(request, timeout):
            captured.update(url=request.full_url, agent=request.get_header("User-agent"),
                            title=request.get_header("Title"), body=request.data)
            return Response()

        with mock.patch.object(host_check, "urlopen", fake_urlopen):
            host_check.ntfy_sender(host_check.Settings())("t", "body", "high", "warning")
        self.assertEqual(captured["url"], "https://ntfy.sh/abastevo-fixture-topic")
        self.assertTrue(captured["agent"].startswith("abastevo-host-check/1"))
        self.assertEqual((captured["title"], captured["body"]), ("t", b"body"))


if __name__ == "__main__":
    unittest.main()
