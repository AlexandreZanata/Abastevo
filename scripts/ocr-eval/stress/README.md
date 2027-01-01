# Supplemental fuel boards

The [frozen corpus](../corpus/stress/manifest.json) contains 160 synthetic
boards, 430 exact product and amount pairs and 32 negative controls. The
development and reserved groups each contain 80 images. They use different
templates from each other, with new geometry and independent seeds. They reuse
the original renderer, so a comparison measures robustness to these variations
and cannot estimate accuracy on a random sample of stations.

The generator tests decimal commas and points, two and three decimal places,
payment conditions, and totals on the same sign. Controls cover service
prices, expired quotes, tax percentages and volume. Store the amount actually
displayed, including a trailing zero when a price has two decimals.

Use the [original build requirements and license](../README.md). Run from the
repository root with a fresh output directory to reproduce the fixtures.
Font and renderer versions can change the JPEG digest. Use the checked-in
images for paired comparisons.

```sh
node --test scripts/ocr-eval/stress/generate.test.mjs
node scripts/ocr-eval/stress/generate.mjs --output /tmp/new-stress-boards
OCR_STRESS_DIR=/tmp/new-stress-boards node --test scripts/ocr-eval/stress/generate.test.mjs
```

Set OCR_EVAL_RENDER_FLAGS to the output of
`pkg-config --cflags --libs pangocairo libjpeg` if those flags are supplied
by the build environment. The generator otherwise obtains them directly.
