# ChatGPT image prompts

The following prompts were submitted verbatim to the built-in ChatGPT `image_gen` tool. Images were generated independently, with no input images.

## 07.png — roadside totem

```text
Use case: photorealistic OCR test image. Asset type: synthetic benchmark scene, portrait 3:4. Scene/backdrop: Brazilian narrow roadside at twilight, modest rural gas station in background, no visible brand. Subject: a single tall narrow roadside fuel price totem, front-facing and large enough to read. Four distinct LED rows, each with short Portuguese fuel label and price: GASOLINA COMUM R$ 5,87; ETANOL R$ 3,92; DIESEL S10 R$ 6,31; DIESEL S500 R$ 6,14. Style/medium: natural documentary smartphone photography, realistic LEDs and slight perspective, crisp readable digits. Lighting: blue-hour twilight with LED glow. Composition: totem dominates frame, all four labels and prices visible, no cropping. Constraints: no people, logos, trademarks, license plates, private details, extra text or watermark. Fictional prices.
```

## 08.png — pump display

```text
Use case: photorealistic OCR test image. Asset type: synthetic benchmark scene, portrait 3:4. Scene/backdrop: close-up of a real-looking Brazilian gas station fuel pump at daytime, neutral unbranded setting. Subject: one pump nozzle docked beside a clear rectangular digital LCD display. Display must show a single fuel type unambiguously labelled GASOLINA COMUM, and three crisp separate Portuguese fields: PREÇO/L R$ 5,96; VOLUME 12,50 L; TOTAL R$ 74,50. Use these exact fictional values consistently (12.50 × 5.96 = 74.50). Style/medium: natural documentary smartphone photo, readable screen, realistic mild reflections. Composition: screen fills much of frame, straight-on, all labels and numbers sharp, no cropping. Constraints: no people, logos, trademarks, license plates, private details, extra text, or watermark.
```

## Provenance and review

Files 01.jpg–06.jpg were copied byte-for-byte from the two Antigravity CLI output directories supplied for this task. Files 07.png–08.png were copied byte-for-byte from the prior ChatGPT image generation outputs. The manifest records SHA-256, dimensions, byte size, and labels read from the visible pixels. The two three-decimal Nano Banana boards retain all displayed digits as milli-BRL values. The cash/card poster has no single unambiguous offer per fuel, so its four visible amounts are listed only in `manual_prices`. The historical notice is classified as `negative`; its expired amounts are recorded as visible context and not as offers.

## Nano Banana prompts

The Antigravity CLI generated three separate JPEGs in each request. The manifest records the photographed amounts. In the second image the ethanol display reads 4,83 even though the prompt requested 4,03.

### 01.jpg through 03.jpg

```text
Use only your native image-generator subagent (Nano Banana generate_image). Generate THREE SEPARATE original photorealistic Brazilian fuel-station scene JPEGs for OCR validation. Run the image tool once per scene, never a collage, no shell, no web, no outside reference files, no code or edits. Return the local generated file path and tool for each. If quota fails stop and report. All scenes fictional, no people, cars, logos, brand names or watermarks. The price boards must be clear and actually readable in Portuguese. (1) A very narrow tall printed price totem shot slightly from below, blue sky, alternating small stacked fuel labels and large digits with raised final decimals. Four distinct price rows "GASOLINA COMUM 5,979", "GASOLINA ADITIVADA 6,159", "ETANOL 3,897", "DIESEL S10 6,237". (2) Three orange dot matrix LED strips with white fuel captions placed to their left on a glossy black nighttime price panel. Heading "NO DINHEIRO". "DIESEL S500 5,94", "ETANOL 4,03", "GASOLINA COMUM 6,23". (3) Close-up of liquid crystal monochrome pump display at a Brazilian gas station, fuel "DIESEL S10", labeled rows "TOTAL R$ 152,75", "LITROS 25,000", "PREÇO POR LITRO R$ 6,110". Soft reflections in the display. No other text.
```

### 04.jpg through 06.jpg

```text
Use only the native Nano Banana image-generator generate_image tool for THREE separate original photorealistic JPEGs for Brazilian fuel price OCR evaluation, one individual photograph per tool call, not a collage. No logos, people, number plates, cars, brand names or unrelated data, no external references, code, web or shell. Stop on any quota issue. Return local file paths and tool used. 1. A tightly spaced two-column poster in a Brazilian fuel station with a header "PREÇO POR LITRO", clearly labeled columns "DINHEIRO" and "CARTÃO" and two offers per product. "GASOLINA COMUM   6,09    6,29" and "ETANOL   4,19   4,39". 2. Negative control at a station, just a notice on the wall that only reports historic prices. Printed large heading "PREÇOS ANTERIORES", followed by "GASOLINA COMUM 5,79", "DIESEL S10 6,05", "ETANOL 3,84". Small line "SEM VIGÊNCIA". No other text or signs. 3. A slightly angled roadside Brazilian gas station photographed from a distance on a wet overcast day, white horizontal banner with three large prices, each directly below a separate fuel name in that column "ETANOL" over "3,889", "GASOLINA ADITIVADA" over "6,279", "DIESEL S500" over "5,979". No payment restrictions. Clear readable prices despite the light rain.
```
