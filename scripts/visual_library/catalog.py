"""Append-only serial register. The current source always supplies the implementation."""
from dataclasses import dataclass

from discover import Key


HEADER = "serial\tevent\tplatform\tkind\tname\tsource\n"


@dataclass(frozen=True)
class Entry:
    serial: str
    event: str
    key: Key


def write(entries):
    lines = [HEADER]
    for entry in entries:
        k = entry.key
        fields = (entry.serial, entry.event, k.platform, k.kind, k.name, k.path)
        if any(not field.strip() or any(c in field for c in "\r\n\t") for field in fields):
            raise ValueError(f"invalid fields for {entry.serial}")
        lines.append("\t".join(fields) + "\n")
    return "".join(lines)


def active(entries):
    """Replaying even hand-edited histories must never recycle an identifier."""
    ids, keys = {}, {}
    next_id = 1
    for row in entries:
        serial, key = row.serial, row.key
        if row.event == "add":
            if serial != f"AV-{next_id:06d}":
                raise ValueError(f"out-of-order or recycled serial {serial}")
            next_id += 1
        elif row.event in ("move", "retire") and serial in ids:
            old = ids.pop(serial)
            del keys[old]
            if row.event == "retire":
                if old != key:
                    raise ValueError(f"incorrect retirement {serial}")
                continue
            if key == old:
                raise ValueError(f"no change in move {serial}")
        else:
            raise ValueError(f"invalid {row.event} for {serial}")
        if key in keys:
            raise ValueError(f"duplicate identity {key}")
        ids[serial], keys[key] = key, serial
    return ids


def read(text, previous=""):
    if not text.startswith(previous):
        raise ValueError("catalog history was rewritten. Restore the committed register and append events")
    entries = []
    for line in text.splitlines()[1:]:
        serial, event, _, kind, name, source = line.split("\t")
        entries.append(Entry(serial, event, Key(source, kind, name)))
    if write(entries) != text:
        raise ValueError("invalid catalog format or platform")
    active(entries)
    return entries


def reconcile(entries, actual, *, check=False, moves=None, retire=()):
    current = active(entries)
    missing = set(actual) - set(current.values())
    removed = {serial: key for serial, key in current.items() if key not in actual}
    updates = dict(moves or {})
    if (set(updates) & set(retire) or set(updates) | set(retire) != set(removed)
            or len(set(updates.values())) != len(updates) or not set(updates.values()) <= missing
            or check and (missing or removed)):
        errors = [f"removed {serial} {key}" for serial, key in removed.items()]
        errors.extend(f"missing {key}" for key in sorted(missing))
        raise ValueError("\n".join(errors + [
            "Run python3 scripts/visual_library sync with an explicit --move or --retire for each removal."
        ]))
    result = list(entries)
    for serial in removed:
        if serial in updates:
            result.append(Entry(serial, "move", updates[serial]))
            missing.remove(updates[serial])
        else:
            result.append(Entry(serial, "retire", removed[serial]))
    last = sum(entry.event == "add" for entry in entries)
    for key in sorted(missing, key=lambda k: (k.platform, k.kind, k.path, k.name)):
        last += 1
        result.append(Entry(f"AV-{last:06d}", "add", key))
    active(result)
    return result
