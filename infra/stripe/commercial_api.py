#!/usr/bin/env python3
"""Provision only Abastevo Commercial API resources via signed-in Stripe CLI (no API key in pod)."""
import argparse
import json
import os
from pathlib import Path
import subprocess

SITE = "https://abastevo.com.br"
PORTAL_SITE = "https://developers.abastevo.com.br"
VERSION = "2026-09-30.endive"
EVENTS = [
    "checkout.session.completed",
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
META = {"metadata[app]": "abastevo", "metadata[abastevo_billing_scope]": "commercial_api"}
PLANS = [
    ("starter", "Abastevo API Starter", 9990, "abastevo_api_starter_monthly_v1", "25.000 consultas/mês, 6 meses de histórico."),
    ("business", "Abastevo API Business", 29990, "abastevo_api_business_monthly_v1", "150.000 consultas/mês, 24 meses de histórico e IP allowlist."),
    ("scale", "Abastevo API Scale", 99990, "abastevo_api_scale_monthly_v1", "1.000.000 consultas/mês, histórico completo e IP allowlist."),
]


def cli(*args):
    result = subprocess.run(
        ["stripe", *args],
        capture_output=True,
        text=True,
        stdin=subprocess.DEVNULL,
        timeout=45,
        check=False,
    )
    try:
        data = json.loads(result.stdout[result.stdout.index("{"):])
    except ValueError:
        raise SystemExit("Stripe CLI failed. Verify active login and mode.") from None
    if result.returncode or data.get("error"):
        error = data.get("error", {})
        raise SystemExit(f"Stripe refused {args[0]} ({error.get('code')}, {error.get('param')})")
    return data


def provision(root: Path, mode: str, account_id: str, webhook: bool) -> None:
    live = mode == "live"
    flags = ["--live"] if live else []
    account = cli("get", "/v1/account", *flags)
    if account.get("id") != account_id or account.get("country") != "BR":
        raise SystemExit("Wrong merchant account")
    if live and not account.get("charges_enabled"):
        raise SystemExit("Merchant cannot accept live charges")
    root = root.resolve()
    if root.is_relative_to(Path(__file__).resolve().parents[2]):
        raise SystemExit("Store provider state outside the repository checkout")
    os.umask(0o077)
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    if root.stat().st_mode & 0o077 or root.stat().st_uid != os.getuid():
        raise SystemExit("State directory must be owned by operator with mode 700")
    path = root / f"commercial-api-{mode}.json"
    state = json.loads(path.read_text()) if path.exists() else {"account": account_id}
    if state["account"] != account_id:
        raise SystemExit("Wrong state directory")

    def ensure(key: str, endpoint: str, fields: dict):
        resource = "/v1/" + endpoint
        if key in state:
            result = cli("get", resource + "/" + state[key]["id"], *flags)
        else:
            args = ["post", resource, *flags, "--confirm", "-i", f"abastevo-commercial-api-{mode}-v1-{key}"]
            for name, value in {**META, **fields}.items():
                args.extend(["-d", f"{name}={value}"])
            result = cli(*args)
        meta = result.get("metadata", {})
        if (
            bool(result.get("livemode")) != live
            or meta.get("app") != "abastevo"
            or meta.get("abastevo_billing_scope") != "commercial_api"
        ):
            raise SystemExit("Stripe scope mismatch: " + key)
        if key not in state:
            saved = {"id": result["id"]}
            if key == "webhook":
                saved["secret"] = result["secret"]
            if key.startswith("link_"):
                saved["url"] = result["url"]
            if key == "portal":
                saved["url"] = result["login_page"]["url"]
            state[key] = saved
            temp = path.with_suffix(".part")
            with temp.open("x") as f:
                json.dump(state, f)
                f.flush()
                os.fsync(f.fileno())
            temp.replace(path)
        print(f"{mode} {key} verified", flush=True)
        return result

    product = ensure("product", "products", {
        "name": "Abastevo API",
        "description": "Infraestrutura gerenciada de dados de combustíveis e histórico oficial ANP.",
    })
    for code, display_name, amount, lookup_key, desc in PLANS:
        price = ensure(f"price_{code}", "prices", {
            "product": product["id"],
            "unit_amount": str(amount),
            "currency": "brl",
            "recurring[interval]": "month",
            "recurring[interval_count]": "1",
            "lookup_key": lookup_key,
            "nickname": f"{display_name} — {desc}",
        })
        if not (
            price["active"]
            and price["product"] == product["id"]
            and price["unit_amount"] == amount
            and price["currency"] == "brl"
            and price["recurring"]["interval"] == "month"
        ):
            raise SystemExit(f"Unexpected price for {code}")
        ensure(f"link_{code}", "payment_links", {
            "line_items[0][price]": price["id"],
            "line_items[0][quantity]": "1",
            "payment_method_types[0]": "card",
            "allow_promotion_codes": "false",
            "after_completion[type]": "redirect",
            "after_completion[redirect][url]": f"{SITE}/developers/console/?checkout=return",
            "subscription_data[metadata][app]": "abastevo",
            "subscription_data[metadata][abastevo_billing_scope]": "commercial_api",
        })

    ensure("portal", "billing_portal/configurations", {
        "business_profile[headline]": "Gerencie sua assinatura da Abastevo API",
        "login_page[enabled]": "true",
        "features[subscription_cancel][enabled]": "true",
        "features[subscription_cancel][mode]": "at_period_end",
        "features[payment_method_update][enabled]": "true",
        "features[invoice_history][enabled]": "true",
        "default_return_url": f"{PORTAL_SITE}/developers/console/",
    })

    if webhook:
        fields = {
            "url": f"{SITE}/v1/developer/billing/webhook",
            "api_version": VERSION,
        }
        for i, ev in enumerate(EVENTS):
            fields[f"enabled_events[{i}]"] = ev
        ensure("webhook", "webhook_endpoints", fields)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("mode", choices=["test", "live"])
    parser.add_argument("--account", required=True)
    parser.add_argument("--state-dir", required=True, type=Path)
    parser.add_argument("--webhook", action="store_true")
    args = parser.parse_args()
    provision(args.state_dir, args.mode, args.account, args.webhook)


if __name__ == "__main__":
    main()
