# Synthetic forecourt scenes

These 13 JPEGs are a separate OCR challenge set in Brazilian Portuguese.
They were generated from fictional descriptions with Google Nano Banana
through the Antigravity CLI (Helium). No station or contributor image was
used as input. The files retain their original C2PA metadata. Re-encoding
them would change the signed bytes. Each image was inspected for visible
product names, grades, amounts, conditions and unrelated services before
scoring. The [manifest](manifest.json) describes the visible result.

Terms: the images were generated with Google Nano Banana and keep their C2PA
record. The repository terms apply only as far as the project holds rights in
them. No image shows a logo or a station brand. One board shows the word PIX,
and the project claims no rights over third-party marks.

The set includes 35 fuel and price pairs on 11 boards and two controls
with no fuel offers. Gasoline with additives uses the existing
`GASOLINE_PREMIUM` wire value. A PIX or cash heading requires a condition
warning even when all prices are legible. File names convey no answers.
Use this small set separately from the [rendered corpus](../ocr-eval/README.md).
Synthetic results cannot measure accuracy on photographs taken by drivers.

## Design references

- The [ANP guide to liquid fuels](https://www.gov.br/anp/pt-br/centrais-de-conteudo/publicacoes/cartilhas-e-guias/arq/combustiveis-liquidos-10-orientacoes/combind.pdf#page=2)
  and the [ANP price survey](https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/precos-revenda-e-de-distribuicao-combustiveis/serie-historica-do-levantamento-de-precos)
  inform product distinctions and price-panel layouts. All amounts are fictional.
- [ML Kit input guidance](https://developers.google.com/ml-kit/vision/text-recognition/v2/android#input-image-guidelines)
  motivates including small captions beside large digits.
- [GasBotty](https://ieeexplore.ieee.org/ielx7/6287639/9668973/09727170.pdf#page=4)
  motivates varying sign geometry and conditions such as night lighting.
  These references contribute no image files.

## Evaluate

Run the [device procedure](../../docs/android/ocr-image.md#evaluating-the-public-synthetic-boards)
with the `challenge` argument. Keep recognition output in local temporary
storage. Use the original JPEG SHA-256 values when comparing revisions.
