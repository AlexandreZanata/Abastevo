# Nano Banana prompts

The following prompt was supplied for three independent original images generated with Google Nano Banana via Antigravity CLI. The output files were copied byte-for-byte.

## 01.jpg through 03.jpg

```text
Use only the native Nano Banana image-generator tool generate_image to make THREE separate original, realistic JPEG photographs of fictional roadside station price boards in Brazil, one image per tool call. Use no files as input, no web, no shell, no code, no file inspection. No brands, people, plates, street names, other legible writing, collages or watermark. Each photo should have a single large main sign and real-world photographic textures. All captions and amounts are painted exactly in Portuguese. Provide the three generated image paths in order.
1. Portrait handheld photo, soft cloudy outdoor light. Very tall blue price board neatly divided into three broad horizontal rows. On EACH row the big white price is printed on the LEFT side and the bold fuel is printed on the RIGHT. The three lines read “4,079 ETANOL”, “5,829 GASOLINA COMUM”, “6,319 DIESEL S10”. Each price has its final third digit raised and slightly smaller, like a superscript. Faint palm trees in background.
2. Slight upward left camera tilt. White painted board, red prices and black letters. Four rows alternate the position of the price and caption. First row: “GASOLINA ADITIVADA 6,287”. Second row: “5,994 GASOLINA COMUM”. Third row: “ETANOL 3,875”. Fourth row: “6,102 DIESEL S500”. Reflections from a car windshield at the edges without obscuring the words or numbers. Subtle line below all rows “SOMENTE NO PIX”.
3. Night smartphone photo of luminous yellow letters on dark gray fuel price totem, subtle rain droplets in foreground, a small covered station in the distance. Side-by-side readable fuel columns with the name underneath each LED number; one on left “6,219” with “DIESEL S10” immediately below, one on right “5,879” with “DIESEL S500” immediately below. Both have decimal commas and all three decimals, with restricted light bloom. No extra prices anywhere.
```

## Actual generation request and review

The three outputs were generated in a single Antigravity request that asked for three separate `generate_image` calls, returning these JPEG paths in order. The displayed images were manually inspected. All three images show exactly three decimal digits after the comma, including the raised final digit in 01.jpg. Image 02.jpg visibly says `SOMENTE NO PIX`, so its `conditional_required` is true and `payment_hint` is `PIX`. Amounts are transcribed from pixels, even where generated text differs from the requested design. SHA-256, width, height and byte size are recorded in `manifest.json`.
