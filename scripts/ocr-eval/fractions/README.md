# Fractional-price evaluation corpus

This frozen supplemental corpus contains 24 synthetic JPEG scenes for evaluating recovery of the milli-BRL digit. It includes raised final digits, true two-decimal controls, normal-baseline three-decimal values, and no-price controls. The generated answer key uses the same schema as `scripts/score-ocr.py` and binds every image with SHA-256.

Regenerate or validate the frozen copy with Python 3, Pillow, Fontconfig, and installed DejaVu Sans, DejaVu Sans Condensed, Liberation Sans, and Lato fonts:

```sh
python3 scripts/ocr-eval/fractions/generate.py
python3 scripts/ocr-eval/fractions/validate.py
python3 -B -m unittest scripts/tests/test_public_ocr_corpus.py
```

The generator accepts `--output DIR` to check reproducibility without replacing the frozen corpus. Fonts and rendering library versions can change raster bytes across platforms; use the checked-in JPEGs for hash-bound evaluations. The dataset is synthetic and publicly inspectable, so it is not blind or field acceptance evidence.

Run a disposable emulator split with:

```sh
python3 scripts/ocr-eval/device.py fractions /tmp/fractions-device-run
```

Keep device output outside the checkout. Do not run OCR as part of corpus generation or validation.
