#!/usr/bin/env python3
"""Audit the published HTML referenced by local sitemap files, without HTTP."""
import argparse
import json
import re
from collections import Counter
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import urlsplit
from xml.etree import ElementTree

ORIGIN = "https://abastevo.com.br"


class Page(HTMLParser):
    def __init__(self):
        super().__init__()
        self.in_head = False
        self.lang = ""
        self.canonicals = []
        self.alternates = {}
        self.descriptions = []
        self.viewport = False
        self.noindex = False
        self.missing_alt = False
        self.duplicate_link = False
        self.blocks = {"title": [], "h1": [], "json": []}
        self.block = None

    def handle_starttag(self, tag, attrs):
        if tag == "head":
            self.in_head = True
        if tag == "h1" or (tag == "title" and self.in_head):
            self.block = tag
            self.blocks[tag].append("")
        if tag not in ("html", "link", "meta", "script", "img"):
            return
        a = {k: (v or "").strip() for k, v in attrs}
        if tag == "html":
            self.lang = a.get("lang")
        elif tag == "link" and self.in_head:
            rel = a.get("rel", "").lower().split()
            if "canonical" in rel:
                self.canonicals.append(a.get("href"))
            if "alternate" in rel and "hreflang" in a:
                lang = a["hreflang"]
                self.duplicate_link |= lang in self.alternates
                self.alternates[lang] = a.get("href", "")
        elif tag == "meta" and self.in_head:
            name, value = a.get("name", "").lower(), a.get("content", "")
            if name == "description":
                self.descriptions.append(value)
            if name == "viewport":
                self.viewport |= "width=device-width" in value.replace(" ", "").lower()
            if name in ("robots", "googlebot"):
                self.noindex |= bool(re.search(r"\b(noindex|none)\b", value, re.I))
        elif tag == "img":
            self.missing_alt |= "alt" not in a
        elif a.get("type") == "application/ld+json":
            self.block = "json"
            self.blocks["json"].append("")

    def handle_data(self, data):
        if self.block:
            self.blocks[self.block][-1] += data

    def handle_endtag(self, tag):
        if tag == "head":
            self.in_head = False
        if self.block == tag or (self.block == "json" and tag == "script"):
            self.block = None


def location(root, url, xml=False):
    if not url.startswith(ORIGIN + "/"):
        return None
    route = urlsplit(url).path
    if url != ORIGIN + route or not re.fullmatch(r"/[A-Za-z0-9_./-]*", route):
        return None
    if ".." in route or "//" in route or "/./" in route:
        return None
    if xml:
        if not re.fullmatch(r"/sitemaps/[A-Za-z0-9_-]+\.xml", route):
            return None
    elif not route.endswith("/"):
        return None
    path = root / route[1:]
    if not xml:
        path /= "index.html"
    return path if path.resolve().is_relative_to(root) else None


def entries(root):
    def read_map(path):
        if not path.resolve().is_relative_to(root):
            raise ValueError("sitemap outside release")
        tree = ElementTree.parse(path)
        rows = [item.text or "" for item in tree.findall("./*/{*}loc")]
        if not rows:
            raise ValueError("empty sitemap")
        return tree.getroot().tag.split("}")[-1], rows

    kind, rows = read_map(root / "sitemap.xml")
    if kind == "urlset":
        yield from rows
    elif kind == "sitemapindex":
        for url in rows:
            path = location(root, url, xml=True)
            if not path:
                raise ValueError("unsafe child sitemap")
            child, pages = read_map(path)
            if child != "urlset":
                raise ValueError("expected urlset")
            yield from pages
    else:
        raise ValueError("unknown sitemap format")


def audit(*roots):
    failures = Counter()
    examples = {}
    locales = Counter()
    pages = {}
    seen = set()
    titles = Counter()
    descriptions = Counter()
    structured = 0

    def fail(reason, route=None):
        failures[reason] += 1
        if route:
            examples.setdefault(reason, route)

    for folder in roots:
        root = folder.resolve(strict=True)
        for url in entries(root):
            path = location(root, url)
            if path is None:
                fail("unsafe")
                continue
            if url in seen:
                fail("duplicate", urlsplit(url).path)
                continue
            seen.add(url)
            route = urlsplit(url).path
            if route.startswith(("/admin/", "/empresas/", "/dados/busca/")):
                fail("private")
                continue
            if not path.is_file():
                fail("missing", route)
                continue
            lang = route.split("/")[1] if route.startswith(("/en/", "/es/")) else "pt-BR"
            locales[lang] += 1
            doc = Page()
            doc.feed(path.read_text(encoding="utf-8"))
            doc.close()
            for reason, ok in (
                ("language", doc.lang == lang),
                ("canonical", doc.canonicals == [url]),
                ("viewport", doc.viewport),
                ("indexability", not doc.noindex),
                ("alt", not doc.missing_alt),
                ("description", len(doc.descriptions) == 1 and doc.descriptions[0]),
                ("title", len(doc.blocks["title"]) == 1 and doc.blocks["title"][0].strip()),
                ("heading", len(doc.blocks["h1"]) == 1 and doc.blocks["h1"][0].strip()),
                ("alternate_duplicate", not doc.duplicate_link),
            ):
                if not ok:
                    fail(reason, route)
            titles.update(doc.blocks["title"])
            descriptions.update(doc.descriptions)
            structured += bool(doc.blocks["json"])
            for data in doc.blocks["json"]:
                try:
                    json.loads(data)
                except ValueError:
                    fail("json_ld", route)
            pages[url] = (lang, doc.alternates)

    for url, (lang, group) in pages.items():
        if not group:
            continue
        if (group.get(lang) != url or not group.get("pt-BR") or
                group.get("x-default") != group["pt-BR"] or
                any(pages.get(link) != (code, group) for code, link in group.items()
                    if code != "x-default")):
            fail("alternates", urlsplit(url).path)
    return {
        "pages": len(pages), "locales": locales, "with_alternates": sum(bool(g) for _, g in pages.values()),
        "with_json_ld": structured, "failures": failures, "examples": examples,
        "repeated_titles": sum(n - 1 for n in titles.values()),
        "repeated_descriptions": sum(n - 1 for n in descriptions.values()),
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--unique", action="store_true", help="also fail on repeated titles or descriptions")
    parser.add_argument("roots", nargs="+", type=Path, help="extracted landing and/or portal roots")
    args = parser.parse_args()
    result = audit(*args.roots)
    print(json.dumps(result, indent=2, sort_keys=True))
    repeat = result["repeated_titles"] or result["repeated_descriptions"]
    raise SystemExit(int(bool(result["failures"] or (args.unique and repeat))))
