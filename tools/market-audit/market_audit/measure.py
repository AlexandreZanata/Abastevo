"""Run one command and print its cost as JSON. Used as a separate small process.

The kernel copies the peak memory of the parent into a new child, so a large
parent would hide the peak of a small reader. This file imports little for
that reason, and its own size is reported as `floorKiB`.

Standard input is a pipe that the auditor keeps open. When the auditor ends for
any reason, the pipe closes and the command is stopped with it.
"""

import json
import os
import select
import signal
import sys
import time


def counters(pid):
    try:
        with open(f"/proc/{pid}/io", encoding="ascii") as handle:
            return dict(line.strip().split(": ") for line in handle)
    except OSError:
        return {}


def main():
    limit, out, err = float(sys.argv[1]), sys.argv[2], sys.argv[3]
    command = sys.argv[4:]
    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
    actions = [
        (os.POSIX_SPAWN_OPEN, 0, os.devnull, os.O_RDONLY, 0),
        (os.POSIX_SPAWN_OPEN, 1, out, flags, 0o600),
        (os.POSIX_SPAWN_OPEN, 2, err, flags, 0o600),
    ]
    started = time.monotonic()
    environment = {"PATH": "/usr/bin:/bin", "LC_ALL": "C.UTF-8"}
    # An interruption waits until the command has somebody who stops it.
    signal.pthread_sigmask(signal.SIG_BLOCK, {signal.SIGINT})
    pid = os.posix_spawnp(
        command[0], command, environment, file_actions=actions, setsigmask=()
    )
    fd, expired = os.pidfd_open(pid), False
    try:
        try:
            signal.pthread_sigmask(signal.SIG_UNBLOCK, {signal.SIGINT})
            ready = select.select([fd, 0], [], [], limit)[0]
        except BaseException:
            os.kill(pid, 9)
            raise
        if fd not in ready:
            expired = not ready
            os.kill(pid, 9)
        os.waitid(os.P_PIDFD, fd, os.WEXITED | os.WNOWAIT)
    finally:
        os.close(fd)
    wall = time.monotonic() - started
    io = counters(pid)
    _, status, usage = os.wait4(pid, 0)
    with open("/proc/self/status", encoding="ascii") as handle:
        floor = next(int(v.split()[1]) for v in handle if v.startswith("VmHWM"))
    result = {
        "exit": os.waitstatus_to_exitcode(status),
        "expired": expired,
        "wallSeconds": round(wall, 3),
        "userSeconds": round(usage.ru_utime, 3),
        "systemSeconds": round(usage.ru_stime, 3),
        "peakRssKiB": usage.ru_maxrss,
        "floorKiB": floor,
        "bytesRead": int(io["rchar"]) if "rchar" in io else None,
        "bytesFromDisk": int(io["read_bytes"]) if "read_bytes" in io else None,
        "bytesWritten": int(io["wchar"]) if "wchar" in io else None,
    }
    print(json.dumps(result))


if __name__ == "__main__":
    main()
