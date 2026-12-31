#!/usr/bin/env python3
"""Check the staging host for the failures that once went unnoticed for days.

Runs as root from abastevo-host-check.timer. Each run evaluates host
invariants and freshness signals, then pushes changes to the operator's ntfy
topic: a rule that starts firing, a firing rule whose subject changes, a
reminder every HOST_CHECK_REPEAT_HOURS, and a resolved notice. Findings never
fail the unit; only a lost notification or an unwritable ledger does.
"""
from datetime import datetime, timezone
from ipaddress import ip_network
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import threading
import time
from urllib.error import HTTPError
from urllib.request import Request, urlopen


USER_AGENT = "abastevo-host-check/1 (+https://abastevo.com.br/)"
CDN_LISTS = ("https://www.cloudflare.com/ips-v4", "https://www.cloudflare.com/ips-v6")
DAILY_BACKUP = re.compile(r"^daily-(\d{8}T\d{6}Z)$")
WATCHED_UNIT_PREFIXES = ("abastevo-", "k3s")
API_APP = "abastevo-temp-api"
DATABASE = "statefulset/abastevo-temp-db"
# One row on every server: the age of the last transaction that a standby
# applied (nothing when it applied none since its start), and if it receives.
STANDBY_STATE = """SELECT pg_is_in_recovery(),
    floor(extract(epoch FROM clock_timestamp() - pg_last_xact_replay_timestamp())),
    EXISTS (SELECT FROM pg_stat_wal_receiver WHERE status = 'streaming')"""
# One row on every server, empty after the first column without the slot.
REPLICA_STATE = """SELECT pg_is_in_recovery(), slot.active,
    floor(extract(epoch FROM clock_timestamp() - slot.inactive_since)),
    coalesce(floor(extract(epoch FROM copy.replay_lag)), 0), slot.wal_status
    FROM (SELECT) AS here
    LEFT JOIN pg_replication_slots AS slot ON slot.slot_name = '{slot}'
    LEFT JOIN pg_stat_replication AS copy ON copy.pid = slot.active_pid"""
# A container in one of these states will not serve until somebody acts.
STUCK_REASONS = ("CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "ErrImageNeverPull",
                 "CreateContainerConfigError", "CreateContainerError", "InvalidImageName")
REQUESTS_TOTAL = re.compile(r'^http_requests_total\{(.*)\} (\S+)$')  # route templates hold braces
REFUSED_TOTAL = re.compile(r'^http_refused_total\{(.*)\} (\S+)$')
LABEL = re.compile(r'(\w+)="((?:[^"\\]|\\.)*)"')


def env_number(name, default):
    raw = os.environ.get(name, "")
    if not raw:
        return default
    value = float(raw)
    if value < 0:
        raise ValueError(f"{name} must not be negative")
    return value


