"""Second tax calculation, written from B-BR-FIS-150 to 159 with Decimal.

It reads the shared vector format directly and holds no rate. Keep it
independent: never translate a change from the Go package into this file.
"""

import datetime
import re
from decimal import (
    ROUND_DOWN,
    ROUND_HALF_EVEN,
    ROUND_HALF_UP,
    Context,
    Decimal,
    localcontext,
)

LIMIT = Decimal(10) ** 12
MODES = {
    "HALF_UP": ROUND_HALF_UP,
    "HALF_EVEN": ROUND_HALF_EVEN,
    "DOWN": ROUND_DOWN,
}
SCALES = {
    "rate": (6, Decimal(100)),
    "quantity": (4, Decimal(10) ** 7),
    "unit_rate": (6, Decimal(10) ** 6),
}
RTC = ("CBS", "IBS_STATE", "IBS_CITY")
SHARED = ("IRPJ", "CSLL", "COFINS", "PIS_PASEP", "CPP", "ICMS", "ISS")
FACTORS = {2029: Decimal("0.9"), 2030: Decimal("0.8")}
# Wide enough for every finite product. Only Simples divides, and its
# denominator is far below the digits kept here.
EXACT = Context(prec=120)


class Refused(Exception):
    def __init__(self, code, field):
        super().__init__(f"{code} at {field}")
        self.reason = [code, field]


def need(condition, code, field):
    if not condition:
        raise Refused(code, field)


def number(kind, text):
    places, top = SCALES[kind]
    match = re.fullmatch(r"(0|[1-9][0-9]*)(?:\.([0-9]+))?", text, re.ASCII)
    need(match, "INVALID_INPUT", "number")
    need(len(match[2] or "") <= places, "PRECISION_LOSS", "number")
    value = Decimal(text)
    need(value <= top, "OUT_OF_RANGE", "number")
    return value


def percent(row, name):
    return number("rate", row[name]) if row.get(name) else Decimal(0)


def show(value):
    text = format(value, "f")
    return text.rstrip("0").rstrip(".") if "." in text else text


def cents(value, mode, field):
    result = value.quantize(Decimal(1), rounding=MODES[mode])
    need(result <= LIMIT, "OUT_OF_RANGE", field)
    return result


def bounded(value, field, code):
    need(value >= 0, code, field)
    need(value <= LIMIT, "OUT_OF_RANGE", field)
    return value


def six_places(value, field):
    need(
        value == value.quantize(Decimal("0.000001")),
        "PRECISION_LOSS",
        field,
    )
    return value


def is_date(text):
    if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}", text or "", re.ASCII):
        return False
    try:
        datetime.date.fromisoformat(text)
    except ValueError:
        return False
    return True


def day(text):
    need(is_date(text), "INVALID_INPUT", "date")
    value = datetime.date.fromisoformat(text)
    need(2026 <= value.year <= 2030, "UNSUPPORTED_DATE", "date")
    return value


def text_ok(value, limit):
    return bool(value) and len(value.encode()) <= limit and value == value.strip()


def digits(value, width):
    return bool(re.fullmatch(rf"[0-9]{{{width}}}", value or "", re.ASCII))


def money(source, name, field):
    value = Decimal(source.get(name, 0))
    need(0 <= value <= LIMIT, "OUT_OF_RANGE", field)
    return value


