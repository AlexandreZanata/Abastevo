"""Source spans for named UI declarations. Mask comments and literals without moving offsets."""
import re
from collections import namedtuple


Span = namedtuple("Span", "kind name start end")
LITERALS = re.compile(
    r'''//[^\n]*|/\*[\s\S]*?\*/|"""[\s\S]*?"""|"(?:\\.|[^"\\\n])*"'''
    r"""|'(?:\\.|[^'\\\n])*'|`(?:\\.|[^`\\])*`"""
)


def mask(match):
    return re.sub(r"[^\n]", " ", match.group())


def mask_literal(match):
    # A literal is an expression, unlike a comment. Leaving whitespace here
    # makes a quoted constant swallow the next declaration after the '='.
    if match.group().startswith(("//", "/*")):
        return mask(match)
    return "_" * len(match.group())


class Blocks:
    def __init__(self, source, *, clean=None):
        self.clean = clean if clean is not None else LITERALS.sub(mask_literal, source)
        self.closes = {}
        pairs = {"(": ")", "{": "}", "[": "]"}
        stack = {end: [] for end in pairs.values()}
        for i, c in enumerate(self.clean):
            if c in pairs:
                stack[pairs[c]].append(i)
            elif c in stack and stack[c]:
                self.closes[stack[c].pop()] = i

    def expression(self, i):
        """A property, expression body or assignment. Skip nested blocks and wrapped calls."""
        while i < len(self.clean):
            if i in self.closes:
                i = self.closes[i] + 1
                continue
            if self.clean[i] == "}":
                break
            if self.clean[i] == ";":
                return i + 1
            if self.clean[i] == "\n" and not (
                self.clean[:i].rstrip().endswith(("=", "=>", "+", ".", "?:"))
                or self.clean[i:].lstrip().startswith((".", "?."))
            ):
                break
            i += 1
        return i

    def function(self, paren):
        """Find the body after the argument list (which can have default closures)."""
        start = self.closes.get(paren)
        if start is None:
            return None
        found = re.search(r"=>|=(?!>)|[{};]", self.clean[start + 1:])
        if not found or found.group() in ("}", ";"):
            return None
        begin = start + 1 + found.start()
        # A TypeScript result can itself be an object type before the body.
        while found.group() == "{" and begin in self.closes:
            cursor = self.closes[begin] + 1
            after = re.match(r"\s*\{", self.clean[cursor:])
            if not after or not self.clean[start + 1:begin].strip().startswith(":"):
                break
            begin = cursor + after.end() - 1
        if found.group() == "{":
            if begin in self.closes:
                return begin, self.closes[begin] + 1
            return None
        return begin, self.expression(begin)


def scoped(rows):
    """Qualify helper names by lexical owner. Ignore source line changes."""
    stack = []
    for row in sorted(rows, key=lambda r: (r.start, -r.end)):
        while stack and stack[-1].end <= row.start:
            stack.pop()
        if row.kind:
            yield row._replace(name=".".join([owner.name for owner in stack] + [row.name]))
        stack.append(row)


COMPOSABLE = re.compile(
    r"@(?:androidx\.compose\.runtime\.)?Composable\b\s*"
    r"(?:(?:@\w+(?:\.\w+)*(?:\([^)]*\))?|private|internal|public|protected|inline|override|actual|open|final|tailrec|suspend|operator)\s+)*"
    r"fun\s+(?:<[^()]+?>\s*)?([\w.]+)\s*\("
)
CUSTOM_VIEW = re.compile(
    r"\bclass\s+(\w+)[^{};]*?\s*:\s*(?:\w+\.)*(?:View|ViewGroup|SurfaceView|TextureView|FrameLayout|LinearLayout|ConstraintLayout|AbstractComposeView)\s*\([^{}]*?\)\s*[^{}]*\{"
)


def kotlin_owners(blocks):
    """Recognize Kotlin owners without extending a bodyless class over the next declaration."""
    for match in re.finditer(
        r"\b(?:companion\s+object\b(?:\s+(\w+))?|(?:class|interface|object)\s+(\w+))"
        r"\s*(?:<[^{};]*?>\s*)?", blocks.clean,
    ):
        cursor = match.end()
        if blocks.clean[cursor:cursor + 1] == "(":
            cursor = blocks.closes.get(cursor, cursor) + 1
        # A bodyless class can implement an interface. Stop at a later
        # declaration instead of claiming the next type or function.
        body = re.match(
            r"\s*(?::(?:(?!\b(?:fun|object|class|interface|val|var)\b)[^;{}@])+)?\{",
            blocks.clean[cursor:],
        )
        if body:
            opening = cursor + body.end() - 1
            if opening in blocks.closes:
                yield Span("", match[1] or match[2] or "Companion", match.start(), blocks.closes[opening] + 1)


