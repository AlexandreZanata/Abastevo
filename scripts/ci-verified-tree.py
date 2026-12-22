#!/usr/bin/env python3
"""Reuse the result of a pull request for the same files on main.

A pull request run tests the merge of its head with main. When main has not
moved, the merge commit holds exactly those files, and running every check a
second time adds an hour of waiting and no information. The last job of a
successful run leaves an artifact named after a digest of the files that the
workflow reads. On main, `check` looks for it and asks GitHub who made it:

* the run belongs to this repository, not to a fork, and to the same workflow;
* it was triggered by a pull request or by main and concluded with success;
* the digest covers the workflow file itself, so a changed check never matches.

Anything else, including an unavailable API, runs every check.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys

# Paths that the Android build never reads; the same list as paths-ignore in
# ci.yml, except contracts. The app embeds the legal texts of the backend. The
# other workflows read the whole tree.
UNREAD = {"ci": ("docs/", "infra/", "backend/")}
READ = (b"backend/internal/platform/legalterms/text/",)
WORKFLOWS = ("quick", "ci", "backend")


def listing():
    return subprocess.run(["git", "ls-tree", "-r", "-z", "HEAD"], check=True, capture_output=True).stdout


def digest(workflow, tree):
    """A digest of mode, object and path of every file that the workflow reads."""
    unread = tuple(p.encode() for p in UNREAD.get(workflow, ()))
    own = f".github/workflows/{workflow}.yml".encode()
    entries, seen = [], False
    for entry in filter(None, tree.split(b"\0")):
        path = entry.split(b"\t", 1)[1]
        seen = seen or path == own
        if unread and not path.startswith(READ) and (path.startswith(unread) or b"/" not in path and path.endswith(b".md")):
            continue
        entries.append(entry)
    if not seen:
        raise SystemExit(f"{own.decode()} is not in the tree")
    return hashlib.sha256(b"\0".join(sorted(entries))).hexdigest()


def artifact_name(workflow, tree):
    return f"verified-{workflow}-{digest(workflow, tree)}"


def trusted(run, workflow, repository):
    return (run.get("path") == f".github/workflows/{workflow}.yml" and run.get("status") == "completed" and run.get("conclusion") == "success"
            and run.get("event") in {"pull_request", "push"} and (run.get("event") != "push" or run.get("head_branch") == "main")
            and run.get("repository", {}).get("full_name") == repository and run.get("head_repository", {}).get("full_name") == repository)


def api(path):
    return json.loads(subprocess.run(["gh", "api", path], check=True, capture_output=True, text=True).stdout)


def verified(workflow, name, repository, get=api):
    """The run that already checked these files, or None."""
    try:
        for artifact in get(f"repos/{repository}/actions/artifacts?name={name}&per_page=20")["artifacts"]:
            if artifact.get("name") == name and not artifact.get("expired"):
                run = get(f"repos/{repository}/actions/runs/{artifact['workflow_run']['id']}")
                if trusted(run, workflow, repository):
                    return run["html_url"]
    except (subprocess.CalledProcessError, KeyError, TypeError, ValueError) as error:
        print(f"cannot read earlier runs ({type(error).__name__}); every check runs", file=sys.stderr)
    return None


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("command", choices=["check", "record"])
    parser.add_argument("--workflow", required=True, choices=WORKFLOWS)
    args = parser.parse_args(argv)
    name = artifact_name(args.workflow, listing())
    outputs = {"name": name}
    if args.command == "check":
        url = verified(args.workflow, name, os.environ["GITHUB_REPOSITORY"]) if os.environ["GITHUB_EVENT_NAME"] == "push" else None
        outputs["verified"] = str(url is not None).lower()
        print(f"these files already passed in {url}" if url else "every check runs")
    else:
        Path(os.environ["RUNNER_TEMP"], "verified-tree.txt").write_text(name + "\n")
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as out:
        out.writelines(f"{key}={value}\n" for key, value in outputs.items())


if __name__ == "__main__":
    main()