class Table:
    """Validated rows. Dates in the wire format compare as text."""

    def __init__(self, rows, rehearsal):
        self.rates = rows.get("rates", [])
        self.reductions = rows.get("reductions", [])
        self.windows = rows.get("windows", [])
        self.bands = rows.get("bands", [])
        self.rehearsal = rehearsal
        self._admit("rate", self.rates, self._rate_ok, self._same_rate)
        self._admit(
            "reduction",
            self.reductions,
            lambda r: text_ok(r["subject"], 40),
            lambda a, b: a["subject"] == b["subject"],
        )
        self._admit("window", self.windows, self._window_ok, lambda a, b: True)
        self._admit("band", self.bands, self._band_ok, self._same_band)

    def _admit(self, name, rows, valid, same):
        for index, row in enumerate(rows):
            period = is_date(row["from"]) and is_date(row["until"])
            need(
                period and row["from"] <= row["until"] and valid(row),
                "INVALID_INPUT",
                name,
            )
            self._evidence(row["evidence"], name)
            for other in rows[:index]:
                shared = row["from"] <= other["until"] and other["from"] <= row["until"]
                need(
                    not (shared and same(row, other)),
                    "OVERLAPPING_VALIDITY",
                    name,
                )

    def _evidence(self, item, name):
        need(text_ok(item.get("act"), 200), "INVALID_INPUT", name + ".act")
        source, reviewer = item.get("source"), item.get("reviewer")
        reviewed_on = item.get("reviewed_on")
        https = bool(source) and source.startswith("https://")
        if item.get("synthetic"):
            clean = not reviewer and not reviewed_on and (https or not source)
            need(clean, "INVALID_INPUT", name + ".evidence")
            need(self.rehearsal, "UNREVIEWED", name + ".evidence")
        else:
            complete = https and text_ok(reviewer, 120) and is_date(reviewed_on)
            need(complete, "UNREVIEWED", name + ".evidence")

    @staticmethod
    def _same_rate(a, b):
        return all(
            a.get(k, "") == b.get(k, "") for k in ("tax", "jurisdiction", "subject")
        )

    @staticmethod
    def _rate_ok(row):
        kind, place = row["tax"], row["jurisdiction"]
        rate, less = percent(row, "rate"), percent(row, "less")
        subject, legacy = row.get("subject", ""), kind in ("ICMS", "ISS")
        if less > rate or (less and kind != "CBS"):
            return False
        if row.get("unit"):
            if kind != "CBS" or not subject or rate or not row.get("unit_rate"):
                return False
            if number("unit_rate", row["unit_rate"]) == 0:
                return False
        elif row.get("unit_rate"):
            return False
        if (row.get("transition") in ("STATUTORY", "ADJUSTED")) != legacy:
            return False
        if row.get("transition") and not legacy:
            return False
        city = ("deduction", "benefit", "withholding", "floor_exempt")
        if kind != "ISS" and any(row.get(k) for k in city):
            return False
        if kind == "CBS":
            return place == "BR"
        if kind in ("IBS_STATE", "ICMS"):
            return digits(place, 2)
        if kind == "IBS_CITY":
            return digits(place, 7)
        if kind != "ISS" or not digits(place, 7) or not subject or rate > 5:
            return False
        if row.get("floor_exempt"):
            return True
        floor = Decimal(2)
        if row["transition"] == "ADJUSTED":
            # A row may start outside the years that this engine calculates.
            floor *= FACTORS.get(int(row["from"][:4]), Decimal(1))
        return rate >= floor

    @staticmethod
    def _window_ok(row):
        parts = row["components"]
        return (
            bool(parts)
            and len(set(parts)) == len(parts)
            and set(parts) <= set(RTC)
            and row["collection"] in ("CONDITIONAL", "DISPLAY_ONLY", "COLLECTIBLE")
        )

    @staticmethod
    def _band_ok(row):
        def complete(pairs):
            names = [name for name, _ in pairs]
            values = [number("rate", value) for _, value in pairs]
            return (
                len(set(names)) == len(names)
                and set(names) <= set(SHARED)
                and all(values)
                and sum(values) == 100
            )

        own, excess = dict(row["shares"]), dict(row.get("excess", []))
        return (
            0 <= row["above"] < row["up_to"] <= LIMIT
            and 0 <= row["deduct"] <= LIMIT
            and percent(row, "rate") > 0
            and complete(row["shares"])
            and (
                not excess
                or complete(row["excess"])
                and "ISS" in own
                and set(excess) == set(own) - {"ISS"}
            )
        )

    @staticmethod
    def _same_band(a, b):
        return (
            a["annex"] == b["annex"]
            and a["above"] < b["up_to"]
            and b["above"] < a["up_to"]
        )

    def rate(self, kind, place, subject, date):
        for row in self.rates:
            key = (row["tax"], row["jurisdiction"], row.get("subject", ""))
            if key == (kind, place, subject) and row["from"] <= date <= row["until"]:
                return row
        raise Refused("NO_RATE", kind)

    def legacy_rate(self, kind, place, subject, date):
        when = day(date)
        need(kind in ("ICMS", "ISS"), "INVALID_INPUT", "tax")
        row = self.rate(kind, place, subject, date)
        value = percent(row, "rate")
        if row["transition"] == "STATUTORY":
            value *= FACTORS.get(when.year, Decimal(1))
        return six_places(value, kind + ".rate")


def collected(window, duties):
    """Whether displayed CBS and IBS are due in this window."""
    if window["collection"] == "CONDITIONAL":
        need(duties in ("MET", "NOT_MET"), "UNDECIDED_COLLECTION", "duties")
        return duties == "NOT_MET"
    need(not duties, "INVALID_INPUT", "duties")
    return window["collection"] == "COLLECTIBLE"


