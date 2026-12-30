#!/usr/bin/env python3
"""Entry point of the offline Mercado audit."""

import os
import signal
import sys


def leave(*_):
    """Before the command exists there is nothing to clean and nothing to say."""
    os._exit(130)


if __name__ == "__main__":
    signal.signal(signal.SIGINT, leave)
    signal.signal(signal.SIGTERM, leave)
    signal.signal(signal.SIGHUP, leave)
    from market_audit.cli import entry

    sys.exit(entry())
