#!/usr/bin/env python3
"""Produce public Universal Links metadata only from a signed Abastevo distribution app."""

import argparse
import json
from pathlib import Path
import plistlib
import re
import subprocess

DOMAIN = "applinks:abastevo.com.br"
FUELS = ("gasolina-comum", "gasolina-aditivada", "gasolina-premium", "etanol",
         "diesel-s10", "diesel-s500", "gnv", "glp")


def association(entitlements):
    app_id = entitlements.get("application-identifier")
    domains = entitlements.get("com.apple.developer.associated-domains")
    if not isinstance(app_id, str) or not re.fullmatch(r"[A-Z0-9]{10}\.com\.anpfuel\.app", app_id):
        raise ValueError("Missing or unexpected application identifier")
    if not isinstance(domains, list) or DOMAIN not in domains:
        raise ValueError("The signed app does not claim the Abastevo domain")
    if entitlements.get("get-task-allow", False) is not False:
        raise ValueError("Use a distribution build")
    components = [{"#": "?*", "exclude": True}, {"?": "?*", "exclude": True}]
    for prefix in ("", *(fuel + "/" for fuel in FUELS)):
        base = "/precos/" + prefix + "??/"
        components.extend([{"/": base + "*/?*", "exclude": True}, {"/": base, "exclude": True},
                           {"/": base + "*/"}, {"/": base + "*"}])
    uuid = "????????-????-????-????-????????????"
    components.extend([{"/": "/postos/" + uuid + "/"}, {"/": "/postos/" + uuid}])
    return {"applinks": {"details": [{"appIDs": [app_id], "components": components}]}}


def signed_entitlements(app):
    path = str(app.resolve(strict=True))
    subprocess.run(["/usr/bin/codesign", "--verify", "--strict", "--deep", "-R=anchor apple generic", path],
                   check=True)
    raw = subprocess.check_output(["/usr/bin/codesign", "-d", "--entitlements", ":-", path])
    return plistlib.loads(raw)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("app", type=Path, help="Distribution-signed .app from the Xcode archive")
    parser.add_argument("--write", action="store_true", help="Write to the public landing source for review")
    args = parser.parse_args()
    text = json.dumps(association(signed_entitlements(args.app)), indent=2) + "\n"
    if args.write:
        root = Path(__file__).resolve().parents[1]
        path = root / "landing/static/.well-known/apple-app-site-association"
        path.write_text(text, encoding="utf-8")
    else:
        print(text, end="")


if __name__ == "__main__":
    main()
