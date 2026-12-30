"""The texts of both apps: Android resources, iOS String Catalogs and what differs between them (B-BR-PARITY-03)."""
import json
import re
import xml.etree.ElementTree as ElementTree
from collections import defaultdict

RESOURCES = "app/src/main/res"
CATALOGS = ("iosApp/Sources/AnpFuelShell/Localizable.xcstrings", "iosApp/Sources/AnpFuelCore/Resources/Localizable.xcstrings")
KEY = "android."
NUMBER = re.compile(r"%(\d+\$)?(lld|@)")


def plain(text):
    """An Android resource as the String Catalog writes it."""
    text = text.strip()
    if len(text) > 1 and text[0] == text[-1] == '"':
        text = text[1:-1]
    else:
        text = re.sub(r"\s*\n\s*", " ", text)
    text = re.sub(r"\\u([0-9a-fA-F]{4})", lambda m: chr(int(m[1], 16)), text)
    text = re.sub(r"\\(.)", lambda m: {"n": "\n", "t": "\t"}.get(m[1], m[1]), text)
    # Java groups the digits with a comma in the format; Swift has no such flag and groups the number itself.
    return re.sub(r"%(\d+\$)?(s|,?d)", lambda m: "%" + (m[1] or "") + ("@" if m[2] == "s" else "lld"), text)


def android(tree, languages):
    """{name: {language: text or {quantity: text}}}"""
    found = defaultdict(dict)
    tree.load(tree.files(f"{RESOURCES}/values"))
    for language, folder in languages.items():
        for path in tree.files(f"{RESOURCES}/{folder}/"):
            if not path.endswith(".xml"):
                continue
            for node in ElementTree.fromstring(tree.read(path).encode()):
                if node.tag == "string":
                    found[node.get("name")][language] = plain("".join(node.itertext()))
                elif node.tag == "plurals":
                    found[node.get("name")][language] = {i.get("quantity"): plain("".join(i.itertext())) for i in node}
    return dict(found)


def value(node):
    node = node.get("substitutions", {}).get("count", node)
    if "stringUnit" in node:
        return node["stringUnit"]["value"]
    return {quantity: value(part) for quantity, part in next(iter(node["variations"].values())).items()}


def node(text):
    if isinstance(text, str):
        return {"stringUnit": {"state": "translated", "value": text}}
    forms = {"variations": {"plural": {quantity: node(part) for quantity, part in text.items()}}}
    if any(NUMBER.search(part) for part in text.values()):
        return forms
    # Words without their number, "point" or "points": Xcode has to be told what they count.
    return node("%#@count@") | {"substitutions": {"count": {"argNum": 1, "formatSpecifier": "lld", **forms}}}


def ios(tree):
    """{key: {language: text}} of both catalogs."""
    found = {}
    for path in CATALOGS:
        if tree.exists(path):
            for key, entry in json.loads(tree.read(path))["strings"].items():
                found[key] = {language: value(part) for language, part in entry.get("localizations", {}).items()}
    return found


def words(text):
    """A text without its placeholders, case and final point, to compare a text that iOS keeps under its own key."""
    if isinstance(text, dict):
        text = text.get("other") or next(iter(text.values()))
    return re.sub(r"[\s.…:]+$", "", re.sub(r"%(\d+\$)?(@|lld|ld|d|\.\d+f)", "%", text)).casefold().strip()


def missing(resources, catalog, reachable):
    """Android texts that a person can see and iOS does not have, under the same name or with the same words."""
    same = {words(entry.get("pt-BR", "")) for entry in catalog.values()} | {words(entry.get("en", "")) for entry in catalog.values()}
    return sorted(name for name in reachable & resources.keys()
                  if KEY + name not in catalog and not {words(resources[name][x]) for x in ("pt-BR", "en") if x in resources[name]} & same)


def places(text):
    """A text with every placeholder of one kind: Swift often passes a number that it already formatted."""
    if isinstance(text, dict):
        return {quantity: places(part) for quantity, part in text.items()}
    return text and NUMBER.sub(r"%\1@", text)


def without_zero(entry, text):
    """Android has no form for zero in most languages. iOS may add one with the words of "other"."""
    if isinstance(entry, dict) and isinstance(text, dict) and "zero" not in text and entry.get("zero") == entry.get("other"):
        return {quantity: part for quantity, part in entry.items() if quantity != "zero"}
    return entry


def renewed(before, text):
    """The Android text for the catalog, with the form for zero that iOS had."""
    kept = value(before) if before else None
    if isinstance(kept, dict) and "zero" in kept and isinstance(text, dict) and "other" in text:
        return {"zero": text["other"], **text}
    return text


def unequal(resources, catalog):
    """{name: languages} of the iOS copies that no longer hold the Android text."""
    found = {}
    for key, entry in catalog.items():
        name = key.removeprefix(KEY)
        if key.startswith(KEY) and name in resources:
            languages = [x for x, text in resources[name].items() if places(without_zero(entry.get(x), text)) != places(text)]
            if languages:
                found[name] = languages
    return found


def dropped(resources, catalog, used):
    """iOS copies of a text that Android deleted or no longer uses."""
    shown = resources.keys() & used
    return sorted(key for key in catalog if key.startswith(KEY) and key.removeprefix(KEY) not in shown)


def lacking(tree, catalog, resources):
    """Android texts that Swift already uses and no catalog holds yet."""
    used = set()
    for path in tree.files("iosApp/Sources/"):
        if path.endswith(".swift"):
            used |= set(re.findall(rf'"{re.escape(KEY)}(\w+)"', tree.read(path)))
    return sorted(name for name in used & resources.keys() if KEY + name not in catalog)


def copy(root, resources, names):
    """Write the Android text again under each name that a catalog has, and add the names that Swift uses and none has."""
    files = {root / path: json.loads((root / path).read_text(encoding="utf-8")) for path in CATALOGS if (root / path).exists()}
    for file, catalog in files.items():
        strings, folder = catalog["strings"], file.relative_to(root / "iosApp/Sources").parts[0]
        source = "\n".join(path.read_text(encoding="utf-8") for path in (root / "iosApp/Sources" / folder).rglob("*.swift"))
        chosen = [name for name in names if KEY + name in strings or f'"{KEY}{name}"' in source]
        for name in chosen:
            if KEY + name not in strings:
                before = [key for key in strings if key.startswith(KEY) and key < KEY + name]
                rows = list(strings.items())
                rows.insert(list(strings).index(max(before)) + 1 if before else 0, (KEY + name, {"extractionState": "manual", "localizations": {}}))
                strings.clear()
                strings.update(rows)
            localizations = strings[KEY + name]["localizations"]
            localizations.update({x: node(renewed(localizations.get(x), text)) for x, text in resources[name].items()})
        if chosen:
            file.write_text(json.dumps(catalog, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
