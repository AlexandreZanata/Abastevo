"""BUC-MARKET-AUDIT-COMPARE: what changed between two editions, and why it counts.

Two numbers are kept apart for every place:

* revision: another value for the same month in the later edition;
* movement: the later month minus the earlier month, both read from the later
  edition, so a revision can never look like growth.
"""

from collections import Counter

from market_audit import workbook
from market_audit.places import Geography, match
from market_audit.report import Problem, Report, relative
from market_audit.verify import FLOOR, JUMP
from market_audit.workbook import Unreadable, fold

LISTED = 15
DRIFT = 1000  # one thousandth of the fleet of a UF or of Brazil
NOTE = (
    "Movement is the change of the registered fleet between two months. It is "
    "not sales, new registrations or revenue."
)
MOVEMENT = (
    "base",
    "code",
    "uf",
    "place",
    "type",
    "before",
    "after",
    "movement",
    "relative",
    "revision",
)


def types_of(place, key="count"):
    values = {t["name"]: t.get(key) for t in place["types"]}
    return None if None in values.values() else values


class Tables:
    """The type counts of one month in the files of one edition, read on demand."""

    def __init__(self, edition, sources, geography, names):
        self.edition, self.sources = edition, sources
        self.geography, self.names = geography, names
        self.kept = {}

    def month(self, month):
        """{code: {type: count}}, or the reason why it is not available."""
        if month not in self.kept:
            self.kept[month] = self._published(month) or self._read(month)
        return self.kept[month]

    def _published(self, month):
        edition = self.edition
        key = {edition.month: "count", edition.months[0]: "previous"}.get(month)
        if key is None:
            return None
        values = {code: types_of(p, key) for code, p in edition.places.items()}
        return values if values.get("BR") else None

    def _read(self, month):
        if self.sources is None:
            return "no-sources"
        edition, raw = self.edition, {}
        for kind in ("city", "state"):
            source = edition.source(month, kind)
            path, reason = self.sources.path(source) if source else (None, "no-source")
            if path is None:
                return reason
            raw[kind] = self.sources.read(source, path)
            if raw[kind] is None:
                return "source-changed"
        try:
            city = workbook.city_sheet(raw["city"], self.names)
            states = {
                fold(edition.places[uf]["name"]): uf for uf in self.geography.states
            }
            state = workbook.state_sheet(raw["state"], self.names, states)
        except Unreadable:
            return "unreadable-layout"
        found = match(
            [(uf, name, (total, counts)) for uf, name, total, counts in city.lines],
            self.geography,
            {k: p["history"][month] for k, p in edition.places.items()},
            lambda value: value[0],
        )
        rows = found.rows | state.states | {"BR": state.brazil}
        return {
            code: dict(zip(self.names, counts)) for code, (_, counts) in rows.items()
        }


