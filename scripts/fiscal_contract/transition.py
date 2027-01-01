"""Extract reviewed boundary cases, never rates or executable instructions."""

import hashlib
import json
from datetime import date

import sources

CALENDAR = sources.DIRECTORY / "regulatory-calendar.md"
# Review edits to the underlying duties and evidence as well as row headers.
REVIEWED_SHA256 = "30ab71f534117af2403216de710a3b2046fd8663c94bdc49e7cdbb2b8192122c"
LAW = ("EC 132/2023, ADCT arts. 125–130", "updated LC 214/2025", "LC 227/2026")
SCHEDULE = ("Act 4", "7", "27", "official schedule")
COURT = (
    "PGFN statement of 23 December",
    "ADI 8053",
    "ADI 8071",
    "Ministry joint notice",
    "operative order, p. 16",
    "24 December RFB/CGIBS instructions",
)
EVENTS = ("Joint Act 12", "Ajuste SINIEF 07/05", "19/16")
FUEL = ("LC 192/2022", "Convênio ICMS 15/23", "Convênio ICMS 199/22")
# Dates are boundary-test anchors only. A range includes both endpoints.
CHANGE = (
    (
        "baseline",
        "Already applicable by end of 2026",
        "baseline",
        (),
        (*SCHEDULE, "CGSN 191 guidance"),
    ),
    (
        "display",
        "1 Jan–28 Feb 2027",
        "guidance",
        ("2027-01-01", "2027-02-28"),
        (*COURT, *SCHEDULE),
    ),
    ("early-scope", "1 Jan 2027", "schedule", ("2027-01-01",), SCHEDULE),
    ("monthly", "15 Feb 2027", "schedule", ("2027-02-15",), SCHEDULE),
    ("registration", "28 Feb 2027", "guidance", ("2027-02-28",), COURT),
    (
        "collection",
        "1 Mar 2027",
        "guidance",
        ("2027-03-01",),
        (*COURT, *LAW, "Senate Resolution 61/2026", "Law 15,588/2026"),
    ),
    ("prior-credits", "1 Mar 2027", "guidance", ("2027-03-01",), COURT),
    ("later-scope", "1 Mar 2027", "schedule", ("2027-03-01",), SCHEDULE),
    ("adjustment", "16 Apr 2027", "guidance", ("2027-04-16",), COURT),
    (
        "technical",
        "During 2027",
        "pending deployment",
        (),
        (
            "SVRS technical notices",
            "Paraná implementation history",
            "deferred rejection",
        ),
    ),
    ("deadlines", "1 Jan 2028", "law", ("2028-01-01",), (*LAW, "Joint Act 12")),
    ("legacy-2029", "1 Jan 2029", "law", ("2029-01-01",), LAW),
    (
        "credentials",
        "By 2–3 Mar 2029",
        "credential transition",
        ("2029-03-02", "2029-03-03"),
        (
            "ITI committee guidance",
            "ITI corporate certificate guidance",
            "ICP-Brasil Resolution 211 and amendments",
        ),
    ),
    ("legacy-2030", "1 Jan 2030", "law", ("2030-01-01",), LAW),
)
BOUNDARIES = (
    ("fuel-units", "31 Jan → 1 Feb 2027", "fuel", ("2027-01-31", "2027-02-01"), FUEL),
    (
        "fuel-streams",
        "1 Mar 2027",
        "fuel",
        ("2027-03-01",),
        (*FUEL, "Joint Act 26/2026"),
    ),
    ("fuel-refresh", "2028–30", "fuel", (), FUEL),
)
CORRECTIONS = tuple(
    (key, label, "event", ("2028-01-01",), EVENTS)
    for key, label in (
        ("cancel-goods", "Ordinary NF-e cancellation"),
        ("cancel-retail", "Ordinary NFC-e cancellation"),
        ("cancel-service", "Ordinary NFS-e cancellation"),
        ("substitution", "Contingency substitution"),
    )
)
EXCEPTIONS = (
    (
        "fuel-early",
        "- **2027–28.**",
        "fuel",
        (),
        (*LAW, "Joint Portaria MF/CGIBS 14/2026"),
    ),
    ("fuel-late", "- **2029–30.**", "fuel", (), LAW),
    (
        "offline-retail",
        "- On **5 April 2027**",
        "contingency",
        ("2027-04-05",),
        ("19/16",),
    ),
    (
        "substitution-goods",
        "**5 May 2027**",
        "contingency",
        ("2027-05-05",),
        ("Ajuste SINIEF 07/05",),
    ),
    (
        "temporary-relief",
        "- Review [Joint Act 8/2026]",
        "exception",
        (),
        ("Joint Act 8/2026", "Joint Act 12"),
    ),
)


