#!/usr/bin/env python3
"""Draw the flat icons of the phone apps and write every copy of them.

One 48 x 48 grid, one colour per icon and white details, only paths. Each fuel is
the same pump with one symbol centred on the same point; cooking gas is a cylinder.
The colours keep 3:1 or more on a white and on a dark card, so both themes share one
file. Usage: build-app-icons.py [--check]
"""
import argparse
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[2]
WHITE = "#FFFFFF"
CENTRE = (18.25, 27.6)  # middle of the free area of the pump
COLORS = {
    "fuel_gasoline_regular": "#E8590C",
    "fuel_gasoline_premium": "#B97900",
    "fuel_gasoline_premium_grade": "#CB1D62",
    "fuel_ethanol": "#1B8A3B",
    "fuel_diesel_s10": "#7143EA",
    "fuel_diesel_s500": "#1565D8",
    "fuel_cng": "#00838F",
    "fuel_lpg_p13": "#D92D20",
    "home_savings": "#1B8A3B",
    "home_community": "#1565D8",
    "home_trust": "#E8590C",
    "home_history": "#1B8A3B",
    "home_location": "#1565D8",
    "home_stations": "#1565D8",
}
ON_IPHONE = {name for name in COLORS if name.startswith("fuel_")} | {"home_savings", "home_community", "home_trust"}


def number(value):
    return f"{value:.2f}".rstrip("0").rstrip(".") if "." in f"{value:.2f}" else str(value)


def move(path, scale, dx, dy):
    """Bake a uniform scale and a shift into absolute path data (M L H V C A Z)."""
    out = []
    for letter, body in re.findall(r"([MLHVCAZ])([^MLHVCAZ]*)", path):
        values = [float(item) for item in re.findall(r"-?\d*\.?\d+", body)]
        if letter == "A":
            values = [item for i in range(0, len(values), 7) for item in (
                values[i] * scale, values[i + 1] * scale, *values[i + 2:i + 5], values[i + 5] * scale + dx, values[i + 6] * scale + dy)]
        elif letter == "H":
            values = [item * scale + dx for item in values]
        elif letter == "V":
            values = [item * scale + dy for item in values]
        else:
            values = [item * scale + (dy if i % 2 else dx) for i, item in enumerate(values)]
        out.append(letter + " ".join(map(number, values)))
    return "".join(out)


def fill(color, path):
    return [(path, color, 0)]


def line(color, width, path):
    return [(path, color, width)]


def placed(shapes, scale, dx, dy):
    return [(move(path, scale, dx, dy), color, width * scale) for path, color, width in shapes]


def symbol(shapes, box, width=99, height=99):
    """Scale a drawing to fit and centre its box on the pump."""
    left, top, right, bottom = box
    scale = min(width / (right - left), height / (bottom - top))
    return placed(shapes, scale, CENTRE[0] - (left + right) / 2 * scale, CENTRE[1] - (top + bottom) / 2 * scale)


def box(x, y, w, h, r):
    return (f"M{x + r} {y}H{x + w - r}A{r} {r} 0 0 1 {x + w} {y + r}V{y + h - r}A{r} {r} 0 0 1 {x + w - r} {y + h}"
            f"H{x + r}A{r} {r} 0 0 1 {x} {y + h - r}V{y + r}A{r} {r} 0 0 1 {x + r} {y}Z")


def disc(x, y, r):
    return f"M{x - r} {y}A{r} {r} 0 1 0 {x + r} {y}A{r} {r} 0 1 0 {x - r} {y}Z"


def wheel(color, x, y, r):
    return fill(color, disc(x, y, r + 1.5)) + fill(WHITE, disc(x, y, r)) + fill(color, disc(x, y, r * .38))


DROP = "M12 2.2C12 2.2 4.9 9.9 4.9 14.9A7.1 7.1 0 0 0 19.1 14.9C19.1 9.9 12 2.2 12 2.2Z"
DROP_BOX = (4.9, 2.2, 19.1, 22)
FLAME = "M12.7 2.2C13 6.2 18.6 8.5 18.6 14.6A6.6 6.9 0 0 1 5.4 14.6C5.4 11.6 6.9 9.7 8.3 8.2C8.7 9.9 9.5 10.9 10.6 11.2C10.1 7.8 10.8 4.5 12.7 2.2Z"


def drop(_):
    return symbol(fill(WHITE, DROP), DROP_BOX, height=15)


def drop_with_spark(color):
    spark = "M12 3C12.9 8.8 15.2 11.1 21 12C15.2 12.9 12.9 15.2 12 21C11.1 15.2 8.8 12.9 3 12C8.8 11.1 11.1 8.8 12 3Z"
    return symbol(fill(WHITE, DROP) + placed(fill(color, spark), .408, 7.1, 9.7), DROP_BOX, height=15)


