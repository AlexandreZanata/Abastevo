# Synthetic fuel-price board OCR evaluation

This corpus targets the local image OCR path in B-BR-PC02 and BUC-PC02. Use the synthetic boards to measure exact fuel and milli-BRL recovery, payment warning recall, and false suggestions on signs without an offer. Image content and answer keys are generated before running OCR. The corpus represents a targeted regression suite for evaluation only.

The generator uses Pango and Cairo for measured typography and libjpeg for optimized JPEG output. It runs offline, uses locally installed open fonts, and draws all artwork procedurally. The generated inputs and answer keys precede any device run. The full run contains 1,296 JPEGs. The new images use their own compositions, prices and namespaces independent of the 2,640 Android `SyntheticBoardCorpus` cases.

| Split | Families | Positive / negative | Total |
| --- | --- | ---: | ---: |
| Development | roadside-tower, canopy-fascia, forecourt-menu, cash-lane, window-poster, pump-displays, receipt-roll, chalk-menu | 768 / 96 | 864 |
| Held-out | mosaic-wall, roadside-blade, digital-marquee, totem-dual-zone | 384 / 48 | 432 |

A split owns whole drawing families and an independent seed namespace. Use development for troubleshooting and keep held-out results for a fixed comparison. The images and answers are publicly inspectable, so the held-out split measures layout transfer under that workflow and cannot provide blind or field acceptance evidence.

Positive signs show two to five current offers. Some include method-of-payment conditions, a plausible decimal in a separate non-offer, or an unsupported fuel grade whose exact amount stays manual. Hard negatives include historical quotes, tax amounts, quality reports, unrelated services, volume readings and unavailable products. Color assignment is independent of the product.

The sample `expected_rows`, `manual_prices`, `conditional_required`, `tags`, `file`, and `sha256` fields follow [`score-ocr.py`](../score-ocr.py). `visual_rows` describes the visible lettering and each row's disposition. Text bounds refer to the JPEG after geometric transforms. Minimum ink heights and contrast are generator measurements. They describe the visual stimulus and are independent of recognition accuracy.

## Use the frozen corpus

