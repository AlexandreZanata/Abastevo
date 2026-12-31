"""Match official municipal labels to IBGE codes without the importer's spelling list."""

import re
from collections import defaultdict
from difflib import SequenceMatcher
from itertools import permutations
from pathlib import Path

from market_audit.edition import bounded, parse
from market_audit.report import Problem
from market_audit.workbook import STATES, UNPLACED, fold

IBGE = (
    Path(__file__).resolve().parents[3]
    / "backend/internal/platform/municipalities/ibge-municipalities.json"
)
LIMIT = 4 << 20
EXACT = "IBGE name"
LAST = "only code left in the UF"
COUNTS = "only code with these counts"


class Geography:
    def __init__(self, path=IBGE):
        try:
            data = parse(bounded(Path(path), LIMIT, "invalid-geography", "geography"))
            self.uf = {code: city["u"] for code, city in data.items()}
            self.name = {code: city["n"] for code, city in data.items()}
            good = data and all(
                re.fullmatch("[0-9]{7}", code)
                and uf in STATES
                and fold(self.name[code])
                for code, uf in self.uf.items()
            )
        except (ValueError, KeyError, TypeError, AttributeError) as exc:
            raise Problem("invalid-geography", "geography") from exc
        if not good:
            raise Problem("invalid-geography", "geography")
        self.states = set(self.uf.values())
        self.exact = {}
        for code, uf in self.uf.items():
            self.exact.setdefault((uf, fold(self.name[code])), []).append(code)

    def expected(self):
        return set(self.uf) | self.states | {"BR"}


SMALL = {"DE", "DA", "DO", "DAS", "DOS", "E", "NO", "NA", "NOS", "NAS", "DEL"}
ROMAN = re.compile(r"(?=..)X{0,3}(IX|IV|V?I{0,3})")


def styled(name, official):
    """How a published name is written: "" as usual, "small" or "capitals".

    "small" is a Roman number in small letters or a preposition in capitals.
    "capitals" is any other word without one capital at its start.
    """
    worst = ""
    pairs = zip(re.split(r"[ -]", name), re.split(r"[ -]", official))
    for number, (word, source) in enumerate(pairs):
        if number and ROMAN.fullmatch(source):
            good = word == source
        elif number and source in SMALL:
            good = word.islower()
        else:
            parts = [v for v in re.sub("^[dD]'", "", word).split("'") if v]
            if not all(v[0].isupper() and v[1:] == v[1:].lower() for v in parts):
                return "capitals"
            continue
        worst = worst if good else "small"
    return worst


def likeness(a, b):
    return round(SequenceMatcher(None, fold(a), fold(b)).ratio(), 2)


class Matching:
    """The rows of one official table by code, with the reason of each match."""

    def __init__(self):
        self.rows = {}
        self.labels = {}
        self.residual = {}
        self.unresolved = []
        self.ambiguous = []  # labels that more than one place could have
        self.doubtful = set()  # and those places
        self.repeated = []
        self.spellings = {}

    def crossed(self):
        """Pairs of unusual labels that would read better with their codes exchanged.

        A match by count follows the edition, so an edition with two exchanged
        places would confirm itself. The spelling is the independent witness.
        """
        found = {}
        items = sorted(self.spellings.values(), key=lambda s: s["code"])
        for i, a in enumerate(items):
            for b in items[i + 1 :]:
                if a["uf"] == b["uf"]:
                    now = a["similarity"] + b["similarity"]
                    other = likeness(a["label"], b["ibge"]) + likeness(
                        b["label"], a["ibge"]
                    )
                    if other > now:
                        found[a["code"]], found[b["code"]] = a, b
        return list(found.values())

    def add(self, code, label, value, evidence, geography):
        self.rows[code] = value
        self.labels[code] = label
        if evidence != EXACT:
            self.spellings[code] = {
                "code": code,
                "uf": geography.uf[code],
                "label": label,
                "ibge": geography.name[code],
                "evidence": evidence,
                "similarity": likeness(label, geography.name[code]),
            }


def tied(uf, group, codes, known, geography):
    """Pairs for labels with one count, or None when the evidence is not enough."""
    if len(codes) == 1:
        return [(codes[0], group[0])]
    found = [known.get((uf, fold(label))) for label, _ in group]
    if sorted(map(str, found)) == codes:
        return list(zip(found, group))
    if all(value == group[0][1] for _, value in group):
        # Every row is equal, so any order gives the same table.
        def fit(order):
            pairs = zip(order, group)
            return sum(likeness(label, geography.name[c]) for c, (label, _) in pairs)

        orders = permutations(codes) if len(codes) < 5 else [codes]
        return list(zip(max(orders, key=fit), group))
    return None


def match(lines, geography, candidates, total, known=None):
    """Resolve (uf, label, value) rows.

    `candidates` gives, for a code, the count that the edition publishes, or
    None. It is used only for labels that are not an IBGE name, and only when
    the count leaves a single possibility. `total` reads the count of a value.
    `known` gives the code that a label had in another month. It only decides
    between places with the same count.
    """
    result = Matching()
    seen, left = set(), defaultdict(list)
    for uf, label, value in lines:
        key = uf, fold(label)
        if key in seen:
            result.repeated.append((uf, label))
            continue
        seen.add(key)
        codes = geography.exact.get(key, ())
        if len(codes) == 1:
            result.add(codes[0], label, value, EXACT, geography)
        elif key[1] == UNPLACED:
            result.residual[uf] = value
        else:
            left[uf].append((label, value))
    for uf, labels in left.items():
        free = {
            code
            for code, state in geography.uf.items()
            if state == uf
            and code not in result.rows
            and candidates.get(code) is not None
        }
        if len(labels) > 1 or len(free) > 1:
            by_count, same = defaultdict(list), defaultdict(list)
            for code in sorted(free):
                by_count[candidates[code]].append(code)
            for label, value in labels:
                same[total(value)].append((label, value))
            labels = []
            for count, group in same.items():
                codes = by_count[count]
                if len(codes) == len(group):
                    pairs = tied(uf, group, codes, known or {}, geography)
                    for code, item in pairs or ():
                        result.add(code, *item, COUNTS, geography)
                    if not pairs:
                        result.ambiguous += [(uf, *item) for item in group]
                        result.doubtful |= set(codes)
                    free -= set(codes)
                else:
                    labels += group
        if len(labels) == 1 and len(free) == 1:
            result.add(free.pop(), *labels[0], LAST, geography)
        else:
            result.unresolved += [(uf, *item) for item in labels]
    return result