def crown(_):
    top = ("M4.4 17.2L2.9 8.3C2.8 7.5 3.6 7 4.2 7.5L7.7 10.2L11.2 4.9C11.6 4.3 12.4 4.3 12.8 4.9L16.3 10.2L19.8 7.5"
           "C20.4 7 21.2 7.5 21.1 8.3L19.6 17.2Z")
    return symbol(fill(WHITE, top) + fill(WHITE, box(4.4, 18.7, 15.2, 2.3, 1.1)), (2.9, 4.4, 21.1, 21), width=15)


def leaf(color):
    blade = "M20.9 3.1C10.6 3 4.2 7.2 4.2 13.8C4.2 17.6 6.9 20.1 10.4 20.1C17.4 20.1 21 13.4 20.9 3.1Z"
    return symbol(fill(WHITE, blade) + line(WHITE, 1.9, "M3.4 21.6C6 16.6 9.6 13 14.6 10.2")
                  + line(color, 1.7, "M7.2 16.4C9.2 13.9 11.6 11.9 14.6 10.2"), (2.4, 3, 20.9, 22.6), height=15.4)


def flame(color):
    heart = "M12.1 12.6C12.4 14.4 15 15.2 15 17.7A3 3 0 0 1 9 17.7C9 15.6 11.1 14.7 12.1 12.6Z"
    return symbol(fill(WHITE, FLAME) + fill(color, heart), (5.4, 2.2, 18.6, 21.5), height=15.6)


def truck(color):
    """Lorry seen from the front, with its mirrors."""
    cab = ("M8 5.4H28C30 5.4 31.6 7 31.6 9V25.4C31.6 26.8 30.4 28 29 28H7C5.6 28 4.4 26.8 4.4 25.4V9C4.4 7 6 5.4 8 5.4Z")
    white = [box(3.4, 0, 29.2, 7, 3), cab, box(5.6, 27, 6.2, 5, 1.6), box(24.2, 27, 6.2, 5, 1.6),
             box(0, 9, 2.8, 7.6, 1.4), box(33.2, 9, 2.8, 7.6, 1.4)]
    cut = [box(7.6, 8, 20.8, 8.2, 1.8), disc(9.8, 21.4, 1.8), disc(26.2, 21.4, 1.8)]
    return symbol(sum((fill(WHITE, path) for path in white), []) + sum((fill(color, path) for path in cut), [])
                  + line(color, 1.7, "M14.8 20H21.2M14.8 23.2H21.2"), (0, 0, 36, 32), width=18.8, height=14.6)


def tractor(color):
    """Tractor seen from the side."""
    body = "M8.8 4H20.6L23.6 13.6H32.6C35 13.6 36.6 15.3 36.6 17.6V24H8.8Z"
    window = "M12.2 6.6C12.2 6 12.6 5.6 13.2 5.6H17.4C17.9 5.6 18.3 5.9 18.4 6.4L20.3 13.6H12.2Z"
    pipe = "M28 14V7.9C28 6.9 28.8 6.1 29.8 6.1C30.8 6.1 31.6 6.9 31.6 7.9V14Z"
    return symbol(fill(WHITE, box(6.4, 1.6, 17, 3.6, 1.8)) + fill(WHITE, body) + fill(color, window) + fill(WHITE, pipe)
                  + wheel(color, 10, 22.2, 9.6) + wheel(color, 31.6, 26, 5.8), (.4, 1.6, 37.4, 31.8), width=18.8, height=15)


def pump(name, inside):
    color = COLORS[name]
    hose = "M30 24.5H31.75A2.9 2.9 0 0 1 34.65 27.4V34.4A3.6 3.6 0 0 0 41.85 34.4V17.8"
    nozzle = ("M34.3 7.6C33.6 7 33.5 5.9 34.1 5.2C34.7 4.5 35.8 4.4 36.5 5L41.6 9.5C42.6 10.4 43.2 11.6 43.2 13V19.4"
              "C43.2 20.4 42.4 21.2 41.4 21.2H39.6C37.2 21.2 35.3 19.3 35.3 16.9V13.2C35.3 12.3 35.8 11.5 36.6 11.1L37.3 10.7Z")
    return (fill(color, "M6.5 41V8.1A4.6 4.6 0 0 1 11.1 3.5H25.4A4.6 4.6 0 0 1 30 8.1V41Z") + fill(color, box(3.5, 39.6, 29.5, 4.9, 2.45))
            + fill(WHITE, box(10.75, 7.5, 15, 8.2, 2.2)) + line(color, 2.7, hose) + fill(color, nozzle) + inside(color))


