#!/usr/bin/env python3
"""Provision only Mercado Pro resources using the signed-in Stripe CLI."""

import argparse
import json
import os
from pathlib import Path

from pauta import cli

SITE = "https://abastevo.com.br"
VERSION = "2026-09-30.endive"
EVENTS = [
    "checkout.session.completed",
    "checkout.session.expired",
    "customer.subscription.created",
    "customer.subscription.updated",
    "customer.subscription.deleted",
    "invoice.paid",
    "invoice.payment_failed",
    "invoice_payment.paid",
    "charge.refunded",
    "charge.dispute.created",
    "charge.dispute.closed",
]
META = {"metadata[app]": "abastevo", "metadata[abastevo_billing_scope]": "market_pro"}


def provision(root, mode, account_id, webhook):
    if mode not in ("live", "test"):
        raise SystemExit("Invalid mode")
    live = mode == "live"
    flags = ["--live"] if live else []
    account = cli("get", "/v1/account", *flags)
    if account.get("id") != account_id or account.get("country") != "BR":
        raise SystemExit("Wrong merchant")
    if live and not account.get("charges_enabled"):
        raise SystemExit("Merchant cannot accept charges")
    root = root.resolve()
    if root.is_relative_to(Path(__file__).resolve().parents[2]):
        raise SystemExit("Store provider state outside the checkout")
    os.umask(0o077)
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    if root.stat().st_mode & 0o077 or root.stat().st_uid != os.getuid():
        raise SystemExit("State directory must belong to the operator with mode 700")
    path = root / f"market-{mode}.json"
    if path.is_symlink() or (
        path.exists()
        and (path.stat().st_uid != os.getuid() or path.stat().st_mode & 0o077)
    ):
        raise SystemExit("Private state file required")
    state = json.loads(path.read_text()) if path.exists() else {"account": account_id}
    if state["account"] != account_id:
        raise SystemExit("Wrong state directory")

    def ensure(key, endpoint, fields):
        resource = "/v1/" + endpoint
        if key in state:
            result = cli("get", resource + "/" + state[key]["id"], *flags)
        else:
            args = [
                "post",
                resource,
                *flags,
                "--confirm",
                "-i",
                f"abastevo-market-{mode}-v1-{key}",
            ]
            for name, value in {**META, **fields}.items():
                args.extend(["-d", name + "=" + value])
            result = cli(*args)
        meta = result.get("metadata", {})
        if (
            result.get("livemode") is not live
            or meta.get("app") != "abastevo"
            or meta.get("abastevo_billing_scope") != "market_pro"
        ):
            raise SystemExit("Stripe scope mismatch: " + key)
        if key in state and state[key]["id"] != result["id"]:
            raise SystemExit("Stripe ID mismatch: " + key)
        if key not in state:
            saved = {"id": result["id"]}
            if key == "webhook":
                saved["secret"] = result["secret"]
            state[key] = saved
            temp = path.with_suffix(".part")
            with temp.open("x") as f:
                json.dump(state, f)
                f.flush()
                os.fsync(f.fileno())
            temp.replace(path)
        print(f"{mode} {key} verified", flush=True)
        return result

    product = ensure(
        "product",
        "products",
        {
            "name": "Abastevo Mercado Pro",
            "description": "Compare municípios e identifique oportunidades com os dados de frota do Abastevo Mercado.",
        },
    )
    price = ensure(
        "price",
        "prices",
        {
            "product": product["id"],
            "unit_amount": "4990",
            "currency": "brl",
            "recurring[interval]": "month",
            "recurring[interval_count]": "1",
            "lookup_key": "abastevo_market_pro_monthly_v1",
        },
    )
    if not (
        product["active"]
        and price["active"]
        and price["product"] == product["id"]
        and price["unit_amount"] == 4990
        and price["currency"] == "brl"
        and price["recurring"]["usage_type"] == "licensed"
        and price["recurring"]["interval"] == "month"
        and price["recurring"]["interval_count"] == 1
    ):
        raise SystemExit("Unexpected price")
    portal = ensure(
        "portal",
        "billing_portal/configurations",
        {
            "business_profile[headline]": "Gerencie sua assinatura do Abastevo Mercado Pro",
            "business_profile[privacy_policy_url]": SITE + "/privacidade/",
            "business_profile[terms_of_service_url]": SITE + "/termos/",
            "default_return_url": SITE + "/mercado/pro/?pagamento=portal",
            "features[subscription_cancel][enabled]": "true",
            "features[subscription_cancel][mode]": "at_period_end",
            "features[subscription_cancel][proration_behavior]": "none",
            "features[payment_method_update][enabled]": "true",
            "features[invoice_history][enabled]": "true",
            "features[customer_update][enabled]": "false",
            "features[subscription_update][enabled]": "false",
            "login_page[enabled]": "false",
        },
    )
    features = portal["features"]
    cancellation = features["subscription_cancel"]
    if not (
        portal["active"]
        and cancellation["enabled"]
        and cancellation["mode"] == "at_period_end"
        and cancellation["proration_behavior"] == "none"
        and features["invoice_history"]["enabled"]
        and features["payment_method_update"]["enabled"]
        and not features["customer_update"]["enabled"]
        and not features.get("subscription_pause", {}).get("enabled")
        and not portal.get("login_page", {}).get("enabled")
        and not features["subscription_update"]["enabled"]
        and portal["default_return_url"] == SITE + "/mercado/pro/?pagamento=portal"
    ):
        raise SystemExit("Unexpected portal configuration")
    if webhook:
        callback = SITE + "/v1/market/pro/webhook"
        endpoint = ensure(
            "webhook",
            "webhook_endpoints",
            {
                "url": callback,
                "api_version": VERSION,
                "description": "Abastevo Mercado Pro",
                **{f"enabled_events[{i}]": value for i, value in enumerate(EVENTS)},
            },
        )
        if not (
            endpoint["status"] == "enabled"
            and endpoint["url"] == callback
            and endpoint["api_version"] == VERSION
            and set(endpoint["enabled_events"]) == set(EVENTS)
            and state["webhook"]["secret"].startswith("whsec_")
        ):
            raise SystemExit("Unexpected webhook configuration")
    print("Verified BRL 49.90 monthly, portal and Mercado Pro scope")


if __name__ == "__main__":
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("mode", choices=["live", "test"])
    args.add_argument("--account", required=True)
    args.add_argument("--state-dir", type=Path, required=True)
    args.add_argument("--webhook", action="store_true")
    opt = args.parse_args()
    provision(opt.state_dir, opt.mode, opt.account, opt.webhook)
