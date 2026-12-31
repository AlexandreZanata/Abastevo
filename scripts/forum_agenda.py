#!/usr/bin/env python3
"""Checks forum posts and puts them in the agenda (B-BR-FOR-20).

  forum_agenda.py validate posts.json   rules of the forum-editorial and forum-copy skills
  forum_agenda.py list                  what is public and what waits
  forum_agenda.py schedule posts.json --reason TEXT

`list` and `schedule` sign in to the admin API with the key of the private file
and never print it. ABASTEVO_ADMIN_URL points at another address of the same
API, for example a port of the cluster forwarded to this computer.
Scheduling again is safe: the title identifies the post.
"""
import argparse
import json
import os
import pathlib
import re
import sys
import urllib.error
import urllib.request
import uuid
from datetime import datetime, timedelta, timezone

ORIGIN = "https://admin.abastevo.com.br"
SOURCE = "00000000-0000-0000-0000-000000000001"  # Equipe Abastevo
BRASILIA = timezone(timedelta(hours=-3))
CATEGORIES = {"FUELS", "ELECTRIC", "TRAFFIC_RULES", "VEHICLES_TECH", "ROADS_MOBILITY", "DRIVER_ECONOMY", "ABASTEVO_DATA"}
FORMATS = {"NEWS", "REPORT", "ARTICLE"}
FIELDS = {"publish_at", "format", "kind", "category", "landing_route", "title", "excerpt", "body_text"}
HYPE = ("descubra", "imperdível", "segredo", "truque", "não perca", "saiba mais", "nos dias de hoje",
        "vale ressaltar", "é importante destacar", "revolucion", "economia garantida", "neste artigo")
GUIDES = pathlib.Path(__file__).resolve().parent.parent / "landing/content"


def numbers(text):
    """The numbers of a text; R$ 0,68 is also 68, as in "68 centavos"."""
    found = set(re.findall(r"\d+(?:[.,]\d+)*", text))
    return found | {number[2:].lstrip("0") for number in found if re.fullmatch(r"0,\d\d", number)}


def known_routes():
    """The guides and tools of the site: the API takes a link to nothing else."""
    routes = {f"/{folder}/{page.stem}/" for folder in ("guias", "ferramentas") for page in (GUIDES / folder).glob("*.md")}
    return routes | set(re.findall(r'"(/(?:guias|ferramentas)/[a-z0-9-]+/)"', (GUIDES / "manifest.json").read_text(encoding="utf-8")))


def problems(post, routes):
    """What stops this post from going out, one sentence each."""
    missing = FIELDS - post.keys()
    if missing:
        return [f"missing {', '.join(sorted(missing))}"]
    found = []
    title, excerpt, body = post["title"], post["excerpt"], post["body_text"]
    everything = f"{title}\n{excerpt}\n{body}"
    for name, text, limit in (("title", title, 80), ("excerpt", excerpt, 160), ("body_text", body, 4000)):
        if not text.strip() or text != text.strip():
            found.append(f"{name} is empty or has loose spaces")
        if len(text) > limit:
            found.append(f"{name} has {len(text)} characters, the limit is {limit}")
    if len(body) < 1800:
        found.append(f"body_text has {len(body)} characters, too short to answer a question")
    if post["category"] not in CATEGORIES or post["format"] not in FORMATS or post["kind"] != "EDITORIAL":
        found.append("unknown category, format or kind")
    if post["landing_route"] not in routes:
        found.append(f"the site has no page {post['landing_route']}")
    at = datetime.fromisoformat(post["publish_at"])
    if at.tzinfo is None or at.astimezone(BRASILIA).strftime("%H:%M") != "09:00" or at.astimezone(BRASILIA).weekday() not in (0, 2, 4):
        found.append("the date is not a Monday, Wednesday or Friday at 09:00 of Brasília")
    if re.search(r"[!—–\U0001F000-\U0001FFFF☀-➿]|\*\*|https?://|\r|\t| {2}|\n{3}", everything):
        found.append("exclamation mark, dash, emoji, address, mark-up or loose space")
    found += [f"empty phrase: {word}" for word in HYPE if word in everything.lower()]
    for name, text in (("title", title), ("excerpt", excerpt)):
        for number in sorted(numbers(text) - numbers(body)):
            found.append(f"{number} of the {name} is not in the body")
    blocks = [block.splitlines() for block in body.split("\n\n")]
    headings = [lines[0] for lines in blocks if len(lines) == 1 and len(lines[0]) <= 80 and lines[0][-1] not in ".:;,!?…" and not lines[0].startswith("- ")]
    if not 3 <= len(headings) <= 9:
        found.append(f"{len(headings)} subheadings, expected from 3 to 9")
    found += [f"long subheading: {text}" for text in headings if len(text) > 60]
    for lines in blocks:
        listed = sum(line.startswith("- ") for line in lines)
        if len(lines) > 1 and listed != len(lines):
            found.append(f"a list mixed with text, or a broken line: {lines[0][:50]}")
    if not blocks[-1][0].startswith(("Fontes:", "Fonte ", "Fontes ")):
        found.append("the last paragraph does not name the sources")
    return found


def validate(posts):
    routes = known_routes()
    faults = {post.get("title", "?"): problems(post, routes) for post in posts}
    for name, key in (("title", "title"), ("date", "publish_at")):
        values = [post.get(key) for post in posts]
        for value in {value for value in values if values.count(value) > 1}:
            faults.setdefault(str(value), []).append(f"repeated {name}")
    return {title: found for title, found in faults.items() if found}


