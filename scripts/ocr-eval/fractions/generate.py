#!/usr/bin/env python3
"""Generate 24 deterministic synthetic price boards for the blind third-digit set."""
from __future__ import annotations

import argparse
import hashlib
import json
import random
import subprocess
from pathlib import Path

from PIL import Image, ImageDraw, ImageEnhance, ImageFilter, ImageFont

SCRIPT_DIR = Path(__file__).resolve().parent
ROOT = SCRIPT_DIR.parent / "corpus" / "fractions"
IMAGES = ROOT / "images"
W, H = 1280, 960
FONTS = [
    "DejaVu Sans:style=Bold",
    "DejaVu Sans Condensed:style=Bold",
    "Liberation Sans:style=Bold",
    "Lato:style=Bold",
]
PALETTES = [
    ((24, 34, 39), (247, 192, 92), (249, 247, 238)),
    ((237, 233, 216), (34, 91, 88), (22, 37, 39)),
    ((31, 39, 48), (100, 192, 183), (245, 246, 237)),
    ((244, 233, 212), (157, 58, 42), (37, 33, 29)),
    ((29, 42, 31), (184, 211, 116), (247, 247, 231)),
    ((229, 235, 240), (42, 79, 120), (22, 34, 44)),
]
PRICE_RANGES = {
    "GASOLINE_REGULAR": (5350, 6290),
    "ETHANOL": (3290, 4890),
    "DIESEL_S10": (5590, 6990),
    "GASOLINE_PREMIUM": (5650, 6790),
    "DIESEL_S500": (5390, 6790),
    "CNG": (3890, 5290),
    "GASOLINE_PREMIUM_GRADE": (6880, 8190),
}
PRODUCTS = [
    ("GASOLINE_REGULAR", "GASOLINA COMUM"),
    ("ETHANOL", "ETANOL"),
    ("DIESEL_S10", "DIESEL S10"),
    ("GASOLINE_PREMIUM", "GASOLINA ADITIVADA"),
    ("DIESEL_S500", "DIESEL S500"),
    ("CNG", "GNV"),
    ("GASOLINE_PREMIUM_GRADE", "GASOLINA PODIUM"),
]
FONT_PATHS = [subprocess.run(["fc-match", "--format=%{file}", name], check=True,
                             text=True, capture_output=True).stdout for name in FONTS]


def seed_for(index: int) -> str:
    return hashlib.sha256(f"jan3-blind-third-digit-v1/{index:03d}".encode()).hexdigest()


def ft(size: int, font_index: int) -> ImageFont.FreeTypeFont:
    return ImageFont.truetype(FONT_PATHS[font_index], size)


def fit(draw: ImageDraw.ImageDraw, text: str, size: int, max_width: int,
        font_index: int) -> ImageFont.FreeTypeFont:
    for candidate in range(size, 19, -1):
        current = ft(candidate, font_index)
        if draw.textbbox((0, 0), text, font=current)[2] <= max_width:
            return current
    return ft(20, font_index)


def text(draw: ImageDraw.ImageDraw, center: tuple[int, int], content: str,
         font: ImageFont.FreeTypeFont, fill: tuple[int, int, int]) -> None:
    box = draw.textbbox((0, 0), content, font=font)
    draw.text((center[0] - (box[2] - box[0]) / 2, center[1] - (box[3] - box[1]) / 2),
              content, font=font, fill=fill)


def luminance(rgb: tuple[int, int, int]) -> float:
    channels = [channel / 255.0 for channel in rgb]
    return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]


def contrast_ratio(first: tuple[int, int, int], second: tuple[int, int, int]) -> float:
    high, low = sorted((luminance(first), luminance(second)), reverse=True)
    return (high + 0.05) / (low + 0.05)


def amount_string(milli: int, currency: bool, elevated: bool, two_decimal: bool = False) -> str:
    whole, decimals = divmod(milli, 1000)
    if elevated:
        value = f"{whole},{decimals // 10:02d}"
        return f"R$ {value}⁽{decimals % 10}⁾" if currency else f"{value}⁽{decimals % 10}⁾"
    value = f"{whole},{decimals // 10:02d}" if two_decimal else f"{whole},{decimals:03d}"
    return f"R$ {value}" if currency else value


