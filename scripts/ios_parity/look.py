"""The design values of both apps: colors, sizes and fonts, read from the Kotlin and Swift sources (B-BR-PARITY-08)."""
import re

NUMBER = r"[\d.]+"


def value(text, name, shared="", depth=0):
    """The color, number or font called `name`, a path of names with an optional theme: `Dark.Error`, `error dark`.

    `shared` is the source whose names the values may use.
    """
    path, _, theme = name.partition(" ")
    at = 0
    for part in path.split("."):
        name = re.escape(part)
        # Where the name is declared, or else where it is given a value.
        match = re.search(rf"\b(?:(?:val|var|let|fun|func|object|enum|struct)\s+|case \.){name}\b(?=\s*(?:=|:|->|\(|\{{))|\.{name}\b(?=\s*->)", text[at:]) \
            or re.search(rf"\b{name}\b(?=\s*[=:])", text[at:])
        if not match:
            return None
        at += match.end()
    rest = text[at:at + 400]
    rest = rest[re.match(r"(?:\s*\([^)]*\))?\s*(?:->|:(?=\s*return)|:\s*[\w.]+\s*=|=|:)?\s*", rest).end():]
    if theme:
        choice = re.search(r"(?:if \(\w+\)|== \.dark \?) (?P<dark>.+?) (?:else|:) (?P<light>.+)", rest.replace("\n", " ") + " ")
        if not choice:
            return None
        rest = choice[theme]
    return read(shared or text, rest, depth)


def read(text, rest, depth):
    rest = re.sub(r"^(?:return\s+|CGFloat\s*=\s*|RoundedCornerShape\(|Color\((?=0x))+", "", rest.lstrip())
    if match := re.match(rf"Color\(red: ({NUMBER}), green: ({NUMBER}), blue: ({NUMBER})", rest):
        return tuple(round(float(part) * 255) for part in match.groups())
    if match := re.match(r"(?:Color\(hex: )?0x(?:FF)?([0-9A-Fa-f]{6})\b", rest):
        return tuple(bytes.fromhex(match[1]))
    if re.match(r"(?:Color)?\.white\b|Color\.White\b", rest):
        return 255, 255, 255
    if match := re.match(r'(?:display\(FontWeight\.(\w+), size = (\d+)|manrope\("(\w+)", (\d+))', rest):
        return match[1] or match[3], int(match[2] or match[4])
    if match := re.match(r"(?:body\(size = |sourceSans\()(\d+)", rest):
        return "text", int(match[1])
    if match := re.match(rf"({NUMBER})(?:\.dp|\.sp)?\b", rest):
        return float(match[1])
    if depth < 4 and (match := re.match(r"([A-Za-z]\w*(?:\.\w+)*)", rest)):
        return value(text, match[1], depth=depth + 1)
    return None


def equal(one, other):
    """Colors may differ by a rounding of a component."""
    if one is None or type(one) is not type(other):
        return False
    if isinstance(one, tuple) and len(one) == len(other) == 3:
        return all(abs(a - b) <= 1 for a, b in zip(one, other))
    return one == other


def shown(found):
    if isinstance(found, tuple):
        return "#" + bytes(found).hex().upper() if len(found) == 3 else f"{found[0]} {found[1]}"
    return "nothing" if found is None else f"{found:g}"
