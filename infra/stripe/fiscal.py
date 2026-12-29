"""Create or verify Fiscal sandbox resources through the signed-in Stripe CLI."""

import argparse
import fcntl
import hashlib
import json
import os
import re
import stat
import subprocess
import tempfile
import time
from pathlib import Path

from revendas import SITE, VERSION, cli

EVENTS = (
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
)
PLANS = {"starter": 29990, "business": 59990, "scale": 159990}
META = {"app": "abastevo", "abastevo_billing_scope": "fiscal"}
RETURN = SITE + "/empresas/"
MAX_LINKS_PER_PLAN = 16
# The v1 cache may expire after 24 hours. Allow time for CLI transit.
CREATE_WINDOW_SECONDS = 24 * 3600 - 5 * 60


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
    except (OSError, subprocess.SubprocessError):
        raise SystemExit(
            "Fiscal setup interrupted. Keep private state for reconciliation"
        ) from None
    except (ValueError, KeyError, AttributeError, TypeError, IndexError):
        raise SystemExit("Malformed private state or Stripe response") from None
    finally:
        os.close(fd)


def unique_fields(pairs):
    obj = dict(pairs)
    require(len(obj) == len(pairs), "Duplicate field in private Fiscal state")
    return obj


def configure(path, directory, account_id, webhook, verify_only, links_per_plan):
    flags = ["--stripe-version", VERSION]
    preflight(account_id)
    state = {"account": account_id}
    if path.exists() or path.is_symlink():
        check_private(path, 0o600)
        state = json.loads(path.read_text(), object_pairs_hook=unique_fields)
        require(state["account"] == account_id, "Wrong merchant state")

    def save():
        candidate = None
        try:
            with tempfile.NamedTemporaryFile(
                mode="w", dir=path.parent, delete=False
            ) as tmp:
                candidate = Path(tmp.name)
                json.dump(state, tmp)
                tmp.flush()
                os.fsync(tmp.fileno())
            candidate.replace(path)
            candidate = None
            os.fsync(directory)
        finally:
            if candidate is not None:
                candidate.unlink(missing_ok=True)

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
    pending_field = "pending_create"
    if pending_field in state:
        pending = state[pending_field]
        requested = catalog | {"link_" + slot for _, slot in slots}
        if webhook:
            requested.add("webhook")
        require(
            not verify_only
            and capacity == links_per_plan
            and type(pending) is dict
            and "review" not in pending
            and pending.get("key") in requested - state.keys(),
            "Reconcile the pending Fiscal creation before changing or verifying setup",
        )

    def create(key, resource, version, values):
        # B-BR-FIS-034. Replaying the same key after cache expiry can create
        # a second object. Preserve the first dispatch time even on a timeout.
        token = f"abastevo-fiscal-test-{version}-" + key
        args = ["post", resource, *flags, "--confirm", "-i", token, *fields(values)]
        request = json.dumps(
            [account_id, links_per_plan, webhook, args], separators=(",", ":")
        )
        intent = {
            "key": key,
            "idempotency_key": token,
            "request_sha256": hashlib.sha256(request.encode()).hexdigest(),
        }
        preflight(account_id)
        now = int(time.time())
        started = last = now
        if pending_field in state:
            previous = state[pending_field]
            started = previous.get("started_at")
            last = previous.get("last_attempt_at")
            require(
                type(started) is int
                and type(last) is int
                and 0 < started <= last < started + CREATE_WINDOW_SECONDS
                and previous
                == intent | {"started_at": started, "last_attempt_at": last},
                "Pending Fiscal request changed. Reconcile before retrying",
            )

        def check_window(at, earliest):
            if not earliest <= at < started + CREATE_WINDOW_SECONDS:
                # A later clock correction must never reopen an expired request.
                state[pending_field]["review"] = True
                save()
                raise SystemExit(
                    "Outside the Fiscal creation retry window. Reconcile in the sandbox"
                )

        check_window(now, last)
        state["links_per_plan"] = links_per_plan
        state[pending_field] = intent | {"started_at": started, "last_attempt_at": now}
        save()
        check_window(int(time.time()), now)
        return cli(*args)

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
            item = create(key, resource, version, expected | (extra or {}))
        else:
            require(
                re.fullmatch(prefix + r"[A-Za-z0-9_]+", saved["id"]), "Invalid state ID"
            )
            item = cli("get", resource + "/" + saved["id"], *flags)
            require(item["id"] == saved["id"], "Stripe resource mismatch")

        if is_link:
            # Response only. Never submit a counter or try to reset one.
            expected["restrictions"]["completed_sessions"]["count"] = 0

        def inspect_resource(obj, secret_source):
            require(
                re.fullmatch(prefix + r"[A-Za-z0-9_]+", obj["id"]), "Invalid Stripe ID"
            )
            require(obj["livemode"] is False, "Unexpected live resource")
            entry = {"id": obj["id"]}
            if key == "webhook":
                obj["enabled_events"] = sorted(obj["enabled_events"])
                require(obj["status"] == "enabled", "Disabled webhook")
                # Only creation discloses a secret. GET cannot attest rotation.
                entry["secret"] = secret_source["secret"]
                require(
                    re.fullmatch(r"whsec_[A-Za-z0-9_]{14,}", entry["secret"]),
                    "Invalid signing secret",
                )
            else:
                require(obj["active"] is True, "Inactive resource")
            require(
                matches(obj, expected), "Unexpected Stripe configuration for " + key
            )
            if key.startswith("price_"):
                require(
                    not obj.get("transform_quantity") and not obj.get("tiers"),
                    "Variable price",
                )
            if key == "portal":
                entry["url"] = obj["login_page"]["url"]
                pause = obj["features"].get("subscription_pause", {})
                require(
                    re.fullmatch(
                        r"https://billing\.stripe\.com/p/login/test_[A-Za-z0-9_]+",
                        entry["url"],
                    )
                    and not pause.get("enabled"),
                    "Invalid portal",
                )
            if is_link:
                entry["url"] = obj["url"]
                require(
                    re.fullmatch(
                        r"https://buy\.stripe\.com/test_[A-Za-z0-9_]+", entry["url"]
                    )
                    and not obj.get("optional_items")
                    and not obj["subscription_data"].get("trial_period_days"),
                    "Invalid fixed payment link",
                )
            return entry

        entry = inspect_resource(item, saved if saved is not None else item)
        if saved is None:
            # The POST can be a cached success. Check current settings before
            # saving this ID or creating any resource which depends on it.
            current = cli("get", resource + "/" + entry["id"], *flags)
            require(
                inspect_resource(current, entry) == entry,
                "Stripe resource changed after creation",
            )
        if is_link:
            unique_link(entry)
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
            del state[pending_field]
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
    require(pending_field not in state, "Unresolved Fiscal creation")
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
