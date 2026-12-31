#!/usr/bin/env python3
"""Compare every anonymous read of two API versions over the same data.

    python3 scripts/api-parity.py --reference http://A --candidate http://B

Run it before a release with the live version as the reference and the new one
as the candidate, each on its own copy of the same backup. It walks the public
GET operations with identifiers discovered in the reference, follows the first
pages, and requires the same status, media type and JSON on both sides. Any
difference fails the run. Only the values listed in CLOCKS may differ, because
they state the time of the answer, and cursors, because each server signs its own.

The candidate must also honour its own validators: a repeated request with the
returned ETag answers 304. Requests carry no credentials. Nothing is written.
"""
import argparse
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from collections import Counter
from concurrent.futures import ThreadPoolExecutor

CLIENT = "abastevo-api-parity"
CLOCKS = {"generated_at", "evaluated_at", "fetched_at", "server_time"}
RANDOM = {"trace_id"}
CURSORS = {"next_cursor", "cursor"}
FUELS = ("GASOLINE_REGULAR", "ETHANOL", "DIESEL_S10")
STATES = "AC AL AM AP BA CE DF ES GO MA MG MS MT PA PB PE PI PR RJ RN RO RR RS SC SE SP TO".split()
NOBODY = "00000000-0000-4000-8000-000000000000"
# The one anonymous read that never ends; its own tests cover it.
STREAMS = {"/v1/forum/posts/{post_id}/stream"}


class Client:
    def __init__(self, base, timeout=30):
        self.base, self.timeout, self.statuses = base.rstrip("/"), timeout, Counter()

    def get(self, path, etag=""):
        reply = self.request(path, etag)
        self.statuses[reply[0]] += 1
        return reply

    def request(self, path, etag):
        """Status, media type, ETag and body. A rate limit is waited out."""
        headers = {"User-Agent": CLIENT, "Accept": "application/json"}
        if etag:
            headers["If-None-Match"] = etag
        for attempt in range(6):
            try:
                with urllib.request.urlopen(urllib.request.Request(self.base + path, headers=headers), timeout=self.timeout) as reply:
                    return reply.status, reply.headers.get_content_type(), reply.headers.get("ETag", ""), reply.read()
            except urllib.error.HTTPError as error:
                if error.code == 429 and attempt < 5:
                    time.sleep(min(float(error.headers.get("Retry-After") or 1), 30))
                    continue
                return error.code, error.headers.get_content_type(), "", error.read()
        raise AssertionError("unreachable")


def normal(value, key=""):
    """The comparable form of a JSON value."""
    if key in CLOCKS | RANDOM and isinstance(value, str):
        return f"<{key}>" if value else ""
    if key in CURSORS and isinstance(value, str):
        return "<cursor>" if value else ""
    if isinstance(value, dict):
        return {k: normal(v, k) for k, v in value.items()}
    if isinstance(value, list):
        return [normal(v) for v in value]
    return value


def difference(a, b, path="$"):
    """The first place where two values differ, or an empty string."""
    if type(a) is not type(b):
        return f"{path}: {type(a).__name__} became {type(b).__name__}"
    if isinstance(a, dict):
        if a.keys() != b.keys():
            return f"{path}: fields removed {sorted(a.keys() - b.keys())} added {sorted(b.keys() - a.keys())}"
        return next((d for k in a if (d := difference(a[k], b[k], f"{path}.{k}"))), "")
    if isinstance(a, list):
        if len(a) != len(b):
            return f"{path}: {len(a)} items became {len(b)}"
        return next((d for i, (x, y) in enumerate(zip(a, b)) if (d := difference(x, y, f"{path}[{i}]"))), "")
    return "" if a == b else f"{path}: value changed"


def compare(reference, candidate, path):
    """One request on both sides: (problem, reference body, candidate body)."""
    status, media, etag, raw = reference.get(path)
    status2, media2, etag2, raw2 = candidate.get(path)
    if (status, media) != (status2, media2):
        return f"{status} {media} became {status2} {media2}", None, None
    if media != "application/json":
        return ("" if raw == raw2 else "body changed"), None, None
    body, body2 = json.loads(raw or b"null"), json.loads(raw2 or b"null")
    problem = difference(normal(body), normal(body2))
    if not problem and etag and reference.get(path, etag)[0] == 304 and (not etag2 or candidate.get(path, etag2)[0] != 304):
        problem = "a repeated request is no longer answered with 304"
    return problem, body, body2


