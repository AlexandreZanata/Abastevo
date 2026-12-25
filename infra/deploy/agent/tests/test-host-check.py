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


def pod(name="abastevo-temp-api-7d9f-x2x", app="abastevo-temp-api", owner="ReplicaSet", ready=True,
        ready_since=timedelta(hours=5), container="worker", waiting=None, finished=None, reason="Error", code=1):
    state = {"waiting": {"reason": waiting}} if waiting else {"running": {}}
    last = {"terminated": {"reason": reason, "exitCode": code, "finishedAt": stamp(finished)}} if finished else {}
    return {"metadata": {"name": name, "labels": {"app": app}, "ownerReferences": [{"kind": owner}]},
            "status": {"phase": "Running",
                       "conditions": [{"type": "Ready", "status": str(ready), "lastTransitionTime": stamp(ready_since)}],
                       "containerStatuses": [{"name": container, "state": state, "lastState": last}]}}


def exposition(served=0, failed=0, probes=0, dealer=0, refused=None):
    """refused: {(cause, kind): total}; a series appears with its first refusal."""
    return "\n".join((
        *(f'http_refused_total{{cause="{cause}",kind="{kind}"}} {count}'
          for (cause, kind), count in (refused or {}).items()),
        "# TYPE http_requests_total counter",
        f'http_requests_total{{class="2xx",method="GET",route="/v1/stations"}} {served}',
        f'http_requests_total{{class="5xx",method="GET",route="/v1/stations/{{id}}"}} {failed}',
        f'http_requests_total{{class="5xx",method="POST",route="/v1/dealer"}} {dealer}',
        f'http_requests_total{{class="5xx",method="GET",route="/health/ready"}} {probes}',
        'http_request_seconds_total{class="5xx",method="GET",route="/v1/stations"} 9e9', ""))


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
        self.pods = [pod()]
        self.caddy = "ActiveState=active\n"
        self.calls = []
        self.exposition = exposition(served=1000)
        self.sites = {}
        self.asked = []
        self.database = ""  # what psql prints in the database pod
        self.cdn = ["198.51.100.0/24", "2001:db8::/32"]  # None: the CDN's site does not answer
        self.cdn_asked = 0

    def __call__(self, argv):
        self.calls.append(argv)
        if argv[:2] == ["systemctl", "show"]:
            unit = argv[2]
            if unit == "fstrim.timer":
                return 0, self.fstrim
            if unit == "caddy.service":
                return 0, self.caddy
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
        if argv[:2] == ["k3s", "kubectl"] and "exec" in argv:
            return (1, "") if self.database is None else (0, self.database + "\n")
        if argv[:2] == ["k3s", "kubectl"]:
            return self.kubectl_code, json.dumps({"items": self.pods if "pods" in argv else self.cronjobs})
        raise AssertionError(f"unexpected command {argv}")

    def metrics(self, pod_name):
        self.scraped = pod_name
        if self.exposition is None:
            raise RuntimeError("no answer")
        return self.exposition

    def http(self, url):
        """One attempt: the next queued answer of the address, else healthy."""
        path = url.partition("?")[0]
        self.asked.append(path)
        queue = self.sites.get(path, [])
        return queue.pop(0) if queue else 200

    def published(self):
        self.cdn_asked += 1
        if self.cdn is None:
            raise OSError("no answer")
        return self.cdn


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
            "HOST_CHECK_MONITORING_LEDGER": str(self.ledger), "HOST_CHECK_MIN_FREE_GIB": "0",
            "HOST_CHECK_DEPLOY_STATE": str(self.tmp), "HOST_CHECK_PUBLIC_RETRY_SECONDS": "0",
            "HOST_CHECK_ROLE_FILE": str(self.tmp / "agent.env"), "HOST_CHECK_SYNC_DIR": str(self.tmp / "sync"),
            "HOST_CHECK_CDN_RANGES_FILE": str(self.tmp / "ranges.caddy")})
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

    def rules(self, counters=None, now=NOW):
        checker = host_check.Checker(host_check.Settings(), run=self.host, now=now, counters=counters,
                                     metrics=self.host.metrics, http=self.host.http, published=self.host.published)
        findings = checker.evaluate()
        self.counters = checker.counters
        return {f["rule"]: f for f in findings}

    def run_main(self, minutes=0):
        return host_check.main(run=self.host, send=self.send, now=NOW + timedelta(minutes=minutes),
                               metrics=self.host.metrics, http=self.host.http, published=self.host.published)

    def release_state(self, rejected, rejected_age, current, applied_age):
        checked = self.write("checked.json", json.dumps(
            {"schema": "abastevo-deploy-checked-v1", "status": "rejected", "sha": rejected * 40, "stage": "migrate"}))
        moment = (NOW - rejected_age).timestamp()
        os.utime(checked, (moment, moment))
        self.write("current.json", json.dumps({"sha": current * 40, "applied_at": stamp(applied_age)}))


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
        self.assertEqual(rules["check_failed"]["key"], "cronjobs,pods,api_errors,readers_refused")
        self.assertIn("root_discard", rules)


