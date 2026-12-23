"""The order of the texts of a screen and what the screen can do, on both sides (B-BR-PARITY-07).

A screen is read from its first function or view, from top to bottom, into every part that it draws.
"""
import re

import source
from source import value

KEY = "android."
ENTRIES = ("Screen", "Route", "Panel", "Content")
ANDROID_KINDS = {"loading": "(?:Circular|Linear)ProgressIndicator", "pull to refresh": "(?i:pullToRefresh)(?:Box)?", "slider": "Slider",
                 "dialog": "(?:Basic)?(?:Alert)?Dialog|ModalBottomSheet", "switch": "Switch", "text field": "(?:Outlined|Basic)?TextField"}
IOS_KINDS = {"loading": r"[A-Z]\w*(?:Loading|Progress)\w*|ProgressView|DownloadBar", "pull to refresh": "refreshable", "slider": "Slider",
             "dialog": "alert|confirmationDialog|sheet|fullScreenCover", "switch": "Toggle", "text field": r"\w*Field|TextEditor|searchable"}


def kinds(words, patterns):
    """What a screen offers, by the parts that it uses."""
    return {kind for kind, pattern in patterns.items() if any(re.fullmatch(pattern, word) for word in words)}


class Reader:
    """Follows the parts of a screen. `parts` holds {name: [(place, tokens)]}."""

    def __init__(self):
        self.parts = {}

    def add(self, name, place, row):
        self.parts.setdefault(name, []).append((place, row))

    def find(self, name, place):
        """The part that code at `place` means: the nearest one with this name."""
        found = self.parts.get(name)
        return found and max(found, key=lambda part: self.nearness(part[0], place))

    def read(self, part, seen, order):
        """Adds the texts of a part to `order` and its place and tokens to `seen`."""
        place, row = part
        if id(row) in seen:
            return
        seen[id(row)] = part
        index = 0
        while index < len(row):
            if text := source.text_at(row, index):
                if text[0].startswith("text "):
                    order.setdefault(text[0][5:])
                index = text[1]
                continue
            kind, word, _ = row[index]
            if kind == "name" and self.calls(row, index) and (called := self.find(word, place)):
                self.read(called, seen, order)
            index += 1


class Kotlin(Reader):
    def __init__(self, files):
        super().__init__()
        for path, text in files.items():
            row = source.readable(text)
            for name, _, (start, end), _ in source.functions(row):
                self.add(name, path, row[start:end])

    @staticmethod
    def nearness(path, place):
        return (path == place) * 2 + (path.rpartition("/")[0] == place.rpartition("/")[0])

    @staticmethod
    def calls(row, index):
        # A method of another object only shares the name.
        return value(row, index + 1) in ("(", "{") and value(row, index - 1) not in (".", "?.")

    def screen(self, name, path):
        """(texts in their order, parts) of a screen: its function, or the first composable of its file."""
        seen, order = {}, {}
        own = [function for function, parts in self.parts.items() if any(part[0] == path for part in parts)]
        entry = next((name + end for end in ENTRIES if name + end in own), None) or next((one for one in own if one[:1].isupper()), None)
        if entry:
            self.read(self.find(entry, path), seen, order)
        return list(order), list(seen.values())


class Swift(Reader):
    """Places are view names: a member belongs to its view, a view to no place."""

    def __init__(self, files):
        super().__init__()
        self.views = {}
        for path, text in files.items():
            row = source.readable(text)
            for index, (kind, word, _) in enumerate(row):
                if kind != "name" or word not in ("struct", "extension", "enum") or index + 1 == len(row):
                    continue
                name, start = value(row, index + 1), index
                while start < len(row) and value(row, start) not in ("{", "}"):
                    start += 1
                if value(row, start) == "{":
                    self.members(name, path, row, start + 1, source.closing(row, start))

    def members(self, name, path, row, index, end):
        while index < end:
            word = value(row, index)
            if word in ("struct", "enum", "class") or word in ("var", "func", "let"):
                start = index
                while start < end and value(row, start) not in ("{", "}", "=") and not (start > index and value(row, start) in ("var", "func", "let")):
                    start = source.closing(row, start) + 1 if value(row, start) in ("(", "[") else start + 1
                if value(row, start) != "{":
                    index = max(start, index + 1)
                    continue
                stop = source.closing(row, start)
                if word in ("var", "func"):
                    member = value(row, index + 1)
                    if member == "body":
                        self.views[name] = path
                        self.add(name, name, row[start:stop])
                    else:
                        self.add(member, name, row[start:stop])
                index = stop
            index += 1

    @staticmethod
    def nearness(owner, place):
        return owner == place

    def find(self, name, place):
        found = super().find(name, place)
        # A member counts only inside its own view; a view or a shared helper counts everywhere.
        return found if found and (found[0] in (name, place) or name[:1].isupper()) else None

    @staticmethod
    def calls(row, index):
        return value(row, index - 1) != "." and value(row, index + 1) != ":"

    def screen(self, view):
        seen, order = {}, {}
        if view in self.views:
            self.read(self.find(view, view), seen, order)
        return [key.removeprefix(KEY) for key in order if key.startswith(KEY)], list(seen.values())


def common(one, other):
    """The longest run of texts that both screens show in the same order."""
    length = [[0] * (len(other) + 1) for _ in range(len(one) + 1)]
    for i in reversed(range(len(one))):
        for j in reversed(range(len(other))):
            length[i][j] = length[i + 1][j + 1] + 1 if one[i] == other[j] else max(length[i + 1][j], length[i][j + 1])
    found, i, j = [], 0, 0
    while i < len(one) and j < len(other):
        if one[i] == other[j]:
            found.append(one[i])
            i, j = i + 1, j + 1
        elif length[i + 1][j] >= length[i][j + 1]:
            i += 1
        else:
            j += 1
    return found


def pair(android, swift, files):
    """The view of `files` that shows most of the Android texts in the same order, with these texts."""
    best = {"view": "", "texts": []}
    for view, path in swift.views.items():
        if path in files and len(texts := common(android, swift.screen(view)[0])) > len(best["texts"]):
            best = {"view": view, "texts": texts}
    return best


def moved(agreed, android, ios):
    """Two texts that Android shows in the order (first, second) and iOS the other way round, or None."""
    shown = [text for text in android if text in set(agreed) & set(ios)]
    place = {text: index for index, text in enumerate(ios)}
    return next(((one, other) for one, other in zip(shown, shown[1:]) if place[one] > place[other]), None)


def words(parts):
    return {word for _, row in parts for kind, word, _ in row if kind == "name"}
