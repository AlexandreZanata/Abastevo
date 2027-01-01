"""A guard for the only mode that exists: no network from this process."""

import sys

from market_audit.report import Problem

_active = False


def _refuse(event, _):
    if event.startswith("socket.") and event != "socket.gethostname":
        raise Problem("network-attempt", "offline")


def enforce():
    """Refuse every socket for the rest of the process. It cannot be undone."""
    global _active
    if not _active:
        sys.addaudithook(_refuse)
        _active = True
