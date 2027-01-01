#!/usr/bin/env python3
"""Generate a compact independent synthetic holdout for fractional-price OCR."""
from __future__ import annotations

import argparse
import hashlib
import json
import random
import subprocess
from pathlib import Path

from PIL import Image, ImageDraw, ImageEnhance, ImageFilter, ImageFont

SCRIPT_DIR = Path(__file__).resolve().parent
DEFAULT_ROOT = SCRIPT_DIR.parent / "corpus" / "fraction-check"
FONTS = [
    "DejaVu Sans:style=Bold",
    "DejaVu Sans Condensed:style=Bold",
    "Liberation Sans:style=Bold",
    "Lato:style=Bold",
]
FONT_PATHS = [subprocess.run(["fc-match", "--format=%{file}", name], check=True,
                             text=True, capture_output=True).stdout for name in FONTS]
PALETTES = [
    ((31, 40, 46), (239, 174, 71), (250, 246, 235)),
    ((239, 230, 205), (39, 95, 84), (24, 38, 37)),
    ((26, 38, 34), (181, 215, 119), (246, 247, 230)),
    ((232, 237, 242), (46, 76, 115), (20, 31, 44)),
    ((45, 34, 35), (211, 112, 88), (250, 242, 233)),
    ((243, 235, 220), (109, 62, 119), (35, 29, 37)),
]
PRODUCTS = [
    ("GASOLINE_REGULAR", "GASOLINA COMUM", 5340, 6260),
    ("ETHANOL", "ETANOL", 3270, 4870),
    ("DIESEL_S10", "DIESEL S10", 5570, 6970),
    ("GASOLINE_PREMIUM", "GASOLINA ADITIVADA", 5640, 6760),
    ("DIESEL_S500", "DIESEL S500", 5370, 6750),
    ("CNG", "GNV", 3870, 5270),
    ("GASOLINE_PREMIUM_GRADE", "GASOLINA PODIUM", 6870, 8170),
]


def seed_for(index: int) -> str:
    return hashlib.sha256(f"extra-fraction-holdout-2027/{index:03d}".encode()).hexdigest()


def font(size: int, index: int) -> ImageFont.FreeTypeFont:
    return ImageFont.truetype(FONT_PATHS[index], size)


def fit(draw: ImageDraw.ImageDraw, value: str, size: int, width: int,
        font_index: int) -> ImageFont.FreeTypeFont:
    for candidate in range(size, 18, -1):
        selected = font(candidate, font_index)
        if draw.textbbox((0, 0), value, font=selected)[2] <= width:
            return selected
    return font(19, font_index)


def centered(draw: ImageDraw.ImageDraw, x: int, y: int, value: str,
             selected: ImageFont.FreeTypeFont, color: tuple[int, int, int]) -> None:
    box = draw.textbbox((0, 0), value, font=selected)
    draw.text((x - (box[2] - box[0]) / 2, y - (box[3] - box[1]) / 2), value,
              font=selected, fill=color)


def amount_text(milli: int, currency: bool, raised: bool, two_decimal: bool) -> str:
    whole, fraction = divmod(milli, 1000)
    if raised:
        base = f"{whole},{fraction // 10:02d}"
        value = f"{base}⁽{fraction % 10}⁾"
    elif two_decimal:
        value = f"{whole},{fraction // 10:02d}"
    else:
        value = f"{whole},{fraction:03d}"
    return f"R$ {value}" if currency else value


