"""Complete report folders and one pointer to the last complete one.

Layout of an output folder:

    .market-audit          marker of a folder owned by this tool
    runs/<digest>/         one immutable report, named by its comparable bytes
    latest -> runs/<digest>
"""

import errno
import fcntl
import hashlib
import os
import shutil
import tempfile
from contextlib import contextmanager
from pathlib import Path

from market_audit.report import Problem

MARKER = ".market-audit"


def inside(a, b):
    return a.is_relative_to(b) or b.is_relative_to(a)


def separate(output, inputs):
    """Refuse an output that could touch an input, following every link."""
    target = real(output)
    if any(inside(target, real(Path(p))) for p in inputs):
        raise Problem("output-overlaps-input", "output")


def apart(work, inputs):
    """Refuse temporary files inside an input. A folder around one is harmless."""
    target = real(work)
    if any(target.is_relative_to(real(Path(p))) for p in inputs):
        raise Problem("output-overlaps-input", "work")


def real(path):
    try:
        return path.resolve()
    except (OSError, RuntimeError) as exc:  # A link loop, before Python 3.13.
        raise Problem("output-write", "output") from exc


def check(output):
    """Accept a new, an empty or an owned folder, before the long work starts."""
    try:
        if output.is_symlink() or (output.exists() and not output.is_dir()):
            raise Problem("output-not-a-folder", "output")
        if output.is_dir() and any(output.iterdir()):
            marker, runs = output / MARKER, output / "runs"
            # A linked `runs` could put the reports inside an input.
            if not marker.is_file() or marker.is_symlink() or runs.is_symlink():
                raise Problem("output-not-owned", "output")
    except (OSError, RuntimeError) as exc:
        raise Problem("output-write", "output") from exc


@contextmanager
def locked(output):
    fd = os.open(output, os.O_DIRECTORY)
    try:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as exc:
            raise Problem("output-busy", "output") from exc
        yield fd
    finally:
        os.close(fd)


def write(path, data):
    with path.open("xb") as handle:
        handle.write(data)
        handle.flush()
        os.fsync(handle.fileno())


def identity(files):
    lines = [
        f"{name} {hashlib.sha256(files[name]).hexdigest()}\n" for name in sorted(files)
    ]
    return hashlib.sha256("".join(lines).encode()).hexdigest()


def intact(folder, files):
    return all(
        (folder / name).is_file() and (folder / name).read_bytes() == data
        for name, data in files.items()
    )


def publish(output, files, volatile):
    """Write a whole report aside, then switch the pointer in one step.

    `files` name the report. `volatile` files hold times and measurements. A
    repeat with the same result replaces only the volatile ones.
    """
    check(output)
    output = real(output)
    created = not output.exists()
    try:
        output.mkdir(parents=True, exist_ok=True)
        with locked(output) as fd:
            check(output)
            if not (output / MARKER).exists():
                write(output / MARKER, b"")
            for stale in output.glob(".partial-*"):
                shutil.rmtree(stale, ignore_errors=True)
            for stale in output.glob(".latest-*"):
                stale.unlink()
            runs = output / "runs"
            runs.mkdir(exist_ok=True)
            name = identity(files)
            target = runs / name
            stage = Path(tempfile.mkdtemp(prefix=".partial-", dir=output))
            try:
                for key, data in files.items():
                    write(stage / key, data)
                for key, data in volatile.items():
                    write(stage / key, data)
                stage.chmod(0o755)
                if target.exists() and not intact(target, files):
                    # A damaged copy of the same report is set aside, not erased.
                    os.replace(target, tempfile.mkdtemp(prefix=".damaged-", dir=output))
                if target.exists():
                    for key in volatile:
                        os.replace(stage / key, target / key)
                else:
                    os.replace(stage, target)
                link = output / f".latest-{os.getpid()}"
                link.unlink(missing_ok=True)
                link.symlink_to(Path("runs") / name)
                os.replace(link, output / "latest")
                os.fsync(fd)
            finally:
                shutil.rmtree(stage, ignore_errors=True)
            return target
    except KeyboardInterrupt:
        if created and output.is_dir():
            _discard_empty(output)
        raise
    except OSError as exc:
        if created and output.is_dir():
            _discard_empty(output)
        full = exc.errno in (errno.ENOSPC, errno.EDQUOT, errno.EFBIG)
        raise Problem("no-space" if full else "output-write", "output") from exc


def _discard_empty(output):
    """Leave no trace of a first report that never became complete."""
    if not (output / "latest").exists():
        for item in (output / "runs", output / MARKER, output):
            try:
                item.rmdir() if item.is_dir() else item.unlink(missing_ok=True)
            except OSError:
                return
