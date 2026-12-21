import importlib.util
from pathlib import Path
import unittest


def load_module():
    path = Path(__file__).with_name("commercial_api.py")
    spec = importlib.util.spec_from_file_location("commercial_api", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class TestCommercialAPIStripeConfig(unittest.TestCase):
    def test_plans_match_product_contract(self):
        mod = load_module()
        expected = [("starter", 9990), ("business", 29990), ("scale", 99990)]
        actual = [(code, amount) for code, _, amount, _, _ in mod.PLANS]
        self.assertEqual(actual, expected)
        self.assertEqual(mod.META["metadata[abastevo_billing_scope]"], "commercial_api")
        self.assertIn("invoice_payment.paid", mod.EVENTS)
        self.assertIn("charge.refunded", mod.EVENTS)
        self.assertEqual(mod.PORTAL_SITE, "https://developers.abastevo.com.br")
        self.assertIn('"login_page[enabled]": "true"', Path(__file__).with_name("commercial_api.py").read_text())


if __name__ == "__main__":
    unittest.main()
