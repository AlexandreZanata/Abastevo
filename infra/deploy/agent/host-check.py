#!/usr/bin/env python3
"""Check the staging host for the failures that once went unnoticed for days.

Runs as root from abastevo-host-check.timer. Each run evaluates host
invariants and freshness signals, then pushes changes to the operator's ntfy
topic: a rule that starts firing, a firing rule whose subject changes, a
reminder every HOST_CHECK_REPEAT_HOURS, and a resolved notice. Findings never
fail the unit; only a lost notification or an unwritable ledger does.
"""
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
from urllib.request import Request, urlopen


USER_AGENT = "abastevo-host-check/1 (+https://abastevo.com.br/)"
DAILY_BACKUP = re.compile(r"^daily-(\d{8}T\d{6}Z)$")
WATCHED_UNIT_PREFIXES = ("abastevo-", "k3s")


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


def run_command(argv):
    try:
        done = subprocess.run(argv, capture_output=True, text=True, timeout=60, check=False)
    except (OSError, subprocess.TimeoutExpired):
        return 127, ""
    return done.returncode, done.stdout


def parse_time(value):
    return datetime.strptime(value, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc)


def hours_since(now, then):
    return (now - then).total_seconds() / 3600


class Checker:
    """Collects findings as (rule, severity, key, detail).

    The key names what is wrong (unit names, a mount source) and drives
    change notices; the detail carries the numbers of this run.
    """

    def __init__(self, settings, run=run_command, now=None):
        self.s = settings
        self.run = run
        self.now = now or datetime.now(timezone.utc)
        self.findings = []
        self.failed_checks = []

    def add(self, rule, severity, key, detail):
        self.findings.append({"rule": rule, "severity": severity, "key": key, "detail": detail})

    def evaluate(self):
        for check in (self.discard, self.fstrim, self.timers, self.failed_units, self.sync_user,
                      self.memory, self.io_pressure, self.disk, self.cronjobs, self.backup):
            try:
                check()
            except Exception:  # a check that cannot run is unknown, never green
                self.failed_checks.append(check.__name__)
        if self.failed_checks:
            names = ",".join(self.failed_checks)
            self.add("check_failed", "critical", names, f"could not evaluate: {names}")
        return self.findings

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
        # record a success; each completed evaluation rewrites its ledger.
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


def notify(ledger, findings, send, now, repeat_hours):
    """Send what changed; return (new ledger, failed sends)."""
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
                send(f"abastevo host: {rule} ({finding['severity']})", finding["detail"],
                     "high" if critical else "default", "rotating_light" if critical else "warning")
                entry.update(notified=stamp, key=finding["key"])
            except Exception:
                failures += 1
                if previous is None:
                    continue  # retry as a new rule next run
        updated[rule] = entry
    for rule in sorted(set(ledger) - set(current)):
        try:
            send(f"abastevo host: {rule} resolved", f"{rule} is no longer firing", "low", "white_check_mark")
        except Exception:
            failures += 1
            updated[rule] = ledger[rule]  # keep it so the resolved notice is retried
    return updated, failures


def load_ledger(path):
    try:
        data = json.loads(path.read_text())
    except FileNotFoundError:
        return {}
    rules = data.get("rules")
    if not isinstance(rules, dict):
        raise ValueError("ledger is malformed")
    return rules


def save_ledger(path, rules):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile("w", dir=path.parent, delete=False) as handle:
        json.dump({"rules": rules}, handle, sort_keys=True)
        handle.flush()
        os.fsync(handle.fileno())
    os.replace(handle.name, path)


def main(run=run_command, send=None, now=None):
    settings = Settings()
    now = now or datetime.now(timezone.utc)
    findings = Checker(settings, run=run, now=now).evaluate()
    ledger = load_ledger(settings.state)
    send = send or ntfy_sender(settings)
    updated, failures = notify(ledger, findings, send, now, settings.repeat_hours)
    save_ledger(settings.state, updated)
    rules = ",".join(sorted(f["rule"] for f in findings)) or "none"
    print(f"abastevo-host-check: firing={rules} notify_failures={failures}")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
