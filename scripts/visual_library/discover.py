"""Inventory and extract live source examples. No generated tree, platform SDK or network."""
from collections import defaultdict
from dataclasses import dataclass
from html.parser import HTMLParser
from pathlib import PurePosixPath as Path
import re
import subprocess
import xml.etree.ElementTree as ET

from declarations import Span, android, apple, browser, mask, LITERALS

WEB = {"admin-web", "chat-web", "business-web", "developer-web", "landing"}
BINARY = {".png", ".webp", ".jpg", ".jpeg", ".ico", ".gif", ".avif", ".ttf", ".otf", ".woff2", ".woff", ".mp4"}
FONTS = {".ttf", ".otf", ".woff2", ".woff"}


@dataclass(frozen=True, order=True)
class Key:
    path: str
    kind: str
    name: str

    @property
    def platform(self):
        return {"app": "android", "maps": "android", "backend": "portal", "iosApp": "ios"}.get(
            self.path.split("/")[0], self.path.split("/")[0]
        )

    def __str__(self):
        return f"{self.path}::{self.kind}::{self.name}"


@dataclass(frozen=True)
class Sample:
    line: int
    code: str
    suffix: str


def resources(path, text):
    p = Path(path)
    folder = p.parent.name.split("-")[0]
    if folder in {"layout", "drawable", "mipmap", "color", "menu", "anim", "animator", "font", "transition"}:
        yield Span(folder, p.stem, 0, len(text))
    elif folder == "values":
        for child in ET.fromstring(text):
            if child.tag in {"style", "color", "dimen", "drawable", "font"}:
                yield child.attrib["name"], child.tag, ET.tostring(child, encoding="unicode").strip()


def styles(text):
    clean = re.sub(r"/\*[\s\S]*?\*/", mask, text)
    for match in re.finditer(r"(--[\w-]+|@[\w-]+)\s*:\s*[^;{}]+;?", clean):
        yield Span("token", match[1], match.start(), match.end())
    # Index each selector, retaining all breakpoint overrides in its example.
    stack = []
    last = 0
    for found in re.finditer(r"""(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*')|[{};]""", clean):
        if found.group() == "{":
            selector = clean[last:found.start()].strip()
            stack.append((selector, found.start() - len(clean[last:found.start()].lstrip())))
        elif found.group() == "}":
            if not stack:
                raise ValueError("unbalanced stylesheet")
            selector, start = stack.pop()
            if not selector.startswith(("@media", "@supports", "@container", "@layer", "@scope")):
                for name in re.split(r",(?![^()]*\))", selector):
                    name = " ".join(name.split())
                    if name:
                        yield Span("css", name, start, found.end())
        elif found.group() != ";":
            continue
        last = found.end()
    if stack:
        raise ValueError("unbalanced stylesheet")


class Sections(HTMLParser):
    """Capture independently addressable blocks, including nested forms and controls."""
    VOID = set("area base br col embed hr img input link meta param source track wbr".split())

    def __init__(self, text):
        super().__init__()
        self.lines = [0] + [m.end() for m in re.finditer("\n", text)]
        self.stack, self.rows = [], []
        self.feed(text)
        self.close()
        for tag, start, name in self.stack:
            if name:
                self.rows.append(Span("element", name, start, len(text)))

    def position(self):
        line, col = self.getpos()
        return self.lines[line - 1] + col

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        name = "#" + attrs["id"] if attrs.get("id") else ""
        if not name and tag in {"section", "article", "form", "nav", "aside", "header", "footer", "main", "dialog", "template"}:
            name = tag + "".join("." + word for word in (attrs.get("class") or "").split())
        if tag in self.VOID:
            if name:
                self.rows.append(Span("element", name, self.position(), self.position() + len(self.get_starttag_text())))
        else:
            self.stack.append((tag, self.position(), name))

    def handle_endtag(self, tag):
        for i in range(len(self.stack) - 1, -1, -1):
            if self.stack[i][0] == tag:
                _, start, name = self.stack[i]
                del self.stack[i:]
                if name:
                    self.rows.append(Span("element", name, start, self.position() + len(tag) + 3))
                break


def templates(path, text):
    """Go's nested if/range/with/block constructs each own their end."""
    literals = LITERALS.finditer(text) if path.endswith(".go") else re.finditer(r"[\s\S]+", text)
    for literal in literals:
        if literal.group().startswith(("//", "/*")):
            continue
        stack = []
        for action in re.finditer(r"{{-?\s*(define|block|if|range|with|end)\b([\s\S]*?)}}", literal.group()):
            if action[1] == "end":
                if stack:
                    start, name = stack.pop()
                    if name:
                        yield Span("template", name, start, literal.start() + action.end())
                continue
            name = ""
            if action[1] in {"define", "block"}:
                match = re.search(r'"([^"]+)"', action[2].replace('\\"', '"'))
                if not match:
                    raise ValueError(f"missing template name in {path}")
                name = match[1]
            stack.append((literal.start() + action.start(), name))
        if any(name for _, name in stack):
            raise ValueError(f"unclosed template in {path}")


