"""Keep the iPhone app equal to the Android app, or say where it is not (docs/ios/parity.md).

check     the register describes this tree, the texts are equal, and every Android change since main is accounted for
record    account for the Android change of one unit: equivalent, pending, different on purpose or not for iOS
pending   what the iPhone app still lacks, the most important first
texts     iOS copies of Android texts that are out of date or that Swift uses and lacks; --write copies them
order     the texts that each screen shows in the same order on both sides; --write takes in new ones
status    how many units are equivalent, pending, different on purpose and only for Android
"""
import argparse
import fnmatch
import functools
import hashlib
import json
import os
import re
import sys
from collections import Counter
from pathlib import Path

import look
import screens
import source
import texts
from tree import Tree, changed

REGISTER = "docs/ios/parity-register.json"
ORDER = "docs/ios/screen-order.json"
COMMAND = "python3 scripts/ios_parity"
ANDROID = re.compile(r"(app|app/[a-z-]+|application|data|domain|maps/engine)/src/(main|ads|noAds)/(kotlin|java)/.+\.(kt|java)$")
ART = re.compile(rf"{texts.RESOURCES}/(drawable|mipmap|raw|font)[^/]*/([^./]+)\.")
CONCERNS = re.compile(r"(app|application|data|domain|maps)/|iosApp/|contracts/testdata/|docs/ios/|scripts/(ios_parity/|tests/test_ios)")
EXAMPLES = "contracts/testdata/"
ANDROID_TEST = re.compile(r"(app|application|data|domain|maps/engine)/src/(test|androidTest)\w*/.+\.kt$")
# The integrity test compares the rows that Swift tests keep as a copy with the shared file.
IOS_TEST = re.compile(r"iosApp/Tests/.+\.swift$|scripts/tests/test_ios_app_integrity\.py$")
RISKS = ("high", "medium", "low")
STATES = ("pending", "different", "not applicable")
LANGUAGES = {"en": "values", "pt-BR": "values-pt-rBR", "es": "values-es", "de": "values-de", "fr": "values-fr",
             "ja": "values-ja", "ru": "values-ru", "zh-Hans": "values-zh-rCN"}