class Admin:
    def __init__(self):
        self.base = os.environ.get("ABASTEVO_ADMIN_URL", ORIGIN).rstrip("/")
        self.csrf = self.cookie = ""
        key = pathlib.Path(os.environ.get("ABASTEVO_ADMIN_KEY_FILE", pathlib.Path.home() / ".config/abastevo/admin-key"))
        if key.stat().st_mode & 0o077:
            sys.exit("the key file must be readable only by its owner (mode 600)")
        self.csrf = self.call("POST", "/v1/admin/session", {"key": key.read_text().strip()})["csrf_token"]

    def call(self, method, path, body=None):
        headers = {"Origin": ORIGIN, "User-Agent": "abastevo-agenda/2", "Accept": "application/json"}
        if body is not None:
            headers |= {"Content-Type": "application/json", "Idempotency-Key": str(uuid.uuid4())}
            if self.csrf:
                headers["X-Admin-CSRF"] = self.csrf
        if self.cookie:
            headers["Cookie"] = self.cookie
        request = urllib.request.Request(self.base + path, method=method, headers=headers,
                                         data=None if body is None else json.dumps(body).encode())
        try:
            with urllib.request.urlopen(request, timeout=30) as answer:
                # The session cookie is Secure, so a forwarded port keeps it by hand.
                for cookie in answer.headers.get_all("Set-Cookie") or []:
                    self.cookie = cookie.split(";", 1)[0]
                return json.loads(answer.read() or b"{}")
        except urllib.error.HTTPError as failure:
            sys.exit(f"{method} {path}: HTTP {failure.code} {failure.read()[:300].decode(errors='replace')}")

    def posts(self):
        found, cursor = [], ""
        while True:
            page = self.call("GET", "/v1/admin/forum/posts?kind=EDITORIAL&limit=50" + (f"&cursor={cursor}" if cursor else ""))
            found += page["items"] or []
            cursor = page.get("next_cursor") or ""
            if not cursor:
                return found

    def waiting(self):
        return self.call("GET", "/v1/admin/forum/schedules")["waiting"] or []


def show(admin):
    waiting = admin.waiting()
    dated = {entry["post_id"] for entry in waiting}
    for post in admin.posts():
        if post["ID"] not in dated:
            print(f"{post['PublicationState']:<10} {'':<9} {post['Title']}")
    for entry in sorted(waiting, key=lambda entry: entry["publish_at"]):
        at = datetime.fromisoformat(entry["publish_at"]).astimezone(BRASILIA)
        stale = "" if entry["approved_revision"] == entry["revision"] else "  TEXT CHANGED, SCHEDULE AGAIN"
        print(f"{entry['state']:<10} {entry['format']:<9} {at:%d/%m/%Y %H:%M}  {entry['title']}{stale}")


def schedule(admin, posts, reason):
    known = {post["Title"]: post for post in admin.posts()}
    waiting = {entry["post_id"]: entry for entry in admin.waiting()}
    mine = {known[item["title"]]["ID"] for item in posts if item["title"] in known}
    taken = {datetime.fromisoformat(entry["publish_at"]).astimezone(BRASILIA).date(): entry["title"]
             for key, entry in waiting.items() if key not in mine}
    clashes = [(item["title"], taken[day]) for item in posts if (day := datetime.fromisoformat(item["publish_at"]).astimezone(BRASILIA).date()) in taken]
    if clashes:
        sys.exit("\n".join(f"{title}: the day belongs to {other}" for title, other in clashes))
    for item in posts:
        post, at = known.get(item["title"]), datetime.fromisoformat(item["publish_at"])
        if post and post["PublicationState"] != "DRAFT":
            print("already", post["PublicationState"], item["title"])
            continue
        text = {field: item[field] for field in ("category", "title", "excerpt", "body_text", "landing_route")}
        if not post:
            post = admin.call("POST", "/v1/admin/forum/posts", {**text, "kind": item["kind"], "source_id": SOURCE, "reason": reason})
        entry = waiting.get(post["ID"])
        if entry and datetime.fromisoformat(entry["publish_at"]) == at and entry["state"] == "SCHEDULED" and entry["approved_revision"] == post["Revision"]:
            print("kept", item["publish_at"], item["title"])
            continue
        admin.call("POST", f"/v1/admin/forum/posts/{post['ID']}/schedule",
                   {"expected_revision": post["Revision"], "publish_at": item["publish_at"], "format": item["format"], "reason": reason})
        print("scheduled", item["publish_at"], item["title"])


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("command", choices=("validate", "list", "schedule"))
    parser.add_argument("file", nargs="?", type=pathlib.Path)
    parser.add_argument("--reason", default="")
    options = parser.parse_args()
    if options.command == "list":
        return show(Admin())
    if not options.file:
        parser.error("name the file with the posts")
    posts = json.loads(options.file.read_text(encoding="utf-8"))
    faults = validate(posts)
    for title, found in faults.items():
        print(title, *(f"  - {problem}" for problem in found), sep="\n")
    if faults:
        sys.exit(1)
    print(f"{len(posts)} posts follow the rules")
    if options.command == "schedule":
        if len(options.reason.strip()) < 10:
            parser.error("--reason tells the audit why, in at least 10 characters")
        admin = Admin()
        schedule(admin, posts, options.reason.strip())
        show(admin)


if __name__ == "__main__":
    main()
