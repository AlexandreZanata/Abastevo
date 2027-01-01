# Reserved board-alignment fixtures

This frozen set contains 32 procedural JPEGs for evaluating same-row fuel/price association when captions and amounts alternate sides, all amounts are reversed, currency markers vary, payment phrases share a row, and captions wrap. It also includes ambiguous gasoline grades, alert controls, and a small rotated-caption challenge. The answer key is synthetic and must remain paired with these image bytes.

Generate the frozen corpus from the repository root with Python 3, Pillow, locally installed fonts, and Fontconfig:

```sh
python3 scripts/ocr-eval/reserve/generate.py
python3 -B -m unittest discover -s scripts/ocr-eval/reserve -p 'test_*.py'
```

The generator's default destination is `scripts/ocr-eval/corpus/reserve`; `--output DIR` writes a reproducibility check to a separate directory without replacing the frozen copy. The fixtures are publicly inspectable and therefore do not provide blind or field acceptance evidence. The scorer-compatible manifest is `scripts/ocr-eval/corpus/reserve/manifest.json`.
