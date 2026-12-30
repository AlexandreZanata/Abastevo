"""What a person can notice in a Kotlin or Swift source (B-BR-PARITY-05).

`difference` compares two versions of some files by their content: texts, values, branches, calls, enum entries, requests
and the order of the blocks. Comments, layout of the code, own names and the place of a function do not count.
"""
import functools
import re
from collections import Counter

TOKEN = re.compile(r'''
    (?P<comment>//[^\n]*|/\*(?:[^*]|\*(?!/))*\*/)|(?P<raw>"""(?:.|\n)*?"""+)
  | (?P<string>"(?:\\\((?:[^()"]|"(?:\\.|[^"\\])*"|\([^()]*\))*\)|\\.|\$\{(?:[^{}"]|"(?:\\.|[^"\\])*")*\}|[^"\\\n])*")
  | (?P<char>'(?:\\.[^']*|[^'\\])')
  | (?P<number>0[xX][0-9A-Fa-f_]+[uUL]*|\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][-+]?\d+)?[fFLuU]*)
  | (?P<name>[A-Za-z_]\w*)
  | (?P<sign><=|>=|===?|!==?|&&|\|\||\?:|\?\.|!!|->|\+=|-=|::|[^\s\w])''', re.X)
UNITS = {"dp", "sp", "em", "seconds", "minutes", "hours", "days", "milliseconds"}
WORDS = {"if", "when", "else", "catch", "while", "for", "switch", "guard"}
SPACED = {"<", ">", "<=", ">=", "+", "-", "*", "/", "%"}
SIGNS = {"==", "!=", "&&", "||", "?:", "!"}
OPEN, CLOSE = set("([{"), set(")]}")
# Code that a person never sees: state holders, coroutines, collections, marks for tests.
PLUMBING = set("""
    let run apply also with takeIf takeUnless use to of lazy remember rememberSaveable rememberCoroutineScope rememberUpdatedState
    mutableStateOf mutableIntStateOf mutableLongStateOf mutableFloatStateOf mutableStateListOf derivedStateOf snapshotFlow produceState
    collectAsState collectAsStateWithLifecycle collect collectLatest emit emitAll flow flowOf flowOn stateIn shareIn asStateFlow
    asSharedFlow update launch async await withContext coroutineScope supervisorScope runBlocking launchIn onEach invoke get set
    LaunchedEffect DisposableEffect SideEffect CompositionLocalProvider onDispose hiltViewModel viewModel testTag semantics key
    listOf listOfNotNull emptyList mutableListOf arrayOf mapOf emptyMap mutableMapOf setOf emptySet mutableSetOf toList toMutableList
    toSet toMap toTypedArray buildList buildMap buildString append add put associateWith associateBy sequenceOf asSequence iterator
    checkNotNull requireNotNull require check error synchronized Triple Pair super this constructor fun arrayListOf hashMapOf
    stringResource pluralStringResource painterResource getString accessibilityIdentifier Task MainActor
""".split())
FRAMEWORK = set("""
    Row Column Box Text Icon Image Spacer Surface Card Button OutlinedButton TextButton IconButton LazyColumn LazyRow FlowRow
    BoxWithConstraints Modifier RoundedCornerShape BorderStroke PaddingValues AlertDialog Dialog Divider HorizontalDivider Switch
    Checkbox RadioButton OutlinedTextField TextField CircularProgressIndicator LinearProgressIndicator VStack HStack ZStack ForEach
    Color Group Section
""".split())


def tokens(text):
    """(kind, value, spaced) of each token; `spaced` is a sign between spaces, as a comparison is and a generic type is not."""
    row = []
    for match in TOKEN.finditer(text):
        kind = match.lastgroup
        if kind == "comment":
            continue
        word, spaced = match.group(), False
        if kind == "sign" and word in SPACED:
            spaced = text[match.start() - 1:match.start()].isspace() and text[match.end():match.end() + 1].isspace()
        row.append((kind, word, spaced))
    return row


def closing(row, start):
    """The index of the sign that closes the one at `start`."""
    depth = 0
    for index in range(start, len(row)):
        if row[index][0] == "sign":
            depth += (row[index][1] in OPEN) - (row[index][1] in CLOSE)
            if not depth:
                return index
    return len(row) - 1


def value(row, index):
    return row[index][1] if 0 <= index < len(row) else ""


