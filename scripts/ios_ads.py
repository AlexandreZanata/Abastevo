#!/usr/bin/env python3
"""Create a separate iOS rewarded-ad project without modifying the standard archive."""

import argparse
import hashlib
from pathlib import Path
import plistlib
import re

ROOT = Path(__file__).resolve().parents[1] / "iosApp"
BASE = "AnpFuel.xcodeproj"
EXTRA = "AnpFuelRewards.xcodeproj"
SAMPLE_APP = "ca-app-pub-3940256099942544~1458002511"
SAMPLE_UNIT = "ca-app-pub-3940256099942544/1712485313"
PACKAGES = [
    ("GoogleMobileAds", "google-mobile-ads", "13.13.0"),
    ("GoogleUserMessagingPlatform", "google-user-messaging-platform", "3.1.0"),
]


def generate(app, unit, root=ROOT):
    if not re.fullmatch(r"ca-app-pub-[0-9]{16}~[0-9]{10}", app) or not re.fullmatch(
        r"ca-app-pub-[0-9]{16}/[0-9]{10}", unit
    ) or app.split("~")[0] != unit.split("/")[0]:
        raise ValueError("Use the two public iOS IDs from the same publisher")
    if app.startswith("ca-app-pub-3940256099942544~") and (app, unit) != (SAMPLE_APP, SAMPLE_UNIT):
        raise ValueError("Only the official iOS sample pair is permitted for test builds")

    project = (root / BASE / "project.pbxproj").read_text(encoding="utf-8")
    info = plistlib.loads((root / "App/Info.plist").read_bytes())
    info.update(GADApplicationIdentifier=app, AbastevoRewardedUnit=unit, GADDelayAppMeasurementInit=True)
    scheme_path = Path("xcshareddata/xcschemes/AnpFuel.xcscheme")
    scheme = (root / BASE / scheme_path).read_text(encoding="utf-8").replace(BASE, EXTRA)

    def inject(needle, addition, count=1):
        nonlocal project
        if project.count(needle) != count:
            raise ValueError(f"Recheck the app target before enabling ads: {needle}")
        project = project.replace(needle, addition + needle)

    refs, products, files, entries = [], [], [], []
    for product, repo, version in PACKAGES:
        ref, dependency, build = [
            hashlib.sha256((kind + product).encode()).hexdigest()[:24].upper()
            for kind in ("remote", "product", "link")
        ]
        url = f"https://github.com/googleads/swift-package-manager-{repo}.git"
        entries.extend([
            f'{ref} = {{isa = XCRemoteSwiftPackageReference; repositoryURL = "{url}"; '
            f'requirement = {{kind = exactVersion; version = {version}; }}; }};',
            f"{dependency} = {{isa = XCSwiftPackageProductDependency; package = {ref}; productName = {product}; }};",
            f"{build} = {{isa = PBXBuildFile; productRef = {dependency}; }};",
        ])
        refs.append(ref)
        products.append(dependency)
        files.append(build)
    inject("/* Begin PBXBuildFile section */", "\n".join(entries) + "\n")
    inject("isa = PBXProject;", "packageReferences = (" + ", ".join(refs) + ");\n\t\t\t")
    inject("name = AnpFuel;\n\t\t\tproductName", "packageProductDependencies = (" + ", ".join(products) + ");\n\t\t\t")
    inject("B4B2D398EE49CE354D4B2E4C /* AnpFuelCore.framework in Frameworks */,", ", ".join(files) + ",\n\t\t\t")
    inject("INFOPLIST_FILE = App/Info.plist;", 'SWIFT_ACTIVE_COMPILATION_CONDITIONS = "$(inherited) ABASTEVO_ADS";\n'
           '\t\t\t\tOTHER_LDFLAGS = "$(inherited) -ObjC";\n\t\t\t\t', 2)
    project = project.replace("INFOPLIST_FILE = App/Info.plist;", f"INFOPLIST_FILE = {EXTRA}/Info.plist;")
    target = root / EXTRA
    target.mkdir(exist_ok=False)
    (target / scheme_path).parent.mkdir(parents=True)
    (target / scheme_path).write_text(scheme, encoding="utf-8")
    (target / "project.pbxproj").write_text(project, encoding="utf-8")
    (target / "Info.plist").write_bytes(plistlib.dumps(info))
    return target


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--sample", action="store_true")
    group.add_argument("--ios-ids", nargs=2, metavar=("APP_ID", "REWARDED_UNIT"))
    args = parser.parse_args()
    generate(*((SAMPLE_APP, SAMPLE_UNIT) if args.sample else args.ios_ids))
