#!/usr/bin/env python3
"""The register of business rules: what proves each one, and where the code is.

`contracts/rules/*.json` has one row for every rule that the documents define.
A row says what kind of rule it is and what holds it: a Lean proof whose cases
the product replays, a test, or nothing yet. A line that is no rule says so.

  sync     add the rules that are new in the documents, as open, and rewrite
           contracts/lean/Abastevo/All.lean
  check    fail when a row claims something that is not there; name new rules
           (`check B-BR-FOR BR-MONEY` shows only those files)
  report   count the rules by family, kind and state
  audit F  compare the proved rows with the audit that Lean wrote to file F

Rule: docs/architecture/rule-contracts.md. Needs no Lean and no network.
"""
import collections
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
RULES = ROOT / "contracts/rules"
LEAN = ROOT / "contracts/lean"
CASES = ROOT / "contracts/testdata/lean"

# The families of rules. Use cases, decisions, tasks, screens and sources have
# identifiers of the same shape and are not rules.
FAMILY = r"(?:B-BR(?:-[A-Z][A-Z0-9]*){0,2}|BR(?:-[A-Z]+)?|BO|ADM|CTB|ENT|EXP|DEF|COR|VAL|IND|R-ARCH)"
ID = re.compile(rf"(?<![A-Za-z0-9-]){FAMILY}-\d{{1,3}}[a-z]?(?![0-9A-Za-z])")
DEFINITION = re.compile(rf"^\s*(?:(?:[-*]|\d+\.|\||\#{{1,6}})\s+)?(\*\*|`)?({FAMILY}-\d{{1,3}}[a-z]?)(?![0-9A-Za-z])(.*)$")

KINDS = {
    "logic": "a decision over values: it can be modelled and proved",
    "data": "held by the database, a transaction or a lock",
    "interface": "text, layout, reading order or what a screen shows",
    "operation": "how the service is run, released, documented or licensed",
}
STATES = {
    "proved": "a Lean theorem, and its cases run against the code",
    "tested": "a test of the product fails when the rule breaks",
    "open": "nothing in the register holds it yet",
    "statement": "no rule: a number, a scope, a gate or a record that nothing could test",
}
FIELDS = {"rule", "title", "doc", "kind", "state", "code", "tests", "models", "note"}


def documents():
    return sorted((ROOT / "docs").rglob("*.md"))


def definitions():
    """Rule -> (score, document, title). The best line of all documents wins."""
    best, mentioned = {}, collections.defaultdict(set)
    for path in documents():
        name = str(path.relative_to(ROOT))
        for line in path.read_text(encoding="utf-8").splitlines():
            for match in ID.finditer(line):
                mentioned[match.group(0)].add(name)
            match = DEFINITION.match(line)
            if not match:
                continue
            mark, rule, rest = match.groups()
            lead = line.strip()[0]
            score = 3 if mark or lead == "#" else 2 if lead == "|" else 1 if lead in "-*" or rest[:2] == " (" or rest[:1] == ":" else 0
            title = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", rest)
            title = re.sub(r"[*`|]", " ", title).strip(" .:—·-–")
            title = re.split(r"(?<=[a-z0-9)])[.:](?:\s|$)|\s{2,}", title)[0].strip()[:140]
            if score and score > best.get(rule, (0,))[0]:
                best[rule] = (score, name, title)
    return best, mentioned


def family(rule):
    return re.sub(r"-\d{1,3}[a-z]?$", "", rule)


def shelf(rule):
    """The file of a rule. Small families that share a word share a file; the
    company rules are many, so they go by hundreds."""
    name = family(rule)
    if name == "B-BR-EMP":
        return f"B-BR-EMP-{int(rule.rsplit('-', 1)[1].rstrip('abcdefgh')) // 100 * 100:03d}.json"
    if name.startswith("B-BR-"):
        return f"B-BR-{re.match('[A-Z]+', name[5:]).group(0)}.json"
    return f"{name}.json"


def order(rule):
    return family(rule), int(re.search(r"(\d+)[a-z]?$", rule).group(1)), rule


def load():
    rows, problems = {}, []
    for path in sorted(RULES.glob("*.json")):
        for row in json.loads(path.read_text(encoding="utf-8")):
            rule = row.get("rule", "?")
            if rule in rows:
                problems.append(f"{rule}: two rows")
            if shelf(rule) != path.name:
                problems.append(f"{rule}: belongs in {shelf(rule)}, not {path.name}")
            rows[rule] = row
    return rows, problems


def save(rows):
    shelves = collections.defaultdict(list)
    for rule in sorted(rows, key=order):
        shelves[shelf(rule)].append(rows[rule])
    RULES.mkdir(parents=True, exist_ok=True)
    for path in RULES.glob("*.json"):
        if path.name not in shelves:
            path.unlink()
    for name, content in shelves.items():
        lines = ",\n".join(json.dumps(row, ensure_ascii=False) for row in content)
        (RULES / name).write_text(f"[\n{lines}\n]\n", encoding="utf-8")


def lean_files():
    return sorted((LEAN / "Abastevo/Rules").rglob("*.lean"))


def lean_index():
    modules, spaces = [], []
    for path in lean_files():
        modules.append("Abastevo.Rules." + ".".join(path.relative_to(LEAN / "Abastevo/Rules").with_suffix("").parts))
        text = path.read_text(encoding="utf-8")
        space = re.search(r"^namespace Abastevo\.(\S+)", text, re.M)
        if space and re.search(r"^def vectors\b", text, re.M):
            spaces.append(space.group(1))
    imports = "\n".join(f"import {name}" for name in modules)
    joined = " ++\n  ".join(f"{space}.vectors" for space in spaces) or "[]"
    return (f"{imports}\n\n-- Written by scripts/rule_contracts.py sync. Do not edit.\n"
            f"namespace Abastevo\ndef allVectors : List Vectors :=\n  {joined}\nend Abastevo\n")


