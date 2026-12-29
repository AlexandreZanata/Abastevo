"""Check estimates in centavos without network access or real payment data."""

import unittest
from dataclasses import replace
from pathlib import Path

from model import PLANS, Scenario, costs, price_target, report, round_cent


class PricingTests(unittest.TestCase):
    def test_half_cent_rounds_up(self):
        self.assertEqual(round_cent(49, 100), 0)
        self.assertEqual(round_cent(50, 100), 1)
        self.assertEqual(round_cent(51, 100), 1)

    def test_full_use_includes_gateway_stripe_and_operating_reserves(self):
        self.assertEqual(
            [costs(plan, Scenario()) for plan in PLANS],
            [
                (1446, 10095, 400, 1500, 2999, 600),
                (2853, 20627, 3000, 3000, 5999, 1200),
                (7543, 67434, 17500, 6000, 15999, 3200),
            ],
        )

    def test_gateway_minimum_and_first_extra_document(self):
        low = Scenario(documents_pct=0, requests_pct=0, gateway_bps=10000)
        for percent, gateway in ((0, 9490), (100, 9490), (101, 9501)):
            with self.subTest(percent=percent):
                self.assertEqual(
                    costs(PLANS[0], replace(low, documents_pct=percent)).gateway,
                    gateway,
                )
        self.assertEqual(costs(PLANS[0], low).processing, 0)

    def test_full_starter_break_even_and_payback(self):
        self.assertIn("Monthly result -43.00", report(Scenario(mix=(46, 0, 0))))
        self.assertIn("Payback unavailable", report(Scenario(mix=(46, 0, 0))))
        self.assertIn("Monthly result 86.50", report(Scenario(mix=(47, 0, 0))))
        self.assertIn("Payback 9 months", report(Scenario(mix=(100, 0, 0))))

    def test_downside_can_lose_money_even_before_fixed_cost(self):
        high = Scenario(
            mix=(0, 0, 100),
            gateway_bps=13000,
            documents_pct=150,
            requests_pct=150,
            support_pct=200,
            tax_bps=1600,
            loss_bps=400,
        )
        self.assertGreater(sum(costs(PLANS[-1], high)), PLANS[-1].price)
        self.assertIn("Break-even unavailable", report(high))
        self.assertIn("Payback unavailable", report(high))

    def test_price_targets_cover_twenty_percent_margin(self):
        # Each tier carries the same share of overhead at 100 subscriptions.
        for plan, expected in zip(PLANS, (285, 517, 1532)):
            with self.subTest(plan=plan.name):
                self.assertEqual(
                    price_target(costs(plan, Scenario()), Scenario()), expected
                )
                proposed = plan._replace(price=expected * 100)
                self.assertGreaterEqual(
                    proposed.price * 80, 100 * (sum(costs(proposed, Scenario())) + 6000)
                )

    def test_target_unavailable_if_revenue_charges_consume_margin(self):
        self.assertIn("| unavailable |", report(Scenario(tax_bps=8000)))

    def test_published_pricing_table_matches_calculator(self):
        root = Path(__file__).resolve().parents[2]
        document = root / "docs/enterprise/fiscal/economics.md"
        self.assertIn(report(Scenario()), document.read_text(encoding="utf-8"))

    def test_rejects_invalid_scenarios(self):
        for args in (
            {"mix": (0, 0, 0)},
            {"mix": (-1, 1, 0)},
            {"mix": (1, 0)},
            {"tax_bps": 10000},
            {"loss_bps": -1},
            {"gateway_bps": -1},
            {"documents_pct": -1},
            {"requests_pct": -1},
            {"support_pct": -1},
            {"fixed_brl": -1},
            {"setup_brl": -1},
        ):
            with self.subTest(args=args), self.assertRaises(ValueError):
                report(Scenario(**args))
