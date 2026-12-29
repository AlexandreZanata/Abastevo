"""Offline Abastevo Fiscal planning model. Amounts use integer BRL centavos."""

import argparse
from dataclasses import dataclass
from decimal import Decimal
from typing import NamedTuple


class Plan(NamedTuple):
    name: str
    price: int
    documents: int
    requests: int
    support: int


CARD_BPS, BILLING_BPS, CARD_FIXED = 399, 70, 39
TARGET_BPS = 2000
PLANS = (
    Plan("Starter", 29990, 100, 25000, 1500),
    Plan("Business", 59990, 1000, 150000, 3000),
    Plan("Scale", 159990, 5000, 1000000, 6000),
)


@dataclass(frozen=True)
class Scenario:
    mix: tuple[int, int, int] = (60, 30, 10)
    fixed_brl: int = 6000
    setup_brl: int = 60000
    tax_bps: int = 1000
    loss_bps: int = 200
    gateway_bps: int = 10638
    documents_pct: int = 100
    requests_pct: int = 100
    support_pct: int = 100

    def __post_init__(self):
        if len(self.mix) != len(PLANS) or sum(self.mix) == 0:
            raise ValueError("supply three counts with at least one subscriber")
        for value in (*self.mix, *(v for k, v in vars(self).items() if k != "mix")):
            if type(value) is not int or value < 0:
                raise ValueError("use nonnegative integers")
        if self.tax_bps + self.loss_bps + CARD_BPS + BILLING_BPS >= 10000:
            raise ValueError("combined revenue charges must be below 100%")


class Costs(NamedTuple):
    stripe: int
    gateway: int
    processing: int
    support: int
    tax: int
    loss: int


def round_cent(numerator, denominator):
    """Round a nonnegative rational value to the nearest integer, ties up."""
    return (2 * numerator + denominator) // (2 * denominator)


def ceil_div(numerator, denominator):
    return -(-numerator // denominator)


def costs(plan, scenario):
    """Estimate one paid term with one successful domestic card payment."""
    docs = ceil_div(plan.documents * scenario.documents_pct, 100)
    calls = ceil_div(plan.requests * scenario.requests_pct, 100)
    gateway = 9490 + 11 * max(0, docs - 100)
    return Costs(
        stripe=CARD_FIXED
        + round_cent(plan.price * CARD_BPS, 10000)
        + round_cent(plan.price * BILLING_BPS, 10000),
        gateway=round_cent(gateway * scenario.gateway_bps, 10000),
        processing=round_cent(3 * docs, 2) + round_cent(calls, 100),
        support=round_cent(plan.support * scenario.support_pct, 100),
        tax=round_cent(plan.price * scenario.tax_bps, 10000),
        loss=round_cent(plan.price * scenario.loss_bps, 10000),
    )


def price_target(items, scenario):
    """Whole BRL for 20% margin, with up to four half-cent rounding increases."""
    net_bps = 10000 - (
        CARD_BPS + BILLING_BPS + scenario.tax_bps + scenario.loss_bps + TARGET_BPS
    )
    if net_bps <= 0:
        return "unavailable"
    fixed = ceil_div(100 * scenario.fixed_brl, sum(scenario.mix))
    expense = fixed + items.gateway + items.processing + items.support + CARD_FIXED + 2
    return ceil_div(expense * 100, net_bps)


def money(cents):
    return f"{Decimal(cents) / 100:.2f}"


def report(scenario):
    count = sum(scenario.mix)
    fixed = 100 * scenario.fixed_brl
    revenue = 0
    contribution = 0
    lines = [
        "| Plan | Paid | BRL | Stripe | Gateway | Processing | Support | Tax | Loss | Variable | Contribution | Break-even | Target BRL |",
        "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |",
    ]
    for plan, paid in zip(PLANS, scenario.mix):
        items = costs(plan, scenario)
        variable = sum(items)
        unit = plan.price - variable
        revenue += paid * plan.price
        contribution += paid * unit
        threshold = ceil_div(fixed, unit) if unit > 0 else "unavailable"
        row = " | ".join(map(money, (plan.price, *items, variable, unit)))
        lines.append(
            f"| {plan.name} | {paid} | {row} | {threshold} | {price_target(items, scenario)} |"
        )

    result = contribution - fixed
    threshold = (
        ceil_div(fixed * count, contribution) if contribution > 0 else "unavailable"
    )
    payback = (
        f"{ceil_div(scenario.setup_brl * 100, result)} months"
        if result > 0
        else "unavailable"
    )
    lines.extend(
        [
            "",
            (
                f"Monthly revenue {money(revenue)}. Variable {money(revenue - contribution)}. "
                f"Fixed {money(fixed)}. Monthly result {money(result)}. "
                f"Margin {Decimal(result) * 100 / revenue:.2f}%."
            ),
            f"Break-even {threshold} at the average contribution. Payback {payback}.",
        ]
    )
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.ArgumentDefaultsHelpFormatter
    )
    parser.add_argument(
        "--mix",
        nargs=3,
        type=int,
        default=Scenario.mix,
        metavar=("STARTER", "BUSINESS", "SCALE"),
        help="paid subscriptions",
    )
    for name, help_text in (
        ("fixed_brl", "monthly portfolio overhead in BRL"),
        ("setup_brl", "one-time investment in BRL"),
        ("tax_bps", "revenue tax reserve in basis points"),
        ("loss_bps", "loss reserve in basis points"),
        ("gateway_bps", "gateway cost multiplier in basis points"),
        ("documents_pct", "document usage as a percentage of the plan"),
        ("requests_pct", "request usage as a percentage of the plan"),
        ("support_pct", "support cost as a percentage of base"),
    ):
        parser.add_argument(
            "--" + name.replace("_", "-"),
            type=int,
            default=getattr(Scenario, name),
            help=help_text,
        )
    try:
        args = parser.parse_args()
        args.mix = tuple(args.mix)
        print(report(Scenario(**vars(args))))
    except ValueError as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
