"""Create or verify Fiscal sandbox resources through the signed-in Stripe CLI."""

import argparse
import fcntl
import json
import os
import re
import stat
import subprocess
import tempfile
from pathlib import Path

from revendas import SITE, VERSION, cli

EVENTS = (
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
)
PLANS = {"starter": 29990, "business": 59990, "scale": 159990}
META = {"app": "abastevo", "abastevo_billing_scope": "fiscal"}
RETURN = SITE + "/empresas/"
MAX_LINKS_PER_PLAN = 16


def fields(values, prefix=""):
    """Encode the same nested values we verify in the response."""
    for key, value in values.items():
        name = f"{prefix}[{key}]" if prefix else key
        if isinstance(value, list):
            value = dict(enumerate(value))
        if isinstance(value, dict):
            yield from fields(value, name)
        else:
            yield "-d"
            yield (
                name
                + "="
                + (str(value).lower() if isinstance(value, bool) else str(value))
            )


def matches(actual, expected):
    if isinstance(expected, dict):
        return isinstance(actual, dict) and all(
            matches(actual.get(k), v) for k, v in expected.items()
        )
    return type(actual) is type(expected) and actual == expected


def require(condition, reason):
    if not condition:
        raise SystemExit(reason)


def check_private(path, mode):
    info = path.lstat()
    kind = stat.S_ISDIR if mode == 0o700 else stat.S_ISREG
    require(
        kind(info.st_mode)
        and info.st_uid == os.getuid()
        and stat.S_IMODE(info.st_mode) == mode,
        "Use operator-owned state with directory mode 700 and file mode 600",
    )


def preflight(account_id):
    """Require the designated active test-only grant before contacting the merchant."""
    require(
        re.fullmatch(r"acct_[A-Za-z0-9]+", account_id)
        and not any(
            os.environ.get(name)
            for name in ("STRIPE_API_KEY", "STRIPE_ACCOUNT", "STRIPE_API_BASE")
        ),
        "Expected an explicit sandbox ID and no Stripe environment overrides",
    )
    try:
        identity = cli("whoami", "--format", "json")
        grants = identity["authorized_accounts"]
        modes = [g["modes"] for g in grants if g["id"] == account_id]
        if (
            identity["authorized"] is not True
            or identity["mode"] != "test"
            or identity["account_id"] != account_id
            or modes != [["test"]]
        ):
            raise ValueError
        account = cli("get", "/v1/account", "--stripe-version", VERSION)
        if account["id"] != account_id or account["country"] != "BR":
            raise ValueError
    except (
        AttributeError,
        KeyError,
        OSError,
        subprocess.SubprocessError,
        SystemExit,
        TypeError,
        ValueError,
    ):
        raise SystemExit(
            "Authorize and select the dedicated Brazilian Fiscal sandbox in Stripe CLI"
        ) from None


def provision(root, mode, account_id, webhook, verify_only=False, links_per_plan=1):
    require(mode == "test", "Fiscal beta only supports Stripe test mode")
    require(
        type(links_per_plan) is int and 1 <= links_per_plan <= MAX_LINKS_PER_PLAN,
        "Expected one to sixteen Fiscal links per plan",
    )
    root = root.resolve()
    require(
        not root.is_relative_to(Path(__file__).resolve().parents[2]),
        "Use state outside the checkout",
    )
    if not verify_only:
        root.mkdir(parents=True, exist_ok=True, mode=0o700)
    require(root.is_dir(), "Missing state directory")
    check_private(root, 0o700)
    fd = os.open(root, os.O_DIRECTORY | os.O_RDONLY)
    try:
        try:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise SystemExit("Fiscal provisioning already running") from None
        configure(
            root / "fiscal-test.json",
            fd,
            account_id,
            webhook,
            verify_only,
            links_per_plan,
        )
    except (ValueError, KeyError, AttributeError, TypeError, IndexError):
        raise SystemExit("Malformed private state or Stripe response") from None
    finally:
        os.close(fd)


