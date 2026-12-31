"""Print self-contained previews as A4 PDF with the project's Chromium setup.

Reads {"date": "YYYY-MM-DD", "jobs": [{"html": path, "pdf": path}]} on stdin.
The browser is offline and any request beyond the preview itself is a failure.
"""

import json
import os
import re
import shutil
import signal
import sys
from pathlib import Path

from playwright.sync_api import Error as BrowserError
from playwright.sync_api import sync_playwright

STAMP = re.compile(rb"/(CreationDate|ModDate) \(D:\d{14}\+00'00'\)")
NODE = re.compile(rb"\(node(\d{8})\)")
# Chromium looks for updates, accounts and time on its own, outside the reach
# of page interception. Without names it finds no server.
QUIET = (
    "--host-resolver-rules=MAP * ~NOTFOUND",
    "--disable-background-networking",
    "--disable-component-update",
    "--disable-domain-reliability",
    "--disable-sync",
    "--no-pings",
)


def reproducible(pdf, day):
    """Remove what changes between two prints of the same document.

    The dates become the review date of the edition, as SOURCE_DATE_EPOCH does.
    The labels of table headers become their rank, since Chromium numbers them
    from a counter that depends on timing. Both replacements keep the length, so
    the cross-reference table stays valid, and ranks keep the name tree sorted.
    """
    stamp = day.replace("-", "").encode() + b"000000"
    result, found = STAMP.subn(rb"/\1 (D:" + stamp + rb"+00'00')", pdf)
    if found != 2 or len(result) != len(pdf):
        raise ValueError("unexpected PDF metadata")
    labels = sorted(set(NODE.findall(result)))
    rank = {label: b"(node%08d)" % i for i, label in enumerate(labels, 1)}
    return NODE.sub(lambda match: rank[match[1]], result)


def print_jobs(jobs, day):
    if not re.fullmatch(r"\d{4}-\d{2}-\d{2}", day):
        raise ValueError("invalid review date")
    chrome = os.getenv("CHROME_BIN") or shutil.which("google-chrome")
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(
            executable_path=chrome,
            args=QUIET,
        )
        try:
            for job in jobs:
                url = Path(job["html"]).resolve().as_uri()
                refused = []
                context = browser.new_context(
                    offline=True, java_script_enabled=False, service_workers="block"
                )
                try:

                    def admit(route, *, url=url, refused=refused):
                        if route.request.url == url:
                            route.continue_()
                        else:
                            refused.append(route.request.url)
                            route.abort()

                    context.route("**/*", admit)
                    page = context.new_page()
                    # Screen rules would make Chromium number elements in random order.
                    page.emulate_media(media="print")
                    page.goto(url, wait_until="load")
                    pdf = page.pdf(
                        prefer_css_page_size=True,
                        print_background=True,
                        tagged=True,
                        outline=True,
                    )
                    if refused:
                        raise ValueError(f"{len(refused)} external requests refused")
                    with open(job["pdf"], "xb") as output:
                        output.write(reproducible(pdf, day))
                finally:
                    context.close()
        finally:
            browser.close()


if __name__ == "__main__":
    os.umask(0o077)
    # Leave through the context manager, which closes the browser and removes
    # its temporary profile.
    for name in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(name, lambda number, _: sys.exit(128 + number))
    request = json.load(sys.stdin)
    try:
        print_jobs(request["jobs"], request["date"])
    except OSError as error:
        sys.exit(f"PDF not written: {error.strerror}")
    except (BrowserError, ValueError) as error:
        sys.exit(f"PDF not printed: {str(error).splitlines()[0]}")