def items(body):
    if not isinstance(body, dict):
        return []
    return next((v for k, v in body.items() if isinstance(v, list) and v and isinstance(v[0], dict)), [])


def walk(reference, candidate, first, pages):
    """Compare a listing and its next pages, each side with its own cursor."""
    problem, a, b = compare(reference, candidate, first)
    found, path = [(first, problem)], first
    rows = items(a)
    for _ in range(pages - 1):
        if problem or not a or not a.get("next_cursor"):
            break
        joint = "&" if "?" in first else "?"
        one = reference.get(first + joint + "cursor=" + urllib.parse.quote(a["next_cursor"], safe=""))
        two = candidate.get(first + joint + "cursor=" + urllib.parse.quote(b["next_cursor"], safe=""))
        path = first + " (next page)"
        if one[0] != two[0]:
            problem, a = f"{one[0]} became {two[0]}", None
        else:
            a, b = json.loads(one[3]), json.loads(two[3])
            problem = difference(normal(a), normal(b))
            rows += items(a)
        found.append((path, problem))
    return found, rows


def plan(stations, week):
    """Requests built from identifiers that the reference returned."""
    ask = lambda path, **query: path + "?" + urllib.parse.urlencode(query)
    singles = ["/health/live", "/health/ready", "/v1/map/regions/br/manifest", "/v1/map/packages/none",
               "/v1/forum/categories", "/v1/privacy/training-terms", "/v1/premium/catalog", "/v1/revendas/catalog", "/v1/pauta/catalog", "/v1/market/pro/catalog",
               "/v1/quality/actions/coverage", "/v1/quality/enforcement/stations/coverage",
               "/v1/public/openapi.json", ask("/v1/public/fuel-prices", fuel="gasolina"), "/v1/public/fuel-prices",
               ask("/v1/charging/coverage", profile="ocm-br-20261021-v1"), ask("/v1/charging/coverage", profile="pbe-2026-pdf-v1")]
    singles += ["/v1/market/fleet/" + area for area in ("BR", "MT", "5107925", "0000000")]
    # Weather alerts come live from INMET, so only their refusal is compared.
    singles += ["/v1/road-costs/" + name for name in ("tolls", "operators", "vehicles", "energy", "motor-oils", "freight-floor", "cities", "road-graph",
                                                      "weather-alerts?municipality=0")]
    for start, end in (("3550308", "3304557"), ("5103403", "5107925"), ("3550308", NOBODY)):
        singles += [ask("/v1/road-costs/trip", **{"from": start, "to": end}), ask("/v1/road-costs/trip", **{"from": start, "to": end, "avoid_tolls": "true"}),
                    ask("/v1/road-costs/freight", **{"from": start, "to": end, "axles": 6, "cargo": "GENERAL"})]
    # Refusals are part of the contract as well.
    singles += ["/v1/stations?limit=0", "/v1/stations?cursor=broken", "/v1/stations/not-an-id", f"/v1/stations/{NOBODY}", f"/v1/stations/{NOBODY}/prices",
                "/v1/stations/nearby", "/v1/stations/nearby?lat=95&lon=0", "/v1/stations/by-cnpj/00000000000000", "/v1/prices/ranking",
                "/v1/feedback/capabilities", "/v1/community/feed", "/v1/community/drivers/zzzz-zzzz-zzzz", f"/v1/observations/{NOBODY}", f"/v1/forum/posts/{NOBODY}",
                f"/v1/forum/comments/{NOBODY}/replies", f"/v1/charging/places/{NOBODY}", f"/v1/quality/actions/{NOBODY}", f"/v1/quality/sanctions/{NOBODY}",
                f"/v1/feedback/comments/{NOBODY}/replies", f"/v1/feedback/comments/{NOBODY}/tally", f"/v1/revendas/proposals/{NOBODY}",
                f"/v1/charging/catalog/{'0' * 64}/offer/derived-database-offer.json", "/v1/contributors/me/observations", "/v1/privacy/training-consent",
                f"/v1/uploads/{NOBODY}", f"/v1/helpdesk/content/{NOBODY}", "/v1/premium/ad-rewards/verify", "/v1/no-such-route"]
    listings = [ask("/v1/stations", limit=50), ask("/v1/contributors", limit=20), ask("/v1/community/drivers/ranking", limit=50),
                ask("/v1/community/drivers/monthly", limit=50), ask("/v1/forum/posts", limit=20), ask("/v1/quality/actions", limit=20), ask("/v1/quality/sanctions", limit=20),
                ask("/v1/quality/enforcement/stations", limit=20)]
    listings += [ask("/v1/quality/revisions", stream=stream, limit=20) for stream in ("pmqc-assay-v1", "enforcement-v1", "sanction-v1")]
    listings += [ask("/v1/charging/places", profile=profile, limit=20) for profile in ("ocm-br-20261021-v1", "pbe-2026-pdf-v1", "charging-br-national-v1")]
    for fuel in FUELS:
        for metric, group in (("OBSERVATION_PRICE", "STATION"), ("AREA_MEAN", "STATE"), ("AREA_MEAN", "MUNICIPALITY")):
            listings.append(ask("/v1/prices/ranking", source="ANP_WEEKLY", survey_week_start=week, fuel=fuel, unit="L", geography="COUNTRY",
                                metric=metric, group_by=group, sort="ASC", limit=20))
    for uf, city in dict.fromkeys((s["state"], s["municipality_code"]) for s in stations if s.get("state") and s.get("municipality_code")):
        singles += [ask("/v1/community/summary", state=uf, municipality_code=city), ask("/v1/community/goal", state=uf, municipality_code=city),
                    ask("/v1/public/fuel-prices", fuel="gasolina", state=uf), ask("/v1/public/fuel-prices", fuel="gasolina", city=city)]
        listings += [ask("/v1/stations", limit=20, state=uf, municipality_code=city), ask("/v1/stations", limit=20, state=uf, q="posto"),
                     ask("/v1/stations", limit=20, q="auto posto sao", state=uf), ask("/v1/quality/enforcement/stations", state=uf, limit=20),
                     ask("/v1/quality/actions", uf=uf, limit=20), ask("/v1/community/drivers/ranking", state=uf, limit=20),
                     ask("/v1/community/drivers/monthly", state=uf, limit=20), ask("/v1/community/missions", state=uf, municipality_code=city, limit=20),
                     ask("/v1/forum/posts", uf=uf, limit=20)]
        for fuel in FUELS:
            listings += [ask("/v1/prices/ranking", source="ANP_WEEKLY", survey_week_start=week, fuel=fuel, unit="L", geography="MUNICIPALITY", uf=uf,
                             ibge_code=city, metric="OBSERVATION_PRICE", group_by="STATION", sort=sort, limit=20) for sort in ("ASC", "DESC")]
            listings += [ask("/v1/community/feed", state=uf, municipality_code=city, fuel_product=fuel, sort=sort, limit=20)
                         for sort in ("recent", "cheapest", "best", "worst")]
    for s in stations:
        root = "/v1/stations/" + s["station_id"]
        singles += [root, root + "/prices", root + "/profile", root + "/announced-prices", root + "/promotions", root + "/guardian",
                    ask("/v1/quality/summary", station_id=s["station_id"])]
        listings += [ask(root + "/official-prices", limit=20), ask("/v1/quality/assays", station_id=s["station_id"], limit=20),
                     ask("/v1/quality/sanctions", station_id=s["station_id"], limit=20), ask("/v1/forum/posts", station_id=s["station_id"], limit=20)]
        for fuel in FUELS:
            singles += [ask(root + "/prices", fuel_product=fuel), ask("/v1/feedback/ratings/stats", station_id=s["station_id"], product=fuel)]
            listings += [ask(root + "/official-prices", fuel_product=fuel, limit=20),
                         ask("/v1/feedback/comments", station_id=s["station_id"], product=fuel, limit=20)]
        if s.get("cnpj_normalized"):
            singles.append("/v1/stations/by-cnpj/" + urllib.parse.quote(s["cnpj_normalized"], safe=""))
        point = s.get("coordinates") or {}
        if "lat" in point and "lon" in point:
            lat, lon = round(point["lat"], 3), round(point["lon"], 3)
            listings += [ask("/v1/stations/nearby", lat=lat, lon=lon, radius_m=radius, limit=50) for radius in (1000, 5000, 20000)]
            listings += [ask("/v1/map/assertions", min_lat=round(lat - .1, 4), min_lon=round(lon - .1, 4), max_lat=round(lat + .1, 4),
                             max_lon=round(lon + .1, 4), source=source, limit=100) for source in ("ANP", "COMMUNITY")]
    return singles, listings


