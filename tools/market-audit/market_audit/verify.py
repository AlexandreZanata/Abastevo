"""BUC-MARKET-AUDIT-VERIFY: one edition against itself and the official controls."""

import re
import unicodedata
from collections import Counter, defaultdict
from itertools import pairwise

from market_audit import renavam, workbook
from market_audit.edition import SHA, stamp
from market_audit.places import Geography, match, styled
from market_audit.report import Report
from market_audit.workbook import Unreadable, fold

TYPES = 21
LISTED = 10
OFFICIAL = {
    "models": "https://dados.transportes.gov.br/dataset/",
    "city": "https://www.gov.br/transportes/",
    "state": "https://www.gov.br/transportes/",
    "models-control": "https://www.gov.br/transportes/",
}
MISSING_LABELS = {"SEMINFORMACAO", "NAOIDENTIFICADO", "NAOSEAPLICA", "NAOINFORMADO", ""}
# A change of one fifth in one month, and of 100 vehicles for a national type,
# is only a reason to look again. It never proves an error.
JUMP = 5
FLOOR = 100
STEP = 20  # the fleet of a UF or of Brazil: one twentieth in one month
APART = 100  # the two bases of a UF or of Brazil: one hundredth of the fleet


def usual(char):
    """Characters that a reader can see and tell apart in an official label."""
    if " " <= char <= "~" or char in "ªº":
        return True
    return unicodedata.category(char)[0] == "L" and unicodedata.name(
        char, ""
    ).startswith("LATIN")


def natural(value):
    return type(value) is int and 0 <= value < 2**53


def close(share, count, total):
    """The edition rounds a percentage to eight decimal places."""
    if not total:
        return share is None
    return isinstance(share, (int, float)) and abs(share - count * 100 / total) < 6e-9


def names_period(url, month):
    """A file name carries its month and year. Publishers drop the cedilla."""
    name = fold(unicodedata.normalize("NFKD", url.rpartition("/@@")[0] or url))
    word = workbook.MONTHS[int(month[5:]) - 1]
    words = (word, "MARO") if word == "MARCO" else (word,)
    return any(w in name for w in words) and month[:4] in name


