"""Match official municipal labels to IBGE codes without the importer's spelling list."""

import json
import re
from collections import defaultdict
from difflib import SequenceMatcher
from pathlib import Path

from market_audit.report import Problem
from market_audit.workbook import UNPLACED, fold

IBGE = (
    Path(__file__).resolve().parents[3]
    / "backend/internal/platform/municipalities/ibge-municipalities.json"
)
EXACT = "IBGE name"
LAST = "only code left in the UF"
COUNTS = "only code with these counts"


class Geography:
    def __init__(self, path=IBGE):
        try:
            data = json.loads(Path(path).read_bytes())
            self.uf = {code: city["u"] for code, city in data.items()}
            self.name = {code: city["n"] for code, city in data.items()}
        except (OSError, ValueError, KeyError, TypeError) as exc:
            raise Problem("invalid-geography", "geography") from exc
        self.states = set(self.uf.values())
        self.exact = {}
        for code, uf in self.uf.items():
            self.exact.setdefault((uf, fold(self.name[code])), []).append(code)

    def expected(self):
        return set(self.uf) | self.states | {"BR"}


SMALL = {"DE", "DA", "DO", "DAS", "DOS", "E", "NO", "NA", "NOS", "NAS", "DEL"}
ROMAN = re.compile(r"(?=..)X{0,3}(IX|IV|V?I{0,3})")


def styled(name, official):
    """Whether a published name writes Roman numbers and small words as usual."""
    pairs = list(zip(re.split(r"[ -]", name), re.split(r"[ -]", official)))
    return all(
        word == source
        if ROMAN.fullmatch(source)
        else source not in SMALL or word.islower()
        for word, source in pairs[1:]
    )


def likeness(a, b):
    return round(SequenceMatcher(None, fold(a), fold(b)).ratio(), 2)


class Matching:
    """The rows of one official table by code, with the reason of each match."""

    def __init__(self):
        self.rows = {}
        self.residual = {}
        self.unresolved = []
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
        if evidence != EXACT:
            self.spellings[code] = {
                "code": code,
                "uf": geography.uf[code],
                "label": label,
                "ibge": geography.name[code],
                "evidence": evidence,
                "similarity": likeness(label, geography.name[code]),
            }


def match(lines, geography, candidates, total):
    """Resolve (uf, label, value) rows.

    `candidates` gives, for a code, the count that the edition publishes, or
    None. It is used only for labels that are not an IBGE name, and only when
    the count leaves a single possibility. `total` reads the count of a value.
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
        if len(labels) > 1:
            by_count, same = defaultdict(list), defaultdict(int)
            for code in free:
                by_count[candidates[code]].append(code)
            for _, value in labels:
                same[total(value)] += 1
            rest = []
            for label, value in labels:
                codes = by_count[total(value)]
                if len(codes) == 1 and same[total(value)] == 1:
                    result.add(codes[0], label, value, COUNTS, geography)
                    free.discard(codes[0])
                else:
                    rest.append((label, value))
            labels = rest
        if len(labels) == 1 and len(free) == 1:
            result.add(free.pop(), *labels[0], LAST, geography)
        else:
            result.unresolved += [(uf, *item) for item in labels]
    return result
