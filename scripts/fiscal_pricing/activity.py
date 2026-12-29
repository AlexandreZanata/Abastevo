"""Offline margin signals for one Fiscal organization and term (B-BR-FIS-037)."""

import argparse
from dataclasses import dataclass

from model import PLANS, TARGET_BPS, Scenario, ceil_div, costs

TIERS = {plan.name.upper(): plan for plan in PLANS}
BASE = Scenario()
PORTFOLIO = sum(BASE.mix)
MILLION = 1_000_000
DEFAULT_COST = 10_000  # BRL centavos per million outcomes, BRL 0.0001 each.


@dataclass(frozen=True)
class Estimate:
    """All amounts use millionths of one centavo, including the thresholds."""

    baseline: int
    target: int
    replay_expense: int
    refusal_expense: int

    @property
    def extra(self):
        return self.replay_expense + self.refusal_expense

    @property
    def result(self):
        return self.baseline - self.extra

    @property
    def remaining(self):
        return self.result - self.target

    @property
    def signal(self):
        if self.remaining <= 0:
            return "REVIEW"
        if self.extra >= self.remaining:
            return "INVESTIGATE"
        return "BELOW_HALF"


def brl(amount):
    """Keep subcent differences visible without floating-point conversion."""
    whole, fraction = divmod(abs(amount), 100 * MILLION)
    digits = f"{fraction:08d}".rstrip("0").ljust(2, "0")
    return f"{'-' if amount < 0 else ''}{whole}.{digits}"


def estimate(
    plan,
    replays,
    refusals,
    *,
    accounts=PORTFOLIO,
    replay_cost=DEFAULT_COST,
    refusal_cost=DEFAULT_COST,
    quota_exceeded=None,
    rate_limited=None,
    quota_cost=None,
    rate_cost=None,
):
    """Reserve full included usage once, then add only uncharged outcomes."""
    if not isinstance(plan, str) or plan not in TIERS:
        raise ValueError("choose STARTER, BUSINESS or SCALE")
    if quota_exceeded is None and rate_limited is None:
        if quota_cost is not None or rate_cost is not None:
            raise ValueError("subset costs require both refusal subset counts")
        quota_exceeded = rate_limited = 0
    if quota_cost is None:
        quota_cost = refusal_cost
    if rate_cost is None:
        rate_cost = refusal_cost
    for value in (
        replays,
        refusals,
        accounts,
        replay_cost,
        refusal_cost,
        quota_exceeded,
        rate_limited,
        quota_cost,
        rate_cost,
    ):
        if type(value) is not int or value < 0:
            raise ValueError(
                "use nonnegative integers and supply subset counts together"
            )
    if accounts == 0:
        raise ValueError("at least one paid account is required")
    other = refusals - quota_exceeded - rate_limited
    if other < 0:
        raise ValueError("refusal subsets exceed total refusals")

    tier = TIERS[plan]
    fixed = ceil_div(BASE.fixed_brl * 100, accounts)
    return Estimate(
        baseline=(tier.price - sum(costs(tier, BASE)) - fixed) * MILLION,
        target=ceil_div(tier.price * TARGET_BPS, 10_000) * MILLION,
        replay_expense=replays * replay_cost,
        refusal_expense=other * refusal_cost
        + quota_exceeded * quota_cost
        + rate_limited * rate_cost,
    )


def main(argv=None):
    parser = argparse.ArgumentParser(
        description=__doc__,
        allow_abbrev=False,
        epilog="Use manual aggregate counts only. Never paste private responses or keys.",
    )
    parser.add_argument("--plan", required=True, choices=TIERS)
    parser.add_argument(
        "--replays", type=int, required=True, help="accepted free recoveries"
    )
    parser.add_argument(
        "--refusals",
        type=int,
        required=True,
        help="all verified refusals, including both limits",
    )
    parser.add_argument(
        "--accounts",
        type=int,
        default=PORTFOLIO,
        help="paid portfolio size for overhead allocation (default 100)",
    )
    parser.add_argument(
        "--quota-exceeded", type=int, help="quota refusals within the total"
    )
    parser.add_argument(
        "--rate-limited",
        type=int,
        help="verified replay limit refusals within the total",
    )
    prices = parser.add_argument_group("Assumed BRL centavos per million outcomes")
    prices.add_argument(
        "--replay-cost",
        type=int,
        default=DEFAULT_COST,
        help="free recoveries (default 10000)",
    )
    prices.add_argument(
        "--refusal-cost",
        type=int,
        default=DEFAULT_COST,
        help="all refusals unless overridden (default 10000)",
    )
    prices.add_argument("--quota-cost", type=int, help="quota subset override")
    prices.add_argument("--rate-cost", type=int, help="replay limit subset override")
    args = parser.parse_args(argv)
    try:
        value = estimate(**vars(args))
    except ValueError as exc:
        parser.error(str(exc))
    print(f"{args.plan} | {args.accounts} paid accounts | {value.signal}")
    print("Offline estimate for one term. Activity may be partial. No billing changes.")
    for label, amount in (
        ("Baseline after overhead", value.baseline),
        ("Target result", value.target),
        ("Starting buffer", value.baseline - value.target),
        ("Free recovery cost", value.replay_expense),
        ("Total refusal cost", value.refusal_expense),
        ("Extra cost", value.extra),
        ("Result after overhead", value.result),
        ("Remaining buffer", value.remaining),
    ):
        print(f"{label} BRL {brl(amount)}")


if __name__ == "__main__":
    main()