def functions(row):
    """(name, first token, body, end) of every function with a body, in Kotlin or Swift, and of every part of a Swift view."""
    for index, (kind, word, _) in enumerate(row):
        if word == "var" and kind == "name" and value(row, index + 3) == "some" and value(row, index + 5) == "{":
            end = closing(row, index + 5)
            yield value(row, index + 1), index, (index + 6, end), end
        if kind != "name" or word not in ("fun", "func"):
            continue
        at, name = index + 1, ""
        while at < len(row) and row[at][1] != "(":
            if row[at][0] == "name":
                name = row[at][1]
            at += 1
        at = closing(row, at) + 1
        while at < len(row) and row[at][1] not in ("{", "=", "}", "fun", "func", "class", "@"):
            at += 1
        if value(row, at) == "{":
            end = closing(row, at)
        elif value(row, at) == "=":
            end = at + 1
            while end < len(row) and row[end][1] not in ("fun", "class", "object", "private", "internal", "override", "@", "}"):
                end = closing(row, end) + 1 if row[end][1] in OPEN else end + 1
        else:
            continue
        yield name, index, (at + 1, end), end


@functools.lru_cache(maxsize=None)
def readable(text):
    """The tokens without imports, annotations, previews and messages that only a developer reads."""
    row = [t for line in re.split(r"(?m)^(?:import|package)\b[^\n]*$", text) for t in tokens(line)]
    drop = set()
    for index, (kind, word, _) in enumerate(row):
        if word == "@" and kind == "sign" and value(row, index + 1) not in ("", " "):
            end = index + 1
            while value(row, end + 1) in (".", ":") and row[end + 2][0] == "name":
                end += 2
            if value(row, end + 1) == "(":
                end = closing(row, end + 1)
            drop.update(range(index, end + 1))
        elif word in ("testTag", "accessibilityIdentifier") and value(row, index + 1) == "(":
            drop.update(range(index - (value(row, index - 1) == "."), closing(row, index + 1) + 1))
        elif word == "Log" and value(row, index + 1) == "." and value(row, index + 3) == "(":
            drop.update(range(index, closing(row, index + 3) + 1))
        elif word in ("require", "check", "requireNotNull", "checkNotNull") and value(row, index + 1) == "(":
            end = closing(row, index + 1)
            if value(row, end + 1) == "{":
                drop.update(range(end + 1, closing(row, end + 1) + 1))
        elif (word == "error" or word.endswith("Exception")) and value(row, index + 1) == "(":
            drop.update(i for i in range(index + 1, closing(row, index + 1)) if row[i][0] in ("string", "raw"))
        elif word in ("label", "contentType", "key") and value(row, index + 1) == "=" and row[index + 2:index + 3] and row[index + 2][0] == "string":
            drop.add(index + 2)
    for name, start, _, end in functions(row):
        before = " ".join(word for _, word, _ in row[max(0, start - 40):start])
        if name.endswith("Preview") and "Preview" in before.replace("Previews", ""):
            drop.update(range(start, end + 1))
    return [t for index, t in enumerate(row) if index not in drop]


def declared(row):
    """Names that a source gives to its own things."""
    names = set()
    for index, (kind, word, _) in enumerate(row):
        if kind != "name":
            continue
        if value(row, index - 1) in ("val", "var", "let", "class", "object", "interface", "struct", "func", "typealias", "case"):
            names.add(word)
        elif value(row, index + 1) == ":" and value(row, index - 1) != "?":
            names.add(word)
        elif value(row, index + 1) == "->" or value(row, index + 1) == "," and value(row, index - 1) in ("{", ","):
            names.add(word)
    return names | {name for name, *_ in functions(row)}


def text_at(row, index):
    """The resource or catalog key that starts at `index`, with the index after it."""
    if row[index][1] == "R" and value(row, index + 1) == "." and value(row, index + 3) == ".":
        kind = value(row, index + 2)
        return ("text " if kind in ("string", "plurals") else f"art {kind}.") + value(row, index + 4), index + 5
    if row[index][1] == "localized" and value(row, index + 1) == ":" and index + 2 < len(row) and row[index + 2][0] == "string":
        return "text " + row[index + 2][1].strip('"'), index + 3
    # GameText.plain("android.games_ok"), the way in which the games of iOS read a text.
    if row[index][0] == "string" and value(row, index - 1) == "(" and value(row, index - 2) in ("plain", "format") and value(row, index - 4) == "GameText":
        return "text " + row[index][1].strip('"'), index + 1
    return None