def android(path, text):
    blocks = Blocks(text)
    rows = []
    for match in COMPOSABLE.finditer(blocks.clean):
        body = blocks.function(match.end() - 1)
        if not body:
            raise ValueError(f"cannot extract Compose body in {path} for {match[1]}")
        rows.append(Span("compose", match[1], match.start(), body[1]))
    for match in re.finditer(r"\bval\s+([\w.]+)(?:\s*:[^=\n]+)?\s+@Composable\s+(?:@ReadOnlyComposable\s+)?get\s*\(", blocks.clean):
        body = blocks.function(match.end() - 1)
        if not body:
            raise ValueError(f"cannot extract Compose getter in {path} for {match[1]}")
        rows.append(Span("compose-getter", match[1], match.start(), body[1]))
    for match in re.finditer(
        r"@get:(?:androidx\.compose\.runtime\.)?Composable\s+"
        r"(?:(?:private|internal|public|protected|override)\s+)*val\s+([\w.]+)(?:\s*:[^=\n]+)?\s+get\s*\(",
        blocks.clean,
    ):
        body = blocks.function(match.end() - 1)
        if not body:
            raise ValueError(f"cannot extract Compose getter in {path} for {match[1]}")
        rows.append(Span("compose-getter", match[1], match.start(), body[1]))
    for match in CUSTOM_VIEW.finditer(blocks.clean):
        rows.append(Span("view", match[1], match.start(), blocks.closes[match.end() - 1] + 1))
    for match in re.finditer(
        r"\bval\s+(\w+)\s*(?::\s*@(?:androidx\.compose\.runtime\.)?Composable\b[^=]*=|(?::[^=\n]+)?=\s*@Composable\b)",
        blocks.clean,
    ):
        rows.append(Span("compose-slot", match[1], match.start(), blocks.expression(match.end())))
    # Do not silently swallow a declaration when a new modifier is introduced.
    for marker in re.finditer(r"(?m)^[ \t]*(@(?:androidx\.compose\.runtime\.)?Composable)\b(?!\s*\()", blocks.clean):
        if not any(row.start <= marker.start(1) < row.end for row in rows):
            raise ValueError(f"unrecognized Compose declaration in {path} line {text.count(chr(10), 0, marker.start()) + 1}")
    if "/theme/" in path:
        objects = set()
        for match in re.finditer(r"\bobject\s+(\w+)\s*\{", blocks.clean):
            objects.add(match.end() - 1)
            rows.append(Span("theme", match[1], match.start(), blocks.closes[match.end() - 1] + 1))
        for match in re.finditer(r"(?m)^ *(?:(?:internal|private|public|const)\s+)*val\s+(\w+)\s*(?::[^=\n]+)?=", blocks.clean):
            if not any(i < match.start() < j and i not in objects for i, j in blocks.closes.items()):
                rows.append(Span("token", match[1], match.start(), blocks.expression(match.end())))
    # Views and theme objects already contribute lexical ownership.
    owners = {row.end for row in rows if row.kind in {"view", "theme"}}
    rows.extend(row for row in kotlin_owners(blocks) if row.end not in owners)
    yield from scoped(rows)


SWIFT_TYPES = re.compile(r"\b(?:struct|class|enum|extension)\s+([\w.]+)(?:\s*<[^{};]*?>)?\s*(?::([^{};]+))?\s*\{")
SWIFT_UI = re.compile(
    r"\b(?:View|App|Scene|Shape|InsettableShape|Layout|ViewModifier|\w+Style|"
    r"UIView(?:Controller)?Representable|UIView|UIViewController|Widget|WidgetBundle)\b"
)


def apple(path, text):
    blocks = Blocks(text)
    rows = []
    for match in SWIFT_TYPES.finditer(blocks.clean):
        end = blocks.closes.get(match.end() - 1)
        if end is None:
            raise ValueError(f"cannot extract Swift type in {path} for {match[1]}")
        kind = "swiftui" if SWIFT_UI.search((match[2] or "").split("where")[0]) else ""
        rows.append(Span(kind, match[1], match.start(), end + 1))
    for match in re.finditer(r"\b(?:func|var)\s+(\w+)(?:\s*<[^{}]+?>)?\s*(\(|:)", blocks.clean):
        if match[1] in ("body", "makeBody"):
            continue
        head = match.end()
        if match[2] == "(":
            head = blocks.closes.get(head - 1, head - 1) + 1
        result = re.match(r"\s*(?:->\s*)?(?:some\s+|any\s+)?(?:SwiftUI\.)?(?:View|AnyView|Text|Image|Label|Button|Color|Shape)\b[^{}=;]*\{", blocks.clean[head:])
        if result and (begin := head + result.end() - 1) in blocks.closes:
            rows.append(Span("swiftui-part", match[1], match.start(), blocks.closes[begin] + 1))
    for match in re.finditer(r"\bstatic\s+(?:let|var)\s+(\w+)\s*(?::[^=\n]+)?=\s*(?:Color|Font|SwiftUI\.Color)\b", blocks.clean):
        rows.append(Span("token", match[1], match.start(), blocks.expression(match.end())))
    yield from scoped(rows)


# An interpolation can contain another template or an object literal. Keep
# byte-for-byte offsets across lines so an assignment example ends at the
# statement's own terminator, never halfway through the generated markup.
JS_STRING = re.compile(
    r"(?:(?<=return )|(?<=[=(,:!])) */(?![/*])(?:\\.|\[(?:\\.|[^\]\\\n])*\]|[^/\\\n\[])+/[gimyusd]*|"
    r"""//[^\n]*|/\*[\s\S]*?\*/|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`""")