def operation(table, facts):
    date, mode = facts["date"], facts["rounding"]
    when = day(date)
    state, city = facts["state"], facts["city"]
    place = digits(state, 2) and digits(city, 7) and city.startswith(state)
    need(place, "INVALID_INPUT", "destination")
    need(mode in MODES, "INVALID_INPUT", "rounding")
    need(facts["regime"] == "ORDINARY", "UNSUPPORTED_REGIME", "regime")
    need(1 <= len(facts["lines"]) <= 990, "INVALID_INPUT", "lines")
    window = next((w for w in table.windows if w["from"] <= date <= w["until"]), None)
    need(window, "NO_WINDOW", "date")
    due = collected(window, facts.get("duties"))
    places = {"CBS": "BR", "IBS_STATE": state, "IBS_CITY": city}
    lines = []
    for line in facts["lines"]:
        lines.append(one_line(table, line, date, when.year, window, places, mode))
    totals = {
        kind: sum(line["taxes"][kind][1] for line in lines)
        for kind in window["components"]
    }
    net = bounded(sum(line["net"] for line in lines), "net", "INVALID_INPUT")
    for kind, value in totals.items():
        bounded(value, kind + ".displayed", "INVALID_INPUT")
    taxes = sum(totals.values()) if window["in_total"] else Decimal(0)
    return {
        "collection": window["collection"],
        "lines": [
            {
                "net": int(line["net"]),
                "base": int(line["base"]),
                "components": [
                    [kind, rate, int(value), int(value) if due else 0]
                    for kind, (rate, value) in line["taxes"].items()
                ],
            }
            for line in lines
        ],
        "totals": [[k, int(v), int(v) if due else 0] for k, v in totals.items()],
        "net": int(net),
        "document_total": int(bounded(net + taxes, "document_total", "INVALID_INPUT")),
        "charged_total": int(net + (taxes if due else 0)),
    }


def one_line(table, line, date, year, window, places, mode):
    names = ("price", "additions", "discount", "adjustment")
    names += ("icms", "iss", "pis", "cofins")
    values = {name: money(line, name, "line.amount") for name in names}
    subject, treatment = line.get("subject", ""), line["treatment"]
    quantity = number("quantity", line.get("quantity") or "0")
    known = ("ON_VALUE", "FUEL_TAXABLE", "FUEL_RESALE")
    need(treatment in known, "UNSUPPORTED_TREATMENT", "line.treatment")
    need(treatment != "FUEL_RESALE", "TAXED_UPSTREAM", "line.treatment")
    fuel = treatment == "FUEL_TAXABLE"
    outside = sum(values[name] for name in names[3:])
    if fuel:
        need(year in (2027, 2028), "UNSUPPORTED_DATE", "line.treatment")
        need(quantity > 0 and line.get("unit"), "INVALID_INPUT", "line.quantity")
        need(outside == 0, "CONFLICTING_RULE", "line.base")
    else:
        empty = quantity == 0 and not line.get("unit")
        need(empty, "INVALID_INPUT", "line.quantity")
    contributions = values["pis"] + values["cofins"]
    allowed = window["contributions"] or contributions == 0
    need(allowed, "CONFLICTING_RULE", "line.contributions")
    net = values["price"] + values["additions"] - values["discount"]
    bounded(net, "net", "NEGATIVE_BASE")
    base = bounded(net - outside, "base", "NEGATIVE_BASE")
    cut = {"cbs": "0", "ibs": "0"}
    if subject and not fuel:
        cut = next(
            (
                r
                for r in table.reductions
                if r["subject"] == subject and r["from"] <= date <= r["until"]
            ),
            None,
        )
        need(cut, "NO_RATE", "reduction")
    taxes = {}
    for kind in window["components"]:
        if fuel and kind == "CBS":
            need(subject, "NO_RATE", kind)
            row = table.rate(kind, places[kind], subject, date)
            need(row["unit"] == line["unit"], "UNIT_MISMATCH", "line.unit")
            reais = quantity * number("unit_rate", row["unit_rate"])
            taxes[kind] = ("", cents(reais * 100, mode, kind))
            continue
        row = table.rate(kind, places[kind], "", date)
        kept = 1 - percent(cut, "cbs" if kind == "CBS" else "ibs") / 100
        rate = (percent(row, "rate") - percent(row, "less")) * kept
        six_places(rate, kind + ".effective")
        taxes[kind] = (show(rate), cents(base * rate / 100, mode, kind))
    return {"net": net, "base": base, "taxes": taxes}


