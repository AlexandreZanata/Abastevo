"""Write differential vectors from the Decimal implementation only."""

import json
import random
from pathlib import Path

import engine

DIRECTORY = Path(__file__).resolve().parents[2] / "contracts/testdata/enterprise/fiscal"
NAMED = DIRECTORY / "tax-v1.json"
GENERATED = DIRECTORY / "tax-differential-v1.json"
SEED = 20261229
DATES = (
    "2026-01-01",
    "2026-12-31",
    "2027-01-01",
    "2027-02-28",
    "2027-03-01",
    "2027-12-31",
    "2028-01-01",
    "2029-01-01",
    "2030-12-31",
)


def load(path):
    return json.loads(path.read_text(encoding="utf-8"))


def result(table, kind, facts):
    try:
        return {"expected": engine.evaluate(table, kind, facts)}
    except engine.Refused as refused:
        return {"refusal": refused.reason}


def amount(rng):
    return rng.randrange(10 ** rng.choice((1, 3, 5, 7, 10)))


def common(rng):
    # Boundary dates without a CBS row stay, but most cases must calculate.
    date = rng.choice(DATES[:6] * 4 + DATES[6:])
    facts = {
        "date": date,
        "regime": "ORDINARY",
        "state": "99",
        "city": "9999999",
        "rounding": rng.choice(sorted(engine.MODES)),
    }
    if date < "2027":
        facts["duties"] = rng.choice(("MET", "NOT_MET"))
    return facts


def operation(rng):
    facts = common(rng)
    facts["lines"] = []
    for _ in range(rng.randint(1, 4)):
        if "2027" <= facts["date"] < "2028" and rng.random() < 0.3:
            facts["lines"].append(
                {
                    "treatment": "FUEL_TAXABLE",
                    "subject": "SYNTH-FUEL",
                    "price": amount(rng),
                    "quantity": f"{rng.randint(1, 9999)}.{rng.randrange(10**4):04}",
                    "unit": "L",
                }
            )
            continue
        price, additions = amount(rng), rng.randrange(1000)
        discount = rng.randint(0, price)
        icms = rng.randint(0, price - discount) // 5
        facts["lines"].append(
            {
                "treatment": "ON_VALUE",
                "subject": rng.choice(("", "", "SYNTH-60", "SYNTH-100")),
                "price": price,
                "additions": additions,
                "discount": discount,
                "icms": icms,
            }
        )
    return facts


def service(rng):
    facts = common(rng)
    price = amount(rng) + 1
    facts |= {
        "incidence": "9999999",
        "code": rng.choice(("140101", "140101", "070201", "170101")),
        "price": price,
        "unconditional_discount": rng.randint(0, price) // 4,
        "conditional_discount": rng.randint(0, price) // 10,
        "iss_party": "PROVIDER",
        "withheld": {"irrf": price * 15 // 1000, "csll": price // 100},
    }
    if facts["code"] == "140101":
        facts["iss_party"] = rng.choice(("PROVIDER", "CUSTOMER"))
        facts["benefit"] = {"percent": f"{rng.randrange(20)}.{rng.randrange(100):02}"}
    if facts["code"] != "170101":
        facts["deduction"] = {"percent": f"{rng.randrange(70)}.{rng.randrange(10**4)}"}
    if facts["date"] < "2027":
        facts |= {"pis": price * 65 // 10000, "cofins": price * 3 // 100}
    return facts


def simples(rng):
    return {
        "date": rng.choice(("2026-01-01", "2026-12-31")),
        "annex": rng.choice(("I", "III")),
        "trailing": rng.randint(1, rng.choice((10**7, 10**8, 360_000_000))),
        "revenue": amount(rng),
        "rounding": rng.choice(sorted(engine.MODES)),
    }


def allocate(rng):
    values = [amount(rng) for _ in range(rng.randint(1, 8))]
    return {"discount": rng.randint(0, sum(values)), "values": values}


def generate():
    rng = random.Random(SEED)
    table = engine.Table(load(NAMED)["table"], True)
    kinds = ((operation, 120), (service, 100), (simples, 80), (allocate, 40))
    cases = []
    for build, count in kinds:
        for index in range(1, count + 1):
            kind, facts = build.__name__, build(rng)
            case = {"id": f"differential-{kind}-{index}", "kind": kind, "input": facts}
            cases.append(case | result(table, kind, facts))
    return cases


def render():
    header = {
        "format_version": 1,
        "provenance": f"Python Decimal results, seed {SEED}. Uses the synthetic "
        "table in tax-v1.json. Never edit by hand.",
    }
    top = json.dumps(header, ensure_ascii=False, indent=0)[:-2]
    rows = [json.dumps(case, separators=(",", ":")) for case in generate()]
    return top + ',\n"cases": [\n' + ",\n".join(rows) + "\n]\n}\n"


if __name__ == "__main__":
    print(render(), end="")