class Settings:
    def __init__(self):
        self.proc = Path(os.environ.get("HOST_CHECK_PROC", "/proc"))
        self.fstab = Path(os.environ.get("HOST_CHECK_FSTAB", "/etc/fstab"))
        self.root = os.environ.get("HOST_CHECK_ROOT", "/")
        self.state = Path(os.environ.get("HOST_CHECK_STATE", "/var/lib/abastevo-host-check/ledger.json"))
        self.topic_file = Path(os.environ.get("HOST_CHECK_TOPIC_FILE", "/etc/abastevo-monitoring/ntfy-topic"))
        self.ntfy_base = os.environ.get("HOST_CHECK_NTFY_BASE", "https://ntfy.sh").rstrip("/")
        self.kubectl = os.environ.get("HOST_CHECK_KUBECTL", "k3s kubectl").split()
        self.namespace = os.environ.get("HOST_CHECK_NAMESPACE", "abastevo-temp")
        self.backup_dir = Path(os.environ.get("HOST_CHECK_BACKUP_DIR", "/opt/abastevo-temp/backups/daily"))
        self.monitoring_ledger = Path(os.environ.get("HOST_CHECK_MONITORING_LEDGER",
                                                     "/var/lib/abastevo-monitoring/alerts-ledger.json"))
        self.min_free_gib = env_number("HOST_CHECK_MIN_FREE_GIB", 60)
        self.min_available_pct = env_number("HOST_CHECK_MIN_AVAILABLE_PCT", 15)
        self.max_io_full = env_number("HOST_CHECK_MAX_IO_FULL_AVG300", 10)
        self.backup_max_hours = env_number("HOST_CHECK_BACKUP_MAX_AGE_HOURS", 26)
        self.registry_max_hours = env_number("HOST_CHECK_REGISTRY_MAX_AGE_HOURS", 30)
        self.monitoring_max_minutes = env_number("HOST_CHECK_MONITORING_MAX_AGE_MINUTES", 20)
        self.offsite_max_hours = env_number("HOST_CHECK_OFFSITE_MAX_AGE_HOURS", 72)
        self.repeat_hours = env_number("HOST_CHECK_REPEAT_HOURS", 4)
        self.deploy_state = Path(os.environ.get("HOST_CHECK_DEPLOY_STATE", "/var/lib/abastevo-deploy"))
        # Longer than the timer interval, so no death falls between two runs.
        self.restart_minutes = env_number("HOST_CHECK_RESTART_WINDOW_MINUTES", 12)
        self.unready_minutes = env_number("HOST_CHECK_UNREADY_MINUTES", 5)
        self.min_api_errors = env_number("HOST_CHECK_MIN_API_ERRORS", 20)
        self.max_api_error_pct = env_number("HOST_CHECK_MAX_API_ERROR_PCT", 5)
        # Refused since the last run, per cause and kind. One address over its
        # own allowance makes many 429 alone, so they need far more.
        self.min_busy_refusals = env_number("HOST_CHECK_MIN_BUSY_REFUSALS", 20)
        self.min_client_refusals = env_number("HOST_CHECK_MIN_CLIENT_REFUSALS", 500)
        self.public_urls = os.environ.get("HOST_CHECK_PUBLIC_URLS", "https://abastevo.com.br/health/ready "
                                          "https://abastevo.com.br/").split()
        self.public_retry_seconds = env_number("HOST_CHECK_PUBLIC_RETRY_SECONDS", 20)
        self.cdn_ranges_file = Path(os.environ.get("HOST_CHECK_CDN_RANGES_FILE", "/etc/caddy/cloudflare-ranges.caddy"))
        # Two servers: empty settings mean that there is no second one.
        self.server = os.environ.get("HOST_CHECK_SERVER", "")
        if not re.fullmatch(r"[A-Za-z0-9_-]{0,20}", self.server):
            raise ValueError("HOST_CHECK_SERVER must be a short label")
        self.role_file = Path(os.environ.get("HOST_CHECK_ROLE_FILE", "/etc/abastevo-deploy/agent.env"))
        self.peer_url = os.environ.get("HOST_CHECK_PEER_URL", "")
        self.replica_slot = os.environ.get("HOST_CHECK_REPLICA_SLOT", "")
        self.replica_max_minutes = env_number("HOST_CHECK_REPLICA_MAX_MINUTES", 10)
        self.standby_warn_minutes = env_number("HOST_CHECK_STANDBY_WARN_MINUTES", 1)
        self.sync_dir = Path(os.environ.get("HOST_CHECK_SYNC_DIR", "/var/lib/abastevo-sync"))
        self.sync_max_minutes = env_number("HOST_CHECK_SYNC_MAX_AGE_MINUTES", 30)
        self.release_max_minutes = env_number("HOST_CHECK_RELEASE_MAX_AGE_MINUTES", 30)


def run_command(argv):
    try:
        done = subprocess.run(argv, capture_output=True, text=True, timeout=60, check=False)
    except (OSError, subprocess.TimeoutExpired):
        return 127, ""
    return done.returncode, done.stdout


