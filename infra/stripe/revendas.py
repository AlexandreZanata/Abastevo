#!/usr/bin/env python3
"""Provision only Revendas resources using the signed-in Stripe CLI (no API key in the service)."""
import argparse
import json
import os
from pathlib import Path
import subprocess

SITE = "https://abastevo.com.br"
VERSION = "2026-09-30.endive"
EVENTS = [
    "checkout.session.completed",
    "customer.subscription.created", "customer.subscription.updated",
    "customer.subscription.deleted", "invoice.paid", "invoice.payment_failed",
    "invoice_payment.paid", "charge.refunded", "charge.dispute.created", "charge.dispute.closed",
]
META = {"metadata[app]": "abastevo", "metadata[abastevo_billing_scope]": "revendas"}


def cli(*args):
    result = subprocess.run(["stripe", *args], capture_output=True, text=True,
                            stdin=subprocess.DEVNULL, timeout=45, check=False)
    try:
        data = json.loads(result.stdout[result.stdout.index("{"):])
    except ValueError:
        raise SystemExit("Stripe CLI failed. Verify the active login and mode.") from None
    if result.returncode or data.get("error"):
        # Never include raw provider payloads or terminal output.
        error = data.get("error", {})
        raise SystemExit(f"Stripe refused {args[0]} ({error.get('code')}, {error.get('param')})")
    return data


def provision(root, mode, account_id, webhook):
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
    path = root / f"revendas-{mode}.json"
    state = json.loads(path.read_text()) if path.exists() else {"account": account_id}
    if state["account"] != account_id:
        raise SystemExit("Wrong state directory")

    def ensure(key, endpoint, fields):
        resource = "/v1/" + endpoint
        if key in state:
            result = cli("get", resource + "/" + state[key]["id"], *flags)
        else:
            args = ["post", resource, *flags, "--confirm", "-i", f"abastevo-revendas-{mode}-v1-{key}"]
            for name, value in {**META, **fields}.items():
                args.extend(["-d", name + "=" + value])
            result = cli(*args)
        meta = result.get("metadata", {})
        if (bool(result.get("livemode")) != live or meta.get("app") != "abastevo"
                or meta.get("abastevo_billing_scope") != "revendas"):
            raise SystemExit("Stripe scope mismatch: " + key)
        if key not in state:
            saved = {"id": result["id"]}
            if key == "webhook":
                saved["secret"] = result["secret"]
            if key == "link":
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
        "name": "Abastevo Revendas",
        "description": "Propostas com a marca da loja, comparativos de custos de combustível ou energia e links para compartilhar com clientes.",
    })
    price = ensure("price", "prices", {
        "product": product["id"], "unit_amount": "7990", "currency": "brl",
        "recurring[interval]": "month", "recurring[interval_count]": "1",
        "lookup_key": "abastevo_revendas_monthly_v1",
    })
    if not (product["active"] and price["active"] and price["product"] == product["id"]
            and price["unit_amount"] == 7990 and price["currency"] == "brl"
            and price["recurring"]["usage_type"] == "licensed"
            and price["recurring"]["interval"] == "month" and price["recurring"]["interval_count"] == 1):
        raise SystemExit("Unexpected price")
    portal = ensure("portal", "billing_portal/configurations", {
        "business_profile[headline]": "Gerencie sua assinatura do Abastevo Revendas",
        "business_profile[privacy_policy_url]": SITE + "/privacidade/",
        "business_profile[terms_of_service_url]": SITE + "/termos/",
        "default_return_url": SITE + "/revendas/?pagamento=portal",
        "features[subscription_cancel][enabled]": "true",
        "features[subscription_cancel][mode]": "at_period_end",
        "features[subscription_cancel][proration_behavior]": "none",
        "features[payment_method_update][enabled]": "true",
        "features[invoice_history][enabled]": "true",
        "features[customer_update][enabled]": "false",
        "features[subscription_update][enabled]": "false",
        "login_page[enabled]": "true",
    })
    features = portal["features"]
    cancellation = features["subscription_cancel"]
    if not (portal["active"] and cancellation["enabled"] and cancellation["mode"] == "at_period_end"
            and cancellation["proration_behavior"] == "none"
            and features["invoice_history"]["enabled"] and features["payment_method_update"]["enabled"]
            and not features["customer_update"]["enabled"] and not features.get("subscription_pause", {}).get("enabled")
            and portal["login_page"]["enabled"] and not features["subscription_update"]["enabled"]
            and portal["login_page"]["url"] == state["portal"]["url"]):
        raise SystemExit("Unexpected portal configuration")
    link = ensure("link", "payment_links", {
        "line_items[0][price]": price["id"], "line_items[0][quantity]": "1",
        "payment_method_types[0]": "card", "allow_promotion_codes": "false",
        "after_completion[type]": "redirect",
        "after_completion[redirect][url]": SITE + "/revendas/?pagamento=sucesso",
        "custom_text[submit][message]": "Renovação mensal automática. Cancele pelo portal da Stripe. Use apenas o link gerado na sua conta do Abastevo.",
        "subscription_data[metadata][app]": "abastevo",
        "subscription_data[metadata][abastevo_billing_scope]": "revendas",
    })
    items = cli("get", "/v1/payment_links/" + link["id"] + "/line_items", *flags)
    if not (link["active"] and not link["allow_promotion_codes"] and link["payment_method_types"] == ["card"]
            and link["payment_method_collection"] == "always" and not link["automatic_tax"]["enabled"]
            and not link["subscription_data"].get("trial_period_days") and not link.get("optional_items")
            and link["url"] == state["link"]["url"] and not items["has_more"] and len(items["data"]) == 1
            and items["data"][0]["quantity"] == 1 and items["data"][0]["price"]["id"] == price["id"]
            and not (items["data"][0].get("adjustable_quantity") or {}).get("enabled")
            and link["after_completion"]["redirect"]["url"] == SITE + "/revendas/?pagamento=sucesso"
            and link["subscription_data"]["metadata"].get("app") == "abastevo"
            and link["subscription_data"]["metadata"].get("abastevo_billing_scope") == "revendas"):
        raise SystemExit("Unexpected payment link")
    if webhook:
        callback = SITE + "/v1/revendas/webhook"
        endpoint = ensure("webhook", "webhook_endpoints", {
            "url": callback, "api_version": VERSION, "description": "Abastevo Revendas",
            **{f"enabled_events[{i}]": value for i, value in enumerate(EVENTS)},
        })
        if not (endpoint["status"] == "enabled" and endpoint["url"] == callback
                and endpoint["api_version"] == VERSION and set(endpoint["enabled_events"]) == set(EVENTS)
                and state["webhook"]["secret"].startswith("whsec_")):
            raise SystemExit("Unexpected webhook configuration")
    print("Verified BRL 79.90 monthly, card, portal and Revendas scope")


if __name__ == "__main__":
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("mode", choices=["live", "test"])
    args.add_argument("--account", required=True)
    args.add_argument("--state-dir", type=Path, required=True)
    args.add_argument("--webhook", action="store_true")
    opt = args.parse_args()
    provision(opt.state_dir, opt.mode, opt.account, opt.webhook)