# A row of a listing leads to its own operations: prefix, field, routes.
DETAILS = (
    ("/v1/forum/posts?", "id", ("/v1/forum/posts/{}", "/v1/forum/posts/{}/comments?limit=20", "/v1/forum/posts/{}/comments?sort=relevant&limit=20")),
    ("/v1/quality/actions?", "id", ("/v1/quality/actions/{}",)),
    ("/v1/quality/sanctions?", "id", ("/v1/quality/sanctions/{}",)),
    ("/v1/quality/revisions?stream=pmqc-assay-v1", "revision_id", ("/v1/quality/revisions/{}?stream=pmqc-assay-v1",)),
    ("/v1/quality/revisions?stream=enforcement-v1", "revision_id", ("/v1/quality/revisions/{}?stream=enforcement-v1",)),
    ("/v1/quality/revisions?stream=sanction-v1", "revision_id", ("/v1/quality/revisions/{}?stream=sanction-v1",)),
    ("/v1/quality/assays?", "sample_ref", ("/v1/quality/samples/{}",)),
    ("/v1/charging/places?", "id", ("/v1/charging/places/{}", "/v1/charging/observations/history?place_id={}")),
    ("/v1/community/feed?", "contribution.observation_id", ("/v1/observations/{}", "/v1/observations/{}/helpfulness?decision_sequence=1")),
    ("/v1/community/drivers/ranking?", "public_alias", ("/v1/community/drivers/{}", "/v1/community/drivers/{}/photo")),
    ("/v1/feedback/comments?", "id", ("/v1/feedback/comments/{}/replies", "/v1/feedback/comments/{}/tally")),
)