def pod_metrics(kubectl, namespace, pod):
    """Read the private metrics of one pod.

    The listener is on the pod's loopback on purpose; a port-forward reaches
    it without publishing anything.
    """
    process = subprocess.Popen(
        [*kubectl, "-n", namespace, "port-forward", "--address", "127.0.0.1", f"pod/{pod}", ":9090"],
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    # A cluster that hangs must not eat the unit's time limit: then no notice
    # at all would leave. Ending the child ends the read below.
    watchdog = threading.Timer(20, process.kill)
    watchdog.start()
    try:
        match = re.match(r"Forwarding from 127\.0\.0\.1:(\d+) ", process.stdout.readline())
        if not match:
            raise RuntimeError("kubectl port-forward")
        with urlopen(f"http://127.0.0.1:{match.group(1)}/metrics", timeout=10) as response:
            return response.read(4 << 20).decode("utf-8", "replace")
    finally:
        watchdog.cancel()
        process.terminate()
        process.stdout.close()
        process.wait(timeout=10)


def http_status(url):
    """Status of one uncached request, 0 when nothing answered."""
    request = Request(url, headers={"User-Agent": USER_AGENT})
    try:
        with urlopen(request, timeout=15) as response:
            return response.status
    except HTTPError as error:
        return error.code
    except OSError:
        return 0


def published_ranges():
    """The address ranges that the CDN publishes; an error page is no list."""
    ranges = []
    for url in CDN_LISTS:
        with urlopen(Request(url, headers={"User-Agent": USER_AGENT}), timeout=10) as response:
            listed = [ip_network(line) for line in response.read(64 << 10).decode("ascii").split()]
        if not listed or any(network.prefixlen < 8 for network in listed):
            raise ValueError(url)
        ranges += map(str, listed)
    return ranges


def uncovered(ranges, others):
    """The ranges that no single range of others contains."""
    return [str(r) for r in ranges
            if not any(r.version == other.version and r.subnet_of(other) for other in others)]


def request_counts(exposition):
    """Requests and 5xx answers per route; probes are not users."""
    total, errors = 0, {}
    for line in exposition.splitlines():
        match = REQUESTS_TOTAL.match(line)
        if not match:
            continue
        labels, count = dict(LABEL.findall(match.group(1))), int(float(match.group(2)))
        route = labels.get("route", "")
        if route.startswith("/health"):
            continue
        total += count
        if labels.get("class") == "5xx":
            errors[route] = errors.get(route, 0) + count
    return total, errors


def refusal_counts(exposition):
    """Requests that the API refused before any work, per cause/kind."""
    refused = {}
    for line in exposition.splitlines():
        match = REFUSED_TOTAL.match(line)
        if match:
            labels = dict(LABEL.findall(match.group(1)))
            refused[f"{labels.get('cause', '')}/{labels.get('kind', '')}"] = int(float(match.group(2)))
    return refused


def parse_time(value):
    return datetime.strptime(value, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)


def hours_since(now, then):
    return (now - then).total_seconds() / 3600


class Checker:
    """Collects findings as (rule, severity, key, detail).

    The key names what is wrong (unit names, a mount source) and drives
    change notices; the detail carries the numbers of this run.
    """

    def __init__(self, settings, run=run_command, now=None, counters=None, metrics=None, http=http_status,
                 published=published_ranges):
        self.s = settings
        self.run = run
        self.metrics = metrics or (lambda pod: pod_metrics(settings.kubectl, settings.namespace, pod))
        self.http = http
        self.published = published
        self.counters = dict(counters or {})
        self.now = now or datetime.now(timezone.utc)
        self.follower = False
        self.reading = None
        self.findings = []
        self.failed_checks = []

    def add(self, rule, severity, key, detail):
        self.findings.append({"rule": rule, "severity": severity, "key": key, "detail": detail})

    def evaluate(self):
        self.attempt(self.role)
        # The primary owns the schedules and the backups. A follower owns only
        # how well it keeps up.
        own = (self.standby, self.sync, self.release_behind) if self.follower \
            else (self.cronjobs, self.backup, self.replica)
        for check in (self.discard, self.fstrim, self.timers, self.failed_units, self.sync_user,
                      self.memory, self.io_pressure, self.disk, *own,
                      self.release, self.pods, self.api_errors, self.readers_refused,
                      self.edge, self.cdn_ranges, self.sites):
            self.attempt(check)
        if self.failed_checks:
            names = ",".join(self.failed_checks)
            self.add("check_failed", "critical", names, f"could not evaluate: {names}")
        return self.findings

    def attempt(self, check):
        try:
            check()
        except Exception:  # a check that cannot run is unknown, never green
            self.failed_checks.append(check.__name__)

    def role(self):
        # The setting of the deploy agent, so a promotion changes one line per
        # server. Only this key is read: the file also names the restricted
        # kubeconfig of the agent.
        try:
            lines = self.s.role_file.read_text().splitlines()
        except FileNotFoundError:
            return
        values = [line.partition("=")[2].strip().strip("\"'") for line in lines if line.startswith("ABASTEVO_ROLE=")]
        value = values[-1] if values else "primary"
        if value not in ("primary", "follower"):
            raise ValueError("ABASTEVO_ROLE")
        self.follower = value == "follower"

    def database(self, sql):
        """The columns of one row, read inside the database pod."""
        code, out = self.run([*self.s.kubectl, "-n", self.s.namespace, "exec", DATABASE, "--", "sh", "-c",
                              'exec psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tA -c "$0"', sql])
        if code != 0:
            raise RuntimeError("psql")
        return out.strip().split("|")

    def systemd_show(self, unit, *props):
        code, out = self.run(["systemctl", "show", unit, "--no-pager", *(f"-p{p}" for p in props)])
        if code != 0:
            raise RuntimeError(f"systemctl show {unit}")
        return dict(line.split("=", 1) for line in out.splitlines() if "=" in line)

    def unit_files(self, pattern):
        code, out = self.run(["systemctl", "list-unit-files", "--no-legend", "--plain", "--no-pager", pattern])
        if code not in (0, 1):  # 1: no unit matched
            raise RuntimeError("systemctl list-unit-files")
        return {f[0]: f[1] for f in (line.split() for line in out.splitlines()) if len(f) >= 2}

    def discard(self):
        # Online discard on the root ext4 looped for weeks in December 2026:
        # the disk stayed ~94% busy and every registry sync failed its guards.
        sources = []
        mounted = [line.split() for line in (self.s.proc / "mounts").read_text().splitlines()]
        root = [f for f in mounted if len(f) >= 4 and f[1] == "/"]
        if root and "discard" in root[-1][3].split(","):
            sources.append("mounted")
        for line in self.s.fstab.read_text().splitlines():
            fields = line.split()
            if len(fields) >= 4 and not fields[0].startswith("#") and fields[1] == "/" \
                    and "discard" in fields[3].split(","):
                sources.append("fstab")
        if sources:
            self.add("root_discard", "critical", ",".join(sources),
                     "root filesystem uses online discard (" + ",".join(sources) + "); use fstrim.timer instead")

    def fstrim(self):
        props = self.systemd_show("fstrim.timer", "UnitFileState", "ActiveState")
        if props.get("UnitFileState") != "enabled" or props.get("ActiveState") != "active":
            self.add("fstrim_off", "warning", "fstrim.timer", "fstrim.timer is not enabled and active")

    def timers(self):
        # A drop-in that reset OnUnitActiveSec= also erased OnBootSec=, so the
        # deploy agent never ran again after a reboot: "active (elapsed)".
        # "running" (its service is active, no next elapse yet) is healthy.
        stalled = []
        for unit, state in sorted(self.unit_files("abastevo-*.timer").items()):
            if state != "enabled":
                continue
            props = self.systemd_show(unit, "ActiveState", "SubState")
            if props.get("ActiveState") != "active" or props.get("SubState") == "elapsed":
                stalled.append(unit)
        if stalled:
            self.add("timer_stalled", "critical", ",".join(stalled),
                     "enabled timers that will never fire again: " + ", ".join(stalled))

    def failed_units(self):
        code, out = self.run(["systemctl", "list-units", "--state=failed", "--no-legend", "--plain", "--no-pager"])
        if code != 0:
            raise RuntimeError("systemctl list-units")
        failed = sorted(f[0] for f in (line.split() for line in out.splitlines())
                        if f and f[0].startswith(WATCHED_UNIT_PREFIXES))
        if failed:
            self.add("units_failed", "critical", ",".join(failed), "failed units: " + ", ".join(failed))

    def sync_user(self):
        # abastevo-rfb-refresh.service runs as User=1000; without that account
        # systemd fails it with 217/USER before it starts.
        if "abastevo-rfb-refresh.service" not in self.unit_files("abastevo-rfb-refresh.service"):
            return
        code, _ = self.run(["getent", "passwd", "1000"])
        if code == 2:
            self.add("sync_user_missing", "critical", "1000",
                     "UID 1000 (abastevo-sync) is missing; abastevo-rfb-refresh.service cannot start")
        elif code != 0:
            raise RuntimeError("getent")

    def memory(self):
        info = {}
        for line in (self.s.proc / "meminfo").read_text().splitlines():
            fields = line.split()
            if len(fields) >= 2:
                info[fields[0].rstrip(":")] = int(fields[1])
        total, available = info["MemTotal"], info["MemAvailable"]
        percent = 100 * available / total
        if percent < self.s.min_available_pct:
            self.add("memory_low", "warning", "",
                     f"available RAM {available // 1024} MiB of {total // 1024} MiB ({percent:.1f}%)")

    def io_pressure(self):
        for line in (self.s.proc / "pressure" / "io").read_text().splitlines():
            if line.startswith("full "):
                values = dict(part.split("=", 1) for part in line.split()[1:])
                full = float(values["avg300"])
                if full > self.s.max_io_full:
                    self.add("io_pressure", "warning", "",
                             f"I/O pressure full avg300={full:.1f}% (all tasks stalled on disk)")
                return
        raise RuntimeError("no full line in /proc/pressure/io")

    def disk(self):
        stats = os.statvfs(self.s.root)
        free_gib = stats.f_bavail * stats.f_frsize / 1024 ** 3
        if free_gib < self.s.min_free_gib:
            self.add("disk_low", "warning", "",
                     f"root has {free_gib:.1f} GiB free (registry sync needs 50 GiB)")

    def cronjobs(self):
        code, out = self.run([*self.s.kubectl, "-n", self.s.namespace, "get", "cronjobs", "-o", "json"])
        if code != 0:
            raise RuntimeError("kubectl get cronjobs")
        jobs = {item["metadata"]["name"]: item for item in json.loads(out)["items"]}
        self.cronjob_age(jobs, "abastevo-registry-sync", "registry_sync_stale", "warning",
                         self.s.registry_max_hours, "h")
        # The evaluator exits 1 while any alert fires, so its CronJob may never
        # record a success; each completed evaluation rewrites its ledger, unless
        # it could deliver none of its notices.
        try:
            evaluated = datetime.fromtimestamp(self.s.monitoring_ledger.stat().st_mtime, timezone.utc)
        except FileNotFoundError:
            evaluated = None
        self.cronjob_age(jobs, "abastevo-monitoring", "monitoring_stale", "critical",
                         self.s.monitoring_max_minutes / 60, "min",
                         last=evaluated, what="last completed evaluation", never="never completed")
        self.cronjob_age(jobs, "abastevo-daily-backup", "backup_job_stale", "critical",
                         self.s.backup_max_hours, "h")

    def cronjob_age(self, jobs, name, rule, severity, limit_hours, unit,
                    last=None, what="last success", never="never succeeded"):
        job = jobs.get(name)
        if job is None:
            self.add(rule, severity, "missing", f"CronJob {name} is missing")
            return
        if job["spec"].get("suspend"):
            self.add(rule, severity, "suspended", f"CronJob {name} is suspended")
            return
        if last is None and job.get("status", {}).get("lastSuccessfulTime"):
            last = parse_time(job["status"]["lastSuccessfulTime"])
        since = last or parse_time(job["metadata"]["creationTimestamp"])
        age = hours_since(self.now, since)
        if age > limit_hours:
            shown = f"{age:.1f} h" if unit == "h" else f"{age * 60:.0f} min"
            label = what if last else f"created, {never},"
            self.add(rule, severity, "stale", f"CronJob {name} {label} {shown} ago")

    def backup(self):
        if not self.s.backup_dir.is_dir():
            self.add("backup_stale", "critical", "missing", f"backup directory {self.s.backup_dir} is missing")
            return
        newest = None
        for entry in self.s.backup_dir.iterdir():
            match = DAILY_BACKUP.match(entry.name)
            if match and entry.is_dir() and (entry / "SHA256SUMS").is_file():
                taken = datetime.strptime(match.group(1), "%Y%m%dT%H%M%SZ").replace(tzinfo=timezone.utc)
                newest = taken if newest is None or taken > newest else newest
        if newest is None:
            self.add("backup_stale", "critical", "none", f"no verified daily backup in {self.s.backup_dir}")
        elif hours_since(self.now, newest) > self.s.backup_max_hours:
            self.add("backup_stale", "critical", "stale",
                     f"newest verified daily backup is {hours_since(self.now, newest):.1f} h old")
        # An operator machine touches this marker after each verified pull
        # (infra/deploy/offsite-backup); without it, no off-host copy is set up.
        marker = self.s.backup_dir / ".offsite-pulled"
        if marker.is_file():
            pulled = datetime.fromtimestamp(marker.stat().st_mtime, timezone.utc)
            age = hours_since(self.now, pulled)
            if age > self.s.offsite_max_hours:
                self.add("offsite_stale", "warning", "stale",
                         f"last verified off-host pull was {age:.1f} h ago")


    def release(self):
        # The agent latches a failed release and tries nothing else for it, so
        # without this rule only the person who merged would ever notice.
        if (self.s.deploy_state / "operator-hold.json").is_file():
            self.add("deploy_hold", "critical", "hold",
                     "a rollback was incomplete: every release waits for `abastevo-deploy-agent release-hold`")
        checked = self.s.deploy_state / "checked.json"
        if not checked.is_file():
            return
        rejected = json.loads(checked.read_text())
        current = json.loads((self.s.deploy_state / "current.json").read_text())
        rejected_at = datetime.fromtimestamp(checked.stat().st_mtime, timezone.utc)
        # The file outlives the problem: a later success makes it history.
        if rejected.get("status") != "rejected" or rejected["sha"] == current["sha"] \
                or parse_time(current["applied_at"]) > rejected_at:
            return
        self.add("release_rejected", "critical", f"{rejected['sha']} {rejected.get('stage', '')}",
                 f"release {rejected['sha'][:8]} was refused at stage {rejected.get('stage', 'unknown')}; "
                 f"{current['sha'][:8]} keeps running. Fix it with a new release or `plan --recheck`")

    def replica(self):
        if not self.s.replica_slot:
            return
        if not re.fullmatch(r"[a-z0-9_]{1,63}", self.s.replica_slot):
            raise ValueError("HOST_CHECK_REPLICA_SLOT")
        standby, active, away, late, wal = self.database(REPLICA_STATE.format(slot=self.s.replica_slot))
        limit = self.s.replica_max_minutes * 60
        if standby == "t":
            key, detail = "role", "this server is the primary by its role, but its database is a standby"
        elif not active:
            key, detail = "no slot", f"replication slot {self.s.replica_slot} does not exist: there is no live copy"
        elif wal == "lost":
            key, detail = "lost", "the other server was away too long: it needs a new first copy of the database"
        elif active == "f" and (not away or int(away) > limit):
            key, detail = "away", f"the other server has not copied the database for {int(away or 0) // 60} min"
        elif active == "t" and int(late) > limit:
            key, detail = "late", f"the copy on the other server is {int(late) // 60} min late"
        else:
            return
        self.add("replica_missing", "critical", key, detail)

    def standby(self):
        standby, age, receives = self.database(STANDBY_STATE)
        if standby != "t":
            self.add("standby_lag", "critical", "role",
                     "this server is a follower by its role, but its database is not a standby")
            return
        # The primary commits every few seconds, so age is delay, not silence.
        # A standby that just started and receives has an age in a moment.
        if not age and receives == "t":
            return
        minutes = int(age) / 60 if age else None
        if minutes is not None and minutes <= self.s.standby_warn_minutes:
            return
        severity = "critical" if minutes is None or minutes > self.s.replica_max_minutes else "warning"
        shown = "of unknown age" if minutes is None else f"{minutes:.0f} min old"
        self.add("standby_lag", severity, severity, f"the data of this standby are {shown} and it "
                 + ("receives" if receives == "t" else "does not receive") + " from the primary")

    def sync(self):
        # One failed run is a moment of the link, so the last good one counts.
        try:
            state = json.loads((self.s.sync_dir / "state.json").read_text())
        except FileNotFoundError:
            self.add("sync_stale", "warning", "missing", "the copy of the photos never ran on this server")
            return
        if state["ok"] is True:
            self.counters["sync"] = datetime.fromisoformat(state["finished_at"].replace("Z", "+00:00")).timestamp()
        good = self.counters.get("sync")
        if good is None:
            self.add("sync_stale", "warning", "failed", "the copy of the photos never succeeded on this server")
        elif self.now.timestamp() - good > self.s.sync_max_minutes * 60:
            self.add("sync_stale", "warning", "stale", "the last good copy of the photos from the primary is "
                     f"{(self.now.timestamp() - good) / 60:.0f} min old")

    def release_behind(self):
        primary = json.loads((self.s.sync_dir / "primary-current.json").read_text())
        try:
            own = json.loads((self.s.deploy_state / "current.json").read_text())["sha"]
        except FileNotFoundError:
            own = "none"
        minutes = hours_since(self.now, parse_time(primary["applied_at"])) * 60
        if own != primary["sha"] and minutes > self.s.release_max_minutes:
            self.add("release_behind", "warning", primary["sha"],
                     f"the primary installed {primary['sha'][:8]} {minutes:.0f} min ago; this server runs {own[:8]}")

    def service_pods(self):
        code, out = self.run([*self.s.kubectl, "-n", self.s.namespace, "get", "pods", "-o", "json"])
        if code != 0:
            raise RuntimeError("kubectl get pods")
        # Job pods end by design, the evaluator's even in Error while it alerts.
        # An evicted pod stays listed as Failed after its replacement serves.
        return [p for p in json.loads(out)["items"]
                if p["status"].get("phase") not in ("Succeeded", "Failed") and not any(o.get("kind") == "Job" for o in p["metadata"].get("ownerReferences") or [])]

    @staticmethod
    def ready_condition(pod):
        return next((c for c in pod["status"].get("conditions") or [] if c["type"] == "Ready"), {})

    def pods(self):
        troubles = []
        for pod in self.service_pods():
            app = pod["metadata"].get("labels", {}).get("app", pod["metadata"]["name"])
            known = len(troubles)
            for container in pod["status"].get("containerStatuses") or []:
                name = f"{app}/{container['name']}"
                waiting = (container.get("state", {}).get("waiting") or {}).get("reason")
                # The restart counter dies with the pod at the next release;
                # the time of the last death does not depend on it.
                died = container.get("lastState", {}).get("terminated") or {}
                if waiting in STUCK_REASONS:
                    troubles.append(f"{name} {waiting}")
                elif died.get("finishedAt") \
                        and hours_since(self.now, parse_time(died["finishedAt"])) * 60 <= self.s.restart_minutes:
                    # Exit code 0 is no comfort: a server that the liveness
                    # probe ends drains and leaves with it.
                    troubles.append(f"{name} {(died.get('reason') or 'Error') if died.get('exitCode') else 'restarted'}")
            ready = self.ready_condition(pod)
            if len(troubles) == known and ready.get("status") != "True" and ready.get("lastTransitionTime") \
                    and hours_since(self.now, parse_time(ready["lastTransitionTime"])) * 60 >= self.s.unready_minutes:
                troubles.append(f"{app} not ready")
        if troubles:
            shown = ", ".join(sorted(set(troubles)))
            self.add("pod_unhealthy", "critical", shown, "containers that died or cannot serve: " + shown)

    def api_reading(self):
        """(pod, metrics) of the serving API pod, or None without one.

        Read once per run for the rules that need it.
        """
        if self.reading is None:
            try:
                self.reading = (self.read_api(), None)
            except Exception as error:
                self.reading = (None, error)
        value, error = self.reading
        if error:
            raise error
        return value

    def read_api(self):
        serving = [p["metadata"]["name"] for p in self.service_pods()
                   if p["metadata"].get("labels", {}).get("app") == API_APP
                   and not p["metadata"].get("deletionTimestamp")
                   and self.ready_condition(p).get("status") == "True"]
        if not serving:
            return None
        pod = sorted(serving)[-1]
        return pod, self.metrics(pod)

    def api_errors(self):
        reading = self.api_reading()
        if reading is None:
            return  # pod_unhealthy and public_site_down own that case
        pod, exposition = reading
        total, errors = request_counts(exposition)
        previous = self.counters.get("api")
        self.counters["api"] = {"pod": pod, "at": self.now.timestamp(), "total": total, "errors": errors}
        if previous is None:
            return
        # Counters start again with every pod.
        same = previous["pod"] == pod and previous["total"] <= total
        base_total, base_errors = (previous["total"], previous["errors"]) if same else (0, {})
        requests = total - base_total
        fresh = {route: count - base_errors.get(route, 0) for route, count in errors.items()}
        failed = sum(fresh.values())
        if failed < self.s.min_api_errors or 100 * failed < self.s.max_api_error_pct * requests:
            return
        severity = "critical" if 2 * failed >= requests else "warning"
        worst = max(sorted(fresh), key=fresh.get)
        minutes = (self.now.timestamp() - previous["at"]) / 60
        self.add("api_errors", severity, severity,
                 f"{failed} of {requests} API requests answered 5xx in {minutes:.0f} min, most on {worst}")

    def readers_refused(self):
        reading = self.api_reading()
        if reading is None:
            return
        pod, exposition = reading
        total, _ = request_counts(exposition)
        refused = refusal_counts(exposition)
        previous = self.counters.get("refused")
        self.counters["refused"] = {"pod": pod, "at": self.now.timestamp(), "total": total, "series": refused}
        if previous is None:
            return
        # Counters start again with every pod and every restart of its
        # container, which shows as a total that went back.
        same = previous["pod"] == pod and previous["total"] <= total \
            and all(refused.get(series, 0) >= count for series, count in previous["series"].items())
        base = previous["series"] if same else {}
        fresh = {series: count - base.get(series, 0) for series, count in refused.items()}
        minimum = {"busy": self.s.min_busy_refusals, "client": self.s.min_client_refusals}
        over = {series: count for series, count in fresh.items()
                if count and count >= minimum.get(series.partition("/")[0], self.s.min_busy_refusals)}
        if not over:
            return
        minutes = (self.now.timestamp() - previous["at"]) / 60
        shown = ", ".join(f"{over[series]} {series}" for series in sorted(over, key=lambda s: (-over[s], s)))
        # Keyed by cause alone: a kind that hovers around its minimum must not
        # send the notice again in every run.
        causes = sorted({series.partition("/")[0] for series in over})
        self.add("readers_refused", "warning", ",".join(causes),
                 f"readers refused in {minutes:.0f} min: {shown} (busy: 503, the room is full; "
                 "client: 429, one address over its allowance)")

    def edge(self):
        # Shared by every site of the host and without Restart= in its unit.
        state = self.systemd_show("caddy.service", "ActiveState").get("ActiveState")
        if state != "active":
            self.add("edge_down", "critical", "caddy.service", f"caddy.service is {state}")

    def cdn_ranges(self):
        # The edge believes the visitor's address only from these ranges. From
        # a missing one all visitors count as one client and share its
        # allowance; with direct requests refused they get no answer at all.
        try:
            lines = self.s.cdn_ranges_file.read_text().splitlines()
        except FileNotFoundError:
            return
        stamp = self.now.timestamp()
        known = self.counters.setdefault("cdn", {"at": stamp, "ranges": []})
        if not known["ranges"] or stamp - known["at"] >= 24 * 3600:
            try:
                known = self.counters["cdn"] = {"at": stamp, "ranges": self.published()}
            except (OSError, ValueError):
                pass  # their outage is no fault here: the last list still counts
        if stamp - known["at"] > 72 * 3600:
            self.add("cdn_ranges", "warning", "unknown",
                     "the published address list of the CDN could not be read for three days")
            return
        if not known["ranges"]:
            return
        listed = [ip_network(word) for line in lines if not line.lstrip().startswith("#")
                  for word in line.split() if "/" in word]
        published = [ip_network(word) for word in known["ranges"]]
        missing, extra = uncovered(published, listed), uncovered(listed, published)
        if missing:
            self.add("cdn_ranges", "critical", ",".join(sorted(missing)),
                     f"the CDN uses addresses that {self.s.cdn_ranges_file.name} lacks: {', '.join(missing)}")
        elif extra:
            self.add("cdn_ranges", "warning", ",".join(sorted(extra)),
                     f"{self.s.cdn_ranges_file.name} trusts addresses that the CDN does not list: {', '.join(extra)}")

    def sites(self):
        # Through the public address, so DNS, Cloudflare and the certificate
        # count too, and the other server through the private link: a server
        # that died tells nobody. A blip is not an outage: three attempts must
        # fail. All addresses share the waits, so that a bad day still ends
        # inside the time limit of the unit.
        peer = [self.s.peer_url] if self.s.peer_url else []
        down = [*self.s.public_urls, *peer]
        for attempt in range(3):
            if attempt and down:
                time.sleep(self.s.public_retry_seconds)
            down = [url for url in down if self.http(f"{url}?host-check={int(time.time())}") != 200]
        public = [url for url in down if url not in peer]
        if public:
            self.add("public_site_down", "critical", ",".join(public),
                     "no healthy answer in three attempts: " + ", ".join(public))
        if len(public) < len(down):
            # Without the follower the site goes on, without the primary not.
            name, severity = ("primary", "critical") if self.follower else ("follower", "warning")
            self.add("peer_down", severity, self.s.peer_url,
                     f"the {name} gives no healthy answer through the link in three attempts")


def ntfy_sender(settings):
    topic = settings.topic_file.read_text().strip()
    if not re.fullmatch(r"[A-Za-z0-9_-]{1,64}", topic):
        raise ValueError("ntfy topic file is malformed")
    url = f"{settings.ntfy_base}/{topic}"

    def send(title, body, priority, tags):
        request = Request(url, data=body.encode("utf-8"), method="POST", headers={
            "User-Agent": USER_AGENT, "Title": title, "Priority": priority, "Tags": tags})
        with urlopen(request, timeout=20) as response:
            if response.status // 100 != 2:
                raise OSError(f"ntfy answered {response.status}")
    return send


def notify(ledger, findings, send, now, repeat_hours, server=""):
    """Send what changed; return (new ledger, failed sends)."""
    source = f"abastevo host {server}".rstrip()
    stamp = now.timestamp()
    current = {f["rule"]: f for f in findings}
    updated, failures = {}, 0
    for rule, finding in sorted(current.items()):
        previous = ledger.get(rule)
        due = previous is None or previous["key"] != finding["key"] \
            or stamp - previous["notified"] >= repeat_hours * 3600
        entry = dict(previous or {"since": stamp, "notified": 0, "key": finding["key"]})
        if due:
            critical = finding["severity"] == "critical"
            try:
                send(f"{source}: {rule} ({finding['severity']})", finding["detail"],
                     "high" if critical else "default", "rotating_light" if critical else "warning")
                entry.update(notified=stamp, key=finding["key"])
            except Exception:
                failures += 1
                if previous is None:
                    continue  # retry as a new rule next run
        updated[rule] = entry
    for rule in sorted(set(ledger) - set(current)):
        try:
            send(f"{source}: {rule} resolved", f"{rule} is no longer firing", "low", "white_check_mark")
        except Exception:
            failures += 1
            updated[rule] = ledger[rule]  # keep it so the resolved notice is retried
    return updated, failures


def load_ledger(path):
    try:
        data = json.loads(path.read_text())
    except FileNotFoundError:
        return {}, {}
    rules, counters = data.get("rules"), data.get("counters", {})
    if not isinstance(rules, dict) or not isinstance(counters, dict):
        raise ValueError("ledger is malformed")
    return rules, counters


def save_ledger(path, rules, counters):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile("w", dir=path.parent, delete=False) as handle:
        json.dump({"rules": rules, "counters": counters}, handle, sort_keys=True)
        handle.flush()
        os.fsync(handle.fileno())
    os.replace(handle.name, path)


def main(run=run_command, send=None, now=None, metrics=None, http=http_status, published=published_ranges):
    settings = Settings()
    now = now or datetime.now(timezone.utc)
    ledger, counters = load_ledger(settings.state)
    checker = Checker(settings, run=run, now=now, counters=counters, metrics=metrics, http=http,
                      published=published)
    findings = checker.evaluate()
    send = send or ntfy_sender(settings)
    updated, failures = notify(ledger, findings, send, now, settings.repeat_hours, settings.server)
    save_ledger(settings.state, updated, checker.counters)
    rules = ",".join(sorted(f["rule"] for f in findings)) or "none"
    print(f"abastevo-host-check: firing={rules} notify_failures={failures}")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