def service(table, facts):
    when, mode = day(facts["date"]), facts["rounding"]
    codes = digits(facts["incidence"], 7) and digits(facts["code"], 6)
    need(codes, "INVALID_INPUT", "service")
    need(mode in MODES, "INVALID_INPUT", "rounding")
    need(facts["regime"] == "ORDINARY", "UNSUPPORTED_REGIME", "regime")
    party = facts["iss_party"]
    need(party in ("PROVIDER", "CUSTOMER"), "INVALID_INPUT", "iss_party")
    price = money(facts, "price", "service.amount")
    discount = money(facts, "unconditional_discount", "service.amount")
    conditional = money(facts, "conditional_discount", "service.amount")
    own = money(facts, "pis", "service.amount")
    own += money(facts, "cofins", "service.amount")
    held = {
        name: money(facts.get("withheld", {}), name, "service.amount")
        for name in ("cp", "irrf", "csll", "pis", "cofins")
    }
    adjustments = {}
    for name in ("deduction", "benefit"):
        item = facts.get(name, {})
        amount = money(item, "amount", "service.amount")
        share = percent(item, "percent")
        need(not (amount and share), "INVALID_INPUT", "service.adjustment")
        adjustments[name] = (amount, share)
    contributions = own + held["pis"] + held["cofins"]
    need(
        when.year < 2027 or contributions == 0,
        "CONFLICTING_RULE",
        "service.contributions",
    )
    row = table.rate("ISS", facts["incidence"], facts["code"], facts["date"])
    reduced = False
    for name, value in adjustments.items():
        need(not any(value) or row.get(name), "NOT_PERMITTED", name)
        reduced = reduced or any(value)
    permitted = party == "PROVIDER" or row.get("withholding")
    need(permitted, "NOT_PERMITTED", "withholding")
    need(when.year < 2029 or not reduced, "UNSUPPORTED_DATE", "service.adjustment")

    after = bounded(price - discount, "discounted", "NEGATIVE_BASE")
    left, taken = after, {}
    for name, field in (("deduction", "deducted"), ("benefit", "iss.base")):
        amount, share = adjustments[name]
        taken[name] = cents(left * share / 100, mode, name) if share else amount
        left = bounded(left - taken[name], field, "NEGATIVE_BASE")
    rate = table.legacy_rate("ISS", facts["incidence"], facts["code"], facts["date"])
    iss = cents(left * rate / 100, mode, "iss")
    if reduced and not row.get("floor_exempt"):
        need(left * rate >= price * 2, "BELOW_ISS_FLOOR", "iss")
    withheld = sum(held.values()) + (iss if party == "CUSTOMER" else 0)
    net = bounded(after - conditional - withheld, "net", "NEGATIVE_NET")
    line = {
        "treatment": "ON_VALUE",
        "subject": facts.get("subject", ""),
        "price": price,
        "discount": discount,
        "adjustment": facts.get("base_adjustment", 0),
        "iss": iss,
        "pis": facts.get("pis", 0),
        "cofins": facts.get("cofins", 0),
    }
    keep = ("date", "state", "city", "regime", "rounding", "duties")
    rtc = operation(table, {k: facts.get(k) for k in keep} | {"lines": [line]})
    return {
        "deduction": int(taken["deduction"]),
        "benefit": int(taken["benefit"]),
        "base": int(left),
        "rate": show(rate),
        "iss": int(iss),
        "withheld": int(withheld),
        "net": int(net),
        "totals": rtc["totals"],
        "document_total": int(net) + rtc["document_total"] - rtc["net"],
        "charged_total": int(net) + rtc["charged_total"] - rtc["net"],
    }