class Releases(Base):
    def test_a_rejected_release_pages_with_its_stage(self):
        self.release_state("b", timedelta(minutes=5), "a", timedelta(days=1))
        finding = self.rules()["release_rejected"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", "b" * 40 + " migrate"))
        self.assertIn("aaaaaaaa", finding["detail"])

    def test_a_newer_release_or_a_successful_recheck_ends_it(self):
        # The agent never deletes checked.json, so its age decides.
        self.release_state("b", timedelta(hours=2), "c", timedelta(hours=1))
        self.assertNotIn("release_rejected", self.rules())
        self.release_state("b", timedelta(minutes=5), "b", timedelta(minutes=1))
        self.assertNotIn("release_rejected", self.rules())

    def test_no_rejection_and_an_operator_hold(self):
        self.assertNotIn("deploy_hold", self.rules())
        self.write("operator-hold.json", "{}")
        self.assertEqual(self.rules()["deploy_hold"]["severity"], "critical")


class Pods(Base):
    def test_a_container_that_died_in_the_last_window_pages(self):
        self.host.pods = [pod(finished=timedelta(minutes=9), reason="OOMKilled", code=137)]
        finding = self.rules()["pod_unhealthy"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", "abastevo-temp-api/worker OOMKilled"))

    def test_an_older_restart_is_quiet(self):
        self.host.pods = [pod(finished=timedelta(hours=3), reason="OOMKilled", code=137)]
        self.assertNotIn("pod_unhealthy", self.rules())

    def test_a_container_that_the_liveness_probe_ended_pages(self):
        # The API and the web server drain on SIGTERM and exit with 0, so a
        # process that stopped answering looks like a clean end.
        self.host.pods = [pod(container="api", finished=timedelta(minutes=2), reason="Completed", code=0)]
        self.assertEqual(self.rules()["pod_unhealthy"]["key"], "abastevo-temp-api/api restarted")

    def test_job_pods_are_not_services(self):
        # The evaluator ends in Error by design while an alert fires.
        self.host.pods = [pod(), pod(owner="Job", ready=False, waiting="CrashLoopBackOff", finished=timedelta(minutes=1))]
        self.assertNotIn("pod_unhealthy", self.rules())

    def test_a_pod_that_an_eviction_or_a_reboot_left_behind_is_quiet(self):
        # It stays in the list as Failed after its replacement serves; an alarm
        # that never ends would teach the owner to ignore the channel.
        left = pod(name="abastevo-temp-web-old", app="abastevo-temp-web", ready=False, ready_since=timedelta(days=2))
        left["status"]["phase"] = "Failed"
        self.host.pods = [pod(), left]
        self.assertNotIn("pod_unhealthy", self.rules())

    def test_a_pod_that_cannot_start_or_stays_unready_pages(self):
        for name in ("CrashLoopBackOff", "ImagePullBackOff", "ErrImageNeverPull", "CreateContainerConfigError"):
            self.host.pods = [pod(waiting=name)]
            self.assertIn(name, self.rules()["pod_unhealthy"]["key"])
        self.host.pods = [pod(ready=False, ready_since=timedelta(minutes=2))]
        self.assertNotIn("pod_unhealthy", self.rules(), "a rollout in progress is normal")
        self.host.pods = [pod(ready=False, ready_since=timedelta(minutes=6))]
        self.assertIn("not ready", self.rules()["pod_unhealthy"]["key"])


class ApiErrors(Base):
    def before(self, minutes=10, **counts):
        self.host.exposition = exposition(**counts)
        self.rules()
        self.counters["api"]["at"] = (NOW - timedelta(minutes=minutes)).timestamp()
        return self.counters

    def test_first_reading_only_remembers(self):
        self.host.exposition = exposition(served=10, failed=500)
        self.assertNotIn("api_errors", self.rules())

    def test_a_share_of_failures_since_the_last_run_pages(self):
        before = self.before(served=1000, failed=30)
        self.host.exposition = exposition(served=1300, failed=60)
        finding = self.rules(before)["api_errors"]
        self.assertEqual((finding["severity"], finding["key"]), ("warning", "warning"))
        self.assertIn("30 of 330", finding["detail"])
        self.host.exposition = exposition(served=1010, failed=60)
        self.assertEqual(self.rules(before)["api_errors"]["severity"], "critical")

    def test_a_handful_a_small_share_and_health_probes_are_quiet(self):
        before = self.before(served=1000)
        for counts in ({"served": 1010, "failed": 19}, {"served": 9000, "failed": 100}, {"served": 1100, "probes": 400}):
            self.host.exposition = exposition(**counts)
            self.assertNotIn("api_errors", self.rules(before), counts)

    def test_the_notice_names_the_route_that_fails_most(self):
        before = self.before(served=1000)
        self.host.exposition = exposition(served=1010, dealer=80)
        self.assertIn("/v1/dealer", self.rules(before)["api_errors"]["detail"])

    def test_a_new_pod_starts_from_zero(self):
        before = self.before(served=9000, failed=9000)
        self.host.pods = [pod(name="abastevo-temp-api-new")]
        self.host.exposition = exposition(served=10, failed=40)
        self.assertIn("40 of 50", self.rules(before)["api_errors"]["detail"])

    def test_only_a_ready_api_pod_is_read(self):
        self.host.pods = [pod(name="draining", ready=False, ready_since=timedelta(minutes=1)),
                          pod(name="abastevo-temp-db-0", app="abastevo-temp-db")]
        self.host.exposition = None
        self.assertNotIn("check_failed", self.rules())
        self.host.pods.append(pod(name="serving"))
        self.assertIn("api_errors", self.rules()["check_failed"]["key"])
        self.assertEqual(self.host.scraped, "serving")

    def test_the_metrics_come_through_a_port_forward(self):
        # The listener is on the pod's loopback; this stands in for kubectl.
        fake = self.write("kubectl", """#!/usr/bin/env python3
import http.server, sys
assert sys.argv[1:] == ["-n", "abastevo-temp", "port-forward", "--address", "127.0.0.1", "pod/serving", ":9090"], sys.argv
class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200); self.end_headers(); self.wfile.write(b"db_up 1\\n")
    def log_message(self, *args): pass
server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
print(f"Forwarding from 127.0.0.1:{server.server_port} -> 9090", flush=True)
server.serve_forever()
""")
        fake.chmod(0o755)
        self.assertEqual(host_check.pod_metrics([str(fake)], "abastevo-temp", "serving"), "db_up 1\n")
        silent = self.write("silent", "#!/bin/sh\nexit 1\n")
        silent.chmod(0o755)
        with self.assertRaises(RuntimeError):
            host_check.pod_metrics([str(silent)], "abastevo-temp", "serving")


BUSY = ("busy", "community")
CLIENT = ("client", "screens")


class ReadersRefused(Base):
    def before(self, refused=None):
        self.host.exposition = exposition(served=1000, refused=refused)
        self.rules()
        self.counters["refused"]["at"] = (NOW - timedelta(minutes=10)).timestamp()
        return self.counters

    def after(self, before, refused, served=2000):
        self.host.exposition = exposition(served=served, refused=refused)
        return self.rules(before).get("readers_refused")

    def test_first_reading_only_remembers(self):
        self.host.exposition = exposition(served=10, refused={BUSY: 5000, CLIENT: 50000})
        self.assertNotIn("readers_refused", self.rules())

    def test_only_the_refusals_since_the_last_run_count(self):
        before = self.before({BUSY: 9000})
        self.assertIsNone(self.after(before, {BUSY: 9019}))
        finding = self.after(before, {BUSY: 9020})
        self.assertEqual((finding["severity"], finding["key"]), ("warning", "busy"))
        self.assertIn("20 busy/community", finding["detail"])
        self.assertIn("10 min", finding["detail"])

    def test_a_cause_that_refused_for_the_first_time_counts_in_full(self):
        before = self.before()
        self.assertEqual(self.after(before, {BUSY: 25})["key"], "busy")

    def test_one_address_over_its_allowance_needs_far_more(self):
        before = self.before()
        self.assertIsNone(self.after(before, {CLIENT: 499}))
        self.assertEqual(self.after(before, {CLIENT: 500})["key"], "client")

    def test_each_cause_and_kind_is_counted_alone(self):
        before = self.before()
        small = {("busy", kind): 15 for kind in ("community", "stations", "nearby")}
        self.assertIsNone(self.after(before, small))
        finding = self.after(before, {("busy", "stations"): 40, BUSY: 90, CLIENT: 700, ("busy", "nearby"): 3})
        self.assertEqual(finding["key"], "busy,client")
        self.assertLess(finding["detail"].index("90 busy/community"), finding["detail"].index("40 busy/stations"))
        self.assertNotIn("nearby", finding["detail"])

    def test_a_kind_that_comes_and_goes_does_not_repeat_the_notice(self):
        sent = []
        self.send = lambda title, *_: sent.append(title)
        totals = {BUSY: 0, ("busy", "stations"): 0}
        for run in range(7):
            totals[BUSY] += 60
            totals[("busy", "stations")] += 25 if run % 2 else 10
            self.host.exposition = exposition(served=1000 * (run + 1), refused=dict(totals))
            self.assertEqual(self.run_main(minutes=10 * run), 0)
        self.assertEqual([title for title in sent if "readers_refused" in title],
                         ["abastevo host: readers_refused (warning)"])

    def test_a_new_pod_starts_from_zero(self):
        before = self.before({BUSY: 100})
        self.host.pods = [pod(name="abastevo-temp-api-new")]
        self.assertIn("110 busy/community", self.after(before, {BUSY: 110})["detail"])

    def test_a_restarted_container_starts_from_zero(self):
        # Same pod name, but the counters went back.
        before = self.before({BUSY: 100, CLIENT: 100})
        finding = self.after(before, {BUSY: 130, CLIENT: 20})
        self.assertIn("130 busy/community", finding["detail"])
        before = self.before({BUSY: 100})
        self.assertIn("30 busy/community", self.after(before, {BUSY: 30}, served=40)["detail"])
        self.assertIn("120 busy/community", self.after(before, {BUSY: 120}, served=40)["detail"])

    def test_the_minimums_are_settings(self):
        with mock.patch.dict(os.environ, {"HOST_CHECK_MIN_BUSY_REFUSALS": "1", "HOST_CHECK_MIN_CLIENT_REFUSALS": "2"}):
            before = self.before()
            self.assertEqual(self.after(before, {BUSY: 1, CLIENT: 1})["key"], "busy")
            self.assertEqual(self.after(before, {CLIENT: 2})["key"], "client")
            self.assertIsNone(self.after(before, {}))

    def test_one_reading_serves_both_rules(self):
        reads = []
        self.host.metrics = lambda name: reads.append(name) or exposition(served=1)
        self.rules()
        self.assertEqual(len(reads), 1)

    def test_an_unreadable_pod_is_unknown_and_keeps_the_last_reading(self):
        before = self.before({BUSY: 100})
        reads = []
        def broken(name):
            reads.append(name)
            raise RuntimeError("no answer")
        self.host.metrics = broken
        finding = self.rules(before)["check_failed"]
        self.assertEqual(finding["key"], "api_errors,readers_refused")
        self.assertEqual(len(reads), 1)
        self.assertEqual(self.counters["refused"], before["refused"])


class PublicSite(Base):
    def test_three_failures_in_one_run_page(self):
        self.host.sites = {"https://abastevo.com.br/health/ready": [503, 0, 502]}
        finding = self.rules()["public_site_down"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", "https://abastevo.com.br/health/ready"))

    def test_a_blip_does_not(self):
        self.host.sites = {"https://abastevo.com.br/": [0, 502]}
        self.assertNotIn("public_site_down", self.rules())

    def test_the_edge_server_is_watched_by_name(self):
        self.host.caddy = "ActiveState=failed\n"
        self.assertEqual(self.rules()["edge_down"]["severity"], "critical")


    def test_every_address_shares_the_same_waits(self):
        # Three attempts per address in turn would outlast the time limit of
        # the unit when both servers are away, and then nobody is told.
        os.environ["HOST_CHECK_PEER_URL"] = PEER
        self.host.sites = {url: [0, 0, 0] for url in ("https://abastevo.com.br/", "https://abastevo.com.br/health/ready", PEER)}
        with mock.patch.object(host_check.time, "sleep") as sleep:
            rules = self.rules()
        self.assertEqual(sleep.call_count, 2)
        self.assertIn(",", rules["public_site_down"]["key"])
        self.assertIn("peer_down", rules)


class CdnRanges(Base):
    """The edge believes the visitor's address only from the listed ranges."""

    def ranges(self, *listed):
        self.write("ranges.caddy", "# 203.0.113.0/24 left the list\n{args[:]} " + " ".join(listed) + "\n")

    def later(self, **delta):
        return self.rules(self.counters, now=NOW + timedelta(**delta)).get("cdn_ranges")

    def test_the_same_list_is_quiet_and_asked_once_a_day(self):
        self.ranges("2001:db8::/32", "198.51.100.0/24")
        self.assertNotIn("cdn_ranges", self.rules())
        self.assertIsNone(self.later(hours=23))
        self.assertEqual(self.host.cdn_asked, 1)
        self.assertIsNone(self.later(hours=25))
        self.assertEqual(self.host.cdn_asked, 2)

    def test_a_new_range_pages_until_the_file_has_it(self):
        self.ranges("198.51.100.0/24", "2001:db8::/32")
        self.host.cdn = [*self.host.cdn, "192.0.2.0/25"]
        finding = self.rules()["cdn_ranges"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", "192.0.2.0/25"))
        self.assertEqual(self.later(minutes=10)["key"], "192.0.2.0/25")
        self.ranges("198.51.100.0/24", "2001:db8::/32", "192.0.2.0/24")  # a wider one covers it
        self.assertEqual(self.later(minutes=20)["severity"], "warning")  # and trusts strangers
        self.ranges("198.51.100.0/24", "2001:db8::/32", "192.0.2.0/25")
        self.assertIsNone(self.later(minutes=30))

    def test_a_range_that_left_the_list_warns(self):
        self.ranges("198.51.100.0/24", "2001:db8::/32", "203.0.113.0/24")
        finding = self.rules()["cdn_ranges"]
        self.assertEqual((finding["severity"], finding["key"]), ("warning", "203.0.113.0/24"))

    def test_a_silent_cdn_site_warns_only_after_three_days(self):
        self.ranges("198.51.100.0/24", "2001:db8::/32")
        self.host.cdn = None
        self.assertNotIn("cdn_ranges", self.rules())
        self.assertNotIn("check_failed", self.rules(self.counters))
        self.assertIsNone(self.later(hours=71))
        self.assertEqual(self.later(hours=73)["key"], "unknown")
        self.host.cdn = ["198.51.100.0/24", "2001:db8::/32"]
        self.assertIsNone(self.later(hours=74))

    def test_a_host_without_the_file_asks_nobody(self):
        self.assertNotIn("cdn_ranges", self.rules())
        self.assertEqual(self.host.cdn_asked, 0)

    def test_only_a_complete_list_is_believed(self):
        def answers(*bodies):
            pages = [mock.MagicMock(**{"__enter__.return_value.read.return_value": body}) for body in bodies]
            return mock.patch.object(host_check, "urlopen", side_effect=pages)
        with answers(b"198.51.100.0/24\n203.0.113.0/24", b"2001:db8::/32\n"):
            self.assertEqual(host_check.published_ranges(), ["198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32"])
        for broken in (b"", b"<html>try again</html>", b"0.0.0.0/0\n"):
            with self.subTest(broken), answers(b"198.51.100.0/24\n", broken), self.assertRaises(ValueError):
                host_check.published_ranges()


PEER = "http://127.0.0.1:29250/health/ready"


class OneServer(Base):
    def test_a_server_alone_asks_nothing_about_a_second_one(self):
        self.write("agent.env", "ABASTEVO_NAMESPACE=abastevo-temp\n")
        self.assertEqual(self.rules(), {})
        self.assertFalse([call for call in self.host.calls if "exec" in call])
        self.assertEqual(set(self.host.asked), {"https://abastevo.com.br/", "https://abastevo.com.br/health/ready"})

    def test_an_unknown_role_is_told_and_the_other_checks_still_run(self):
        self.write("agent.env", "ABASTEVO_ROLE=standby\n")
        self.host.failed = "k3s.service loaded failed failed Lightweight Kubernetes\n"
        rules = self.rules()
        self.assertEqual(rules["check_failed"]["key"], "role")
        self.assertIn("units_failed", rules)


class Primary(Base):
    """The server whose database the other one copies."""

    def setUp(self):
        super().setUp()
        os.environ.update(HOST_CHECK_REPLICA_SLOT="server_b", HOST_CHECK_PEER_URL=PEER)
        self.host.database = "f|t||0|reserved"

    def test_a_live_copy_is_quiet_and_the_usual_rules_stay(self):
        self.assertEqual(self.rules(), {})
        self.host.cronjobs = []
        self.assertIn("backup_job_stale", self.rules())
        asked = next(call for call in self.host.calls if "exec" in call)
        self.assertEqual(asked[2:6], ["-n", "abastevo-temp", "exec", "statefulset/abastevo-temp-db"])
        self.assertIn("slot_name = 'server_b'", asked[-1])

    def test_a_copy_that_left_pages_after_ten_minutes(self):
        self.host.database = "f|f|599|0|reserved"
        self.assertNotIn("replica_missing", self.rules(), "a restart of the other server is normal")
        self.host.database = "f|f|601|0|reserved"
        finding = self.rules()["replica_missing"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", "away"))
        self.assertIn("10 min", finding["detail"])
        self.host.database = "f|f|90000|0|lost"
        self.assertEqual(self.rules()["replica_missing"]["key"], "lost")

    def test_a_copy_that_is_late_or_was_never_made_pages(self):
        self.host.database = "f|t||600|extended"
        self.assertNotIn("replica_missing", self.rules())
        self.host.database = "f|t||601|extended"
        self.assertEqual(self.rules()["replica_missing"]["key"], "late")
        self.host.database = "f|||0|"
        self.assertEqual(self.rules()["replica_missing"]["key"], "no slot")

    def test_a_primary_whose_database_is_a_standby_pages(self):
        self.host.database = "t|||0|"
        self.assertEqual(self.rules()["replica_missing"]["key"], "role")

    def test_a_database_that_does_not_answer_is_unknown(self):
        self.host.database = None
        self.assertEqual(self.rules()["check_failed"]["key"], "replica")

    def test_the_slot_name_cannot_carry_sql(self):
        os.environ["HOST_CHECK_REPLICA_SLOT"] = "b' OR true --"
        self.assertEqual(self.rules()["check_failed"]["key"], "replica")
        self.assertFalse([call for call in self.host.calls if "exec" in call])

    def test_the_other_server_is_watched(self):
        self.host.sites = {PEER: [0, 503]}
        self.assertNotIn("peer_down", self.rules())
        self.host.sites = {PEER: [503, 0, 503]}
        finding = self.rules()["peer_down"]
        self.assertEqual((finding["severity"], finding["key"]), ("warning", PEER))


class Follower(Base):
    """The server whose database is a standby."""

    def setUp(self):
        super().setUp()
        self.write("agent.env", "# role\nABASTEVO_ROLE=primary\nKUBECONFIG=/etc/x\nABASTEVO_ROLE=\"follower\"\n")
        os.environ.update(HOST_CHECK_REPLICA_SLOT="server_a", HOST_CHECK_PEER_URL=PEER)
        (self.tmp / "sync").mkdir()
        self.sync(timedelta(minutes=2))
        self.releases("a", "a", timedelta(days=1))
        self.host.database = "t|3|t"

    def sync(self, age, ok=True):
        self.write("sync/state.json", json.dumps(
            {"finished_at": stamp(age), "ok": ok, "primary_sha": "a" * 40}))

    def releases(self, primary, own, age):
        self.write("sync/primary-current.json", json.dumps({"sha": primary * 40, "applied_at": stamp(age)}))
        self.write("current.json", json.dumps({"sha": own * 40, "applied_at": stamp(timedelta(days=2))}))

    def test_a_healthy_follower_is_quiet_without_schedules_and_backups(self):
        self.host.cronjobs = [cronjob("abastevo-daily-backup", suspend=True)]
        for entry in self.backups.iterdir():
            (entry / "SHA256SUMS").unlink()
        self.assertEqual(self.rules(), {})
        self.assertFalse([call for call in self.host.calls if "cronjobs" in call])

    def test_the_rules_of_the_host_stay(self):
        self.host.pods = [pod(waiting="CrashLoopBackOff")]
        self.host.caddy = "ActiveState=failed\n"
        self.release_state("b", timedelta(minutes=5), "a", timedelta(days=1))
        self.assertLessEqual({"pod_unhealthy", "edge_down", "release_rejected"}, set(self.rules()))

    def test_the_age_of_the_standby(self):
        for age, severity in (("-2", None), ("60", None), ("61", "warning"), ("600", "warning"), ("601", "critical")):
            self.host.database = f"t|{age}|t"
            finding = self.rules().get("standby_lag")
            self.assertEqual(finding and finding["severity"], severity, age)
        self.assertEqual(finding["key"], "critical")

    def test_a_standby_that_applied_nothing_yet(self):
        self.host.database = "t||t"  # it just started and receives
        self.assertNotIn("standby_lag", self.rules())
        self.host.database = "t||f"
        self.assertEqual(self.rules()["standby_lag"]["severity"], "critical")

    def test_a_follower_whose_database_was_promoted_pages(self):
        self.host.database = "f|9|f"
        finding = self.rules()["standby_lag"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", "role"))

    def test_a_standby_that_does_not_answer_is_unknown(self):
        self.host.database = None
        self.assertEqual(self.rules()["check_failed"]["key"], "standby")

    def test_the_copy_of_the_photos_grows_old(self):
        self.sync(timedelta(minutes=31))
        finding = self.rules()["sync_stale"]
        self.assertEqual((finding["severity"], finding["key"]), ("warning", "stale"))
        (self.tmp / "sync" / "state.json").unlink()
        self.assertEqual(self.rules()["sync_stale"]["key"], "missing")

    def test_one_failed_copy_is_quiet_and_a_series_is_not(self):
        self.rules()
        before = self.counters
        self.sync(timedelta(minutes=1), ok=False)
        self.assertNotIn("sync_stale", self.rules(before))
        before["sync"] = (NOW - timedelta(minutes=31)).timestamp()
        self.assertEqual(self.rules(before)["sync_stale"]["key"], "stale")
        self.assertEqual(self.rules({})["sync_stale"]["key"], "failed")  # none ever succeeded

    def test_a_release_that_did_not_arrive(self):
        self.releases("b", "a", timedelta(minutes=29))
        self.assertNotIn("release_behind", self.rules())
        self.releases("b", "a", timedelta(minutes=31))
        finding = self.rules()["release_behind"]
        self.assertEqual((finding["severity"], finding["key"]), ("warning", "b" * 40))
        self.assertIn("aaaaaaaa", finding["detail"])
        (self.tmp / "current.json").unlink()
        self.assertIn("release_behind", self.rules())

    def test_the_primary_is_watched_through_the_link(self):
        self.host.sites = {PEER: [0, 0, 0]}
        finding = self.rules()["peer_down"]
        self.assertEqual((finding["severity"], finding["key"]), ("critical", PEER))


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

    def test_a_notice_names_its_server(self):
        os.environ["HOST_CHECK_SERVER"] = "B"
        self.write("proc/mounts", "/dev/sda1 / ext4 rw,discard 0 0\n")
        self.run_main()
        self.write("proc/mounts", "/dev/sda1 / ext4 rw 0 0\n")
        self.run_main(10)
        self.assertEqual([title for title, _ in self.sent],
                         ["abastevo host B: root_discard (critical)", "abastevo host B: root_discard resolved"])
        os.environ["HOST_CHECK_SERVER"] = "B\nPriority: max"
        with self.assertRaises(ValueError):
            host_check.Settings()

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
        self.assertEqual(self.run_main(), 0)
        state = json.loads((self.tmp / "state" / "ledger.json").read_text())
        self.assertEqual(list(state["rules"]), ["root_discard"])
        self.assertEqual(self.run_main(10), 0)
        self.assertEqual(len(self.sent), 1)
        self.fail = True
        self.write("proc/mounts", "/dev/sda1 / ext4 rw 0 0\n")
        self.assertEqual(self.run_main(15), 1)
        state = json.loads((self.tmp / "state" / "ledger.json").read_text())
        self.assertEqual(list(state["rules"]), ["root_discard"])
        self.assertEqual(state["counters"]["api"]["total"], 1000)

    def test_malformed_topic_or_ledger_fails_closed(self):
        self.topic.write_text("https://example.invalid/steal\n")
        with self.assertRaises(ValueError):
            host_check.ntfy_sender(host_check.Settings())
        (self.tmp / "state").mkdir()
        (self.tmp / "state" / "ledger.json").write_text('{"rules": []}')
        with self.assertRaises(ValueError):
            self.run_main()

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


class HostUnits(unittest.TestCase):
    def test_the_monthly_batch_dies_before_the_database(self):
        # It may use 7 GB of a shared host. When memory runs out the kernel
        # chooses, and without this line PostgreSQL is a likely choice.
        unit = (SCRIPT.parents[1] / "registry" / "abastevo-rfb-refresh.service").read_text()
        self.assertIn("\nOOMScoreAdjust=1000\n", unit.split("[Service]")[1])


if __name__ == "__main__":
    unittest.main()