def field(row, name):
    for part in name.split("."):
        row = row.get(part) if isinstance(row, dict) else None
    return row


def details(path, rows, limit=5):
    for prefix, name, routes in DETAILS:
        if path.startswith(prefix):
            ids = [v for row in rows if isinstance(v := field(row, name), str)][:limit]
            return [route.format(urllib.parse.quote(i, safe="")) for i in ids for route in routes]
    return []


def discover(reference, count):
    """Stations from every state, plus the survey week that the reference has."""
    stations = []
    for uf in STATES:
        status, _, _, raw = reference.get(f"/v1/stations?limit=50&state={uf}")
        if status != 200:
            raise SystemExit(f"reference refused the station list: {status}")
        rows = items(json.loads(raw))
        step = max(1, len(rows) // count)
        stations += rows[::step][:count]
    if not stations:
        raise SystemExit("the reference has no stations: nothing would be compared")
    week = ""
    for s in stations:
        prices = items(json.loads(reference.get(f"/v1/stations/{s['station_id']}/official-prices?limit=1")[3]))
        week = max([week] + [p["survey_week"]["start"] for p in prices])
    return stations, week


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--reference", required=True)
    parser.add_argument("--candidate", required=True)
    parser.add_argument("--stations", type=int, default=2, help="stations of each state")
    parser.add_argument("--pages", type=int, default=3)
    parser.add_argument("--workers", type=int, default=4)
    args = parser.parse_args(argv)
    reference, candidate = Client(args.reference), Client(args.candidate)
    stations, week = discover(reference, args.stations)
    singles, listings = plan(stations, week)
    results = []
    with ThreadPoolExecutor(args.workers) as pool:
        for path, (found, rows) in zip(listings, pool.map(lambda p: walk(reference, candidate, p, args.pages), listings)):
            results += found
            singles += details(path, rows)
        singles = list(dict.fromkeys(singles))
        results += zip(singles, pool.map(lambda p: compare(reference, candidate, p)[0], singles))
    failures = [(p, r) for p, r in results if r]
    for path, reason in failures[:50]:
        print(f"DIFFERENT {path}: {reason}")
    statuses = " ".join(f"{k}={v}" for k, v in sorted(reference.statuses.items()))
    print(f"{len(results)} answers compared ({statuses}), {len(failures)} different")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