def cylinder(color):
    handle = ("M12.6 5.3C12.6 4.3 13.4 3.5 14.4 3.5H33.6C34.6 3.5 35.4 4.3 35.4 5.3C35.4 6.3 34.6 7.1 33.6 7.1H33.3V14H29.7V7.1H26.1V8.7"
              "H27.4A1.3 1.3 0 0 1 27.4 11.3H26.1V14H21.9V11.3H20.6A1.3 1.3 0 0 1 20.6 8.7H21.9V7.1H18.3V14H14.7V7.1H14.4C13.4 7.1 12.6 6.3 12.6 5.3Z")
    parts = [handle, "M16.5 13H31.5C38.4 13 42.5 17.2 42.5 23.6V31.2H5.5V23.6C5.5 17.2 9.6 13 16.5 13Z",
             "M5.5 33.6H42.5C42.2 38.4 38.4 41.4 32.8 41.4H15.2C9.6 41.4 5.8 38.4 5.5 33.6Z",
             "M13.5 40H34.5V42.6C34.5 43.7 33.6 44.6 32.5 44.6H15.5C14.4 44.6 13.5 43.7 13.5 42.6Z"]
    return sum((fill(color, part) for part in parts), []) + placed(fill(WHITE, FLAME), .608, 16.7, 15.1)


def savings(color):
    pig = ("M37.2 14.2L38.2 9.6C38.4 8.6 37.3 7.9 36.5 8.5L31.9 12C30 11.4 27.8 11 25.4 11H21.6C13.2 11 6.8 16.6 6.8 24.2C6.8 28.8 9 32.6 12.6 35.1"
           "V39.4C12.6 40.8 13.7 41.9 15.1 41.9H17.7C19.1 41.9 20.2 40.8 20.2 39.4V37.8H27.8V39.4C27.8 40.8 28.9 41.9 30.3 41.9H32.9"
           "C34.3 41.9 35.4 40.8 35.4 39.4V35.3C37.5 33.8 39 31.9 39.9 29.8H42C43.4 29.8 44.5 28.7 44.5 27.3V22.9C44.5 21.5 43.4 20.4 42 20.4"
           "H40.6C39.9 18 38.8 15.9 37.2 14.2Z")
    return (fill(color, pig) + line(color, 2.6, "M7 25.5C4.6 25.4 3.3 23.9 3.5 21.8") + fill(WHITE, disc(34.2, 21.6, 1.8))
            + line(WHITE, 2.3, "M18.2 16.8C20.6 16 23.6 15.9 26.2 16.3") + fill(color, disc(22.6, 5.2, 3.7)))


def community(color):
    left = ("M10.4 25.2C5.6 25.2 2.6 28.7 2.6 33.8V34.6C2.6 36 3.7 37.1 5.1 37.1H10.6V35.6C10.6 31.6 12.7 28.2 16.2 26.3"
            "C15 25.5 13.4 25.2 12 25.2Z")
    right = ("M37.6 25.2C42.4 25.2 45.4 28.7 45.4 33.8V34.6C45.4 36 44.3 37.1 42.9 37.1H37.4V35.6C37.4 31.6 35.3 28.2 31.8 26.3"
             "C33 25.5 34.6 25.2 36 25.2Z")
    middle = "M24 24.4C17.4 24.4 13 28.9 13 35.6V37.9C13 39.6 14.3 40.9 16 40.9H32C33.7 40.9 35 39.6 35 37.9V35.6C35 28.9 30.6 24.4 24 24.4Z"
    parts = [disc(10.4, 17.6, 4.9), disc(37.6, 17.6, 4.9), left, right, disc(24, 13.8, 6.9), middle]
    return sum((fill(color, part) for part in parts), [])


def trust(color):
    shield = ("M24 3.8C24.5 3.8 24.9 3.9 25.3 4.1L38.4 9C39.9 9.6 40.8 11 40.8 12.6V22.5C40.8 32.4 34.6 39.6 25.5 43.8C24.5 44.3 23.5 44.3 22.5 43.8"
              "C13.4 39.6 7.2 32.4 7.2 22.5V12.6C7.2 11 8.1 9.6 9.6 9L22.7 4.1C23.1 3.9 23.5 3.8 24 3.8Z")
    return fill(color, shield) + line(WHITE, 4, "M16.4 24.4L21.9 29.8L32 18.8")


def history(color):
    return fill(color, box(6, 27, 9.6, 14, 2.6)) + fill(color, box(19.2, 18.5, 9.6, 22.5, 2.6)) + fill(color, box(32.4, 7, 9.6, 34, 2.6))