def facts(row, ignored=frozenset()):
    """How often each thing that matters occurs."""
    found, index = Counter(), 0
    while index < len(row):
        kind, word, spaced = row[index]
        if text := text_at(row, index):
            found[text[0]] += 1
            index = text[1]
            continue
        if kind in ("string", "raw", "char"):
            for key in re.findall(r'localized:\s*"([^"]+)"', word):
                found[f"text {key}"] += 1
            if re.search(r"\w", word):
                found[f"literal {word}"] += 1
        elif kind == "number":
            unit = value(row, index + 2) if value(row, index + 1) == "." and value(row, index + 2) in UNITS else ""
            number = re.sub(r"(?<=\d)_|[LuU]+$|(?<=\d)[fF]$", "", word) if not word.lower().startswith("0x") else word.upper().rstrip("UL")
            if number not in ("0", "1", "0.0", "1.0"):
                found[f"value {number}{'.' + unit if unit else ''}"] += 1
        elif kind == "sign" and (word in SIGNS or word in SPACED and spaced):
            found[f"rule {word}"] += 1
        elif kind == "name" and word in WORDS:
            found[f"rule {word}"] += 1
        elif kind == "name" and word not in ignored and word not in PLUMBING:
            if re.fullmatch(r"[A-Z][A-Z0-9_]{2,}", word):
                found[f"constant {word}"] += 1
            elif value(row, index + 1) in ("(", "{") and value(row, index - 1) not in ("fun", "func", "class", "struct", "object", "enum", "interface", "extension"):
                found[f"call {word}"] += 1
        index += 1
    return found


def blocks(row, ignored):
    """For each function, its texts and composables in the order in which they appear first."""
    result = {}
    for name, _, (start, end), _ in functions(row):
        order, index = {}, start
        while index < end:
            if text := text_at(row, index):
                order.setdefault(text[0])
                index = text[1]
                continue
            kind, word, _ = row[index]
            if kind == "name" and word[:1].isupper() and value(row, index + 1) in ("(", "{") and word not in ignored | FRAMEWORK | PLUMBING:
                order.setdefault(word)
            index += 1
        # Two functions with one name are two overloads: their order cannot be told apart.
        result[name] = None if name in result else list(order)
    return result


def names(files):
    return set().union(*(declared(readable(text)) for text in files.values()))


def changes(before, after, ignored=None):
    """(added facts, removed facts, functions in another order) between two sets of files.

    `ignored` holds the own names that the change brings or takes away: a new name for an old thing is no difference.
    """
    if ignored is None:
        ignored = names(before) ^ names(after)
    counts, orders = [], []
    for files in (before, after):
        count, order = Counter(), {}
        for text in files.values():
            row = readable(text)
            count.update(facts(row, ignored))
            order.update(blocks(row, ignored))
        counts.append(count)
        orders.append(order)
    moved = []
    for name, now in orders[1].items():
        then = orders[0].get(name)
        if now and then:
            both = set(now) & set(then)
            if [x for x in now if x in both] != [x for x in then if x in both]:
                moved.append(name)
    return counts[1] - counts[0], counts[0] - counts[1], sorted(moved)


def lines(added, removed, moved=()):
    """One line per difference."""
    def times(count):
        return f" ×{count}" if count > 1 else ""
    return sorted([f"+ {fact}{times(n)}" for fact, n in added.items()] + [f"- {fact}{times(n)}" for fact, n in removed.items()]) \
        + [f"~ order in {name}" for name in moved]


def difference(before, after):
    return lines(*changes(before, after))


def new_parts(before, after, ignored):
    """The facts of each file and each function that only `after` has, the largest first."""
    old = {name for text in before.values() for name, *_ in functions(readable(text))}
    parts = []
    for path, text in after.items():
        row = readable(text)
        if path not in before:
            parts.append(facts(row, ignored))
        parts += [facts(row[start:end], ignored) for name, _, (start, end), _ in functions(row) if name not in old]
    return sorted((part for part in parts if part), key=lambda part: -part.total())


def reachable_texts(sources):
    """Resource names that running code can show. Previews and composables that nothing calls do not count."""
    parts, calls = [], Counter()
    for text in sources.values():
        row = readable(text)
        spans = [(name, start, end) for name, start, _, end in functions(row) if name[:1].isupper()]
        owner = [None] * len(row)
        for number, (name, start, end) in enumerate(spans):
            for index in range(start, min(end + 1, len(row))):
                owner[index] = number
        own = [(name, Counter(), set()) for name, *_ in spans] + [(None, Counter(), set())]
        for index, (kind, word, _) in enumerate(row):
            _, words, texts = own[len(spans) if owner[index] is None else owner[index]]
            if kind == "name" and word[:1].isupper() and value(row, index - 1) != "fun":
                words[word] += 1
            if word == "R" and value(row, index + 2) in ("string", "plurals"):
                texts.add(value(row, index + 4))
        parts += own
    for _, words, _ in parts:
        calls.update(words)
    alive = True
    while alive:
        alive = False
        for index, (name, words, _) in enumerate(parts):
            if name and calls[name] - words[name] <= 0:
                calls.subtract(words)
                parts[index] = (None, Counter(), set())
                alive = True
    return set().union(*(texts for *_, texts in parts)) if parts else set()
