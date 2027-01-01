# Independent fractional-price holdout

This frozen supplemental corpus has 12 deterministic synthetic JPEGs: six with a raised final milli-BRL digit and six controls, including genuine two-decimal prices. No real offers or station data are used. The manifest follows the `score-ocr.py` schema and SHA-256 binds each answer key to its image.

Generate and validate locally with Python 3, Pillow, Fontconfig, and the installed DejaVu Sans, DejaVu Sans Condensed, Liberation Sans, and Lato fonts:

```sh
python3 scripts/ocr-eval/fraction-check/generate.py
python3 scripts/ocr-eval/fraction-check/validate.py
```

Use `generate.py --output DIR` to check reproducibility without replacing the frozen copy. Rendering is deterministic for a given font and Pillow environment; use the frozen JPEGs for cross-machine hash comparisons. The set is synthetic and publicly inspectable, so it is not blind or field acceptance evidence.
