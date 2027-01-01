# Nano Banana prompts

The following prompt was supplied for three independent original images generated with Google Nano Banana via Antigravity CLI. The output files were copied byte-for-byte.

## 01.jpg through 03.jpg

```text
Use only the native Nano Banana image-generator generate_image tool for THREE separate original photorealistic JPEGs for Brazilian fuel price OCR evaluation, one individual photograph per tool call, not a collage. No logos, people, number plates, cars, brand names or unrelated data, no external references, code, web or shell. Stop on any quota issue. Return local file paths and tool used. 1. A tightly spaced two-column poster in a Brazilian fuel station with a header "PREÇO POR LITRO", clearly labeled columns "DINHEIRO" and "CARTÃO" and two offers per product. "GASOLINA COMUM   6,09    6,29" and "ETANOL   4,19   4,39". 2. Negative control at a station, just a notice on the wall that only reports historic prices. Printed large heading "PREÇOS ANTERIORES", followed by "GASOLINA COMUM 5,79", "DIESEL S10 6,05", "ETANOL 3,84". Small line "SEM VIGÊNCIA". No other text or signs. 3. A slightly angled roadside Brazilian gas station photographed from a distance on a wet overcast day, white horizontal banner with three large prices, each directly below a separate fuel name in that column "ETANOL" over "3,889", "GASOLINA ADITIVADA" over "6,279", "DIESEL S500" over "5,979". No payment restrictions. Clear readable prices despite the light rain.
```

## Actual generation request and review

The three outputs were generated in a single Antigravity request that asked for three separate `generate_image` calls, returning these JPEG paths in order. The displayed images were manually inspected. All three images show exactly three decimal digits after the comma, including the raised final digit in 01.jpg. Image 02.jpg visibly says `SOMENTE NO PIX`, so its `conditional_required` is true and `payment_hint` is `PIX`. Amounts are transcribed from pixels, even where generated text differs from the requested design. SHA-256, width, height and byte size are recorded in `manifest.json`.
