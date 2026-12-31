"""BUC-MARKET-AUDIT-COMPARE: what changed between two editions, and why it counts.

Two numbers are kept apart for every place:

* revision: another value for the same month in the later edition;
* movement: the later month minus the earlier month, both read from the later
  edition, so a revision can never look like growth.

RENAVAM has one month in each edition. Its difference between two months is
therefore movement and revision together, and only two editions of the same
month show a revision of it alone.
"""

from collections import defaultdict

from market_audit import workbook
from market_audit.places import Geography, match
from market_audit.report import Problem, Report, relative
from market_audit.verify import JUMP, jumps
from market_audit.workbook import Unreadable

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
        found = self.published(month) or self.read(month)
        return found if isinstance(found, (dict, str)) else found[0]

    def published(self, month):
        edition = self.edition
        key = {edition.month: "count", edition.months[0]: "previous"}.get(month)
        if key is None:
            return None
        values = {
            code: types
            for code, p in edition.places.items()
            if p["history"][month] is not None and (types := types_of(p, key))
        }
        return values if "BR" in values else None

    def read(self, month):
        """The counts and the labels of the files, or the reason for neither."""
        if month not in self.kept:
            self.kept[month] = self._read(month)
        return self.kept[month]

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
            state = workbook.state_sheet(raw["state"], self.names)
        except Unreadable:
            return "unreadable-layout"
        found = match(
            [(uf, name, (total, counts)) for uf, name, total, counts in city.lines],
            self.geography,
            {k: p["history"][month] for k, p in edition.places.items()},
            lambda value: value[0],
        )
        rows = found.rows | state.states | {"BR": state.brazil}
        counts = {code: dict(zip(self.names, n)) for code, (_, n) in rows.items()}
        return counts, found.labels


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
        self.same = before.month == after.month
        self.revised = defaultdict(set)  # municipalities by month
        self.revisions = []
        self.unchanged_file = {}
        self.absent = set()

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
            pair = self.files(month, ("city", "state"))
            if pair is None:
                self.absent.add(month)
            self.unchanged_file[month] = pair is not False
        self.unchanged_models = not self.same or (
            self.files(self.b.month, ("models", "models-control")) is not False
        )
        old = {k: self.a.manifest.get(k) for k in ("version", "geographyRules")}
        report.check("rules", len(old))
        for key, value in old.items():
            if self.b.manifest.get(key) != value:
                report.row("rules", "rules-changed", "review", type=key)

    def files(self, month, kinds):
        """True for equal files, False for other files, None when nobody has any."""
        same = None
        for kind in kinds:
            old, new = self.a.source(month, kind), self.b.source(month, kind)
            where = {"month": month, "source": kind}
            if not old and not new:
                continue
            self.report.check("source-files")
            if not old or not new:
                same = False
            elif old["sha256"] == new["sha256"]:
                same = same is not False
                if old["url"] != new["url"]:
                    self.report.row("source-files", "address-moved", "info", **where)
            else:
                same = False
                moved = old["url"] != new["url"]
                label = "republished" if moved else "silent-replacement"
                self.report.row("source-files", label, "review", **where)
        return same

    def revise(self, check, month, code, kind, old, new, source=""):
        """Another value for the same month, place and type."""
        self.report.row(
            check,
            "count-revision",
            month=month,
            source=source,
            code=code,
            place=self.b.places[code]["name"],
            type=kind,
            expected=old,
            observed=new,
        )
        if None not in (old, new):
            self.revisions.append((month, source, code, kind, old, new))

    def history(self):
        report, a, b = self.report, self.a.places, self.b.places
        for month in self.common:
            if month in self.absent:
                continue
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
                if None not in (old, new):
                    self.revise("history", month, code, "", old, new)
                    if len(code) == 7:
                        self.revised[month].add(code)
                    continue
                report.row(
                    "history",
                    "coverage-lost" if new is None else "coverage-gained",
                    "divergence" if new is None else "review",
                    month=month,
                    code=code,
                    place=b[code]["name"],
                    expected=old,
                    observed=new,
                )
            changed += self.types(month)
            self.labels(month)
            if all(files) and not self.unchanged_file[month] and not changed:
                report.row("history", "hash-only", "review", month=month)

    def types(self, month):
        """Type revisions of one month.

        With equal files only published types can differ: from the types of the
        other edition, or from what its own official file says.
        """
        report = self.report
        stated = [t.published(month) for t in self.tables]
        old, new = (
            t.month(month) if any(stated) or not self.unchanged_file[month] else ""
            for t in self.tables
        )
        unread = isinstance(old, str) or isinstance(new, str)
        if self.unchanged_file[month] and unread:
            report.check("types", len(self.shared), note="equal files are inherited")
            return 0
        if isinstance(old, str) or isinstance(new, str):
            reason = old if isinstance(old, str) else new
            report.row(
                "types", "types-not-comparable", "unverified", month=month, note=reason
            )
            return 1
        changed = 0
        for code in self.shared:
            if None in (e.places[code]["history"][month] for e in (self.a, self.b)):
                continue
            before, after = old.get(code), new.get(code)
            if before is None or after is None:
                changed += 1
                report.row(
                    "types",
                    "types-not-comparable",
                    "unverified",
                    month=month,
                    code=code,
                    place=self.b.places[code]["name"],
                    note="label not identified",
                )
                continue
            report.check("types", len(self.names))
            for name in self.names:
                if before[name] != after[name]:
                    changed += 1
                    self.revise("types", month, code, name, before[name], after[name])
                    if len(code) == 7:
                        self.revised[month].add(code)
        return changed

    def labels(self, month):
        """Another spelling of a municipality between two different files."""
        if self.unchanged_file[month]:
            return
        read = [t.read(month) for t in self.tables]
        if any(isinstance(r, str) for r in read):
            return
        old, new = (labels for _, labels in read)
        self.report.check("source-labels", len(old.keys() & new.keys()))
        for code in sorted(old.keys() & new.keys()):
            if old[code] != new[code]:
                self.report.row(
                    "source-labels",
                    "spelling-only",
                    "info",
                    month=month,
                    source="city",
                    code=code,
                    place=new[code],
                    note=f"was {old[code]}",
                )

    def renavam(self):
        """Every RENAVAM count of two editions of the same month."""

        def values(place):
            found = {"": place["modelTotal"], "unassigned": place["modelUnassigned"]}
            for kind in ("brands", "models"):
                found[f"{kind}: unknown"] = place[kind]["unknown"]
                found |= {
                    f"{kind}: {t['name']}": t["count"] for t in place[kind]["top"]
                }
            return found

        changed, month = 0, self.b.month
        self.report.check("renavam-revision", len(self.shared))
        for code in self.shared:
            old, new = (values(e.places[code]) for e in (self.a, self.b))
            for key in sorted(old.keys() | new.keys()):
                x, y = old.get(key), new.get(key)
                if x != y:
                    # A name outside a list has no known count, so it stays empty.
                    changed += 1
                    self.revise("renavam-revision", month, code, key, x, y, "models")
        if not self.unchanged_models and not changed:
            self.report.row(
                "renavam-revision", "hash-only", "review", month=month, source="models"
            )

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
        if self.same:
            self.renavam()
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
        same_places = all(
            p["history"].get(a.month) is not None
            for k, p in b.places.items()
            if len(k) == 7
        )
        plated = new["total"] - base if base is not None and same_places else None
        # The later edition states both months of the plated fleet for its own
        # places. RENAVAM needs the same places in both to be comparable.
        removed = sum(
            p["modelTotal"]
            for k, p in a.places.items()
            if len(k) == 7 and k not in b.places
        )
        added = sum(
            p["modelTotal"]
            for k, p in b.places.items()
            if len(k) == 7 and k not in a.places
        )
        assigned = new["modelTotal"] - added - old["modelTotal"] + removed
        renavam = assigned + new["modelUnassigned"] - old["modelUnassigned"]
        report.figures["national"] = {
            "platedMovement": plated,
            "renavamMovement": renavam,
            "renavamAssignedMovement": assigned,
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
                    relative=None,  # A distance is not a count.
                    note="RENAVAM count minus plated fleet, in each edition",
                )

    def leaders(self):
        """National brands, models and parts without a name that break their series.

        A name outside the list has at most the count of the last listed one.
        """
        old, new = self.a.places["BR"], self.b.places["BR"]
        x, y = old["modelUnassigned"], new["modelUnassigned"]
        pairs = [("unassigned", x, y, x, y)]
        for kind, unknown in (("brands", "unknownBrands"), ("models", "unknownModels")):
            x, y = old[kind]["unknown"], new[kind]["unknown"]
            pairs.append((unknown, x, y, x, y))
            lists = [
                {t["name"]: t["count"] for t in p[kind]["top"]} for p in (old, new)
            ]
            limits = [
                min(names.values(), default=0) if place[kind]["other"] else 0
                for names, place in zip(lists, (old, new))
            ]
            for name in sorted(lists[0].keys() | lists[1].keys()):
                a, b = lists[0].get(name), lists[1].get(name)
                x = min(limits[0], b) if a is None else a
                y = min(limits[1], a) if b is None else b
                pairs.append((name, x, y, a, b))
        self.report.check("national-ranking", len(pairs))
        for name, x, y, stated, now in pairs:
            if jumps(x, y, JUMP):
                self.report.row(
                    "national-ranking",
                    "national-break",
                    "review",
                    month=self.b.month,
                    source="models",
                    code="BR",
                    type=name,
                    expected=stated,
                    observed=now,
                    note=""
                    if None not in (stated, now)
                    else f"outside the list, at most {x if stated is None else y}",
                )

    def basis(self, month):
        """Type counts of the earlier month as the later edition states them.

        Without its file, equal bytes allow the types of the earlier edition, but
        only for a place whose total is still the same.
        """
        a, b = self.a.places, self.b.places
        found = self.tables[1].month(month)
        if isinstance(found, str):
            if not self.unchanged_file[month]:
                return {}
            found = {
                code: types
                for code, types in self.tables[0].published(month).items()
                if code in b and a[code]["total"] == b[code]["history"][month]
            }
        return {
            code: types
            for code, types in found.items()
            if code in b and b[code]["history"][month] is not None
        }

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

        # A UF grows by a whole city when that city has no count in one month.
        partial = {
            scope
            for code, p in b.places.items()
            if len(code) == 7 and p["history"][month] is None
            for scope in (p["uf"], "BR")
        }
        for code in sorted(partial & set(self.shared)):
            report.row(
                "movement",
                "variation-with-another-coverage",
                "review",
                month=month,
                code=code,
                place=b.places[code]["name"],
                note="the earlier month has fewer municipalities",
            )

        def line(base, code, kind, before, after, revision):
            known = before is not None and (base != "plated" or code not in partial)
            return {
                "base": base,
                "code": code,
                "uf": b.places[code]["uf"],
                "place": b.places[code]["name"],
                "type": kind,
                "before": before,
                "after": after,
                "movement": after - before if known else None,
                "relative": relative(before, after) if known else None,
                "revision": revision,
            }

        for code in self.shared:
            old, new = a.places[code], b.places[code]
            before = new["history"][month]
            revision = None if before is None else before - old["total"]
            lines.append(line("plated", code, "", before, new["total"], revision))
            values, earlier = types_of(new), types_of(old)
            if basis and before is not None and code not in basis:
                report.row(
                    "movement",
                    "types-not-comparable",
                    "unverified",
                    month=month,
                    code=code,
                    place=new["name"],
                    note="label not identified",
                )
            for name, n in (basis.get(code) or {}).items():
                item = line("plated", code, name, n, values[name], n - earlier[name])
                if item["movement"] or item["revision"] or item["movement"] is None:
                    types.append(item)
            x, y = old["modelTotal"], new["modelTotal"]
            revision = None
            if self.same:
                x, revision = y, y - x
            renavam.append(line("renavam", code, "", x, y, revision))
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
            fields = [c.lower() for c in columns[1:-1]] + ["relative"]
            chosen = sorted(
                items, key=lambda r: (-abs(r[key]), r["code"], r["type"], str(r))
            )
            rows = [
                [i, *(r[k] for k in fields)] for i, r in enumerate(chosen[:LISTED], 1)
            ]
            self.report.tables.append(
                {"title": title, "note": note, "columns": columns, "rows": rows}
            )

        def cities(items, test):
            return [
                r for r in items if len(r["code"]) == 7 and r["movement"] and test(r)
            ]

        states = [r for r in lines if len(r["code"]) == 2]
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
            "Largest relative movement by type",
            cities(types, lambda r: r["before"]),
            "relative",
            "Only types with vehicles in the earlier month. Read it with the counts.",
        )
        show(
            "Movement by type from a base of zero",
            cities(types, lambda r: r["before"] == 0),
            "movement",
            "A percentage does not exist for these types.",
        )
        show(
            "Largest RENAVAM movement",
            cities(renavam, lambda r: True),
            "movement",
            "Another base, with other coverage. It is never added to the plated fleet. "
            "Each edition has one month of it, so a correction cannot be separated.",
        )
        columns = [
            *("Rank", "Code", "UF", "Place", "Month", "Type"),
            *("Before", "After", "Revision", "%"),
        ]
        revised = [
            {
                "code": code,
                "uf": self.b.places[code]["uf"],
                "place": self.b.places[code]["name"],
                "month": month,
                "type": kind,
                "before": x,
                "after": y,
                "revision": y - x,
                "movement": y - x,
                "relative": relative(x, y),
            }
            for month, _, code, kind, x, y in self.revisions
            if len(code) == 7
        ]
        show(
            "Largest revisions",
            revised,
            "revision",
            "The same month with another count in the later edition.",
        )
        show(
            "Largest relative revisions",
            [r for r in revised if r["before"]],
            "relative",
            "Only counts that were not zero in the earlier edition.",
        )
        show(
            "Revisions from a base of zero",
            [r for r in revised if r["before"] == 0],
            "revision",
            "A percentage does not exist for these counts.",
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
            state = "absent from both" if month in self.absent else "compared"
            if month not in self.common:
                state = "left the window" if month < self.b.months[0] else "new"
            files = {True: "equal", False: "different"}.get(
                None if month in self.absent else self.unchanged_file.get(month)
            )
            rows.append([month, state, old, new, files, len(self.revised[month])])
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