def make_scene(index: int) -> dict:
    rng = random.Random(int(seed_for(index)[:16], 16))
    elevated = index < 6
    two_decimal = 6 <= index < 10
    group = "raised-final-digit" if elevated else "two-decimal-control" if two_decimal else "normal-three-decimals"
    width, height = [(980, 720), (1100, 780), (1180, 820)][index % 3]
    palette_index = (index * 5 + rng.randrange(len(PALETTES))) % len(PALETTES)
    products = rng.sample(PRODUCTS, k=3 + index % 2)
    rows = []
    for row_index, (fuel, label, low, high) in enumerate(products):
        if elevated:
            milli = low + rng.randrange(high - low + 1)
            milli = (milli // 10) * 10 + (index * 7 + row_index * 3) % 10
        elif two_decimal:
            milli = rng.randrange((low + 9) // 10, high // 10 + 1) * 10
        else:
            milli = rng.randrange(low, high + 1)
        rows.append({
            "fuel": fuel,
            "label": label,
            "milli_brl": milli,
            "raised_final_digit": elevated,
            "currency": rng.choice([True, False]),
        })
    return {
        "id": f"extra-holdout-{index + 1:03d}",
        "seed": seed_for(index),
        "scenario": group,
        "width": width,
        "height": height,
        "font_index": rng.randrange(len(FONT_PATHS)),
        "font_size": rng.choice([50, 56, 62, 68]),
        "label_size": rng.choice([29, 33, 37, 41]),
        "label_shift": rng.choice([-22, -10, 10, 22]),
        "price_shift": rng.choice([-28, -12, 12, 28]),
        "angle": rng.choice([-3.0, -1.8, -0.6, 0.7, 1.9, 3.1]),
        "blur": rng.choice([0.0, 0.16, 0.28, 0.42]),
        "contrast": rng.choice([0.91, 0.97, 1.0, 1.06, 1.11]),
        "palette_index": palette_index,
        "lighting": rng.choice(["even", "warm-edge", "cool-edge", "soft-glow"]),
        "currency_pattern": index % 3,
        "rows": rows,
        "title": ["PREÇOS NA BOMBA", "COMBUSTÍVEIS", "VALORES DO DIA", "TABELA DE PREÇOS"][index % 4],
        "footer": ["MARCA DA REDE • PREÇO NA BOMBA", "ATENDIMENTO LOCAL • VALORES EM R$",
                   "REDE DE COMBUSTÍVEIS • PREÇOS DO DIA"][index % 3],
    }


def render(scene: dict) -> Image.Image:
    width, height = scene["width"], scene["height"]
    background, accent, ink = PALETTES[scene["palette_index"]]
    image = Image.new("RGB", (width, height), background)
    if scene["lighting"] == "warm-edge":
        glow = Image.new("RGBA", image.size, (0, 0, 0, 0))
        ImageDraw.Draw(glow).ellipse((width - 170, 8, width - 15, 170), fill=(*accent, 26))
        image = Image.alpha_composite(image.convert("RGBA"), glow.filter(ImageFilter.GaussianBlur(28))).convert("RGB")
    draw = ImageDraw.Draw(image)
    margin = round(min(width, height) * 0.075)
    x0, y0, x1, y1 = margin, margin, width - margin, height - margin
    frame = tuple(min(255, channel + 18) for channel in background)
    shadow = Image.new("RGBA", image.size, (0, 0, 0, 0))
    ImageDraw.Draw(shadow).rounded_rectangle((x0 + 10, y0 + 12, x1 + 10, y1 + 12), radius=28,
                                             fill=(0, 0, 0, 72))
    image = Image.alpha_composite(image.convert("RGBA"), shadow.filter(ImageFilter.GaussianBlur(12))).convert("RGB")
    draw = ImageDraw.Draw(image)
    draw.rounded_rectangle((x0, y0, x1, y1), radius=28, fill=frame, outline=accent, width=5)
    draw.rounded_rectangle((x0 + 20, y0 + 18, x1 - 20, y0 + 92), radius=15, fill=accent)
    title_color = background if abs(sum(accent) - sum(background)) > abs(sum(accent) - sum(ink)) else ink
    centered(draw, width // 2, y0 + 55, scene["title"], fit(draw, scene["title"], 34, x1 - x0 - 70,
                                                               scene["font_index"]), title_color)
    if scene["lighting"] == "cool-edge":
        draw.rectangle((x0 + 5, y0 + 5, x0 + 13, y1 - 5), fill=accent)
    elif scene["lighting"] == "soft-glow":
        draw.ellipse((x0 + 220, y0 + 120, x1 - 190, y0 + 320), fill=tuple(min(255, c + 8) for c in frame))

    top = y0 + 120
    bottom = y1 - 70
    row_height = (bottom - top) / len(scene["rows"])
    for row_index, row in enumerate(scene["rows"]):
        y_top = round(top + row_index * row_height)
        y_bottom = round(top + (row_index + 1) * row_height)
        center_y = (y_top + y_bottom) // 2
        if row_index:
            draw.line((x0 + 28, y_top, x1 - 28, y_top), fill=accent, width=3)
        left = x0 + 42
        label_width = round((x1 - x0) * 0.43)
        price_left = x0 + round((x1 - x0) * 0.52)
        label_font = fit(draw, row["label"], scene["label_size"], label_width, scene["font_index"])
        centered(draw, left + label_width // 2 + scene["label_shift"], center_y, row["label"], label_font, ink)
        amount = row["milli_brl"]
        whole, fraction = divmod(amount, 1000)
        currency_prefix = "R$ " if row["currency"] else ""
        base = f"{currency_prefix}{whole},{fraction // 10:02d}"
        if row["raised_final_digit"]:
            base_font = fit(draw, base, scene["font_size"], 330, scene["font_index"])
            digit = str(fraction % 10)
            digit_font = font(max(31, round(base_font.size * 0.66)), scene["font_index"])
            base_box = draw.textbbox((0, 0), base, font=base_font)
            digit_box = draw.textbbox((0, 0), digit, font=digit_font)
            base_width = base_box[2] - base_box[0]
            digit_width = digit_box[2] - digit_box[0]
            total_width = base_width + digit_width + 4
            x = price_left + (x1 - margin - price_left - total_width) // 2 + scene["price_shift"]
            y = center_y - (base_box[3] - base_box[1]) // 2
            draw.text((x, y), base, font=base_font, fill=ink)
            draw.text((x + base_width + 4, center_y - round(base_font.size * 0.75)), digit,
                      font=digit_font, fill=ink)
        else:
            display = amount_text(amount, row["currency"], raised=False,
                                  two_decimal=scene["scenario"] == "two-decimal-control")
            selected = fit(draw, display, scene["font_size"], x1 - margin - price_left - 20,
                           scene["font_index"])
            centered(draw, (price_left + x1 - margin) // 2 + scene["price_shift"], center_y, display, selected, ink)

    footer_y = y1 - 36
    centered(draw, width // 2, footer_y, scene["footer"], fit(draw, scene["footer"], 19,
                                                               x1 - x0 - 60, scene["font_index"]), ink)
    image = image.rotate(scene["angle"], resample=Image.Resampling.BICUBIC, fillcolor=background)
    image = ImageEnhance.Contrast(image).enhance(scene["contrast"])
    if scene["blur"]:
        image = image.filter(ImageFilter.GaussianBlur(scene["blur"]))
    return image


def display_for(row: dict, scenario: str) -> str:
    return amount_text(row["milli_brl"], row["currency"], row["raised_final_digit"],
                       scenario == "two-decimal-control")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=DEFAULT_ROOT)
    root = parser.parse_args().output.resolve()
    images = root / "images"
    images.mkdir(parents=True, exist_ok=True)
    samples = []
    for index in range(12):
        case = make_scene(index)
        path = images / f"{case['id']}.jpg"
        render(case).save(path, format="JPEG", quality=94, optimize=True, subsampling=0)
        offers = [{"fuel": row["fuel"], "milli_brl": row["milli_brl"]} for row in case["rows"]]
        samples.append({
            "id": case["id"], "file": path.name,
            "sha256": hashlib.sha256(path.read_bytes()).hexdigest(), "seed": case["seed"],
            "split": "held-out", "family": "extra-photo-style", "scenario": case["scenario"],
            "class": "offers", "locale": "pt-BR",
            "tags": ["held-out", case["scenario"], case["lighting"],
                     FONTS[case["font_index"]].split(":", 1)[0].lower().replace(" ", "-")],
            "expected_rows": offers, "manual_prices": [], "conditional_required": False,
            "payment_hint": None, "visible_context": {"title": case["title"], "footer": case["footer"]},
            "visual_rows": [{"label": row["label"], "display": display_for(row, case["scenario"]),
                             "disposition": "offer", "milli_brl": row["milli_brl"]} for row in case["rows"]],
            "image": {"width": case["width"], "height": case["height"], "bytes": path.stat().st_size,
                      "angle_degrees": case["angle"], "blur_radius": case["blur"],
                      "contrast_factor": case["contrast"], "font_family": FONTS[case["font_index"]],
                      "label_size": case["label_size"], "price_size": case["font_size"],
                      "label_shift": case["label_shift"], "price_shift": case["price_shift"]},
        })
    groups = {name: sum(sample["scenario"] == name for sample in samples) for name in
              ("raised-final-digit", "two-decimal-control", "normal-three-decimals")}
    manifest = {
        "schema_version": 1, "corpus": "extra-fraction-holdout-v1",
        "purpose": "Independent synthetic fractional-price validation set", "preview": False,
        "provenance": {"method": "Deterministic local Pillow drawing with installed fonts",
                       "training_data": False, "human_or_station_data": False},
        "summary": {"images": len(samples), "image_bytes": sum(s["image"]["bytes"] for s in samples), **groups},
        "samples": samples,
    }
    (root / "manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"Generated {len(samples)} independent scenes ({sum(s['image']['bytes'] for s in samples)} bytes).")


if __name__ == "__main__":
    main()