def configure(path, directory, account_id, webhook, verify_only, links_per_plan):
    flags = ["--stripe-version", VERSION]
    preflight(account_id)
    state = {"account": account_id}
    if path.exists() or path.is_symlink():
        check_private(path, 0o600)
        state = json.loads(path.read_text())
        require(state["account"] == account_id, "Wrong merchant state")

    def save():
        with tempfile.NamedTemporaryFile(
            mode="w", dir=path.parent, delete=False
        ) as tmp:
            json.dump(state, tmp)
            tmp.flush()
            os.fsync(tmp.fileno())
        os.replace(tmp.name, path)
        os.fsync(directory)

    # Slots are appended in rounds across all plans. A crash may leave only
    # a prefix. Never skip a saved slot or silently reduce the requested pool.
    capacity = state.get("links_per_plan", 0)
    require(
        type(capacity) is int
        and 0 <= capacity <= links_per_plan
        and (not verify_only or links_per_plan == capacity),
        "Use the saved Fiscal link count or explicitly expand it",
    )
    slots = [
        (code, f"{code}_{number:02}")
        for number in range(1, links_per_plan + 1)
        for code in PLANS
    ]
    legacy = {"link_" + code for code in PLANS}
    saved_slots = {k for k in state if k.startswith("link_")} - legacy
    catalog = {"product", "portal"} | {"price_" + code for code in PLANS}
    require(
        len(saved_slots) <= capacity * len(PLANS)
        and saved_slots == {"link_" + slot for _, slot in slots[: len(saved_slots)]}
        and (not saved_slots or catalog.issubset(state)),
        "Invalid Fiscal slot inventory",
    )
    seen_ids, seen_urls = set(), set()

    def unique_link(entry):
        require(
            entry["id"] not in seen_ids and entry["url"] not in seen_urls,
            "Duplicate Fiscal link",
        )
        seen_ids.add(entry["id"])
        seen_urls.add(entry["url"])

    # A legacy record cannot qualify as a new slot even if its limit changed.
    # Preserve it, and require an operator to reconcile and retire it first.
    for key in sorted(legacy.intersection(state)):
        old = state[key]
        require(re.fullmatch(r"plink_[A-Za-z0-9_]+", old["id"]), "Invalid legacy link")
        item = cli("get", "/v1/payment_links/" + old["id"], *flags)
        require(
            matches(
                item,
                {
                    "id": old["id"],
                    "url": old["url"],
                    "metadata": META,
                    "livemode": False,
                    "active": False,
                },
            ),
            "Reconcile and deactivate legacy Fiscal test links before proceeding",
        )
        unique_link(old)

    def ensure(key, endpoint, prefix, expected, extra=None):
        resource = "/v1/" + endpoint
        expected = {"metadata": META, **expected}
        saved = state.get(key)
        is_link = endpoint == "payment_links"
        if key not in state:
            require(not verify_only, "Missing Fiscal state for " + key)
            version = "v2" if is_link else "v1"
            if state.get("links_per_plan") != links_per_plan:
                state["links_per_plan"] = links_per_plan
                save()
            preflight(account_id)
            item = cli(
                "post",
                resource,
                *flags,
                "--confirm",
                "-i",
                f"abastevo-fiscal-test-{version}-" + key,
                *fields(expected | (extra or {})),
            )
        else:
            require(
                re.fullmatch(prefix + r"[A-Za-z0-9_]+", saved["id"]), "Invalid state ID"
            )
            item = cli("get", resource + "/" + saved["id"], *flags)
            require(item["id"] == saved["id"], "Stripe resource mismatch")

        require(
            re.fullmatch(prefix + r"[A-Za-z0-9_]+", item["id"]), "Invalid Stripe ID"
        )
        require(item["livemode"] is False, "Unexpected live resource")
        entry = {"id": item["id"]}
        if key == "webhook":
            item["enabled_events"] = sorted(item["enabled_events"])
            require(item["status"] == "enabled", "Disabled webhook")
            entry["secret"] = (saved if saved is not None else item)["secret"]
            require(
                re.fullmatch(r"whsec_[A-Za-z0-9_]{14,}", entry["secret"]),
                "Invalid signing secret",
            )
        else:
            require(item["active"] is True, "Inactive resource")
        if is_link:
            # Response only. Never submit a counter or try to reset one.
            expected["restrictions"]["completed_sessions"]["count"] = 0
        require(matches(item, expected), "Unexpected Stripe configuration for " + key)
        if key.startswith("price_"):
            require(
                not item.get("transform_quantity") and not item.get("tiers"),
                "Variable price",
            )
        if key == "portal":
            entry["url"] = item["login_page"]["url"]
            require(
                re.fullmatch(
                    r"https://billing\.stripe\.com/p/login/test_[A-Za-z0-9_]+",
                    entry["url"],
                )
                and not item["features"].get("subscription_pause", {}).get("enabled"),
                "Invalid portal",
            )
        if is_link:
            entry["url"] = item["url"]
            unique_link(entry)
            # An idempotent POST can return a cached creation response even
            # after a completion. Verify current restrictions on a fresh GET.
            if saved is None:
                item = cli("get", resource + "/" + entry["id"], *flags)
                require(
                    matches(
                        item, expected | entry | {"livemode": False, "active": True}
                    ),
                    "Unexpected current Fiscal link",
                )
            require(
                re.fullmatch(
                    r"https://buy\.stripe\.com/test_[A-Za-z0-9_]+", entry["url"]
                )
                and not item.get("optional_items")
                and not item["subscription_data"].get("trial_period_days"),
                "Invalid fixed payment link",
            )
            items = cli("get", resource + "/" + item["id"] + "/line_items", *flags)
            require(
                items["has_more"] is False and len(items["data"]) == 1,
                "Expected exactly one item",
            )
            line = items["data"][0]
            require(
                matches(
                    line,
                    {"quantity": 1, "price": {"id": extra["line_items"][0]["price"]}},
                )
                and not (line.get("adjustable_quantity") or {}).get("enabled"),
                "Invalid link item",
            )
        if saved is not None:
            require(saved == entry, "Stripe resource drift")
        else:
            state[key] = entry
            save()
        return item["id"]

    product = ensure(
        "product",
        "products",
        "prod_",
        {
            "name": "Abastevo Fiscal",
            "url": SITE + "/fiscal/",
            "description": "Beta de controle de estoque, despesas e rascunhos sem valor fiscal.",
        },
    )
    ensure(
        "portal",
        "billing_portal/configurations",
        "bpc_",
        {
            "business_profile": {
                "headline": "Gerencie sua assinatura do Abastevo Fiscal",
                "privacy_policy_url": SITE + "/privacidade/",
                "terms_of_service_url": SITE + "/termos/",
            },
            "default_return_url": RETURN,
            "login_page": {"enabled": True},
            "features": {
                "subscription_cancel": {
                    "enabled": True,
                    "mode": "at_period_end",
                    "proration_behavior": "none",
                },
                "invoice_history": {"enabled": True},
                "payment_method_update": {"enabled": True},
                "subscription_update": {"enabled": False},
                "customer_update": {"enabled": False},
            },
        },
    )
    prices = {}
    for code, amount in PLANS.items():
        prices[code] = ensure(
            "price_" + code,
            "prices",
            "price_",
            {
                "product": product,
                "nickname": "Abastevo Fiscal " + code.title(),
                "unit_amount": amount,
                "currency": "brl",
                "billing_scheme": "per_unit",
                "recurring": {
                    "interval": "month",
                    "interval_count": 1,
                    "usage_type": "licensed",
                },
                "lookup_key": f"abastevo_fiscal_{code}_monthly_v1",
            },
        )
    for code, slot in slots:
        ensure(
            "link_" + slot,
            "payment_links",
            "plink_",
            {
                "metadata": {
                    **META,
                    "abastevo_fiscal_link_policy": "single_use_v1",
                    "abastevo_fiscal_slot": slot,
                },
                "restrictions": {"completed_sessions": {"limit": 1}},
                "payment_method_types": ["card"],
                "payment_method_collection": "always",
                "allow_promotion_codes": False,
                "automatic_tax": {"enabled": False},
                "after_completion": {"type": "redirect", "redirect": {"url": RETURN}},
                "subscription_data": {"metadata": META},
                "custom_text": {
                    "submit": {
                        "message": f"Fiscal {code.title()} • Teste de assinatura mensal. Sem cobrança real. Cancele pelo portal da Stripe."
                    }
                },
            },
            {"line_items": [{"price": prices[code], "quantity": 1}]},
        )

    if webhook:
        ensure(
            "webhook",
            "webhook_endpoints",
            "we_",
            {
                "url": SITE + "/v1/fiscal/webhook",
                "api_version": VERSION,
                "description": "Abastevo Fiscal",
                "enabled_events": sorted(EVENTS),
            },
        )
    print("Verified Abastevo Fiscal sandbox resources")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=["test"])
    parser.add_argument("--account", required=True)
    parser.add_argument("--state-dir", type=Path)
    parser.add_argument("--preflight", action="store_true")
    parser.add_argument("--webhook", action="store_true")
    parser.add_argument("--verify-only", action="store_true")
    parser.add_argument(
        "--links-per-plan",
        type=int,
        choices=range(1, MAX_LINKS_PER_PLAN + 1),
        help="Unused single-completion links per plan (default 1)",
    )
    args = parser.parse_args(argv)
    if args.preflight:
        if (
            args.state_dir
            or args.webhook
            or args.verify_only
            or args.links_per_plan is not None
        ):
            parser.error("Use --preflight without provisioning options")
        preflight(args.account)
        print("Verified active Fiscal test sandbox and Brazilian merchant")
    elif not args.state_dir:
        parser.error("Provisioning and verification require --state-dir")
    else:
        provision(
            args.state_dir,
            args.mode,
            args.account,
            args.webhook,
            args.verify_only,
            args.links_per_plan or 1,
        )


if __name__ == "__main__":
    main()