INTERPOLATION = re.compile(JS_STRING.pattern + r"|[{}]")
TEMPLATE = re.compile(r"\\[\s\S]|`|\$\{")


def template_end(text, cursor):
    while part := TEMPLATE.search(text, cursor):
        cursor = part.end()
        if part.group() == "`":
            return cursor
        if part.group() == "$" + "{":
            depth = 1
            while inner := INTERPOLATION.search(text, cursor):
                cursor = inner.end()
                if inner.group() == "`":
                    cursor = template_end(text, cursor)
                depth += (inner.group() == "{") - (inner.group() == "}")
                if not depth:
                    break
    raise ValueError("unterminated JS template literal")


def javascript(text):
    clean, markup, cursor = [], [], 0
    while found := JS_STRING.search(text, cursor):
        end = template_end(text, found.end()) if found.group() == "`" else found.end()
        clean.append(text[cursor:found.start()])
        markup.append(clean[-1])
        if found.group().lstrip().startswith("/"):
            clean.append(mask(found))
            markup.append(clean[-1])
        else:
            clean.append("_" * (end - found.start()))
            markup.append(text[found.start():end])
        cursor = end
    return "".join(clean) + text[cursor:], "".join(markup) + text[cursor:]


BROWSER = re.compile(
    r"\b(?:document|createElement(?:NS)?|createTextNode|querySelector(?:All)?|getElementById|"
    r"replaceChildren|appendChild|innerHTML|textContent|classList|setAttribute|insertAdjacentHTML|"
    r"HTMLElement|controls|make|button|panel|input|area|select|form|jsx|createPortal)\b"
)
MARKUP = re.compile(r"<![Dd][Oo][Cc][Tt][Yy][Pp][Ee]\s+html|</?[a-z][\w-]*[ />]")
JSX = re.compile(r"(?<![\w$.])</?(?:[A-Z][\w$]*|[\w$]+\.[\w$.]+)(?:\s|/?>)|<>")
DOM_CREATION = re.compile(r"^\s*(?:[\w$]+\.)*create(?:Element(?:NS)?|TextNode)\s*\(")
JS_NAMED = re.compile(
    r"\bfunction\s+([\w$]+)(?:<[^{}()]+>)?\s*\("
    r"|(?:^|[;{}])\s*(?:(?:private|public|override|async|static|protected|get)\s+)*(#?[\w$]+)\s*\(",
    re.M,
)
ASSIGN = re.compile(r"\b(?:let|const|var)\s+([\w$]+)\s*(?::[^=;\n]+)?=(?!=)")


def browser(path, text):
    clean, markup = javascript(text)
    blocks = Blocks(text, clean=clean)

    def has_markup(start, end):
        return MARKUP.search(markup, start, end) or (
            path.endswith((".tsx", ".jsx")) and JSX.search(clean, start, end)
        )

    rows = []
    for match in re.finditer(r"\bclass\s+(\w+)[^{;]*\{", blocks.clean):
        opening = match.end() - 1
        if opening in blocks.closes and (
            BROWSER.search(blocks.clean, opening, blocks.closes[opening]) or match[1].endswith("View")
        ):
            rows.append(Span("dom-class", match[1], match.start(), blocks.closes[opening] + 1))
    for match in JS_NAMED.finditer(blocks.clean):
        name = match[1] or match[2]
        if name in ("if", "for", "while", "switch", "catch", "return"):
            continue
        paren = match.end() - 1
        # A plain call is not a declared method.
        if not match[1] and not re.match(r"\s*(?::[^;{}=\n]+)?\s*\{", blocks.clean[blocks.closes.get(paren, paren) + 1:]):
            continue
        body = blocks.function(paren)
        if not body:
            continue
        start, end = body
        if (BROWSER.search(blocks.clean, start, end) or has_markup(start, end)
                or name.startswith(("mount", "render"))):
            rows.append(Span("renderer", name, match.start() if match[1] else match.start(2), end))
    for match in ASSIGN.finditer(blocks.clean):
        end = blocks.expression(match.end())
        body = blocks.clean[match.end():end]
        arrow = re.match(r"\s*(?:async\s+)?(?:<[^()]+>\s*)?(?:\([^;{}]*\)|[\w$]+)\s*(?::[^;{}]+)?=>", body)
        if has_markup(match.end(), end) or DOM_CREATION.match(body) or (
            arrow and (BROWSER.search(body) or match[1].startswith(("mount", "render")))
        ):
            rows.append(Span("renderer", match[1], match.start(), end))
        if match[1].upper().endswith("ICONS"):
            for icon in re.finditer(r"""(?m)^\s*(?:['"])?([\w-]+)['"]?\s*:\s*['"`]M[^'"`]+['"`]""", text[match.end():end]):
                rows.append(Span("icon", f"{match[1]}.{icon[1]}", match.end() + icon.start(), match.end() + icon.end()))
    yield from scoped(rows)