def scene(index: int) -> dict:
    rng = random.Random(int(seed_for(index)[:16], 16))
    if index < 12:
        group, count = "raised-final-digit", 3 + index % 2
    elif index < 18:
        group, count = "two-decimal-control", 3
    elif index < 22:
        group, count = "normal-three-decimals", 3
    else:
        group, count = "no-price", 3
    chosen = (PRODUCTS[:count] if group == "raised-final-digit" else PRODUCTS[:3]
              if group == "two-decimal-control" else rng.sample(PRODUCTS, 3))
    prices = []
    rows = []
    for row, (fuel, label) in enumerate(chosen[:count]):
        if group == "raised-final-digit":
            cents = [583, 387, 627, 618, 806, 543, 694][row % 7]
            last = (index * 3 + row * 4) % 10
            milli = cents * 10 + last
            raised = True
        elif group == "two-decimal-control":
            low, high = PRICE_RANGES[fuel]
            milli = rng.randrange((low + 9) // 10, high // 10 + 1) * 10
            raised = False
        elif group == "normal-three-decimals":
            low, high = PRICE_RANGES[fuel]
            milli = rng.randrange(low, high + 1)
            raised = False
        else:
            milli = None
            raised = False
        prices.append(milli)
        rows.append({"fuel": fuel, "label": label, "milli_brl": milli,
                     "raised_final_digit": raised, "currency": bool(rng.randrange(2))})
    title = {
        "raised-final-digit": "PREÇOS NA BOMBA",
        "two-decimal-control": "TABELA DO DIA",
        "normal-three-decimals": "COMBUSTÍVEIS",
        "no-price": "PREÇOS EM ATUALIZAÇÃO" if index == 22 else "BOMBA EM MANUTENÇÃO",
    }[group]
    footer = "MARCA DA REDE • ATENDIMENTO LOCAL" if group == "two-decimal-control" else "VALORES EM R$ / LITRO"
    if group == "two-decimal-control":
        footer = ["MARCA BR • PREÇO NA BOMBA", "REDE LOCAL • MARCA DA CASA", "BANDEIRA • ATENDIMENTO", "POSTO DA REDE • PREÇO VIGENTE", "MARCA DA REDE • CONSULTA LOCAL", "ATENDIMENTO • MARCA DA CASA"][index - 12]
    if group == "no-price":
        footer = "CONSULTE O ATENDENTE • SEM OFERTA DISPONÍVEL"
        rows = [{"fuel": None, "label": label, "milli_brl": None,
                 "raised_final_digit": False, "currency": False}
                for label in ("GASOLINA COMUM", "ETANOL", "DIESEL S10")]
    return {
        "id": f"jan3-blind-{index + 1:03d}",
        "seed": seed_for(index),
        "group": group,
        "rows": rows,
        "title": title,
        "footer": footer,
        "font_index": rng.randrange(len(FONT_PATHS)),
        "label_size": rng.choice([32, 35, 38, 41]),
        "price_size": rng.choice([56, 61, 66, 71]),
        "label_shift": rng.choice([-24, -12, 0, 12, 24]),
        "price_shift": rng.choice([-34, -18, 0, 18, 34]),
        "palette_index": rng.randrange(len(PALETTES)),
        "angle": rng.choice([-3.2, -2.1, -1.0, 0.0, 1.4, 2.5, 3.1]),
        "blur": rng.choice([0.0, 0.18, 0.28, 0.4, 0.55]),
        "contrast": rng.choice([0.90, 0.96, 1.0, 1.05, 1.10]),
        "lighting": rng.choice(["even", "warm-corner", "cool-edge", "soft-glow"]),
        "prices": prices,
    }


def render(case: dict) -> Image.Image:
    background, accent, ink = PALETTES[case["palette_index"]]
    image = Image.new("RGB", (W, H), background)
    if case["lighting"] == "warm-corner":
        glow = Image.new("RGBA", (W, H), (0, 0, 0, 0))
        glow_draw = ImageDraw.Draw(glow)
        glow_draw.ellipse((W - 215, 8, W - 18, 205), fill=(*accent, 30))
        glow = glow.filter(ImageFilter.GaussianBlur(36))
        image = Image.alpha_composite(image.convert("RGBA"), glow).convert("RGB")
    draw = ImageDraw.Draw(image)
    pad = 104
    x0, y0, x1, y1 = pad, pad, W - pad, H - pad
    panel = tuple(min(255, channel + 22) for channel in background)
    draw.rounded_rectangle((x0, y0, x1, y1), radius=36, fill=panel, outline=accent, width=5)
    if case["lighting"] == "cool-edge":
        draw.rectangle((x0 + 4, y0 + 4, x0 + 18, y1 - 4), fill=accent)
    elif case["lighting"] == "soft-glow":
        draw.ellipse((x0 + 250, y0 + 110, x1 - 200, y0 + 410), fill=tuple(min(255, c + 10) for c in panel))
    draw.rounded_rectangle((x0 + 22, y0 + 20, x1 - 22, y0 + 110), radius=18, fill=accent)
    title_font = fit(draw, case["title"], 38, x1 - x0 - 80, case["font_index"])
    title_ink = background if contrast_ratio(accent, background) >= contrast_ratio(accent, ink) else ink
    text(draw, (W // 2, y0 + 65), case["title"], title_font, title_ink)

    row_top, row_bottom = y0 + 135, y1 - 78
    count = len(case["rows"])
    row_height = (row_bottom - row_top) / count
    for index, row in enumerate(case["rows"]):
        top = round(row_top + index * row_height)
        bottom = round(row_top + (index + 1) * row_height)
        center = (top + bottom) // 2
        if index:
            draw.line((x0 + 35, top, x1 - 35, top), fill=accent, width=3)
        left_box = (x0 + 62, top + 16, x0 + 500, bottom - 16)
        right_box = (x0 + 550, top + 12, x1 - 54, bottom - 12)
        label_font = fit(draw, row["label"], case["label_size"], left_box[2] - left_box[0], case["font_index"])
        text(draw, ((left_box[0] + left_box[2]) // 2 + case["label_shift"], center), row["label"], label_font, ink)
        if row["milli_brl"] is None:
            unavailable = "—"
            text(draw, ((right_box[0] + right_box[2]) // 2, center), unavailable, ft(64, case["font_index"]), ink)
            continue
        amount = row["milli_brl"]
        whole, decimals = divmod(amount, 1000)
        prefix = "R$ " if row["currency"] else ""
        base = f"{prefix}{whole},{decimals // 10:02d}"
        final_digit = str(decimals % 10)
        if row["raised_final_digit"]:
            base_font = fit(draw, base, case["price_size"], 330, case["font_index"])
            digit_font = ft(max(34, int(base_font.size * 0.68)), case["font_index"])
            base_box = draw.textbbox((0, 0), base, font=base_font)
            final_box = draw.textbbox((0, 0), final_digit, font=digit_font)
            base_width = base_box[2] - base_box[0]
            digit_width = final_box[2] - final_box[0]
            total_width = base_width + digit_width + 5
            start_x = (right_box[0] + right_box[2] - total_width) // 2 + case["price_shift"]
            base_y = center - (base_box[3] - base_box[1]) // 2
            draw.text((start_x, base_y), base, font=base_font, fill=ink)
            digit_y = center - int(base_font.size * 0.77)
            draw.text((start_x + base_width + 5, digit_y), final_digit, font=digit_font, fill=ink)
        else:
            display = amount_string(amount, row["currency"], elevated=False,
                                    two_decimal=case["group"] == "two-decimal-control")
            normal_font = fit(draw, display, case["price_size"], right_box[2] - right_box[0], case["font_index"])
            text(draw, ((right_box[0] + right_box[2]) // 2 + case["price_shift"], center), display, normal_font, ink)

    footer_y = y1 - 42
    footer_font = fit(draw, case["footer"], 22, x1 - x0 - 80, case["font_index"])
    text(draw, (W // 2, footer_y), case["footer"], footer_font, ink)
    if case["lighting"] == "warm-corner":
        draw.line((x0 + 300, y0 + 2, x1 - 80, y0 + 2), fill=(255, 239, 187), width=3)
    image = image.rotate(case["angle"], resample=Image.Resampling.BICUBIC, fillcolor=background)
    image = ImageEnhance.Contrast(image).enhance(case["contrast"])
    if case["blur"]:
        image = image.filter(ImageFilter.GaussianBlur(case["blur"]))
    return image


def manifest_sample(case: dict, path: Path) -> dict:
    offers = [row for row in case["rows"] if row["fuel"] is not None]
    expected = [{"fuel": row["fuel"], "milli_brl": row["milli_brl"]} for row in offers]
    visual = []
    for row in case["rows"]:
        if row["milli_brl"] is None:
            visible = "—"
        elif row["raised_final_digit"]:
            visible = amount_string(row["milli_brl"], row["currency"], elevated=True)
        else:
            visible = amount_string(row["milli_brl"], row["currency"], elevated=False,
                                     two_decimal=case["group"] == "two-decimal-control")
        visual.append({"label": row["label"], "display": visible,
                       "disposition": "offer" if row["fuel"] else "non-offer",
                       "milli_brl": row["milli_brl"]})
    image_bytes = path.read_bytes()
    return {
        "id": case["id"], "file": path.name,
        "sha256": hashlib.sha256(image_bytes).hexdigest(),
        "seed": case["seed"], "split": "held-out", "family": case["group"],
        "scenario": case["group"], "class": "offers" if expected else "hard-negative",
        "locale": "pt-BR", "tags": ["held-out", case["group"], "angled", case["lighting"],
                                       FONTS[case["font_index"]].split(":", 1)[0].lower().replace(" ", "-"),
                                       "elevated-thousandth" if case["group"] == "raised-final-digit" else "normal-baseline"],
        "expected_rows": expected, "manual_prices": [],
        "conditional_required": False, "payment_hint": None,
        "visible_context": {"title": case["title"], "footer": case["footer"]},
        "visual_rows": visual,
        "image": {"width": W, "height": H, "bytes": len(image_bytes), "angle_degrees": case["angle"],
                  "blur_radius": case["blur"], "contrast_factor": case["contrast"],
                  "font_family": FONTS[case["font_index"]], "label_size": case["label_size"],
                  "price_size": case["price_size"], "label_shift": case["label_shift"],
                  "price_shift": case["price_shift"]},
    }


def main() -> None:
    global ROOT, IMAGES
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT, help="corpus destination")
    args = parser.parse_args()
    ROOT = args.output.resolve()
    IMAGES = ROOT / "images"
    IMAGES.mkdir(parents=True, exist_ok=True)
    cases = [scene(index) for index in range(24)]
    samples = []
    for case in cases:
        path = IMAGES / f"{case['id']}.jpg"
        render(case).save(path, format="JPEG", quality=95, optimize=True, subsampling=0)
        samples.append(manifest_sample(case, path))
    summary = {
        "images": len(samples), "image_bytes": sum(s["image"]["bytes"] for s in samples),
        "raised_final_digit": sum(s["scenario"] == "raised-final-digit" for s in samples),
        "two_decimal_control": sum(s["scenario"] == "two-decimal-control" for s in samples),
        "normal_three_decimals": sum(s["scenario"] == "normal-three-decimals" for s in samples),
        "no_price": sum(s["scenario"] == "no-price" for s in samples),
    }
    manifest = {
        "schema_version": 1,
        "corpus": "jan3-blind-third-digit-v1",
        "purpose": "Blind synthetic OCR evaluation of elevated third price digits",
        "preview": False,
        "provenance": {"method": "Deterministic local Pillow drawing with installed fonts",
                       "training_data": False, "human_or_station_data": False},
        "summary": summary,
        "samples": samples,
    }
    (ROOT / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"Generated {summary['images']} scenes; {summary['raised_final_digit']} elevated, "
          f"{summary['two_decimal_control']} two-decimal controls, "
          f"{summary['normal_three_decimals']} normal three-decimal, {summary['no_price']} without price.")


if __name__ == "__main__":
    main()