class Comparison:
    def __init__(self, before, after, sources, geography):
        self.a, self.b = before.usable(), after.usable()
        if before.month > after.month:
            raise Problem("editions-out-of-order", "compare")
        self.report = Report(
            "compare", {"sources": "available" if sources else "not given"}
        )
        self.report.subject = {"before": before.subject(), "after": after.subject()}
        self.names = sorted(types_of(before.places["BR"]) or ())
        self.tables = [
            Tables(e, sources, geography, self.names) for e in (before, after)
        ]
        self.common = [m for m in before.months if m in after.months]
        self.shared = sorted(before.places.keys() & after.places.keys())
        self.revised = Counter()
        self.unchanged_file = {}

    def run(self):
        report, a, b = self.report, self.a, self.b
        report.figures = {
            "monthsCompared": self.common,
            "monthsDropped": [m for m in a.months if m not in self.common],
            "monthsAdded": [m for m in b.months if m not in self.common],
            "placesCompared": len(self.shared),
        }
        report.check("comparable")
        same_types = types_of(b.places["BR"]).keys() == set(self.names)
        if not self.common or not same_types:
            reason = "types changed" if self.common else "no common month"
            report.row("comparable", "not-comparable", "unverified", note=reason)
            return report
        self.places()
        self.sources()
        self.history()
        self.denominators()
        self.movement()
        self.months()
        return report

    def places(self):
        report, a, b = self.report, self.a.places, self.b.places
        report.check("places", len(a.keys() | b.keys()))
        removed, added = sorted(a.keys() - b.keys()), sorted(b.keys() - a.keys())
        for code in removed:
            report.row(
                "places",
                "code-removed",
                month=self.a.month,
                code=code,
                place=a[code]["name"],
                expected=a[code]["total"],
            )
        for code in added:
            place = b[code]
            twins = [
                old
                for old in removed
                if a[old]["uf"] == place["uf"]
                and all(
                    a[old]["history"][m] == place["history"][m] for m in self.common
                )
            ]
            note = "same history as " + ", ".join(twins) if twins else ""
            report.row(
                "places",
                "code-added",
                "review",
                month=self.b.month,
                code=code,
                place=place["name"],
                observed=place["total"],
                note=note,
            )
        for code in self.shared:
            old, new = a[code]["name"], b[code]["name"]
            if old != new:
                report.row(
                    "places",
                    "spelling-only",
                    "info",
                    month=self.b.month,
                    code=code,
                    place=new,
                    note=f"was {old}",
                )

    def sources(self):
        report = self.report
        for month in self.common:
            same = True
            for kind in ("city", "state"):
                old, new = self.a.source(month, kind), self.b.source(month, kind)
                where = {"month": month, "source": kind}
                report.check("source-files", 1)
                if not old and not new:
                    continue
                if not old or not new:
                    same = False
                elif old["sha256"] == new["sha256"]:
                    if old["url"] != new["url"]:
                        report.row("source-files", "address-moved", "info", **where)
                else:
                    same = False
                    label = (
                        "silent-replacement"
                        if old["url"] == new["url"]
                        else "republished"
                    )
                    report.row("source-files", label, "review", **where)
            self.unchanged_file[month] = same
        old = {k: self.a.manifest.get(k) for k in ("version", "geographyRules")}
        report.check("rules", len(old))
        for key, value in old.items():
            if self.b.manifest.get(key) != value:
                report.row("rules", "rules-changed", "review", type=key)

    def history(self):
        report, a, b = self.report, self.a.places, self.b.places
        for month in self.common:
            files = self.a.source(month, "city"), self.b.source(month, "city")
            if (
                a["BR"]["history"][month] is not None
                and b["BR"]["history"][month] is None
            ):
                report.check("history")
                report.row(
                    "history",
                    "month-lost",
                    month=month,
                    code="BR",
                    expected=a["BR"]["history"][month],
                )
                continue
            changed = 0
            report.check("history", len(self.shared))
            for code in self.shared:
                old, new = a[code]["history"][month], b[code]["history"][month]
                if old == new:
                    continue
                changed += 1
                status = "divergence"
                if new is None:
                    label = "coverage-lost"
                elif old is None:
                    label, status = "coverage-gained", "review"
                else:
                    label = "count-revision"
                    self.revised[month] += len(code) == 7
                report.row(
                    "history",
                    label,
                    status,
                    month=month,
                    code=code,
                    place=b[code]["name"],
                    expected=old,
                    observed=new,
                )
            changed += self.types(month)
            if all(files) and not self.unchanged_file[month] and not changed:
                report.row("history", "hash-only", "review", month=month)

    def types(self, month):
        """Type revisions of one month. Equal files need no second reading."""
        report, a = self.report, self.a.places
        direct = self.a.month == self.b.month == month
        if self.unchanged_file[month] and not direct:
            report.check("types", len(self.shared), note="equal files are inherited")
            return 0
        if a["BR"]["history"][month] is None:
            return 0
        old, new = (t.month(month) for t in self.tables)
        if isinstance(old, str) or isinstance(new, str):
            reason = old if isinstance(old, str) else new
            report.row(
                "types", "types-not-comparable", "unverified", month=month, note=reason
            )
            return 1
        changed = 0
        for code in self.shared:
            before, after = old.get(code), new.get(code)
            if before is None or after is None:
                continue
            report.check("types", len(self.names))
            for name in self.names:
                if before[name] != after[name]:
                    changed += 1
                    report.row(
                        "types",
                        "count-revision",
                        month=month,
                        code=code,
                        place=self.b.places[code]["name"],
                        type=name,
                        expected=before[name],
                        observed=after[name],
                    )
        return changed

    def denominators(self):
        report, a, b = self.report, self.a, self.b
        report.check("denominators", 1)
        for kind in ("models", "models-control"):
            old, new = a.source(a.month, kind) or {}, b.source(b.month, kind) or {}
            for key in ("rules", "schema"):
                if old.get(key) != new.get(key):
                    report.row(
                        "denominators",
                        "denominator-changed",
                        "review",
                        month=b.month,
                        source=kind,
                        type=key,
                    )
            if a.month == b.month and old.get("total") != new.get("total"):
                report.row(
                    "denominators",
                    "count-revision",
                    month=b.month,
                    code="BR",
                    source=kind,
                    expected=old.get("total"),
                    observed=new.get("total"),
                )
        for code in self.shared:
            old, new = a.places[code]["modelTotal"], b.places[code]["modelTotal"]
            if old and not new:
                report.row(
                    "denominators",
                    "coverage-lost",
                    "review",
                    month=b.month,
                    code=code,
                    source="models",
                    expected=old,
                    observed=new,
                )
        same = all(
            a.places[k]["modelTotal"] == b.places[k]["modelTotal"] for k in self.shared
        )
        if a.month != b.month and same:
            report.row(
                "denominators",
                "repeated-month",
                "review",
                month=b.month,
                source="models",
                note="every RENAVAM count is equal to the earlier month",
            )
        old, new = a.places["BR"], b.places["BR"]
        base = new["history"].get(a.month)
        plated = None if base is None else new["total"] - base
        renavam = sum(new[k] - old[k] for k in ("modelTotal", "modelUnassigned"))
        report.figures["national"] = {
            "platedMovement": plated,
            "renavamMovement": renavam,
            "renavamAssignedMovement": new["modelTotal"] - old["modelTotal"],
            "unknownBrands": [old["brands"]["unknown"], new["brands"]["unknown"]],
            "unknownModels": [old["models"]["unknown"], new["models"]["unknown"]],
            # Places where the two bases count another number of vehicles.
            "placesWithTwoCounts": [
                sum(p["total"] != p["modelTotal"] for p in e.places.values())
                for e in (a, b)
            ],
        }
        self.relation()
        self.leaders()
        if a.month != b.month and plated and plated * renavam < 0:
            report.row(
                "denominators",
                "bases-in-opposite-directions",
                "review",
                month=b.month,
                code="BR",
                source="models",
                expected=old["modelTotal"] + old["modelUnassigned"],
                observed=new["modelTotal"] + new["modelUnassigned"],
                note=f"plated fleet changed by {plated}",
            )

    def relation(self):
        """The distance between the two bases, which other editions keep stable."""

        def gap(place):
            return place["modelTotal"] - place["total"]

        self.report.check("bases-relation", len(self.shared))
        for code in self.shared:
            old, new = self.a.places[code], self.b.places[code]
            if len(code) == 7 or not old["total"] or not new["total"]:
                continue
            change = gap(new) / new["total"] - gap(old) / old["total"]
            if abs(change) * DRIFT > 1:
                self.report.row(
                    "bases-relation",
                    "bases-relation-changed",
                    "review",
                    month=self.b.month,
                    source="models",
                    code=code,
                    place=new["name"],
                    expected=gap(old),
                    observed=gap(new),
                    note="RENAVAM count minus plated fleet, in each edition",
                )

    def leaders(self):
        """National brands, models and parts without a name that break their series.

        A name outside the list has at most the count of the last listed one.
        """
        old, new = self.a.places["BR"], self.b.places["BR"]
        pairs = [("unassigned", old["modelUnassigned"], new["modelUnassigned"])]
        for kind, unknown in (("brands", "unknownBrands"), ("models", "unknownModels")):
            pairs.append((unknown, old[kind]["unknown"], new[kind]["unknown"]))
            lists = [
                {t["name"]: t["count"] for t in p[kind]["top"]} for p in (old, new)
            ]
            limits = [
                min(names.values(), default=0) if place[kind]["other"] else 0
                for names, place in zip(lists, (old, new))
            ]
            for name in sorted(lists[0].keys() | lists[1].keys()):
                x, y = lists[0].get(name), lists[1].get(name)
                if x is None:
                    x = min(limits[0], y)
                if y is None:
                    y = min(limits[1], x)
                pairs.append((name, x, y))
        self.report.check("national-ranking", len(pairs))
        for name, x, y in pairs:
            if abs(y - x) >= FLOOR and abs(y - x) * JUMP > max(x, y):
                self.report.row(
                    "national-ranking",
                    "national-break",
                    "review",
                    month=self.b.month,
                    source="models",
                    code="BR",
                    type=name,
                    expected=x,
                    observed=y,
                )

    def basis(self, month):
        """Type counts of the earlier month as the later edition states them."""
        if self.unchanged_file[month] and self.a.month != self.b.month:
            return {code: types_of(p) for code, p in self.a.places.items()}
        found = self.tables[1].month(month)
        return {} if isinstance(found, str) else found

    def movement(self):
        report, a, b = self.report, self.a, self.b
        month = a.month
        if month not in self.common:
            report.row("movement", "not-comparable", "unverified", month=month)
            return
        report.check("movement", len(self.shared))
        lines, types, renavam = [], [], []
        basis = self.basis(month)
        if not basis:
            report.row(
                "movement",
                "types-not-comparable",
                "unverified",
                month=month,
                type="all",
            )

        def line(base, code, kind, before, after, revision):
            return {
                "base": base,
                "code": code,
                "uf": b.places[code]["uf"],
                "place": b.places[code]["name"],
                "type": kind,
                "before": before,
                "after": after,
                "movement": None if before is None else after - before,
                "relative": relative(before, after),
                "revision": revision,
            }

        for code in self.shared:
            old, new = a.places[code], b.places[code]
            before = new["history"][month]
            revision = None if before is None else before - old["total"]
            lines.append(line("plated", code, "", before, new["total"], revision))
            values, earlier = types_of(new), types_of(old)
            for name, n in (basis.get(code) or {}).items():
                item = line("plated", code, name, n, values[name], n - earlier[name])
                if item["movement"] or item["revision"]:
                    types.append(item)
            renavam.append(
                line("renavam", code, "", old["modelTotal"], new["modelTotal"], None)
            )
        report.lists["movement.csv"] = (MOVEMENT, lines + types + renavam)
        self.ranking(lines, types, renavam)

    def ranking(self, lines, types, renavam):
        """Largest differences, with a base of zero kept out of percentages."""
        columns = [
            "Rank",
            "Code",
            "UF",
            "Place",
            "Type",
            "Before",
            "After",
            "Movement",
            "%",
        ]

        def show(title, items, key, note=""):
            chosen = sorted(items, key=lambda r: (-abs(r[key]), r["code"], r["type"]))
            rows = [
                [
                    i,
                    r["code"],
                    r["uf"],
                    r["place"],
                    r["type"],
                    r["before"],
                    r["after"],
                    r["movement"],
                    r["relative"],
                ]
                for i, r in enumerate(chosen[:LISTED], 1)
            ]
            self.report.tables.append(
                {"title": title, "note": note, "columns": columns, "rows": rows}
            )

        def cities(items, test):
            return [
                r for r in items if len(r["code"]) == 7 and r["movement"] and test(r)
            ]

        states = [r for r in lines if len(r["code"]) == 2 and r["movement"] is not None]
        self.report.tables.append(
            {
                "title": "Brazil and UFs",
                "note": NOTE,
                "columns": columns[1:4] + columns[5:],
                "rows": [
                    [
                        r[k]
                        for k in (
                            "code",
                            "uf",
                            "place",
                            "before",
                            "after",
                            "movement",
                            "relative",
                        )
                    ]
                    for r in states
                ],
            }
        )
        show("Largest absolute movement", cities(lines, lambda r: True), "movement")
        show(
            "Largest relative movement",
            cities(lines, lambda r: r["before"]),
            "relative",
            "Only places with vehicles in the earlier month. Read it with the counts.",
        )
        show(
            "Movement from a base of zero",
            cities(lines, lambda r: r["before"] == 0),
            "movement",
            "A percentage does not exist for these places.",
        )
        show("Largest movement by type", cities(types, lambda r: True), "movement")
        show(
            "Largest RENAVAM movement",
            cities(renavam, lambda r: True),
            "movement",
            "Another base, with other coverage. It is never added to the plated fleet.",
        )
        gaps = [r["code"] for r in lines if r["movement"] is None]
        self.report.figures["placesWithoutMovement"] = gaps
        self.report.figures["placesWithSmallerFleet"] = len(
            cities(lines, lambda r: r["movement"] < 0)
        )
        rows = []
        for name in ("brands", "models"):
            old, new = (
                {t["name"]: t["count"] for t in e.places["BR"][name]["top"]}
                for e in (self.a, self.b)
            )
            for label in sorted(
                old.keys() | new.keys(), key=lambda k: (-new.get(k, 0), k)
            ):
                x, y = old.get(label), new.get(label)
                gap = None if None in (x, y) else y - x
                rows.append([name, label, x, y, gap])
        self.report.tables.append(
            {
                "title": "National RENAVAM rankings",
                "note": "An empty cell means outside the ten listed, not zero.",
                "columns": ["List", "Label", "Before", "After", "Movement"],
                "rows": rows,
            }
        )

    def months(self):
        rows = []
        for month in sorted({*self.a.months, *self.b.months}):
            old = self.a.places["BR"]["history"].get(month)
            new = self.b.places["BR"]["history"].get(month)
            state = "compared"
            if month not in self.common:
                state = "left the window" if month < self.b.months[0] else "new"
            files = {True: "equal", False: "different"}.get(
                self.unchanged_file.get(month)
            )
            rows.append([month, state, old, new, files, self.revised[month]])
        self.report.tables.insert(
            0,
            {
                "title": "Periods",
                "columns": [
                    "Month",
                    "State",
                    "Before",
                    "After",
                    "Files",
                    "Revised municipalities",
                ],
                "rows": rows,
            },
        )


def compare(before, after, sources=None, geography=None):
    return Comparison(before, after, sources, geography or Geography()).run()