Use the JPEGs in [`corpus/images/`](corpus/images/) with the device OCR evaluation harness. Run [the device procedure](../../docs/android/ocr-image.md#evaluating-the-public-synthetic-boards) in batches to stay within the instrumentation limit. The full [`manifest.json`](corpus/manifest.json) may be used as-is when sampling all 1,296 images. To run one split, create its manifest and send the matching JPEGs to the device. The scorer requires exact file membership.

```sh
node scripts/ocr-eval/subset-manifest.mjs scripts/ocr-eval/corpus/manifest.json held-out /tmp/boards-held-out.json
python3 scripts/score-ocr.py /tmp/boards-held-out.json /tmp/ocr-results.json \
  --images scripts/ocr-eval/corpus/images \
  --require-device-hash --output /tmp/boards-held-out-report.json
```

Use `development` in the subset command to select the development set. Interpret `failed` separately from exact recognition and false suggestions. Recognition of a negative may legitimately produce no `rows`. Negative prices and measurements never become offers in the answer key. An exact unsupported amount listed in `manual_prices` can be recovered for manual review without assigning a fuel. `conditional_required` marks a visible restriction on the price. The method stays in `payment_hint`.

## Reproduce and verify

Run the generator with Node.js 20 or later, a C++20 compiler, `pkg-config`, Fontconfig's `fc-match`, and development packages for Cairo, Pango and libjpeg. The renderer uses GLib from Pango's existing linkage. These tools are used for offline fixture generation. The reference Linux output uses Cairo 1.18.0, Pango 1.52.1 and libjpeg-turbo 2.1.5. Font files and hinting versions affect the raster, so use the frozen JPEGs for hash-qualified comparisons across machines.

Install the font families Fira Sans (including Condensed and Compressed), Lato, Open Sans, DejaVu Sans, DejaVu Sans Mono, Liberation Serif and Liberation Mono. The generator checks family names and fails on missing glyphs. Fira Sans, Lato and Liberation use the SIL Open Font License. DejaVu uses its Bitstream Vera-based license. The installed Open Sans package on the reference Linux host uses Apache 2.0. The corpus distributes rendered lettering and contains no font binaries. Cairo (LGPL/MPL), Pango and GLib (LGPL), and libjpeg-turbo (permissive IJG/BSD/zlib terms) are local build tools from the OS.

```sh
node --test scripts/ocr-eval/generate.test.mjs
node scripts/ocr-eval/generate.mjs --output /tmp/rebuilt-board-corpus
OCR_EVAL_CORPUS=/tmp/rebuilt-board-corpus node --test scripts/ocr-eval/generate.test.mjs
```

Add `--preview` for six cases per family in a fresh output directory. Without `--output`, the generator writes `scripts/ocr-eval/corpus/`. Generation stages the complete corpus before renaming it into place. Choose a fresh path when regenerating alongside the frozen files.

Each case declares its family, split, seed, scenario, color palette, font, image dimensions, JPEG setting and transform. `visual_rows` contains the visible caption and amount, the disposition, and the transformed `[x, y, width, height]` ink bounds. The generated JPEG headers and the encoded SHA-256 hashes are checked against the manifest. The generator also checks unencoded raster hashes and compares offer maps against the current corpus and Android v1 catalog. It rejects out-of-frame and overlapping ink, missing glyphs and rows below the contrast or ink-height floor. The minimum amount height records the smallest glyph line, including a raised thousandth or an unavailable-price dash. Unavailable-price dashes have no numeric readability threshold. The mean JPEG size is bounded at 65 KB. All data follows the repository license described in [`corpus/LICENSE.txt`](corpus/LICENSE.txt).

Perceptual screening compares every development JPEG to every held-out JPEG. Each image is decoded to grayscale, then sampled for an 8×8 low-frequency DCT pHash and a 64-bit horizontal difference hash. The summary reports all cross-split pairs with pHash distance at most six. A pair is flagged as a near duplicate at pHash distance at most four and difference-hash distance at most eight. Low-frequency fingerprints surface visually similar layouts and supplement the exact image and offer-map identity checks.

## Supplemental price and caption layouts

Freeze the reader before inspecting the [32 reserved synthetic boards](reserve/README.md).
Score the [three Nano Banana scenes](../ocr-scenes/price-order/manifest.json) separately.
Their [prompts](../ocr-scenes/price-order/prompts.md) describe the requested layouts.
The expected amounts come from the rendered images.

Follow the [Android evaluation setup](../../docs/android/ocr-image.md#supplemental-evaluation)
and run these splits against each version on the same disposable emulator.

```sh
results=$(mktemp -d)
python3 scripts/ocr-eval/device.py reserve "$results/reserve"
python3 scripts/ocr-eval/device.py price-order "$results/order"
```

The runner checks the input hashes and removes the view text before saving scores.
Count exact fuel and price matches, missed offers, incorrect suggestions, extra
unassigned amounts, missing payment warnings and timeouts separately.

## Final-digit challenges

Keep these sets separate from each other and from the original scenes.
The [fractional-price controls](fractions/README.md) contain 24 boards.
The [independent check](fraction-check/README.md) includes 12 more boards
with different prices and product orders. Its 42 expected pairs include 21
raised thousandths and 21 matched controls. The [currency scenes](../ocr-scenes/currency/manifest.json)
contain nine offers on a chalkboard, a PIX-only LED panel and three printed
columns. See the [original prompt](../ocr-scenes/currency/prompts.md).

Freeze each reader before using a new set. Keep the first measurement,
including timeouts, even if the same set is later used to improve the reader.

```sh
results=$(mktemp -d)
python3 scripts/ocr-eval/device.py fractions "$results/fractions"
python3 scripts/ocr-eval/device.py fraction-check "$results/fraction-check"
python3 scripts/ocr-eval/device.py currency "$results/currency"
```
