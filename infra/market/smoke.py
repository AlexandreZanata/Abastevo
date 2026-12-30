"""Read-only Mercado release checks against the reviewed checkout edition."""

import argparse
import hashlib
import http.client
import json
import re
import sys
from functools import partial
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PUBLIC = "https://abastevo.com.br"
LOCAL = "http://127.0.0.1:4180"
CATALOG = "/v1/market/pro/catalog"
STATUS = "/v1/market/pro/status"
PRICES = "/precos/market-routes.json"
PRO = "/mercado/pro/"
ROUTES = {"BR": "/mercado/", "MT": "/mercado/mt/", "5107925": "/mercado/mt/sorriso/"}


class CheckFailed(ValueError):
    """Safe diagnostic, never containing a response body."""


def require(condition, message):
    if not condition:
        raise CheckFailed(message)


def fetch(origin, path):
    # Only these two hosts. HTTPConnection never follows a redirect or keeps
    # cookies and does not consult ambient proxy settings or login files.
    if origin == PUBLIC:
        client = http.client.HTTPSConnection("abastevo.com.br", timeout=12)
    elif origin == LOCAL:
        client = http.client.HTTPConnection("127.0.0.1", 4180, timeout=12)
    else:
        raise CheckFailed("unexpected origin")
    try:
        if path == STATUS:
            client.request(
                "POST",
                STATUS,
                b"{}",
                {"Origin": origin, "Content-Type": "application/json"},
            )
        else:
            client.request("GET", path)
        response = client.getresponse()
        require(
            response.status == (400 if path == STATUS else 200),
            f"{path} returned HTTP {response.status}",
        )
        if path in (STATUS, CATALOG, PRICES):
            cache = response.getheader("Cache-Control", "").lower().split(",")
            require("no-store" in map(str.strip, cache), f"{path} allows caching")
        body = response.read((1 << 20) + 1)
        require(len(body) <= 1 << 20, f"{path} too large")
        if path == STATUS and (origin == PUBLIC or body):
            require(
                json.loads(body)["error"]["code"] == "market-pro.request",
                "unexpected status refusal",
            )
        return body
    except (http.client.HTTPException, OSError):
        raise CheckFailed(f"{path} transport failure") from None
    finally:
        client.close()


def catalog(data, sales):
    expected = {
        "amount_centavos": 4990,
        "currency": "BRL",
        "interval": "month",
        "free_limit": 10,
        "sales": sales == "on",
    }
    require(
        type(data["sales"]) is bool and data == expected,
        "unexpected Mercado Pro catalog",
    )


def asset(get, source, name):
    base, ext = name.rsplit(".", 1)
    match = re.search(
        rf"""(?:href="/assets/|src="/assets/|['"]\./)({base}\.([a-f0-9]{{8}})\.{ext})['"]""",
        source,
    )
    require(match, f"missing reference to {name}")
    raw = get("/assets/" + match[1])
    require(
        raw and hashlib.sha256(raw).hexdigest()[:8] == match[2], f"damaged asset {name}"
    )
    return raw.decode()


def portal(get, routes):
    index = json.loads(get(PRICES))
    prices = index["routes"]
    require(
        index["version"] == 1
        and prices
        and all(
            code in routes
            and target == routes[code].replace("/mercado/", "/precos/", 1)
            for code, target in prices.items()
        ),
        "price index does not match fleet routes",
    )
    key = next((code for code in reversed(ROUTES) if code in prices), None)
    require(key, "missing price sample for Sorriso, MT or BR")
    path = ROUTES[key].replace("/mercado/", "/precos/", 1)
    require(
        f'href="{ROUTES[key]}"' in get(path).decode(),
        "price page has no matching return link",
    )


def check(get, data, sales, with_portal):
    meta, places = data["metadata"], data["places"]
    year, month = meta["month"].split("-")
    months = json.loads((ROOT / "landing/content/i18n/pt-BR.json").read_bytes())[
        "months"
    ]
    period = f"{months[int(month) - 1]} de {year}"
    index = json.loads(get("/mercado/routes.json"))
    routes = index["routes"]
    require(
        index["version"] == 1
        and routes.keys() == places.keys()
        and len(routes) == meta["areas"],
        "wrong fleet route coverage",
    )
    home = get("/").decode()
    require(
        all(f'href="{path}"' in home for path in (ROUTES["BR"], PRO)),
        "missing home links",
    )
    for code, path in ROUTES.items():
        place = places[code]
        require(
            routes[code] == path
            and json.loads(get("/v1/market/fleet/" + code)) == place,
            f"fleet mismatch for {code}",
        )
        page = get(path).decode()
        total = format(place["total"], ",").replace(",", ".")
        require(
            f'<link rel="canonical" href="{PUBLIC}{path}"' in page
            and f"<dd>{total}<small>{period}</small>" in page
            and re.search(rf'"dateModified"\s*:\s*"{meta["reviewed"]}"', page)
            and f'href="{PRO}"' in page
            and ('href="/consultar/"' in page or 'href="/precos/' in page),
            f"wrong page or edition at {path}",
        )
        if code == "BR":
            asset(get, page, "market.css")
            search = json.loads(
                asset(get, asset(get, page, "market.js"), "market-places.json")
            )
            require(
                ["Sorriso", "MT", ROUTES["5107925"]] in search, "missing search entry"
            )
    pro = get(PRO).decode()
    require(
        f'<link rel="canonical" href="{PUBLIC}{PRO}"' in pro
        and 'href="/mercado/"' in pro
        and "10 análises por mês" in pro
        and period in pro,
        "wrong Pro page",
    )
    asset(get, pro, "market-pro.css")
    asset(get, pro, "market-account.css")
    script = asset(get, pro, "market-pro.js")
    asset(get, asset(get, script, "market-account.js"), "account-forms.js")
    cities = json.loads(asset(get, script, "market-cities.json"))
    require(["5107925", "Sorriso", "MT"] in cities, "missing comparison city")
    sample = json.loads(asset(get, script, "market-example.json"))
    require(
        sample["month"] == meta["month"] and places["5107925"] in sample["cities"],
        "stale Pro example",
    )
    mesh = json.loads(
        asset(get, json.dumps(sample["files"]["MT"]), "market-geo-MT.json")
    )
    require("5107925" in mesh["paths"], "missing Sorriso geometry")
    require(
        get("/assets/social/mercado.png").startswith(b"\x89PNG\r\n\x1a\n"),
        "invalid share image",
    )
    catalog(json.loads(get(CATALOG)), sales)
    get(STATUS)
    if with_portal:
        portal(get, routes)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--origin", choices=(PUBLIC, LOCAL), default=PUBLIC)
    parser.add_argument("--sales", choices=("off", "on"), default="off")
    parser.add_argument("--portal", action="store_true")
    args = parser.parse_args()
    sys.path.insert(0, str(ROOT / "tools/market-prep"))
    import release

    try:
        data = release.read(release.DATA)
        check(partial(fetch, args.origin), data, args.sales, args.portal)
    except CheckFailed as exc:
        parser.exit(1, f"Mercado check failed: {exc}\n")
    except (OSError, TypeError, LookupError, AttributeError, ValueError):
        parser.exit(1, "Mercado check failed: invalid edition or response\n")
    print(
        f"Mercado OK {args.origin} {data['metadata']['month']} areas={len(data['places'])} sales={args.sales} portal={args.portal}"
    )


if __name__ == "__main__":
    main()
