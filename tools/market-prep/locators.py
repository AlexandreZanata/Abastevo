"""Generate shared locator layers from the vetted IBGE mesh with Shapely 2."""

import json
import math
import re
from pathlib import Path

from shapely import Polygon, union_all, make_valid
from shapely.ops import polylabel
from shapely.affinity import affine_transform

landing = Path(__file__).resolve().parents[2] / "landing"
base = landing / "content/market-locators"
original = landing / "content/market-geometry"
prototype = (landing / "static/assets/market-country.svg").read_text()
resources = prototype[prototype.index("<linearGradient") : prototype.index("</defs>")]
marker = prototype[prototype.index("<ellipse rx=") : prototype.rindex("</g>")]


def path(geom):
    coords = list(geom.exterior.coords)[:-1]
    return "M" + " ".join(str(round(x)) + "," + str(round(y)) for x, y in coords) + "Z"


def polygons(g):
    if g.geom_type == "Polygon":
        if not g.is_empty:
            yield g
    elif hasattr(g, "geoms"):
        for v in g.geoms:
            yield from polygons(v)


def dump(obj):
    return json.dumps(obj, ensure_ascii=False, separators=(",", ":"))


def build(uf):
    source = json.loads((original / (uf + ".json")).read_bytes())
    mesh = source["paths"]
    rows = [{"code": code} for code in sorted(mesh)]
    polys = []
    w, h = source["box"][2:]
    k = min(1740 / w, 1240 / (h * 0.866))
    a, b, c, d = k, k * 0.05, -0.065 * k, 0.866 * k
    tx, ty = 960 - (a * w + b * h) / 2, 822 - (c * w + d * h) / 2

    def xy(p):
        return round(a * p.x + b * p.y + tx), round(c * p.x + d * p.y + ty)

    lines = []
    for row in rows:
        shapes = []
        for ring in re.findall("M([^Z]+)Z", mesh[row["code"]]):
            coords = [tuple(map(int, pt.split(","))) for pt in ring.split()]
            if len(coords) < 3:
                continue
            poly = Polygon(coords)
            shapes.extend(polygons(poly if poly.is_valid else make_valid(poly)))
        assert shapes, row
        major = max(shapes, key=lambda g: g.area)
        row["pin"] = xy(polylabel(major, tolerance=0.75))
        polys.extend(shapes)
        lines.append(path(affine_transform(major.simplify(4), [a, b, c, d, tx, ty])))
    border = list(polygons(union_all(polys)))
    outer = "".join(
        path(affine_transform(poly.simplify(4), [a, b, c, d, tx, ty]))
        for poly in border
        if poly.area > 26
    )
    assert outer
    strength = max(0.095, min(0.55, 4.7 / math.sqrt(len(rows))))
    relief = f'''<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 1920 1660">
 <defs><path id="b" d="{outer}"/>{resources}</defs>
 <g stroke-linejoin="round">
 <use xlink:href="#b" y="157" x="4" filter="url(#shadow)" fill="#0e5639" opacity=".36"/>
 <g fill="url(#coast)" stroke="url(#coast)" stroke-width="13">{"".join(f'<use xlink:href="#b" y="{h}"/>' for h in range(89, 0, -11))}</g>
 <use xlink:href="#b" fill="url(#surface)" stroke="#0e995a" stroke-width="12"/>
 <path d="{"".join(lines)}" fill="none" stroke="#e5fff2" stroke-width="9" opacity="{strength:.3f}"/>
 <use xlink:href="#b" fill="none" stroke="#c1f7da" stroke-width="9"/>
 </g>@PIN@</svg>'''
    (base / (uf + ".svg")).write_text(relief.replace("@PIN@", ""))
    return {r["code"]: r["pin"] for r in rows}


if __name__ == "__main__":
    base.mkdir(exist_ok=True)
    locations = {
        p.stem: build(p.stem)
        for p in sorted(original.glob("??.json"))
        if p.stem != "BR"
    }
    (base / "centres.json").write_text(dump(locations) + "\n")
    (base / "pin.svg").write_text(
        '<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="-260 -632 520 772"><defs>'
        + resources
        + "</defs>"
        + marker
        + "</svg>"
    )