def location(color):
    pin = ("M24 3.5C15.2 3.5 8.2 10.5 8.2 19.2C8.2 28.6 16.8 37.2 22.1 43.4C23.1 44.6 24.9 44.6 25.9 43.4C31.2 37.2 39.8 28.6 39.8 19.2"
           "C39.8 10.5 32.8 3.5 24 3.5Z")
    return fill(color, pin) + fill(WHITE, disc(24, 19.2, 6.3))


def stations(color):
    folds = ["M4.5 14.2C4.5 13 5.2 11.9 6.3 11.4L14.6 7.6C15.3 7.3 16 7.8 16 8.5V35.2C16 35.9 15.6 36.5 15 36.8L6.6 40.6C5.6 41.1 4.5 40.3 4.5 39.2Z",
             "M19 8.3C19 7.6 19.7 7.1 20.4 7.4L28.1 10.9C28.7 11.2 29 11.7 29 12.3V39.7C29 40.4 28.3 40.9 27.6 40.6L19.9 37.1C19.3 36.8 19 36.3 19 35.7Z",
             "M43.5 33.8C43.5 35 42.8 36.1 41.7 36.6L33.4 40.4C32.7 40.7 32 40.2 32 39.5V12.8C32 12.1 32.4 11.5 33 11.2L41.4 7.4C42.4 6.9 43.5 7.7 43.5 8.8Z"]
    return sum((fill(color, fold) for fold in folds), [])


SYMBOLS = {
    "fuel_gasoline_regular": drop,
    "fuel_gasoline_premium": drop_with_spark,
    "fuel_gasoline_premium_grade": crown,
    "fuel_ethanol": leaf,
    "fuel_diesel_s10": truck,
    "fuel_diesel_s500": tractor,
    "fuel_cng": flame,
}
ALONE = {
    "fuel_lpg_p13": cylinder,
    "home_savings": savings,
    "home_community": community,
    "home_trust": trust,
    "home_history": history,
    "home_location": location,
    "home_stations": stations,
}


def shapes(name):
    drawn = pump(name, SYMBOLS[name]) if name in SYMBOLS else ALONE[name](COLORS[name])
    return placed(drawn, 1, 0, 0)


def svg(drawn):
    paths = "".join(
        f'  <path d="{path}" fill="none" stroke="{color}" stroke-width="{number(width)}" stroke-linecap="round" stroke-linejoin="round"/>\n'
        if width else f'  <path d="{path}" fill="{color}"/>\n' for path, color, width in drawn)
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0 0 48 48">\n{paths}</svg>\n'


def vector(drawn):
    paths = "".join(
        f'    <path\n        android:pathData="{path}"\n        android:strokeColor="{color}"\n        android:strokeWidth="{number(width)}"\n'
        '        android:strokeLineCap="round"\n        android:strokeLineJoin="round" />\n'
        if width else f'    <path\n        android:fillColor="{color}"\n        android:pathData="{path}" />\n' for path, color, width in drawn)
    return ('<?xml version="1.0" encoding="utf-8"?>\n<!-- Generated by scripts/assets/build-app-icons.py. -->\n'
            '<vector xmlns:android="http://schemas.android.com/apk/res/android"\n    android:width="48dp"\n    android:height="48dp"\n'
            f'    android:viewportWidth="48"\n    android:viewportHeight="48">\n{paths}</vector>\n')


def files():
    for name in COLORS:
        drawn = shapes(name)
        yield f"docs/assets/{name.split('_')[0]}-icons/ic_{name}.svg", svg(drawn)
        yield f"app/src/main/res/drawable/ic_{name}.xml", vector(drawn)
        if name in ON_IPHONE:
            folder = f"iosApp/Assets.xcassets/Artwork/ic_{name}.imageset"
            yield f"{folder}/ic_{name}.svg", svg(drawn)
            yield f"{folder}/Contents.json", json.dumps({
                "images": [{"filename": f"ic_{name}.svg", "idiom": "universal"}],
                "info": {"author": "xcode", "version": 1},
                "properties": {"preserves-vector-representation": True, "template-rendering-intent": "original"},
            }, indent=2) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail when a copy differs from the drawing")
    check = parser.parse_args().check
    stale = []
    for path, text in files():
        target = ROOT / path
        if check:
            if not target.exists() or target.read_text(encoding="utf-8") != text:
                stale.append(path)
        else:
            target.write_text(text, encoding="utf-8")
    if stale:
        raise SystemExit("run scripts/assets/build-app-icons.py; these files differ:\n" + "\n".join(stale))
    print(f"app icons ok: {len(COLORS)} drawings")


if __name__ == "__main__":
    main()