class Verifier:
    def __init__(self, edition, sources, geography, *, deep=False, expected=()):
        self.edition = edition
        self.sources = sources
        self.geography = geography
        self.deep = deep
        self.expected = dict(expected)
        self.places = edition.places
        self.report = Report(
            "verify",
            {
                "sources": "read again" if sources else "not requested",
                "renavamRows": "read again" if deep else "not requested",
            },
        )
        self.types = []
        self.months = {m: {"month": m} for m in edition.months}
        self.spellings = {}
        self.residuals = {}
        self.titles = defaultdict(dict)
        self.notes = {}
        self.previous = None  # month, rows by code
        self.national = None  # month, counts by type

    def run(self):
        report, edition = self.report, self.edition
        report.subject = edition.subject()
        report.check("edition-digest")
        if not edition.intact:
            report.row("edition-digest", "archive-digest", month=edition.month)
            return report
        self.identity()
        if not self.shape():
            return report
        self.arithmetic()
        self.hierarchy()
        self.rankings()
        self.names()
        self.bases()
        self.repeated()
        self.series()
        if self.sources:
            self.official()
        self.summary()
        return report

    # The edition alone.

    def identity(self):
        report, edition = self.report, self.edition
        manifest = {k: v for k, v in edition.manifest.items() if k != "sha256"}
        report.check("edition-metadata")
        if edition.metadata != manifest:
            report.row("edition-metadata", "metadata-differs", month=edition.month)
        report.check("source-identity", len(edition.sources))
        seen = Counter((s["month"], s["kind"]) for s in edition.sources)
        for (month, kind), n in seen.items():
            if n > 1:
                report.row(
                    "source-identity", "repeated-source", month=month, source=kind
                )
            if month not in edition.months:
                report.row(
                    "source-identity", "source-outside-window", month=month, source=kind
                )
        digests, addresses = defaultdict(list), defaultdict(list)
        for s in edition.sources:
            where = {"month": s["month"], "source": s["kind"]}
            digests[s["sha256"]].append(where)
            addresses[s["url"]].append(where)
            if not SHA.fullmatch(s["sha256"]):
                report.row("source-identity", "invalid-digest", **where)
            if not s["url"].startswith(OFFICIAL[s["kind"]]) or re.search(
                r"[?#\\\s]|\.\.", s["url"]
            ):
                report.row("source-identity", "unofficial-address", **where)
            elif not names_period(s["url"], s["month"]):
                report.row(
                    "source-identity", "address-names-no-period", "review", **where
                )
            if s.get("id") and s["id"] not in s["url"]:
                report.row("source-identity", "id-not-in-address", **where)
        for label, groups in (
            ("one-file-two-periods", digests),
            ("one-address-two-files", addresses),
        ):
            for uses in groups.values():
                for where in uses[1:]:
                    report.row("source-identity", label, **where)
        report.check("calendar-coverage", len(edition.months))
        for month in edition.months:
            pair = [k for k in ("city", "state") if edition.source(month, k)]
            if len(pair) == 1:
                report.row("calendar-coverage", "incomplete-pair", month=month)
            elif not pair:
                label = "missing-current" if month == edition.month else "missing-month"
                status = "divergence" if month == edition.month else "review"
                report.row("calendar-coverage", label, status, month=month)
        for kind in ("models", "models-control"):
            if not edition.source(edition.month, kind):
                report.row(
                    "calendar-coverage",
                    "missing-current",
                    month=edition.month,
                    source=kind,
                )

    def shape(self):
        """Stop before arithmetic when a place cannot be interpreted at all."""
        report, edition = self.report, self.edition
        expected = self.geography.expected()
        report.check("places", len(expected))
        for code in sorted(expected - self.places.keys()):
            report.row("places", "place-missing", month=edition.month, code=code)
        for code in sorted(self.places.keys() - expected):
            report.row("places", "place-unknown", month=edition.month, code=code)
        report.check("place-shape", len(self.places))
        sound = True
        try:
            names = {t["name"] for t in self.places["BR"]["types"]}
            self.types = sorted(names)
        except (KeyError, TypeError):
            report.row("place-shape", "no-country", month=edition.month)
            return False
        for code, place in self.places.items():
            try:
                good = (
                    place["id"] == code
                    and place["month"] == edition.month
                    and place["uf"] == self.geography.uf.get(code, code)
                    and isinstance(place["name"], str)
                    and list(place["history"]) == edition.months
                    and all(n is None or natural(n) for n in place["history"].values())
                    and natural(place["total"])
                    and natural(place["unassigned"])
                    and natural(place["modelTotal"])
                    and natural(place["modelUnassigned"])
                    and len(place["types"]) == TYPES == len(names)
                    and {t["name"] for t in place["types"]} == names
                    and all(
                        natural(t["count"]) and natural(t.get("previous", 0))
                        for t in place["types"]
                    )
                    and all(
                        natural(place[r][k])
                        for r in ("brands", "models")
                        for k in ("unknown", "other")
                    )
                    and all(
                        isinstance(t["name"], str) and natural(t["count"])
                        for r in ("brands", "models")
                        for t in place[r]["top"]
                    )
                    and {"annual", "monthly", "parentShare"} <= place.keys()
                )
            except (KeyError, TypeError, AttributeError):
                good = False
            if not good:
                sound = False
                report.row(
                    "place-shape", "invalid-place", month=edition.month, code=code
                )
        report.check("expected", len(self.expected))
        for name, value in self.expected.items():
            actual = {
                "areas": len(self.places),
                "total": self.places["BR"].get("total"),
            }
            if actual[name] != value:
                report.row(
                    "expected",
                    "unexpected-figure",
                    month=edition.month,
                    type=name,
                    expected=value,
                    observed=actual[name],
                )
        if not self.expected:
            del report.checks["expected"]
        return sound

    def differ(self, check, label, expected, observed, code, **fields):
        if expected != observed:
            fields.setdefault("month", self.edition.month)
            self.report.row(
                check,
                label,
                code=code,
                place=self.places.get(code, {}).get("name", ""),
                expected=expected,
                observed=observed,
                **fields,
            )

    def arithmetic(self):
        report, edition, n = self.report, self.edition, len(self.places)
        for name in ("type-sum", "headline", "variation", "shares"):
            report.check(name, n)
        manifest = edition.manifest
        brazil = self.places["BR"]
        self.differ(
            "headline", "manifest-total", manifest.get("total"), brazil["total"], "BR"
        )
        self.differ("headline", "manifest-areas", manifest.get("areas"), n, "BR")
        base = edition.months[0]
        for code, place in self.places.items():
            total, history = place["total"], place["history"]
            self.differ("headline", "history-end", total, history[edition.month], code)
            counts = [t["count"] for t in place["types"]]
            self.differ("type-sum", "types-differ-from-total", total, sum(counts), code)
            before = [t["previous"] for t in place["types"] if "previous" in t]
            if history[base] is None:
                self.differ(
                    "type-sum", "invented-base", 0, len(before), code, month=base
                )
            else:
                self.differ(
                    "type-sum",
                    "base-types-differ-from-total",
                    history[base],
                    sum(before) if len(before) == TYPES else None,
                    code,
                    month=base,
                )
            for name, back in (("monthly", 1), ("annual", 12)):
                old = history[edition.months[-1 - back]]
                claim = place[name]
                if old is None:
                    good = claim is None
                else:
                    good = (
                        isinstance(claim, dict)
                        and claim.get("delta") == total - old
                        and close(claim.get("percent"), total - old, old)
                    )
                if not good:
                    report.row(
                        "variation",
                        "invented-variation" if old is None else "variation-differs",
                        month=edition.months[-1 - back],
                        code=code,
                        place=place["name"],
                        type=name,
                        expected=None if old is None else total - old,
                        observed=claim.get("delta")
                        if isinstance(claim, dict)
                        else None,
                    )
            parent = "BR" if len(code) == 2 else place["uf"]
            whole = self.places.get(parent, {}).get("total")
            good = (
                place["parentShare"] is None
                if code == "BR"
                else close(place["parentShare"], total, whole)
            )
            good = good and all(
                close(t["percent"], t["count"], total) for t in place["types"]
            )
            good = good and all(
                close(t["percent"], t["count"], place["modelTotal"])
                for r in ("brands", "models")
                for t in place[r]["top"]
            )
            if not good:
                report.row(
                    "shares",
                    "share-differs",
                    month=edition.month,
                    code=code,
                    place=place["name"],
                )

    def hierarchy(self):
        """Municipalities to UF to Brazil, leaving the declared residual in view."""
        report, edition = self.report, self.edition
        cities = {k: p for k, p in self.places.items() if len(k) == 7}
        report.check(
            "hierarchy", len(edition.months) * (len(self.geography.states) + 1)
        )
        for month in edition.months:
            brazil = self.places["BR"]["history"][month]
            source = edition.source(month, "city")
            if brazil is None:
                if source:
                    report.row("hierarchy", "lost-observation", month=month, code="BR")
                continue
            sums = Counter()
            for place in cities.values():
                sums[place["uf"]] += place["history"][month] or 0
            states = {
                uf: self.places[uf]["history"][month]
                for uf in self.geography.states
                if uf in self.places
            }
            if None in states.values():
                report.row("hierarchy", "incomplete-country", month=month, code="BR")
                continue
            self.differ(
                "hierarchy",
                "states-differ",
                brazil,
                sum(states.values()),
                "BR",
                month=month,
            )
            declared = (source or {}).get("unassigned", 0)
            gaps = {
                uf: total - sums[uf]
                for uf, total in states.items()
                if total != sums[uf]
            }
            for uf, gap in gaps.items():
                if gap < 0:
                    self.differ(
                        "hierarchy",
                        "cities-exceed-state",
                        states[uf],
                        sums[uf],
                        uf,
                        month=month,
                    )
            self.differ(
                "hierarchy",
                "residual-differs",
                declared,
                sum(gaps.values()),
                "BR",
                month=month,
            )
            self.residuals[month] = gaps
        report.check("residual", len(self.places))
        gaps = self.residuals.get(edition.month, {})
        for code, place in self.places.items():
            expected = sum(gaps.values()) if code == "BR" else gaps.get(code, 0)
            self.differ(
                "residual", "residual-differs", expected, place["unassigned"], code
            )

    def rankings(self):
        report, edition = self.report, self.edition
        for name in ("ranking-sum", "ranking-order", "ranking-labels"):
            report.check(name, 2 * len(self.places))
        for code, place in self.places.items():
            for name in ("brands", "models"):
                ranks = place[name]
                top = [(t["name"], t["count"]) for t in ranks["top"]]
                parts = sum(n for _, n in top) + ranks["other"] + ranks["unknown"]
                self.differ(
                    "ranking-sum",
                    "parts-differ-from-renavam",
                    place["modelTotal"],
                    parts,
                    code,
                    type=name,
                )
                ordered = sorted(top, key=lambda t: (-t[1], t[0]))
                if (
                    top != ordered
                    or len({k for k, _ in top}) != len(top)
                    or len(top) > LISTED
                    or any(not n for _, n in top)
                    or (len(top) < LISTED and ranks["other"])
                ):
                    report.row(
                        "ranking-order",
                        "ranking-order",
                        month=edition.month,
                        code=code,
                        type=name,
                    )
                for label, n in top:
                    if fold(label) in MISSING_LABELS:
                        report.row(
                            "ranking-labels",
                            "missing-label-ranked",
                            month=edition.month,
                            code=code,
                            place=place["name"],
                            type=name,
                            observed=n,
                        )
                    elif unicodedata.normalize("NFC", label) != label:
                        report.row(
                            "ranking-labels",
                            "label-not-composed",
                            month=edition.month,
                            code=code,
                            type=name,
                        )
                    elif not all(map(usual, label)):
                        report.row(
                            "ranking-labels",
                            "unusual-character",
                            "review",
                            month=edition.month,
                            code=code,
                            type=name,
                        )
        self.renavam_totals()

    def renavam_totals(self):
        report, edition = self.report, self.edition
        report.check("renavam-hierarchy", len(self.places))
        sums = Counter()
        for code, place in self.places.items():
            if code != "BR":
                sums["BR" if len(code) == 2 else place["uf"]] += place["modelTotal"]
        for code in (*self.geography.states, "BR"):
            if code in self.places:
                self.differ(
                    "renavam-hierarchy",
                    "renavam-parts-differ",
                    sums[code],
                    self.places[code]["modelTotal"],
                    code,
                )
        source = edition.source(edition.month, "models") or {}
        control = edition.source(edition.month, "models-control") or {}
        labels = source.get("unassignedByLabel", {})
        brazil = self.places["BR"]
        differing = sum(p["total"] != p["modelTotal"] for p in self.places.values())
        for label, expected, observed in (
            ("assigned-differs", source.get("assigned"), brazil["modelTotal"]),
            ("unassigned-differs", source.get("unassigned"), brazil["modelUnassigned"]),
            ("unassigned-labels", source.get("unassigned"), sum(labels.values())),
            (
                "renavam-total",
                source.get("total"),
                brazil["modelTotal"] + brazil["modelUnassigned"],
            ),
            ("control-total", source.get("total"), control.get("total")),
            ("differing-places", source.get("differingPlaces"), differing),
        ):
            self.differ("renavam-hierarchy", label, expected, observed, "BR")
        for code, place in self.places.items():
            if code != "BR":
                self.differ(
                    "renavam-hierarchy",
                    "local-unassigned",
                    0,
                    place["modelUnassigned"],
                    code,
                )

    def names(self):
        """The published names against the IBGE table. Style is only noted."""
        self.report.check("place-names", sum(len(k) == 7 for k in self.places))
        for code, place in self.places.items():
            official = self.geography.name.get(code) if len(code) == 7 else None
            if official is None:
                continue
            name = place["name"]
            if name.upper() != official.upper():
                self.report.row(
                    "place-names",
                    "other-name",
                    month=self.edition.month,
                    code=code,
                    place=name,
                )
            elif not styled(name, official.upper()):
                self.report.row(
                    "place-names",
                    "name-style",
                    "info",
                    month=self.edition.month,
                    code=code,
                    place=name,
                )

    def bases(self):
        """Two official counts of the same vehicles. They differ, but not by much."""
        self.report.check("bases-relation", len(self.places))
        for code, place in self.places.items():
            plated, renavam = place["total"], place["modelTotal"]
            apart = abs(renavam - plated)
            part = JUMP if len(code) == 7 else APART
            if apart >= FLOOR and apart * part > max(plated, renavam):
                self.report.row(
                    "bases-relation",
                    "bases-far-apart",
                    "review",
                    month=self.edition.month,
                    source="models",
                    code=code,
                    place=place["name"],
                    expected=plated,
                    observed=renavam,
                )

    def repeated(self):
        """Two months with every municipal total equal suggest one file used twice."""
        months = self.edition.months
        self.report.check("repeated-month", len(months) - 1)
        cities = [p["history"] for k, p in self.places.items() if len(k) == 7]
        for old, new in pairwise(months):
            if all(h[old] is not None and h[old] == h[new] for h in cities):
                self.report.row("repeated-month", "repeated-month", "review", month=new)

    def series(self):
        """Coverage that changes inside the window makes a variation doubtful."""
        report, months = self.report, self.edition.months
        places = self.places
        cities = {k: p for k, p in places.items() if len(k) == 7}
        report.check("series-coverage", len(places) * len(months))
        gaps = {}
        for month in months:
            if places["BR"]["history"][month] is None:
                continue
            gaps[month] = [k for k, p in cities.items() if p["history"][month] is None]
            for code in gaps[month]:
                report.row(
                    "series-coverage",
                    "place-without-observation",
                    "review",
                    month=month,
                    code=code,
                    place=places[code]["name"],
                )
        for name, back in (("monthly", 1), ("annual", 12)):
            month = months[-1 - back]
            codes = gaps.get(month) or []
            for code in sorted(
                {"BR", *(places[k]["uf"] for k in codes)} if codes else ()
            ):
                report.row(
                    "series-coverage",
                    "variation-with-another-coverage",
                    "review",
                    month=month,
                    code=code,
                    place=places[code]["name"],
                    type=name,
                    note="the earlier month has fewer municipalities",
                )
        for code, place in places.items():
            history = place["history"]
            for old, new in pairwise(months):
                if history[old] and history[new] == 0:
                    report.row(
                        "series-coverage",
                        "sudden-zero",
                        "review",
                        month=new,
                        code=code,
                        place=place["name"],
                        expected=history[old],
                        observed=0,
                    )
        self.totals(gaps)
        known = [m for m in months if m in self.residuals]
        report.check("residual-series", len(known))
        for old, new in pairwise(known):
            a, b = self.residuals[old], self.residuals[new]
            for code in sorted(a.keys() | b.keys()):
                if a.get(code, 0) != b.get(code, 0):
                    report.row(
                        "residual-series",
                        "residual-changed",
                        "review",
                        month=new,
                        code=code,
                        expected=a.get(code, 0),
                        observed=b.get(code, 0),
                    )

    def totals(self, gaps):
        """A fleet that moves much more in one month than any real one does."""
        self.report.check("total-series", len(self.places))
        for code, place in self.places.items():
            history = place["history"]
            for old, new in pairwise(self.edition.months):
                a, b = history[old], history[new]
                # A gap or a sudden zero already has its own row.
                if a is None or not b:
                    continue
                if len(code) == 2:
                    missing = set(gaps.get(old, ())) ^ set(gaps.get(new, ()))
                    if any(code in ("BR", self.places[k]["uf"]) for k in missing):
                        continue
                part = JUMP if len(code) == 7 else STEP
                if abs(b - a) >= FLOOR and abs(b - a) * part > max(a, b):
                    self.report.row(
                        "total-series",
                        "total-break",
                        "review",
                        month=new,
                        code=code,
                        place=place["name"],
                        expected=a,
                        observed=b,
                    )

    # The official files.

    def official(self):
        report, edition = self.report, self.edition
        report.check("source-files", len(edition.sources))
        for name in (
            "workbook-period",
            "workbook-scope",
            "exchanged-rows",
            "type-series",
            "municipal-control",
            "city-history",
            "city-types",
            "state-history",
            "state-types",
            "regional-subtotals",
            "national-shares",
            "city-state-types",
            "place-labels",
            "fuel-total",
            "source-rows",
        ):
            report.check(name, 0)
        paths = {}
        for source in edition.sources:
            where = {"month": source["month"], "source": source["kind"]}
            path, reason = self.sources.path(source)
            if path is None:
                report.row("source-files", reason, "unverified", **where)
            else:
                paths[source["month"], source["kind"]] = path
        for month in edition.months:
            self.month(month, paths)
        self.scopes()
        path = paths.get((edition.month, "models-control"))
        if path:
            self.read("models-control", edition.month, path, self.fuel)
        if self.deep:
            for name in ("raw-totals", "raw-rankings"):
                report.check(name, 0)
            path = paths.get((edition.month, "models"))
            if path:
                self.raw(path)

    def read(self, kind, month, path, use, *args):
        """Interpret one file. An unknown layout is missing evidence, not a verdict."""
        raw = self.sources.read(self.edition.source(month, kind), path)
        if raw is None:
            self.report.row(
                "source-files", "source-changed", "unverified", month=month, source=kind
            )
            return None
        try:
            return use(raw, *args)
        except Unreadable as exc:
            self.report.row(
                "source-files",
                "unreadable-layout",
                "unverified",
                month=month,
                source=kind,
                note=str(exc),
            )
            return None

    def month(self, month, paths):
        types, city, state = self.types, None, None
        if path := paths.get((month, "city")):
            city = self.read("city", month, path, workbook.city_sheet, types)
        if path := paths.get((month, "state")):
            names = {
                fold(self.places[uf]["name"]): uf
                for uf in self.geography.states
                if uf in self.places
            }
            state = self.read("state", month, path, workbook.state_sheet, types, names)
        for kind, sheet in (("city", city), ("state", state)):
            if sheet:
                self.report.check("workbook-period")
                found, self.titles[kind][month] = workbook.periods(
                    sheet.title, kind == "state"
                )
                where = {"month": month, "source": kind}
                if not found:
                    self.report.row("workbook-period", "no-period", "review", **where)
                elif found != {month}:
                    self.report.row(
                        "workbook-period",
                        "other-period",
                        note=", ".join(sorted(found)),
                        **where,
                    )
        sums = self.city_month(month, city) if city else None
        if state:
            self.notes[month] = state.notes
            self.state_month(month, state, sums)

    def scopes(self):
        """The words around the period and below the tables stay the same."""
        groups = [(kind, "title-changed", t) for kind, t in self.titles.items()]
        for kind, label, texts in (*groups, ("state", "note-changed", self.notes)):
            self.report.check("workbook-scope", len(texts))
            common = Counter(texts.values()).most_common(1)
            for month, text in texts.items():
                if text != common[0][0]:
                    self.report.row(
                        "workbook-scope",
                        label,
                        "review",
                        month=month,
                        source=kind,
                    )

    def exchanged(self, month, rows):
        """A place whose numbers fit another place of the same UF much better."""
        self.report.check("exchanged-rows", len(rows))
        last, self.previous = self.previous, (month, rows)
        if last is None:
            return

        def distance(a, b):
            return sum(abs(x - y) for x, y in zip(a, b))

        for code, (total, counts) in rows.items():
            before = last[1].get(code)
            if before is None:
                continue
            own = distance(counts, before[1])
            if own * JUMP <= max(total, before[0]):
                continue
            uf = self.geography.uf[code]
            others = [
                (distance(counts, row[1]), other)
                for other, row in last[1].items()
                if other != code and self.geography.uf[other] == uf
            ]
            near, other = min(others, default=(own, ""))
            if near * 2 < own:
                self.report.row(
                    "exchanged-rows",
                    "looks-like-another-place",
                    "review",
                    month=month,
                    source="city",
                    code=code,
                    place=self.geography.name[code],
                    expected=before[0],
                    observed=total,
                    note=f"closer to {other}",
                )

    def type_series(self, month, counts):
        """A national type count that breaks its own series in one month."""
        self.report.check("type-series", len(counts))
        last, self.national = self.national, counts
        if last is None:
            return
        for name, new, old in zip(self.types, counts, last):
            own = abs(new - old)
            if own < FLOOR or own * JUMP <= max(new, old):
                continue
            near, other = min(
                (abs(new - n), t) for t, n in zip(self.types, last) if t != name
            )
            self.report.row(
                "type-series",
                "type-break",
                "review",
                month=month,
                source="state",
                code="BR",
                type=name,
                expected=old,
                observed=new,
                note=f"closer to {other}" if near * 2 < own else "",
            )

    def published(self, code, month):
        """The type counts that the edition publishes for this month, if any."""
        key = {self.edition.month: "count", self.edition.months[0]: "previous"}.get(
            month
        )
        if key is None:
            return None
        values = {t["name"]: t.get(key) for t in self.places[code]["types"]}
        return [values[name] for name in self.types]

    def compare_types(self, check, code, month, official, kind):
        ours = self.published(code, month) if code in self.places else None
        if ours is None:
            return
        self.report.check(check, TYPES)
        for name, expected, observed in zip(self.types, official, ours):
            self.differ(
                check,
                "count-mismatch",
                expected,
                observed,
                code,
                month=month,
                type=name,
                source=kind,
            )

    def city_month(self, month, sheet):
        report = self.report
        where = {"month": month, "source": "city"}
        published = {
            code: place["history"][month]
            for code, place in self.places.items()
            if len(code) == 7
        }
        found = match(
            [(uf, name, (total, counts)) for uf, name, total, counts in sheet.lines],
            self.geography,
            published,
            lambda value: value[0],
        )
        self.labels(found, month, "city")
        self.exchanged(month, found.rows)
        report.check("city-history", len(self.geography.uf))
        sums = defaultdict(lambda: [0] * TYPES)
        for uf, _, total, counts in sheet.lines:
            for i, n in enumerate(counts):
                sums[uf][i] += n
            if sum(counts) != total:
                report.row("city-types", "official-types-differ", **where, code=uf)
        for code in sorted(self.geography.uf):
            ours = published.get(code)
            row = found.rows.get(code)
            if row is None:
                if ours is not None and code in published:
                    label = "invented-observation" if ours else "absence-as-zero"
                    self.differ("city-history", label, None, ours, code, **where)
                continue
            if code not in published:
                continue
            label = "lost-observation" if ours is None else "count-mismatch"
            self.differ("city-history", label, row[0], ours, code, **where)
            self.compare_types("city-types", code, month, row[1], "city")
        total = sum(line[2] for line in sheet.lines)
        report.check("municipal-control")
        self.differ(
            "municipal-control",
            "national-cell-differs",
            sheet.control,
            total,
            "BR",
            **where,
        )
        residual = {uf: value[0] for uf, value in found.residual.items() if value[0]}
        report.check("residual", 0)
        if residual != self.residuals.get(month, {}):
            report.row(
                "residual",
                "official-residual-differs",
                expected=sum(residual.values()),
                observed=sum(self.residuals.get(month, {}).values()),
                **where,
            )
        self.source_rows(month, "city", len(sheet.lines), total)
        self.months[month] |= {"cityRows": len(sheet.lines), "total": total}
        self.months[month]["unassigned"] = sum(residual.values())
        return sums

    def labels(self, found, month, kind):
        self.report.check("place-labels", len(found.rows))
        for uf, label in found.repeated:
            self.report.row(
                "place-labels",
                "repeated-row",
                month=month,
                source=kind,
                code=uf,
                place=label,
            )
        for uf, label, _ in found.unresolved:
            self.report.row(
                "place-labels",
                "unknown-label",
                month=month,
                source=kind,
                code=uf,
                place=label,
            )
        for item in found.crossed():
            self.report.row(
                "place-labels",
                "labels-crossed",
                "review",
                month=month,
                source=kind,
                code=item["code"],
                place=item["label"],
            )
        for code, item in found.spellings.items():
            key = code, fold(item["label"])
            entry = self.spellings.setdefault(key, item | {"tables": 0})
            entry["tables"] += 1
            entry["evidence"] = max(entry["evidence"], item["evidence"])

    def source_rows(self, month, kind, rows, total):
        source = self.edition.source(month, kind)
        self.report.check("source-rows")
        for label, expected, observed in (
            ("rows-differ", rows, source.get("rows")),
            ("total-differs", total, source.get("total")),
        ):
            self.differ(
                "source-rows", label, expected, observed, "BR", month=month, source=kind
            )

    def state_month(self, month, sheet, sums):
        report = self.report
        where = {"month": month, "source": "state"}
        for label in sheet.repeated:
            report.row("place-labels", "unknown-label", **where, place=label)
        self.type_series(month, sheet.brazil[1])
        lines = sheet.states | {"BR": sheet.brazil}
        report.check("state-history", len(self.geography.states) + 1)
        for code in sorted(self.geography.states | {"BR"}):
            if code not in lines:
                report.row("state-history", "state-missing", **where, code=code)
                continue
            total, counts = lines[code]
            if code in self.places:
                ours = self.places[code]["history"][month]
                self.differ(
                    "state-history", "count-mismatch", total, ours, code, **where
                )
            self.compare_types("state-types", code, month, counts, "state")
            if sums is not None and code != "BR":
                report.check("city-state-types", TYPES)
                for name, expected, observed in zip(self.types, counts, sums[code]):
                    self.differ(
                        "city-state-types",
                        "tables-disagree",
                        expected,
                        observed,
                        code,
                        month=month,
                        type=name,
                    )
        for region, members in workbook.REGIONS.items():
            report.check("regional-subtotals", TYPES + 1)
            row = sheet.regions.get(region)
            if row is None:
                report.row(
                    "regional-subtotals", "region-missing", **where, place=region
                )
                continue
            parts = [sheet.states.get(uf, (0, [0] * TYPES)) for uf in members.split()]
            expected = [
                sum(p[0] for p in parts),
                *map(sum, zip(*(p[1] for p in parts))),
            ]
            for name, a, b in zip(("TOTAL", *self.types), expected, (row[0], *row[1])):
                if a != b:
                    report.row(
                        "regional-subtotals",
                        "region-differs",
                        **where,
                        place=region,
                        type=name,
                        expected=a,
                        observed=b,
                    )
        report.check("national-shares", 2 * TYPES + 1)
        if sheet.national is None or sheet.shares is None:
            report.row("national-shares", "no-percentage-table", "unverified", **where)
        else:
            whole, counts = sheet.national
            for name, a, b in zip(
                ("TOTAL", *self.types),
                (sheet.brazil[0], *sheet.brazil[1]),
                (whole, *counts),
            ):
                self.differ(
                    "national-shares",
                    "second-table-differs",
                    a,
                    b,
                    "BR",
                    type=name,
                    **where,
                )
            for name, n, share in zip(self.types, counts, sheet.shares):
                if not whole or abs(share - n / whole) > 1e-12:
                    report.row(
                        "national-shares",
                        "share-differs",
                        **where,
                        code="BR",
                        type=name,
                    )
        self.source_rows(month, "state", len(lines), sheet.brazil[0])
        self.months[month]["stateRows"] = len(lines)

    def fuel(self, raw):
        """Every RENAVAM denominator against the independent fuel distribution."""
        report, month = self.report, self.edition.month
        where = {"month": month, "source": "models-control"}
        table = workbook.fuel_table(raw)
        names = {
            fold(self.places[uf]["name"]): uf
            for uf in self.geography.states
            if uf in self.places
        }
        sums, keys, unplaced = Counter(), set(), Counter()
        for state, city, fuel, n in table.lines:
            key = fold(state), fold(city), fuel
            if key in keys:
                report.row("fuel-total", "repeated-row", **where, place=city)
            keys.add(key)
            if state == city and key[0] in MISSING_LABELS:
                unplaced[state] += n
            else:
                sums[names.get(key[0], state), city] += n
        published = {k: p["modelTotal"] for k, p in self.places.items() if len(k) == 7}
        found = match(
            [(uf, city, n) for (uf, city), n in sums.items()],
            self.geography,
            published,
            lambda n: n,
        )
        self.labels(found, month, "models-control")
        report.check("fuel-total", len(published))
        for code, ours in published.items():
            expected = found.rows.get(code)
            swapped = ours == self.places[code]["total"] != expected
            label = "denominator-swapped" if swapped else "count-mismatch"
            self.differ("fuel-total", label, expected, ours, code, **where)
        source = self.edition.source(month, "models") or {}
        if dict(unplaced) != source.get("unassignedByLabel"):
            report.row("fuel-total", "unplaced-differs", **where, code="BR")
        total = sum(n for *_, n in table.lines)
        if table.total is not None:
            self.differ(
                "fuel-total", "grand-total-differs", total, table.total, "BR", **where
            )
        self.source_rows(month, "models-control", len(table.lines), total)

    def raw(self, path):
        report, month = self.report, self.edition.month
        where = {"month": month, "source": "models"}
        source = self.edition.source(month, "models")
        try:
            before = stamp(path)
            data = renavam.read(path, month, self.places, self.geography)
            if stamp(path) != before or self.sources.path(source)[0] != path:
                raise Unreadable("changed")
        except Unreadable as exc:
            report.row(
                "source-files",
                "unreadable-layout",
                "unverified",
                note=str(exc),
                **where,
            )
            return
        self.labels(data.found, month, "models")
        cities = [k for k in self.places if len(k) == 7]
        report.check("raw-totals", len(cities))
        for code in cities:
            self.differ(
                "raw-totals",
                "count-mismatch",
                data.found.rows.get(code),
                self.places[code]["modelTotal"],
                code,
                **where,
            )
        source = self.edition.source(month, "models")
        if data.unplaced != source.get("unassignedByLabel"):
            report.row("raw-totals", "unplaced-differs", **where, code="BR")
        self.source_rows(month, "models", data.rows, data.total)
        for code, place in self.places.items():
            listed = {t["name"]: t["count"] for t in place["models"]["top"]}
            report.check("raw-rankings", len(listed) + 1)
            if code not in data.listed:
                report.row("raw-rankings", "place-missing", code=code, **where)
                continue
            for label, n in listed.items():
                self.differ(
                    "raw-rankings",
                    "count-mismatch",
                    data.listed[code][label],
                    n,
                    code,
                    type="models",
                    **where,
                )
            least, most = data.unknown[code]
            unknown = place["models"]["unknown"]
            if not least <= unknown <= most:
                bound = least if unknown < least else most
                self.differ(
                    "raw-rankings",
                    "unknown-out-of-range",
                    bound,
                    unknown,
                    code,
                    type="models",
                    **where,
                )
            self.differ(
                "raw-rankings",
                "larger-description-omitted",
                0,
                data.omitted[code],
                code,
                type="models",
                **where,
            )

    def summary(self):
        report, edition = self.report, self.edition
        brazil = self.places["BR"]
        cities = [p for k, p in self.places.items() if len(k) == 7]
        base = edition.months[0]
        gaps = {
            m: n
            for m in edition.months
            if (n := sum(p["history"][m] is None for p in cities))
        }
        spellings = sorted(
            self.spellings.values(), key=lambda s: (s["code"], s["label"])
        )
        report.figures = {
            "areas": len(self.places),
            "platedTotal": brazil["total"],
            "renavamAssigned": brazil["modelTotal"],
            "renavamUnassigned": brazil["modelUnassigned"],
            "unassignedPlated": {
                k: p["unassigned"] for k, p in self.places.items() if p["unassigned"]
            },
            "unknownBrands": brazil["brands"]["unknown"],
            "unknownModels": brazil["models"]["unknown"],
            "placesWithSmallerFleet": sum(
                p["history"][base] is not None and p["total"] < p["history"][base]
                for p in cities
            ),
            "placesWithoutObservation": gaps,
            "spellings": spellings,
        }
        rows = []
        for month in edition.months:
            data = self.months[month]
            pair = [edition.source(month, k) for k in ("city", "state")]
            rows.append(
                [
                    month,
                    brazil["history"][month],
                    data.get("total"),
                    data.get("cityRows"),
                    data.get("stateRows"),
                    data.get("unassigned"),
                    gaps.get(month, 0),
                    *(s["sha256"][:12] if s else None for s in pair),
                ]
            )
        report.tables.append(
            {
                "title": "Months",
                "note": "The official total is read again from the municipal sheet.",
                "columns": [
                    "Month",
                    "Edition",
                    "Official",
                    "City rows",
                    "UF rows",
                    "No municipality",
                    "Places without observation",
                    "City file",
                    "UF file",
                ],
                "rows": rows,
            }
        )
        if spellings:
            report.tables.append(
                {
                    "title": "Labels that are not the IBGE name",
                    "note": "Matched by elimination. Similarity compares the two spellings.",
                    "columns": [
                        "Code",
                        "UF",
                        "Official label",
                        "IBGE",
                        "Evidence",
                        "Similarity",
                    ],
                    "rows": [
                        [
                            s["code"],
                            s["uf"],
                            s["label"],
                            s["ibge"],
                            s["evidence"],
                            s["similarity"],
                        ]
                        for s in spellings
                    ],
                }
            )


def verify(edition, sources, geography=None, **options):
    return Verifier(edition, sources, geography or Geography(), **options).run()
