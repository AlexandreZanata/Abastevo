#!/usr/bin/env python3
"""Generate the offline iOS editions from the published Portuguese source articles."""

import json
from pathlib import Path
from urllib.parse import urljoin
from xml.etree import ElementTree

ROOT = Path(__file__).resolve().parents[1]
TARGET = ROOT / "iosApp/Sources/AnpFuelCore/Resources/PublishedDocuments.json"


def visible_text(node):
    return " ".join("".join(node.itertext()).split())


def reference(node, anchor, base):
    # Mark the exact occurrence, even when the same word also appears as prose.
    marker = "\uffff"
    original = anchor.text
    if not original or marker in visible_text(node):
        raise ValueError("An inline link needs a text label")
    anchor.text = marker + original
    before, _, _ = visible_text(node).partition(marker)
    anchor.text = original
    offset = len(before.encode("utf-16-le")) // 2
    return {"title": visible_text(anchor), "offset": offset, "url": urljoin(base, anchor.attrib["href"])}


def article(page, version):
    source = (ROOT / "landing/static" / page / "index.html").read_text(encoding="utf-8")
    body = source[source.index("<article"):source.index("</article>") + len("</article>")]
    root = ElementTree.fromstring(body.replace("&rsaquo;", "›"))
    if page == "privacidade":
        if root.get("data-policy-version") != f"2026-12-26-v{version}" or f"Versão {version}" not in visible_text(root):
            raise ValueError("Update the privacy edition and the application consent version together")
    elif version != "2026-12" or "Última atualização: Dezembro de 2026" not in visible_text(root):
        raise ValueError("Update the terms edition and the application consent version together")

    base = f"https://abastevo.com.br/{page}/"
    blocks = []

    def visit(node):
        if node.tag == "nav" or node.get("class") == "policy-actions":
            # Web-only shortcuts. The reader builds its own index from the actual headings.
            return
        if node.tag in {"article", "section", "aside", "dl", "div", "ul"}:
            if (node.text or "").strip() or any((child.tail or "").strip() for child in node):
                raise ValueError(f"Unmapped text in {node.tag}")
            first = len(blocks)
            for child in node:
                visit(child)
            if node.get("id"):
                blocks[first]["anchor"] = base + "#" + node.get("id")
            return
        if node.tag not in {"p", "h1", "h2", "dt", "dd", "li"} or not visible_text(node):
            raise ValueError(f"Unmapped legal block {node.tag}")
        links = [reference(node, a, base) for a in node.iter("a")]
        blocks.append({"kind": node.tag, "text": visible_text(node), "links": links})

    visit(root)
    return {"version": version, "website": base, "blocks": blocks}


def generate():
    content = {"terms": article("termos", "2026-12"), "privacy": article("privacidade", "1.6")}
    return json.dumps(content, ensure_ascii=False, indent=2) + "\n"


if __name__ == "__main__":
    TARGET.write_text(generate(), encoding="utf-8")