def build(text, catalog):
    lines = text.splitlines()
    day = catalog["review_date"]
    if (
        f"**Documentary review as of {day}.**" not in text
        or catalog["network_authorized"] is not False
    ):
        raise ValueError("review date or execution authority")
    urls = {}
    for row in catalog["sources"]:
        for ref in row["references"]:
            if ref["file"] != CALENDAR.relative_to(sources.ROOT).as_posix():
                continue
            line = ref["line"] - 1
            if (
                not 0 <= line < len(lines)
                or sources.publisher(row["url"]) != row["host"]
            ):
                raise ValueError("unreviewed calendar source")
            label = ref["label"]
            if urls.setdefault(label, row["url"]) != row["url"]:
                raise ValueError("ambiguous reference")

    def position(marker):
        hits = [i for i, line in enumerate(lines) if marker in line]
        if len(hits) != 1:
            raise ValueError("missing or repeated calendar marker")
        return hits[0]

    def item(spec, i, body):
        key, marker, category, dates, labels = spec
        if marker not in lines[i] or not all(label in urls for label in labels):
            raise ValueError("review source mapping")
        return {
            "key": key,
            "marker": marker,
            "category": category,
            "dates": [date.fromisoformat(d).isoformat() for d in dates],
            "line": i + 1,
            "text": body,
            "sources": [urls[label] for label in labels],
        }

    def paragraph(spec):
        i = position(spec[1])
        stop = i + 1
        while (
            stop < len(lines)
            and lines[stop]
            and (spec[0] == "judicial-review" or lines[stop].startswith(" "))
        ):
            stop += 1
        return item(spec, i, " ".join(line.strip() for line in lines[i:stop]))

    items = []
    for heading, specs in (
        ("| Effective window | What changes for the issuer | Required check |", CHANGE),
        (
            "| Boundary | Change to test under clause 7 | Failure to prevent |",
            BOUNDARIES,
        ),
        (
            "| Operation | 2027 and special cases | National deadline from 1 Jan 2028 under art. 208 |",
            CORRECTIONS,
        ),
    ):
        start = position(heading) + 2
        if lines[start - 1] != "|---|---|---|":
            raise ValueError("unexpected table shape")
        if start + len(specs) >= len(lines) or lines[start + len(specs)].strip():
            raise ValueError("review calendar row count")
        for i, spec in enumerate(specs, start):
            row = lines[i].split("|")
            if (
                len(row) != 5
                or row[0]
                or row[4]
                or row[1].strip() != spec[1]
                or not all(s.strip() for s in row[1:4])
            ):
                raise ValueError("review calendar columns")
            category = spec[2]
            if (
                specs is CHANGE
                and category != "baseline"
                and not row[2].strip().lower().startswith(f"**{category}.**")
            ):
                raise ValueError("review applicability")
            event = item(spec, i, lines[i])
            event["columns"] = dict(
                zip(
                    (v.strip() for v in heading.split("|")[1:4]),
                    (v.strip() for v in row[1:4]),
                    strict=True,
                )
            )
            items.append(event)
    items.extend(paragraph(spec) for spec in EXCEPTIONS)
    warning = paragraph(
        ("judicial-review", "**Critical exception for 2027.**", "guidance", (), COURT)
    )
    digest = hashlib.sha256(text.encode()).hexdigest()
    if digest != REVIEWED_SHA256:
        raise ValueError(
            "calendar changed, review evidence and boundary cases before updating the pin"
        )
    return {
        "format_version": 1,
        "review_date": day,
        "network_authorized": False,
        "automatic_decisions": False,
        "purpose": "Review dates only. Recheck court orders, current law, deployment, jurisdiction, taxpayer and competence before any decision.",
        "file": CALENDAR.relative_to(sources.ROOT).as_posix(),
        "sha256": digest,
        "court_review": warning,
        "items": items,
    }


if __name__ == "__main__":
    print(
        json.dumps(
            build(CALENDAR.read_bytes().decode(), sources.index()),
            indent=2,
            ensure_ascii=False,
        )
    )