def simples(table, facts):
    day(facts["date"])
    mode = facts["rounding"]
    need(mode in MODES, "INVALID_INPUT", "rounding")
    trailing = money(facts, "trailing", "revenue")
    revenue = money(facts, "revenue", "revenue")
    need(trailing, "START_OF_ACTIVITY", "trailing")
    need(trailing <= 360_000_000, "ABOVE_SUBLIMIT", "trailing")
    band = next(
        (
            b
            for b in table.bands
            if b["annex"] == facts["annex"]
            and b["from"] <= facts["date"] <= b["until"]
            and b["above"] < trailing <= b["up_to"]
        ),
        None,
    )
    need(band, "NO_BAND", "trailing")
    nominal = percent(band, "rate")
    # Percentage of the revenue. Kept as a fraction until each rounding.
    paid = trailing * nominal - Decimal(band["deduct"]) * 100
    need(paid > 0, "NEGATIVE_BASE", "effective.numerator")
    shares = {name: number("rate", value) for name, value in band["shares"]}
    total = cents(revenue * paid / trailing / 100, mode, "total")
    capped = paid * shares.get("ISS", 0) > 5 * 100 * trailing
    amounts = {}
    if capped:
        need(band.get("excess"), "NO_RATE", "iss_excess")
        split = {name: number("rate", value) for name, value in band["excess"]}
        paid_split = paid - 5 * trailing
        amounts["ISS"] = cents(revenue * 5 / 100, mode, "share.ISS")
    else:
        split, paid_split = shares, paid
    top = max(split.values())
    largest = next(name for name in split if split[name] == top)
    for name, share in split.items():
        if name != largest:
            exact = revenue * paid_split * share / trailing / 10000
            amounts[name] = cents(exact, mode, "share." + name)
    amounts[largest] = bounded(
        total - sum(amounts.values()), "share." + largest, "NEGATIVE_BASE"
    )
    effective = (paid / trailing).quantize(Decimal("0.000001"), rounding=MODES[mode])
    return {
        "nominal": show(nominal),
        "effective": show(effective),
        "total": int(total),
        "iss_capped": capped,
        "shares": [[name, int(amounts[name])] for name in shares],
    }


def allocate(discount, values):
    need(1 <= len(values) <= 990, "INVALID_INPUT", "values")
    need(0 <= discount <= LIMIT, "OUT_OF_RANGE", "discount")
    total = sum(values)
    fits = all(value >= 0 for value in values) and total <= LIMIT
    need(fits, "OUT_OF_RANGE", "values")
    need(discount <= total, "NEGATIVE_BASE", "discount")
    if not discount:
        return [0] * len(values)
    parts = [divmod(discount * value, total) for value in values]
    spare = discount - sum(part for part, _ in parts)
    order = sorted(range(len(values)), key=lambda i: (-parts[i][1], i))
    chosen = set(order[:spare])
    return [part + (i in chosen) for i, (part, _) in enumerate(parts)]


def reconcile(expected, declared, tolerance):
    need(tolerance in (0, 1), "INVALID_INPUT", "tolerance")
    same = len(declared["lines"]) == len(expected["lines"])
    need(same, "MISSING_COMPONENT", "lines")
    kinds = sorted(row[0] for row in expected["totals"])

    def values(pairs, field):
        complete = sorted(name for name, _ in pairs) == kinds
        need(complete, "MISSING_COMPONENT", field)
        for _, value in pairs:
            need(0 <= value <= LIMIT, "OUT_OF_RANGE", field)
        return dict(pairs)

    total = declared["document_total"]
    need(0 <= total <= LIMIT, "OUT_OF_RANGE", "document_total")
    rows = []
    lines = []
    for index, line in enumerate(expected["lines"], 1):
        field = f"lines.{index}"
        found = values(declared["lines"][index - 1], field)
        lines.append(found)
        for kind, _, displayed, _ in line["components"]:
            rows.append((f"{field}.{kind}", found[kind], displayed))
    totals = values(declared["totals"], "totals")
    for kind, displayed, _ in expected["totals"]:
        rows.append(("sum." + kind, totals[kind], sum(x[kind] for x in lines)))
        rows.append(("totals." + kind, totals[kind], displayed))
    rows.append(("document_total", total, expected["document_total"]))
    return [[p, a, b, abs(a - b) <= tolerance] for p, a, b in rows if a != b]


def evaluate(table, kind, facts):
    """Return the expected object or raise Refused for one vector."""
    with localcontext(EXACT):
        if kind == "operation":
            return operation(table, facts)
        if kind == "service":
            return service(table, facts)
        if kind == "simples":
            return simples(table, facts)
        if kind == "legacy":
            keys = ("tax", "jurisdiction", "subject", "date")
            return {"rate": show(table.legacy_rate(*(facts[k] for k in keys)))}
        if kind == "allocate":
            return {"shares": allocate(facts["discount"], facts["values"])}
        if kind == "reconcile":
            expected = operation(table, facts["operation"])
            found = reconcile(expected, facts["declared"], facts["tolerance"])
            return {"differences": found}
        if kind == "table":
            Table(facts["rows"], facts["mode"] == "REHEARSAL")
            return {"accepted": True}
        if kind == "number":
            places, _ = SCALES[facts["type"]]
            return {"value": int(number(facts["type"], facts["text"]).scaleb(places))}
    raise ValueError(f"unknown vector kind {kind}")