def visual_source(path):
    p = Path(path)
    # Suffixes alone also reject shipping pages such as latest/ and contests/.
    if (any(s.lower() in {"test", "tests", "androidtest", "enterprisedevicetest"}
            or p.parts[0] == "iosApp" and s.endswith("Tests") for s in p.parts[:-1])
            or {"fixture", "fixtures", "node_modules", "build", "dist", "vendor"} & set(p.parts)
            or p.name.endswith(("_test.go", ".test.ts", ".test.js", ".test.mjs", ".spec.ts", ".spec.js"))):
        return False
    if p.parts[0] in {"app", "maps"}:
        return (p.suffix in {".kt", ".xml", ".svg", ".mapcss", ".sdf", ".obj", ".mtl", ".gltf"} | BINARY
                or (p.name.startswith("drules_proto_") and p.suffix == ".bin"))
    if p.parts[0] == "iosApp":
        return p.suffix in {".swift", ".svg", ".storyboard", ".xib"} or (
            p.name == "Contents.json" and p.parent.suffix in {".imageset", ".appiconset", ".colorset", ".symbolset"}
        )
    if p.parts[0] in WEB:
        return p.name != "check.mjs" and p.suffix in {".ts", ".tsx", ".js", ".jsx", ".mjs", ".html", ".css", ".svg"} | BINARY
    return p.parts[0] == "backend" and (
        p.suffix in {".css", ".gohtml", ".tmpl", ".html", ".svg"} or (p.suffix == ".go" and "portalgen" in p.parts)
    )


def binary_sample(p):
    """A source-level reference keeps private build outputs small, including font and icon variants."""
    key = Key(str(p), "font" if p.suffix in FONTS else "asset", p.stem)
    if key.platform == "android":
        if "res" in p.parts:
            group = p.parent.name.split("-")[0]
            code = f"Font(R.font.{p.stem})" if group == "font" else f"painterResource(R.{group}.{p.stem})"
        else:
            code = f'context.assets.open("{str(p).split("/assets/")[-1]}")'
        return key, Sample(1, code, ".kt")
    url = "/" + str(p).split("/static/")[-1]
    if p.suffix in FONTS:
        return key, Sample(1, f'@font-face {{ font-family: "{p.stem}"; src: url("{url}"); }}', ".css")
    tag = "<video controls" if p.suffix == ".mp4" else '<img alt=""'
    return key, Sample(1, f'{tag} src="{url}">' + ("</video>" if p.suffix == ".mp4" else ""), ".html")


def discover(path, text):
    if not visual_source(path):
        return
    p = Path(path)
    if p.suffix in BINARY or p.suffix == ".bin":
        yield binary_sample(p)
        return
    if p.suffix == ".kt":
        rows = android(path, text)
    elif p.suffix == ".swift":
        rows = apple(path, text)
    elif p.suffix == ".xml":
        rows = resources(path, text)
    elif p.suffix == ".sdf":
        rows = [Span("atlas", p.stem, 0, len(text))]
        for symbol in re.finditer(r'<symbol\s+[^>]*?\bname="([^"]+)"[^>]*/>', text):
            rows.append(Span("symbol", symbol[1], symbol.start(), symbol.end()))
        if len(rows) != 1 + len(ET.fromstring(text).findall(".//symbol")):
            raise ValueError("unrecognized map symbol")
    elif p.suffix in {".css", ".mapcss"}:
        rows = styles(text)
    elif p.suffix in {".go", ".gohtml", ".tmpl"}:
        rows = templates(path, text)
    elif p.suffix == ".html":
        name = "/".join(p.parts[1:])
        rows = [Span("page", name, 0, len(text)), *Sections(text).rows]
    elif p.suffix in {".ts", ".tsx", ".js", ".jsx", ".mjs"}:
        rows = browser(path, text)
    else:
        name = p.parent.stem if p.name == "Contents.json" else p.stem
        rows = [Span("asset", name, 0, len(text))]
    grouped = defaultdict(list)
    for row in rows:
        if isinstance(row, Span):
            code = text[row.start:row.end].strip()
            key, position = Key(path, row.kind, row.name), row.start
        else:
            name, kind, code = row
            key, position = Key(path, kind, name), max(0, text.find('name="' + name + '"'))
        if not code:
            raise ValueError(f"empty source for {key}")
        grouped[key].append((position, code))
    for key, spans in grouped.items():
        line = text.count("\n", 0, spans[0][0]) + 1
        suffix = ".gohtml" if key.kind == "template" else p.suffix
        yield key, Sample(line, "\n\n".join(code for _, code in spans), suffix)


def inventory(root):
    names = subprocess.check_output(
        ["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--",
         "app", "maps", "iosApp", *sorted(WEB), "backend"], cwd=root
    )
    result = {}
    symbols = {}
    for name in sorted(set(names.decode().split("\0")) - {""}):
        if not visual_source(name):
            continue
        path = root / name
        if path.is_symlink() or not path.resolve().is_relative_to(root):
            raise ValueError(f"unsafe source path {name}")
        if not path.exists():
            continue  # tracked deletion, caught by reconciliation
        text = "" if path.suffix in BINARY or path.suffix == ".bin" else path.read_text(encoding="utf-8")
        try:
            for key, sample in discover(name, text):
                if key.kind == "symbol":
                    # Multiple density/night atlases implement one named map symbol.
                    preference = ("/mdpi/" not in name, "/light/" not in name, name)
                    if key.name not in symbols or preference < symbols[key.name][0]:
                        symbols[key.name] = (preference, key, sample)
                else:
                    result[key] = sample
        except (ValueError, ET.ParseError, KeyError) as error:
            raise ValueError(f"{name} - {error}") from error
    result.update((key, example) for _, key, example in symbols.values())
    return result
