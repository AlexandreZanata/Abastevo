"""Offline margin checks using synthetic counts, never signed requests."""

import io
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

from activity import brl, estimate, main
from model import PLANS, Scenario, costs


class ActivityTests(unittest.TestCase):
    def test_plan_buffers_and_thresholds_at_full_allowance(self):
        for plan, baseline, target, capacity in (
            ("STARTER", "69.50", "59.98", 95200),
            ("BUSINESS", "173.11", "119.98", 531300),
            ("SCALE", "363.14", "319.98", 431600),
        ):
            with self.subTest(plan=plan):
                clean = estimate(plan, 0, 0)
                self.assertEqual(brl(clean.result), baseline)
                self.assertEqual(brl(clean.target), target)
                for count, signal in (
                    (capacity // 2 - 1, "BELOW_HALF"),
                    (capacity // 2, "INVESTIGATE"),
                    (capacity - 1, "INVESTIGATE"),
                    (capacity, "REVIEW"),
                    (capacity + 1, "REVIEW"),
                ):
                    self.assertEqual(estimate(plan, count, 0).signal, signal)
                self.assertEqual(estimate(plan, 0, capacity).remaining, 0)

    def test_default_rates_agree_with_existing_processing_reserve(self):
        for plan in PLANS:
            extra = (
                costs(plan, Scenario()).processing
                - costs(plan, Scenario(requests_pct=0)).processing
            )
            name = plan.name.upper()
            self.assertEqual(estimate(name, plan.requests, 0).extra, extra * 1000000)
            self.assertEqual(estimate(name, 0, plan.requests).extra, extra * 1000000)

    def test_subsets_never_add_to_total_refusals(self):
        counts = {"quota_exceeded": 3, "rate_limited": 4}
        prices = {"replay_cost": 12000, "refusal_cost": 5000}
        pooled = estimate("STARTER", 2, 10, **prices)
        self.assertEqual(estimate("STARTER", 2, 10, **counts, **prices), pooled)
        split = estimate(
            "STARTER", 2, 10, **counts, **prices, quota_cost=2000, rate_cost=1000
        )
        self.assertEqual(split.extra, 2 * 12000 + 3 * 5000 + 3 * 2000 + 4 * 1000)
        zero = estimate("STARTER", 0, 7, **counts, quota_cost=0, rate_cost=0)
        self.assertEqual(zero.extra, 0)

    def test_portfolio_changes_only_the_overhead_allocation(self):
        low = estimate("STARTER", 1, 1, accounts=3)
        other = estimate("STARTER", 1, 1, accounts=7)
        self.assertEqual(low.extra, other.extra)
        self.assertEqual(brl(other.result), "-727.6502")
        self.assertEqual(estimate("STARTER", 0, 0, accounts=86).signal, "REVIEW")
        self.assertEqual(estimate("STARTER", 0, 0, accounts=87).signal, "BELOW_HALF")

    def test_documented_stress_rows_use_exact_subcent_thresholds(self):
        doc = (
            Path(__file__).resolve().parents[2] / "docs/enterprise/fiscal/economics.md"
        )
        text = doc.read_text(encoding="utf-8")
        for heading, replays, refusals, options in (
            ("Default costs, one command", 86400, 1209600, {}),
            ("Default costs, 15 commands", 1296000, 0, {}),
            *(
                (
                    f"Rate refusals at {price} centavos per million",
                    86400,
                    1209600,
                    {"quota_exceeded": 0, "rate_limited": 1209600, "rate_cost": price},
                )
                for price in (72, 73)
            ),
        ):
            value = estimate("STARTER", replays, refusals, **options)
            row = " | ".join(map(brl, (value.extra, value.result, value.remaining)))
            self.assertIn(f"| {heading} | {row} | {value.signal} |", text)

    def test_reject_unknown_inconsistent_or_fractional_inputs(self):
        for change in (
            {"plan": "FREE"},
            {"replays": -1},
            {"refusals": 1.5},
            {"refusals": True},
            {"accounts": 0},
            {"accounts": -1},
            {"replay_cost": -1},
            {"refusal_cost": "0"},
            {"quota_cost": 0},
            {"rate_cost": 0},
            {"quota_exceeded": 2},
            {"rate_limited": 1},
            {"quota_exceeded": 3, "rate_limited": 1},
            {"quota_exceeded": -1, "rate_limited": 1},
            {"quota_exceeded": 0, "rate_limited": 0, "rate_cost": -5},
        ):
            with self.subTest(change=change), self.assertRaises(ValueError):
                estimate(**{"plan": "STARTER", "replays": 1, "refusals": 3, **change})

    def test_cli_manual_counts_and_partial_observation_warning(self):
        out = io.StringIO()
        args = "--plan STARTER --replays 86400 --refusals 1209600 --accounts 100"
        with redirect_stdout(out):
            main(args.split())
        self.assertIn("REVIEW", out.getvalue())
        self.assertIn("BRL -60.10", out.getvalue())
        self.assertIn("partial", out.getvalue())
        for invalid in ("", args + " --quota-cost 0", args + " --accounts 2.5"):
            with redirect_stderr(io.StringIO()), self.assertRaises(SystemExit) as error:
                main(invalid.split())
            self.assertEqual(error.exception.code, 2)
