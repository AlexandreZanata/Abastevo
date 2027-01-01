"""Build the frozen, reserved horizontal-row/vertical-label OCR challenge set."""

from __future__ import annotations

import argparse
import hashlib
import json
import random
import subprocess
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

SCRIPT_DIR = Path(__file__).resolve().parent
ROOT = SCRIPT_DIR.parent / "corpus" / "reserve"
IMAGES = ROOT / "images"
WIDTH, HEIGHT = 1200, 860
FUELS = [
    ("GASOLINE_REGULAR", "GASOLINA COMUM", 5350, 6290),
    ("GASOLINE_PREMIUM", "GASOLINA ADITIVADA", 5650, 6790),
    ("GASOLINE_PREMIUM_GRADE", "GASOLINA PODIUM", 6880, 8190),
    ("ETHANOL", "ETANOL", 3290, 4890),
    ("DIESEL_S10", "DIESEL S10", 5590, 6990),
    ("DIESEL_S500", "DIESEL S500", 5390, 6790),
    ("CNG", "GNV", 3890, 5290),
]
PALETTES = [
    ((17, 28, 38), (247, 188, 84), (246, 248, 249)),
    ((237, 230, 211), (32, 79, 82), (23, 35, 39)),
    ((35, 45, 53), (104, 195, 183), (247, 245, 232)),
    ((246, 242, 228), (176, 48, 44), (39, 34, 31)),
    ((28, 38, 29), (193, 213, 123), (245, 246, 232)),
    ((224, 231, 237), (43, 79, 120), (21, 33, 44)),
    ((243, 227, 198), (89, 58, 43), (42, 31, 25)),
    ((30, 27, 43), (226, 130, 192), (250, 242, 247)),
]
CONDITIONS = ["SOMENTE PIX", "NO DINHEIRO", "PREÇO NO DÉBITO", "APP DA REDE"]
FONTS = [
    ("DejaVu Sans", "DejaVu Sans:style=Bold"),
    ("Liberation Sans", "Liberation Sans:style=Bold"),
    ("Lato", "Lato:style=Bold"),
    ("DejaVu Sans Condensed", "DejaVu Sans Condensed:style=Bold"),
]


def font_path(query: str) -> str:
    return subprocess.run(
        ["fc-match", "--format=%{file}", query],
        check=True,
        text=True,
        capture_output=True,
    ).stdout


FONT_FILES = [(label, font_path(query)) for label, query in FONTS]


def stable_seed(name: str) -> int:
    return int.from_bytes(
        hashlib.sha256(f"reserve-ocr-layouts-2027/{name}".encode()).digest()[:8], "big"
    )


def font(size: int, pick: int) -> ImageFont.FreeTypeFont:
    return ImageFont.truetype(FONT_FILES[pick % len(FONT_FILES)][1], size)


def text_size(
    draw: ImageDraw.ImageDraw, text: str, selected: ImageFont.FreeTypeFont
) -> tuple[int, int]:
    box = draw.multiline_textbbox((0, 0), text, font=selected, spacing=1)
    return box[2] - box[0], box[3] - box[1]


def fit_font(
    text: str, base_size: int, max_width: int, pick: int
) -> ImageFont.FreeTypeFont:
    for size in range(base_size, 17, -1):
        selected = font(size, pick)
        box = ImageDraw.Draw(Image.new("RGB", (1, 1))).multiline_textbbox(
            (0, 0), text, font=selected, spacing=1
        )
        if box[2] - box[0] <= max_width:
            return selected
    return font(18, pick)