def marked():
    """Rule -> the Lean files that mark a theorem with it."""
    found = collections.defaultdict(set)
    for path in lean_files():
        for block in re.findall(r"@\[rule ([^\]]*)\]", path.read_text(encoding="utf-8")):
            for rule in re.findall(r'"([^"]+)"', block):
                found[rule].add(str(path.relative_to(ROOT)))
    return found


def missing(reference, cache):
    """A reference is `path` or `path#name`; the name must be in the file."""
    path, _, name = reference.partition("#")
    if path not in cache:
        file = ROOT / path
        cache[path] = file.read_text(encoding="utf-8", errors="replace") if file.is_file() else None
    if cache[path] is None:
        return f"{path} does not exist"
    if name and name not in cache[path]:
        return f"{path} has no {name}"
    return ""


def check(*shelves):
    """With shelves, such as B-BR-FOR, only their problems are shown."""
    rows, problems = load()
    defined, mentioned = definitions()
    proofs, cache = marked(), {}
    for rule, row in rows.items():
        say = lambda text: problems.append(f"{rule}: {text}")  # noqa: E731
        if set(row) != FIELDS:
            say(f"fields {sorted(set(row) ^ FIELDS)} are missing or unknown")
            continue
        if rule not in mentioned:
            say("no document names it any more; remove the row")
        if row["kind"] not in KINDS or row["state"] not in STATES:
            say(f"unknown kind or state: {row['kind']}, {row['state']}")
        for reference in row["code"] + row["tests"]:
            if reason := missing(reference, cache):
                say(reason)
        if row["state"] == "statement":
            if not row["note"].strip():
                say("a statement needs a note with its reason")
            if row["code"] or row["tests"] or row["models"]:
                say("a statement has no code, test or model: such a row is a rule")
            if row["kind"] != "operation":
                say("only an operation row can be a statement: a decision, data or a screen can be tested")
        elif row["state"] != "open" and not row["tests"]:
            say(f"{row['state']} without a test")
        if row["state"] == "proved":
            if rule not in proofs:
                say("proved, but no theorem carries it")
            if not row["models"] or not row["code"]:
                say("proved without the model or the code that it is compared with")
            for model in row["models"]:
                if not (CASES / f"{model}.json").is_file():
                    say(f"the model {model} has no cases")
                elif not any(f'"{model}"' in (cache.get(test.partition("#")[0]) or "") for test in row["tests"]):
                    say(f"none of its tests replays {model}")
        elif rule in proofs:
            say("a theorem carries it, but the row does not say proved")
    for rule in proofs:
        if rule not in rows:
            problems.append(f"{rule}: a theorem names a rule that is not registered")
    index = LEAN / "Abastevo/All.lean"
    if index.read_text(encoding="utf-8") != lean_index():
        problems.append("contracts/lean/Abastevo/All.lean is old: run sync")
    new = sorted(set(defined) - set(rows), key=order)
    if new:
        print(f"{len(new)} rules are new in the documents and not registered yet (run sync): {', '.join(new[:12])}"
              + (" …" if len(new) > 12 else ""))
    if shelves:
        problems = [problem for problem in problems if ID.match(problem) and shelf(problem.split(":")[0])[:-5] in shelves]
    for problem in problems:
        print(f"ERROR {problem}", file=sys.stderr)
    if not problems:
        states = collections.Counter(r["state"] for r in rows.values())
        apart = states.pop("statement", 0)
        print(f"{states.total()} rules registered; " + ", ".join(f"{count} {state}" for state, count in sorted(states.items()))
              + (f"; {apart} lines that are no rule" if apart else ""))
    return 1 if problems else 0


def sync():
    rows, _ = load()
    defined, mentioned = definitions()
    for rule in mentioned:
        if rule in rows:
            continue
        _, document, title = defined.get(rule, (0, sorted(mentioned[rule])[0], ""))
        rows[rule] = {"rule": rule, "title": title, "doc": document, "kind": "logic", "state": "open",
                      "code": [], "tests": [], "models": [],
                      "note": "" if rule in defined else "named, but no document defines it"}
    save(rows)
    (LEAN / "Abastevo/All.lean").write_text(lean_index(), encoding="utf-8")
    print(f"{len(rows)} rules")
    return 0


def report():
    rows, _ = load()
    table = collections.defaultdict(collections.Counter)
    for rule, row in rows.items():
        for key in (family(rule), "TOTAL"):
            table[key][row["state"]] += 1
            if row["state"] != "statement":
                table[key][row["kind"]] += 1
    print(f"{'family':<20}" + "".join(f"{name:>11}" for name in [*STATES, *KINDS]))
    for name in sorted(table, key=lambda key: (key == "TOTAL", key)):
        print(f"{name:<20}" + "".join(f"{table[name][column]:>11}" for column in [*STATES, *KINDS]))
    return 0


def audit(path):
    rows, _ = load()
    proved = {rule for rule, row in rows.items() if row["state"] == "proved"}
    lean = {entry["rule"] for entry in json.loads(pathlib.Path(path).read_text(encoding="utf-8"))}
    for rule in sorted(proved ^ lean, key=order):
        print(f"ERROR {rule}: " + ("Lean has no proof" if rule in proved else "proved in Lean, not in the register"), file=sys.stderr)
    return 1 if proved ^ lean else 0


if __name__ == "__main__":
    commands = {"sync": sync, "check": check, "report": report, "audit": audit}
    if len(sys.argv) < 2 or sys.argv[1] not in commands:
        sys.exit(__doc__)
    sys.exit(commands[sys.argv[1]](*sys.argv[2:]))