class Register:
    def __init__(self, tree):
        self.tree = tree
        self.data = json.loads(tree.read(REGISTER))
        self.units, self.items = self.data["units"], self.data["items"]
        self.languages = self.data.get("languages", LANGUAGES)
        patterns = sorted(((pattern, unit) for unit, entry in self.units.items() for pattern in entry["android"]),
                          key=lambda row: -len(row[0].split("*")[0]) * 2 - ("*" not in row[0]))
        self.patterns = [(re.compile(fnmatch.translate(pattern.replace("**", "*"))), unit) for pattern, unit in patterns]
        self.owners = {}

    def unit(self, path):
        """The unit of an Android file: the most precise pattern wins."""
        if path not in self.owners:
            self.owners[path] = next((unit for pattern, unit in self.patterns if pattern.match(path)), None)
        return self.owners[path]

    def open_items(self, unit, state="pending"):
        return [item for item in self.items if item["unit"] == unit and item["state"] == state]

    def state(self, unit):
        if "android_only" in self.units[unit]:
            return "not applicable"
        return next((state for state in ("pending", "different") if self.open_items(unit, state)), "equivalent")

    def explained_as_a_whole(self, unit):
        """The iPhone has nothing of this unit, and an item says so."""
        return not self.units[unit].get("ios") and any(item["unit"] == unit for item in self.items)

    def ios_files(self, unit):
        """The Swift files of a unit. A name may end with * for a family of files; one without a match is kept as it is."""
        paths = []
        for name in self.units[unit].get("ios", []):
            pattern = f"iosApp/Sources/{name}.swift"
            paths += fnmatch.filter(self.tree.files("iosApp/Sources/"), pattern) or [pattern]
        return sorted(set(paths))

    def save(self, root):
        (root / REGISTER).write_text(json.dumps(self.data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def android_files(tree):
    return [path for path in tree.paths if ANDROID.match(path)]


def structure(register):
    """Problems of the register itself: files, screens and items that do not exist, and files without a unit."""
    tree, problems = register.tree, []
    files = android_files(tree)
    owners = {path: register.unit(path) for path in files}
    for path, unit in owners.items():
        if unit is None:
            problems.append(f"{path} belongs to no unit. Add its path to a unit of {REGISTER}, or a new unit with its iOS files.")
    screens = {Path(path).stem.removesuffix("Screen"): unit for path, unit in owners.items() if path.endswith("Screen.kt")}
    named = {screen: unit for unit, entry in register.units.items() for screen in entry.get("screens", [])}
    for screen, unit in screens.items():
        if unit and named.get(screen) != unit:
            problems.append(f"The Android screen {screen} is not in the screens of the unit {unit}. Name it there with its iOS files, "
                            "or record it as pending.")
    for screen in named.keys() - screens.keys():
        problems.append(f"The Android screen {screen} no longer exists. Take it out of the register, and out of the iPhone app.")
    present = set(owners.values())
    for unit, entry in register.units.items():
        if unit not in present:
            problems.append(f"The unit {unit} has no Android file any more.")
        if "android_only" in entry:
            if not entry["android_only"].strip() or entry.get("ios") or entry.get("screens"):
                problems.append(f"The unit {unit} is only for Android: it needs a reason, and no iOS files or screens.")
        elif not entry.get("ios") and not register.explained_as_a_whole(unit):
            problems.append(f"The unit {unit} names no iOS file and has no item that says why.")
        for path in register.ios_files(unit):
            if not tree.exists(path):
                problems.append(f"The iOS file {path.removeprefix('iosApp/Sources/').removesuffix('.swift')} of the unit {unit} does not exist.")
        for suite in entry.get("suites", []):
            if not tree.exists(f"iosApp/Tests/AnpFuelCoreTests/{suite}Tests.swift"):
                problems.append(f"The iOS test {suite}Tests of the unit {unit} does not exist.")
    for item in register.items:
        name = item.get("what", "")[:60]
        if item.get("unit") not in register.units or item.get("state") not in STATES or not name:
            problems.append(f"The item “{name}” needs a known unit, one of the states {', '.join(STATES)}, and what differs.")
        elif item["state"] == "pending" and (item.get("risk") not in RISKS or not item.get("since")):
            problems.append(f"The pending item “{name}” needs a risk ({', '.join(RISKS)}) and the commit since when.")
        elif item["state"] != "pending" and not item.get("why", "").strip():
            problems.append(f"The item “{name}” needs a reason in `why`.")
    return problems


def examples(register):
    """Shared examples that only one app proves."""
    tree = register.tree
    android, ios = ({word for path in tree.paths if test.match(path) for word in re.findall(r"[\w.-]+", tree.read(path))}
                    for test in (ANDROID_TEST, IOS_TEST))
    names = [path.removeprefix(EXAMPLES) for path in tree.files(EXAMPLES) if path.endswith((".json", ".jsonl", ".psv", ".csv"))]
    count = Counter(Path(name).name for name in names)
    names = [name for name in names if count[Path(name).name] == 1]  # manifest.json says nothing about who reads it

    def read(name, words):
        """Tests name a file in full, or without its suffix when the name can be no other word."""
        return Path(name).name in words or "-" in Path(name).stem and Path(name).stem in words

    alone = [name for name in names if read(name, android) and not read(name, ios)]
    patterns = [(f"The item “{item['what'][:60]}”", pattern) for item in register.items for pattern in item.get("fixtures", [])]
    patterns += [("The list only_android_examples", pattern)
                 for chosen in register.data.get("only_android_examples", {}).values() for pattern in chosen]
    problems = [f"Android tests read {EXAMPLES}{name} and no iOS test does. Read it in iosApp/Tests too, "
                "or name it in the `fixtures` of an item or in only_android_examples." for name in alone
                if not any(fnmatch.fnmatchcase(name, pattern) for _, pattern in patterns)]
    problems += [f"The shared rules of {EXAMPLES}{name} have no Android test." for name in names
                 if name.startswith("parity/") and not read(name, android)]
    return problems + [f"{owner} names the example {pattern}, but iOS reads it now or Android does not. Take it out."
                       for owner, pattern in patterns if not fnmatch.filter(alone, pattern)]


class Screens:
    """Order, means and design values of the screens that both apps have."""

    def __init__(self, register):
        tree = self.tree = register.tree
        self.register = register
        self.kotlin = screens.Kotlin({path: tree.read(path) for path in android_files(tree) if path.startswith("app/")})
        self.swift = screens.Swift({path: tree.read(path) for path in tree.files("iosApp/Sources/") if path.endswith(".swift")})
        self.order = json.loads(tree.read(ORDER)) if tree.exists(ORDER) else {}
        self.paths = {screen: path for path in android_files(tree) if path.endswith("Screen.kt") and (unit := register.unit(path))
                      and (screen := Path(path).stem.removesuffix("Screen")) in register.units[unit].get("screens", [])
                      and register.units[unit].get("ios")}

    def problems(self):
        found = []
        for screen in sorted(self.paths.keys() ^ self.order.keys()):
            found.append(f"The screen {screen} is new or gone in {ORDER}: {COMMAND} order --write")
        for screen in sorted(self.paths.keys() & self.order.keys()):
            unit, agreed = self.register.unit(self.paths[screen]), self.order[screen]
            android, parts = self.kotlin.screen(screen, self.paths[screen])
            ios, views = self.swift.screen(agreed["view"])
            if agreed["view"] and not views:
                found.append(f"The view {agreed['view']} of the screen {screen} does not exist any more: {COMMAND} order --write")
            elif pair := screens.moved(agreed["texts"], android, ios):
                found.append(f"The order of the screen {screen} differs: Android shows {pair[0]} before {pair[1]}, iOS ({agreed['view']}) after it. "
                             f"Move it on iOS too, or record it and then: {COMMAND} order --write")
            own = [part for part in parts if self.register.unit(part[0]) == unit]
            files = " ".join(self.tree.read(path) for path in self.register.ios_files(unit) if self.tree.exists(path))
            lacking = screens.kinds(screens.words(own), screens.ANDROID_KINDS) \
                - screens.kinds(screens.words(views) | set(re.findall(r"\w+", files)), screens.IOS_KINDS)
            explained = {kind for item in self.register.items if item["unit"] == unit for kind in item.get("kinds", [])}
            for kind in sorted(lacking - explained):
                found.append(f"The screen {screen} has a part of the kind “{kind}” on Android and none on iOS. "
                             f"Add it there, or name it in the `kinds` of an item of {unit}.")
        return found + self.look()

    def look(self):
        found, folder = [], "app/src/main/kotlin/com/anpfuel/app/ui/"
        pairs = self.register.data.get("look", {})
        named = {folder + name.partition(" ")[0] + ".kt" for name in pairs} \
            | {"iosApp/Sources/" + name.partition(" ")[0] + ".swift" for name in pairs.values()}
        gone = {path for path in named if not self.tree.exists(path)}
        for path in sorted(gone):
            found.append(f"The design file {path.removeprefix(folder)} does not exist any more. Write its new name into `look` of the register.")
        for android, ios in pairs.items():
            values = []
            if gone & {folder + android.partition(" ")[0] + ".kt", "iosApp/Sources/" + ios.partition(" ")[0] + ".swift"}:
                continue
            for name, start, end in ((android, folder, ".kt"), (ios, "iosApp/Sources/", ".swift")):
                file, _, path = name.partition(" ")
                shared = "iosApp/Sources/AnpFuelShell/DesignSystem.swift"
                values.append(look.value(self.tree.read(start + file + end), path,
                                         self.tree.read(shared) if ios is name and self.tree.exists(shared) else ""))
            if not look.equal(*values):
                found.append(f"The design value {android} is {look.shown(values[0])} and {ios} is {look.shown(values[1])}. "
                             "Make them equal, correct the names in `look` of the register, or record the difference and take the pair out.")
        return found

    def write(self, root):
        rows = {}
        for screen in sorted(self.paths):
            files = self.register.ios_files(self.register.unit(self.paths[screen]))
            rows[screen] = screens.pair(self.kotlin.screen(screen, self.paths[screen])[0], self.swift, files)
        text = ",\n".join(f"  {json.dumps(screen)}: {json.dumps(row)}" for screen, row in rows.items())
        (root / ORDER).write_text(f"{{\n{text}\n}}\n" if rows else "{}\n", encoding="utf-8")
        return rows


class Texts:
    """Differences between the texts of both apps, without the ones that the register already explains."""

    def __init__(self, register):
        tree = register.tree
        self.register = register
        self.resources, self.catalog = texts.android(tree, register.languages), texts.ios(tree)
        # Only the module `app` has resources and composables.
        self.files = {path: tree.read(path) for path in android_files(tree) if path.startswith("app/")}
        reachable = source.reachable_texts(self.files)
        # A manifest or another resource may be the only one that shows a text.
        for path in tree.paths:
            if re.match(r"app/src/main/(AndroidManifest\.xml|res/(xml|layout|values)/)", path):
                reachable |= set(re.findall(r"@(?:string|plurals)/(\w+)", tree.read(path)))
        self.missing = texts.missing(self.resources, self.catalog, reachable)
        self.unequal = texts.unequal(self.resources, self.catalog)
        self.dropped = texts.dropped(self.resources, self.catalog, reachable)

    def explained(self, field):
        return [pattern for item in self.register.items for pattern in item.get(field, [])]

    def left(self, names, field):
        patterns = self.explained(field)
        return [name for name in names if not any(fnmatch.fnmatchcase(name, pattern) for pattern in patterns)]

    def sample(self, name):
        text = self.resources[name].get("pt-BR", self.resources[name].get("en", ""))
        text = text if isinstance(text, str) else texts.words(text)
        return f"{name} (“{text[:60]}{'…' if len(text) > 60 else ''}”)"

    @functools.cached_property
    def users(self):
        """The units that show each text, in the order of their files."""
        found = {}
        for path, text in self.files.items():
            for name in re.findall(r"\bR\.(?:string|plurals)\.(\w+)", text):
                found.setdefault(name, {})[self.register.unit(path)] = True
        return {name: list(units) for name, units in found.items()}

    def used_in(self, unit):
        return {name for name, units in self.users.items() if unit in units}

    def problems(self):
        found = []
        for name in self.left(self.missing, "texts"):
            unit = self.users.get(name, ["?"])[0]
            found.append(f"iOS has no text {self.sample(name)}. Use it there as \"{texts.KEY}{name}\", or: {COMMAND} record {unit} --pending …")
        for name in self.left(self.unequal, "differs"):
            found.append(f"The iOS text {texts.KEY}{name} differs from Android in {', '.join(self.unequal[name])}. "
                         f"Copy it: {COMMAND} texts --write")
        for key in self.left(self.dropped, "ios_texts"):
            found.append(f"iOS still shows {key}, which Android does not use any more. Remove it there too.")
        for field, names, what in (("texts", self.missing, "iOS has it now"), ("differs", self.unequal, "it is equal now"),
                                   ("ios_texts", self.dropped, "iOS or Android changed it")):
            for item in self.register.items:
                for pattern in item.get(field, []):
                    if not fnmatch.filter(names, pattern):
                        found.append(f"The item “{item['what'][:60]}” lists the text {pattern}, but {what}. Take it out of the item.")
        return found


class Change:
    """What an Android change did to one unit."""

    def __init__(self, added, removed, moved):
        self.added, self.removed, self.moved = added, removed, moved

    @property
    def lines(self):
        return source.lines(self.added, self.removed, self.moved)

    @property
    def fingerprint(self):
        return hashlib.sha256("\n".join(self.lines).encode()).hexdigest()[:12]


def renamed_texts(before, after, languages):
    """New resource name -> old name, when only the name changed."""
    old, new = texts.android(before, languages), texts.android(after, languages)
    gone = {json.dumps(old[name], sort_keys=True): name for name in old.keys() - new.keys()}
    return {name: gone[text] for name in new.keys() - old.keys() if (text := json.dumps(new[name], sort_keys=True)) in gone}


def android_changes(register, before, after):
    """{unit: Change} for the units whose content a person could notice."""
    paths = changed(before, after)
    versions = {}
    before.load(path for path in paths if ANDROID.match(path))
    for path in paths:
        if ANDROID.match(path) and (unit := register.unit(path)):
            for side, tree in enumerate((before, after)):
                if tree.exists(path):
                    versions.setdefault(unit, ({}, {}))[side][path] = tree.read(path)
    if any(path.startswith(texts.RESOURCES + "/values") for path in paths) and versions:
        for new, old in renamed_texts(before, after, register.languages).items():
            for _, files in versions.values():
                for path in files:
                    files[path] = re.sub(rf"\b(R\.(?:string|plurals)\.){new}\b", rf"\g<1>{old}", files[path])
    ignored = set().union(*(source.names(old) for old, _ in versions.values())) ^ set().union(*(source.names(new) for _, new in versions.values()))
    found = {unit: Change(*source.changes(old, new, ignored)) for unit, (old, new) in versions.items()}
    forget_moves(found, versions, ignored)
    art = {f"R.{match[1]}.{match[2]}" for path in paths if (match := ART.match(path)) and before.exists(path)}
    if art:
        for path in android_files(after):
            for name in art & set(re.findall(r"\bR\.\w+\.\w+", after.read(path))):
                found.setdefault(register.unit(path), Change(Counter(), Counter(), [])).added[f"art {name[2:]} redrawn"] = 1
    return {unit: change for unit, change in found.items() if unit and change.lines}


def forget_moves(found, versions, ignored):
    """A file or function that went from one unit to another is no difference."""
    for unit, (old, new) in versions.items():
        for part in source.new_parts(old, new, ignored):
            if not part <= found[unit].added:
                continue
            origin = next((other for other, change in found.items() if other != unit and part <= change.removed), None)
            if origin:
                found[unit].added -= part
                found[origin].removed -= part


def ios_changed(register, before, after, unit):
    paths = set(changed(before, after))
    files = [path for path in register.ios_files(unit) if path in paths]
    sides = [{path: tree.read(path) for path in files if tree.exists(path)} for tree in (before, after)]
    return bool(files) and bool(source.difference(*sides))


def gate(register, before, after, shown):
    """(problems, notes) of the Android changes since `before`."""
    problems, notes = [], []
    for unit, change in sorted(android_changes(register, before, after).items()):
        entry = register.units[unit]
        reviewed = entry.get("reviewed", {})
        if "android_only" in entry:
            notes.append(f"{unit}: only for Android")
        elif register.explained_as_a_whole(unit):
            notes.append(f"{unit}: not on iOS, already {register.state(unit)}")
        elif reviewed.get("change") == change.fingerprint:
            notes.append(f"{unit}: recorded as {reviewed['as']}")
        elif ios_changed(register, before, after, unit):
            notes.append(f"{unit}: iOS changed too")
        else:
            rows = sorted(change.lines, key=lambda line: (line[2:].split(" ")[0] not in ("text", "value", "literal", "order", "art"), line[2:]))
            if len(rows) > shown:
                rows = rows[:shown] + [f"… {len(rows) - shown} more (--all)"]
            files = ", ".join(path.rpartition("/")[2] for path in register.ios_files(unit))
            problems.append(f"Android changed {unit} and the iPhone app did not:\n" + "\n".join(f"      {row}" for row in rows)
                            + f"\n    Either change iOS too ({files}),\n    or say what it means for iOS:\n"
                            f"      {COMMAND} record {unit} --pending \"what is missing\" --risk high|medium|low\n"
                            f"      {COMMAND} record {unit} --equivalent \"why iOS already does this\"\n"
                            f"      {COMMAND} record {unit} --different \"what stays different\" --why \"reason\"\n"
                            f"      {COMMAND} record {unit} --not-ios \"reason\"")
    return problems, notes


def base_tree(root, options):
    head = Tree(root, getattr(options, "head", None))
    try:
        point = head.git("merge-base", options.base, head.revision or "HEAD").strip()
    except ValueError as error:
        raise ValueError(f"cannot compare with {options.base}: {error}. Fetch it first (git fetch origin main).") from error
    return Tree(root, point), head


def check(root, options):
    before, after = base_tree(root, options)
    if not options.full and not any(CONCERNS.match(path) for path in changed(before, after)):
        print(f"ios parity: ok, nothing of the two apps changed since {options.base}")
        return 0
    register = Register(Tree(root) if options.head is None or not after.exists(REGISTER) else after)
    problems = []
    if register.tree.revision == after.revision:
        problems += structure(register)
        problems += examples(register)
        problems += Texts(register).problems()
        problems += Screens(register).problems()
    found, notes = gate(register, before, after, 10_000 if options.all else 12)
    problems += found
    for note in notes:
        print(f"  {note}")
    if problems:
        print("\nThe iPhone app must follow this change, or the register must say why not (docs/ios/parity.md):\n")
        for problem in problems:
            print(f"  - {problem}")
        return 1
    print("ios parity: ok, " + summary(register))
    return 0


def summary(register):
    count = Counter(register.state(unit) for unit in register.units)
    return ", ".join(f"{count[state]} {name}" for state, name in (("equivalent", "equivalent"), ("pending", "pending"),
                     ("different", "different on purpose"), ("not applicable", "only for Android")))


def record(root, options):
    before, after = base_tree(root, options)
    register = Register(after)
    unit = options.unit
    if unit not in register.units:
        raise ValueError(f"there is no unit {unit}. Units: {', '.join(sorted(register.units))}")
    state, what = next((state, text) for state in ("equivalent", "pending", "different", "not_ios") if (text := getattr(options, state)) is not None)
    if not what.strip() or state == "different" and not (options.why or "").strip():
        raise ValueError("a reason is needed, in a few words that another person understands")
    if state == "pending" and not options.risk:
        raise ValueError("--pending needs --risk high, medium or low: what the user of the iPhone loses")
    changes = android_changes(register, before, after)
    change = changes.get(unit)
    for name in register.units.keys() - changes.keys():
        register.units[name].pop("reviewed", None)  # main has that change by now
    found = Texts(register)
    used = found.used_in(unit)
    lacking = [name for name in found.left(found.missing, "texts") if name in used]
    unequal = [name for name in found.left(found.unequal, "differs") if name in used]
    if not change and not lacking and not unequal:
        raise ValueError(f"Android did not change {unit} since {options.base}: nothing to record")
    if state != "equivalent" and (state != "not_ios" or lacking):
        item = next((item for item in register.items if item["unit"] == unit and item["what"] == what.strip()), None)
        if item is None:
            item = {"unit": unit, "state": {"not_ios": "not applicable"}.get(state, state), "what": what.strip()}
            register.items.append(item)
        if state == "pending":
            item |= {"risk": options.risk, "since": options.since or after.git("rev-parse", "--short=9", "HEAD").strip()}
        else:
            item["why"] = (options.why or what).strip()
        for field, names in (("texts", lacking), ("differs", unequal)):
            if names:
                item[field] = sorted(set(item.get(field, [])) | set(names))
        register.items.sort(key=lambda row: (list(register.units).index(row["unit"]), STATES.index(row["state"])))
    if change:
        register.units[unit]["reviewed"] = {"change": change.fingerprint, "as": {"not_ios": "not for iOS"}.get(state, state), "why": what.strip()}
    register.save(root)
    print(f"{unit}: recorded in {REGISTER}")
    return 0


def pending(root, options):
    register = Register(Tree(root))
    rows = [item for item in register.items if item["state"] == "pending"]
    print(f"# What the iPhone app still lacks\n\n{len(rows)} items. {summary(register).capitalize()}.")
    for risk in RISKS:
        chosen = [item for item in rows if item["risk"] == risk]
        if chosen:
            print(f"\n## {risk.capitalize()} effect on the user\n\n| Unit | Missing | Since |\n|---|---|---|")
            for item in chosen:
                print(f"| {item['unit']} | {item['what']} | {item['since']} |")
    return 0


def copy_texts(root, options):
    found = Texts(Register(Tree(root)))
    names = found.left(found.unequal, "differs")
    for name in names:
        print(f"{texts.KEY}{name}: {', '.join(found.unequal[name])}")
    new = texts.lacking(found.register.tree, found.catalog, found.resources)
    for name in new:
        print(f"{texts.KEY}{name}: Swift uses it and the catalog does not have it")
    names += new
    if names and options.write:
        texts.copy(root, found.resources, names)
        print(f"{len(names)} copied from Android")
        return 0
    return 1 if names else 0


def order(root, options):
    found = Screens(Register(Tree(root)))
    if options.write:
        rows = found.write(root)
        print(f"{len(rows)} screens, {sum(len(row['texts']) for row in rows.values())} texts in the same order")
        return 0
    problems = found.problems()
    print("\n".join(problems) or "the order of every screen agrees")
    return 1 if problems else 0


def main(arguments):
    parser = argparse.ArgumentParser(prog=COMMAND, description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[2], help=argparse.SUPPRESS)
    commands = parser.add_subparsers(dest="command", required=True)
    base = {"default": os.environ.get("PARITY_BASE", "origin/main"), "help": "compare with this revision (default: %(default)s)"}
    one = commands.add_parser("check")
    one.add_argument("--base", **base)
    one.add_argument("--head", help="check this revision instead of the files on the disk")
    one.add_argument("--all", action="store_true", help="show every difference")
    one.add_argument("--full", action="store_true", help="read both apps even if nothing of them changed")
    one = commands.add_parser("record")
    one.add_argument("unit")
    one.add_argument("--base", **base)
    choice = one.add_mutually_exclusive_group(required=True)
    choice.add_argument("--equivalent", metavar="WHY", help="iOS already behaves like this")
    choice.add_argument("--pending", metavar="WHAT", help="iOS must follow later")
    choice.add_argument("--different", metavar="WHAT", help="iOS stays different on purpose; give --why")
    choice.add_argument("--not-ios", metavar="WHY", help="the change does not concern iOS")
    one.add_argument("--risk", choices=RISKS)
    one.add_argument("--why")
    one.add_argument("--since", metavar="COMMIT")
    commands.add_parser("pending")
    one = commands.add_parser("texts")
    one.add_argument("--write", action="store_true")
    one = commands.add_parser("order")
    one.add_argument("--write", action="store_true")
    commands.add_parser("status")
    options = parser.parse_args(arguments)
    try:
        return {"check": check, "record": record, "pending": pending, "texts": copy_texts, "order": order,
                "status": lambda root, _: print(summary(Register(Tree(root)))) or 0}[options.command](options.root, options)
    except ValueError as error:
        print(f"ERROR: {error}", file=sys.stderr)
        return 1