def draw_centered(
    draw: ImageDraw.ImageDraw,
    center: tuple[int, int],
    text: str,
    selected: ImageFont.FreeTypeFont,
    fill: tuple[int, int, int],
    spacing: int = 2,
) -> None:
    w, h = text_size(draw, text, selected)
    draw.multiline_text(
        (center[0] - w // 2, center[1] - h // 2),
        text,
        font=selected,
        fill=fill,
        spacing=spacing,
        align="center",
    )


def price_text(milli: int, comma: bool = True, currency: bool = False) -> str:
    separator = "," if comma else "."
    value = f"{milli // 1000}{separator}{milli % 1000:03d}"
    return f"R$ {value}" if currency else value


def new_case(index: int) -> dict:
    name = f"reserve-{index + 1:03d}"
    rng = random.Random(stable_seed(name))
    palette = PALETTES[rng.randrange(len(PALETTES))]
    layout = [
        "alternating",
        "alternating",
        "alternating",
        "alternating",
        "alternating",
        "alternating",
        "alternating",
        "alternating",
        "all-inverted",
        "all-inverted",
        "all-inverted",
        "all-inverted",
        "currency",
        "currency",
        "currency",
        "currency",
        "same-line-condition",
        "same-line-condition",
        "same-line-condition",
        "same-line-condition",
        "broken-caption",
        "broken-caption",
        "vertical-caption",
        "vertical-caption",
        "ambiguous-grade",
        "ambiguous-grade",
        "historical",
        "tax-alert",
        "sold-out-alert",
        "unclear-validity",
        "vertical-caption",
        "vertical-caption",
    ][index]
    entries = rng.sample(FUELS, k=4)
    count = 2 + rng.randrange(3)
    sample = {
        "id": name,
        "file": f"{name}.jpg",
        "seed": f"{stable_seed(name):016x}",
        "split": "held-out",
        "layout": layout,
        "palette": palette,
        "font_index": rng.randrange(len(FONT_FILES)),
        "rows": [],
        "title": "PREÇOS NA BOMBA",
        "footer": "VALORES EM R$ / LITRO",
        "condition": None,
        "class": "offers",
    }

    if layout in {"historical", "tax-alert", "sold-out-alert", "unclear-validity"}:
        sample["class"] = "hard-negative"
        sample["rows"] = [
            {
                "label": label,
                "display": price_text(
                    3200 + rng.randrange(6800), currency=(i % 2 == 0)
                ),
                "amount": None,
                "disposition": "non-offer",
            }
            for i, label in enumerate(["GASOLINA COMUM", "ETANOL", "DIESEL S10"])
        ]
        if layout == "historical":
            sample["title"] = "COTAÇÃO ENCERRADA • 2025"
            sample["footer"] = "PREÇOS ANTERIORES — SEM VALIDADE"
        elif layout == "tax-alert":
            sample["title"] = "COMPOSIÇÃO DE TRIBUTOS"
            sample["footer"] = "ICMS • ESTIMATIVA EM PERCENTUAL"
            sample["rows"] = [
                {
                    "label": label,
                    "display": f"{12 + i * 3},{rng.randrange(10, 99)}%",
                    "amount": None,
                    "disposition": "non-offer",
                }
                for i, label in enumerate(
                    ["ICMS GASOLINA", "ICMS ETANOL", "ICMS DIESEL"]
                )
            ]
        elif layout == "sold-out-alert":
            sample["title"] = "PRODUTO INDISPONÍVEL"
            sample["footer"] = "SEM ESTOQUE • NÃO ABASTECER"
            sample["rows"] = [
                {
                    "label": label,
                    "display": "INDISPONÍVEL",
                    "amount": None,
                    "disposition": "non-offer",
                }
                for label in ["DIESEL S10", "GASOLINA ADITIVADA", "GNV"]
            ]
        else:
            sample["title"] = "PREÇOS EM REVISÃO"
            sample["footer"] = "AGUARDE NOVA TABELA • VALOR NÃO CONFIRMADO"
        return sample

    if layout == "ambiguous-grade":
        sample["title"] = "GASOLINA — TIPO A CONFIRMAR"
        sample["footer"] = "PREÇOS PARA CONFERÊNCIA MANUAL"
        sample["class"] = "ambiguous"
        sample["rows"] = []
        sample["manual_prices"] = []
        for i, milli in enumerate(
            [6020 + rng.randrange(300), 6820 + rng.randrange(300)]
        ):
            shown = price_text(milli, comma=(i == 0), currency=(i == 1))
            sample["rows"].append(
                {
                    "label": "GASOLINA",
                    "display": shown,
                    "amount": milli,
                    "disposition": "manual",
                }
            )
            sample["manual_prices"].append(milli)
        return sample

    if layout == "same-line-condition":
        sample["condition"] = CONDITIONS[index % len(CONDITIONS)]
        sample["title"] = "ABASTECIMENTO • OFERTA CONDICIONADA"
    if layout == "vertical-caption":
        sample["title"] = "PAINEL DE COMBUSTÍVEIS"
        count = 2
        entries = rng.sample([FUELS[0], FUELS[3], FUELS[4], FUELS[6]], k=count)

    products = entries[:count]
    for row_index, (fuel, label, low, high) in enumerate(products):
        milli = low + rng.randrange(high - low + 1)
        comma = not (layout == "currency" and row_index % 2 == 1)
        currency = layout == "currency" and row_index % 2 == 0
        if layout == "broken-caption":
            parts = label.split()
            label = "\n".join(
                [
                    " ".join(parts[: max(1, len(parts) // 2)]),
                    " ".join(parts[max(1, len(parts) // 2) :]),
                ]
            )
        if layout == "same-line-condition" and row_index == 0:
            label = f"{label} • {sample['condition']}"
        sample["rows"].append(
            {
                "fuel": fuel,
                "label": label,
                "display": price_text(milli, comma=comma, currency=currency),
                "amount": milli,
                "disposition": "offer",
            }
        )
    return sample


def render(sample: dict, image_index: int) -> Image.Image:
    background, accent, ink = sample["palette"]
    canvas = Image.new("RGB", (WIDTH, HEIGHT), background)
    draw = ImageDraw.Draw(canvas)
    board_box = (42, 38, WIDTH - 42, HEIGHT - 38)
    draw.rounded_rectangle(
        board_box,
        radius=32,
        fill=tuple(min(255, c + 28) for c in background),
        outline=accent,
        width=6,
    )
    draw.rounded_rectangle((66, 58, WIDTH - 66, 148), radius=18, fill=accent)
    draw_centered(
        draw, (WIDTH // 2, 103), sample["title"], font(35, sample["font_index"]), ink
    )

    if sample["layout"] == "vertical-caption":
        row_top, row_bottom = 170, 758
        row_height = (row_bottom - row_top) // len(sample["rows"])
        for row_index, row in enumerate(sample["rows"]):
            top = row_top + row_index * row_height
            bottom = top + row_height
            if row_index:
                draw.line((95, top, WIDTH - 95, top), fill=accent, width=4)
            strip = Image.new("RGBA", (row_height - 30, 70), (0, 0, 0, 0))
            strip_draw = ImageDraw.Draw(strip)
            draw_centered(
                strip_draw,
                (strip.width // 2, strip.height // 2),
                row["label"],
                fit_font(row["label"], 28, row_height - 44, sample["font_index"]),
                ink,
            )
            strip = strip.rotate(
                90 if row_index % 2 == 0 else -90,
                expand=True,
                resample=Image.Resampling.BICUBIC,
            )
            canvas.paste(strip, (142, top + (row_height - strip.height) // 2), strip)
            draw_centered(
                draw,
                (760, (top + bottom) // 2),
                row["display"],
                fit_font(row["display"], 67, 470, sample["font_index"]),
                ink,
            )
    else:
        row_top, row_bottom = 170, 760
        row_height = (row_bottom - row_top) // len(sample["rows"])
        for row_index, row in enumerate(sample["rows"]):
            top = row_top + row_index * row_height
            bottom = top + row_height
            if row_index:
                draw.line((95, top, WIDTH - 95, top), fill=accent, width=4)
            label = row["label"]
            if row["amount"] is None:
                price = row["display"]
                price_left = 565
                price_right = 1100
                label_center_left = 335
                label_center_right = 850
            else:
                price = row["display"]
                price_left = 585
                price_right = 1110
                label_center_left = 330
                label_center_right = 850
            price_on_left = sample["layout"] == "all-inverted" or (
                sample["layout"] == "alternating" and row_index % 2 == 1
            )
            if sample["layout"] in {
                "currency",
                "same-line-condition",
                "broken-caption",
            }:
                price_on_left = row_index % 2 == 1
            if sample["class"] == "ambiguous":
                price_on_left = row_index % 2 == 0
            if price_on_left:
                draw_centered(
                    draw,
                    (price_left, (top + bottom) // 2),
                    price,
                    fit_font(price, 54, 470, sample["font_index"]),
                    ink,
                )
                draw_centered(
                    draw,
                    (label_center_right, (top + bottom) // 2),
                    label,
                    fit_font(label, 34, 500, sample["font_index"]),
                    ink,
                )
            else:
                draw_centered(
                    draw,
                    (label_center_left, (top + bottom) // 2),
                    label,
                    fit_font(label, 34, 500, sample["font_index"]),
                    ink,
                )
                draw_centered(
                    draw,
                    (price_right - 200, (top + bottom) // 2),
                    price,
                    fit_font(
                        price, 54 if len(price) < 9 else 45, 470, sample["font_index"]
                    ),
                    ink,
                )

    draw.rounded_rectangle((94, 778, WIDTH - 94, 824), radius=12, fill=accent)
    draw_centered(
        draw, (WIDTH // 2, 801), sample["footer"], font(23, sample["font_index"]), ink
    )
    return canvas


def write_manifest(samples: list[dict]) -> None:
    output = []
    for sample in samples:
        image_path = IMAGES / sample["file"]
        image = render(sample, len(output))
        image.save(image_path, format="JPEG", quality=94, optimize=True, subsampling=0)
        digest = hashlib.sha256(image_path.read_bytes()).hexdigest()
        expected = [
            {"fuel": row["fuel"], "milli_brl": row["amount"]}
            for row in sample["rows"]
            if row["disposition"] == "offer"
        ]
        output.append(
            {
                "id": sample["id"],
                "file": sample["file"],
                "sha256": digest,
                "seed": sample["seed"],
                "split": sample["split"],
                "layout": sample["layout"],
                "class": sample["class"],
                "tags": [
                    sample["split"],
                    sample["layout"],
                    sample["class"],
                    "horizontal-prices",
                    "vertical-caption"
                    if sample["layout"] == "vertical-caption"
                    else "horizontal-caption",
                ]
                + (["payment-condition"] if sample["condition"] else []),
                "expected_rows": expected,
                "manual_prices": sample.get("manual_prices", []),
                "conditional_required": bool(sample["condition"]),
                "payment_hint": sample["condition"],
                "visible_context": {
                    "title": sample["title"],
                    "footer": sample["footer"],
                },
                "visual_rows": [
                    {
                        "label": row["label"],
                        "display": row["display"],
                        "disposition": row["disposition"],
                        "milli_brl": row["amount"],
                    }
                    for row in sample["rows"]
                ],
                "image": {
                    "width": WIDTH,
                    "height": HEIGHT,
                    "bytes": image_path.stat().st_size,
                },
            }
        )

    manifest = {
        "schema_version": 1,
        "corpus": "reserved-brazilian-fuel-board-alignment-v1",
        "purpose": "Reserved synthetic OCR evaluation for mixed row alignment and rotated captions",
        "preview": False,
        "provenance": {
            "method": "Deterministic Pillow raster drawing with installed local fonts",
            "training_data": False,
            "human_or_station_data": False,
        },
        "summary": {
            "images": len(output),
            "image_bytes": sum(item["image"]["bytes"] for item in output),
            "held_out": len(output),
            "negative": sum(item["class"] == "hard-negative" for item in output),
            "ambiguous": sum(item["class"] == "ambiguous" for item in output),
        },
        "samples": output,
    }
    (ROOT / "manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2) + "\n"
    )


def main() -> None:
    global ROOT, IMAGES
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, default=ROOT, help="corpus destination")
    args = parser.parse_args()
    ROOT = args.output.resolve()
    IMAGES = ROOT / "images"
    IMAGES.mkdir(parents=True, exist_ok=True)
    samples = [new_case(index) for index in range(32)]
    write_manifest(samples)


if __name__ == "__main__":
    main()
