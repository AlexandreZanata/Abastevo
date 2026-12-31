"""Checks, divergence rows, the verdict and their stable JSON, CSV and Markdown."""

import csv
import io
import json
import re

STATUSES = ("pass", "info", "review", "unverified", "divergence")
VERDICT = {
    "pass": "pass",
    "info": "pass",
    "review": "review",
    "unverified": "incomplete",
    "divergence": "divergence",
}
EXIT = {"pass": 0, "divergence": 1, "operational": 2, "review": 3, "incomplete": 3}
COLUMNS = (
    "check",
    "status",
    "class",
    "source",
    "month",
    "code",
    "place",
    "type",
    "expected",
    "observed",
    "difference",
    "relative",
    "note",
)
SHOWN = 20
_FORMULA = re.compile(r"^[\s'\"]*[=+\-@\uff1d\uff0b\uff0d\uff20]|^[\t\r\n]")


class Problem(Exception):
    """An operational failure. It carries fixed words and never input text."""

    def __init__(self, label, stage, *, month="", source=""):
        super().__init__(label)
        self.data = {"class": label, "stage": stage, "month": month, "source": source}


def encode(data):
    """The one JSON form of every comparable output."""
    text = json.dumps(
        data, sort_keys=True, ensure_ascii=False, allow_nan=False, indent=1
    )
    return (text + "\n").encode()


def relative(old, new):
    """Percent of the older count. Only a count above zero can be a base."""
    if not old or old < 0 or new is None:
        return None
    try:
        return round((new - old) * 100 / old, 6)
    except OverflowError:
        return None


def order(row):
    return tuple(str(row.get(name) or "") for name in COLUMNS)


class Report:
    def __init__(self, command, scope):
        self.command = command
        self.scope = scope
        self.subject = {}
        self.figures = {}
        self.tables = []
        self.checks = {}
        self.rows = []
        self.lists = {}

    def check(self, name, examined=1, *, note=""):
        """Register a check. It passes unless a row of the same name says otherwise."""
        entry = self.checks.setdefault(name, {"examined": 0, "note": ""})
        entry["examined"] += examined
        entry["note"] = note or entry["note"]

    def row(self, check, label, status="divergence", **fields):
        """One proven difference, one item to review or one thing left unverified."""
        if check not in self.checks:
            self.check(check, 0)
        expected, observed = fields.get("expected"), fields.get("observed")
        if isinstance(expected, int) and isinstance(observed, int):
            fields.setdefault("difference", observed - expected)
            fields.setdefault("relative", relative(expected, observed))
        self.rows.append({"check": check, "class": label, "status": status, **fields})

    def summary(self):
        result, found = [], {}
        for row in self.rows:
            found.setdefault(row["check"], []).append(row["status"])
        for name in sorted(self.checks):
            entry = self.checks[name]
            rows = found.get(name, [])
            status = max(rows, key=STATUSES.index, default="pass")
            if status == "info":
                status = "pass"
            if status == "pass" and not entry["examined"]:
                status = "unverified"
            line = {"id": name, "status": status, "examined": entry["examined"]}
            line |= {s: rows.count(s) for s in STATUSES[2:]}
            if entry["note"]:
                line["note"] = entry["note"]
            result.append(line)
        return result

    def finish(self):
        """Every comparable file by name, and the exit status."""
        self.rows.sort(key=order)
        checks = self.summary()
        worst = max((c["status"] for c in checks), key=STATUSES.index)
        verdict = VERDICT[worst]
        classes = {}
        for row in self.rows:
            classes[row["class"]] = classes.get(row["class"], 0) + 1
        data = {
            "version": 1,
            "command": self.command,
            "scope": self.scope,
            "subject": self.subject,
            "verdict": verdict,
            "exit": EXIT[verdict],
            "checks": checks,
            "classes": classes,
            "figures": self.figures,
            "tables": self.tables,
        }
        files = {
            "report.json": encode(data),
            "divergences.csv": table(COLUMNS, self.rows),
            "report.md": markdown(data, self.rows),
        } | {name: table(*content) for name, content in self.lists.items()}
        return files, EXIT[verdict], verdict


def table(columns, rows):
    text = io.StringIO()
    writer = csv.DictWriter(text, columns, lineterminator="\n", restval="")
    writer.writeheader()
    for row in rows:
        # A spreadsheet must show an official label, never run it as a formula.
        writer.writerow(
            {
                k: "'" + v if isinstance(v, str) and v and _FORMULA.match(v) else v
                for k, v in row.items()
            }
        )
    return text.getvalue().encode()


def cell(value):
    if value is None:
        return "—"
    if isinstance(value, bool):
        return "yes" if value else "no"
    if isinstance(value, int):
        return f"{value:,}"
    if isinstance(value, dict):
        return " · ".join(cell(v) for v in value.values())
    if isinstance(value, list):
        return ", ".join(cell(v) for v in value) or "—"
    return str(value).replace("|", "\\|").replace("\n", " ") or "—"


def grid(columns, rows):
    lines = ["| " + " | ".join(columns) + " |", "|" + "---|" * len(columns)]
    lines += ["| " + " | ".join(cell(v) for v in row) + " |" for row in rows]
    return lines


def markdown(data, rows):
    lines = [
        f"# Mercado audit · {data['command']}",
        "",
        f"Verdict **{data['verdict']}**, exit {data['exit']}.",
        "",
    ]
    for group in ("subject", "scope"):
        lines += [f"* {k}: `{cell(v)}`" for k, v in data[group].items()]
    lines += ["", "## Checks", ""]
    lines += grid(
        ("Check", "Status", "Examined", "Divergences", "Review", "Unverified", "Note"),
        [
            [
                c["id"],
                c["status"],
                c["examined"],
                c["divergence"],
                c["review"],
                c["unverified"],
                c.get("note", ""),
            ]
            for c in data["checks"]
        ],
    )
    for item in data["tables"]:
        lines += ["", f"## {item['title']}", ""]
        if item.get("note"):
            lines += [item["note"], ""]
        lines += grid(item["columns"], item["rows"]) if item["rows"] else ["None."]
    lines += ["", "## Differences", ""]
    if rows:
        first = sorted(rows, key=lambda r: -STATUSES.index(r["status"]))
        shown = [[r.get(k) for k in COLUMNS[:-1]] for r in first[:SHOWN]]
        lines += grid(COLUMNS[:-1], shown)
        if len(rows) > SHOWN:
            lines += [
                "",
                (
                    f"{SHOWN} of {len(rows):,} rows, the worst status first. "
                    "All are in `divergences.csv`."
                ),
            ]
    else:
        lines += ["None."]
    return ("\n".join(lines) + "\n").encode()
