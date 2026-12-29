# Offline NCM snapshot for goods

**B-BR-FIS-030.** Check an exact eight-digit NCM against the reviewed
Brazilian nomenclature in Annex I only. Preserve leading zeros. Verify the
entire workbook and the extracted code list before returning any results.
Fail closed on an unreadable source, changed bytes, unexpected structure,
duplicate code or failed control. A code's presence establishes only that
the reviewed file contains it. An absent code requires a source review.
Neither result determines the correct classification, validity on the
transaction date, tax treatment or NF-e/NFC-e acceptance.

**BUC-FIS-NCM-01.** An agent verifies a local copy of the public workbook,
optionally checks one code or exports only sorted codes. The verifier uses
Python's standard library offline. Supply no invoices, taxpayer details,
credentials or private product files. The [product declaration](products.md)
remains independent. This check cannot change a profile or authorize issuance.

## Source and version

[Gecex Resolution 272/2021, article 1](https://www.gov.br/mdic/pt-br/assuntos/camex/resolucoes/gecex/resolucoes-compiladas/resolucao-gecex-no-272-de-19-de-novembro-de-2021-compilada)
places the NCM itself in Annex I alongside the Common External Tariff (TEC).
The [MDIC publication](https://www.gov.br/mdic/pt-br/assuntos/camex/se-camex/strat/tarifas/vigentes)
identifies the consolidated workbook dated 2026-12-10.
The [official MDIC workbook](https://www.gov.br/mdic/pt-br/assuntos/camex/estrategia-comercial/arquivos-listas/10-12-2026-anexos-i-a-x-resolucao-gecex-272-21.xlsx)
is an XLSX file of 1,436,122 bytes with SHA-256
`6a5daff40d9082c6cf17cbc1b492d17303ee420fb846762a3f6fc9cb36f55ced`.

The first sheet, `Anexo I - TEC`, identifies SH-2022 in A1. A2 names
[Gecex Resolution 948/2026](https://www.in.gov.br/web/dou/-/resolucao-gecex-n-948-de-4-de-agosto-de-2026-723734269)
as its last incorporated change. That act is dated 2026-08-04, published
2026-08-06 and effective 2026-11-01. The change to the description of
`3824.99.83` appears in B6657. Distinguish the date of this amendment from
the workbook publication and the date of a particular transaction.

Use the [Receita Federal download guidance](https://www.gov.br/receitafederal/pt-br/assuntos/aduana-e-comercio-exterior/classificacao-fiscal-de-mercadorias/download-ncm-nomenclatura-comum-do-mercosul)
and [Classif history](https://portalunico.siscomex.gov.br/classif/#/nomenclatura/avancada?perfil=publico)
to investigate changes. The [public Classif JSON](https://portalunico.siscomex.gov.br/classif/api/publico/nomenclatura/download/json)
covers the current table. During the 2026-12-29 check in Mato Grosso it
redirected to a scheduled maintenance response (`PUCX-ER0014`). Reject
maintenance messages even if the server returns JSON. Never substitute
trade-specific unit mappings, statistical correlations or a cached result
for a date-specific review.

## Reproduction

Save the official XLSX outside the checkout. From the repository root,
replace the example path with its local path.

```sh
python3 -B -m unittest discover -s scripts/fiscal_ncm
python3 -B scripts/fiscal_ncm/verify.py --archive /private/mdic.xlsx
python3 -B scripts/fiscal_ncm/verify.py --archive /private/mdic.xlsx --code 84212300
python3 -B scripts/fiscal_ncm/verify.py --archive /private/mdic.xlsx --extract
```

The [verifier](../../../scripts/fiscal_ncm/verify.py) prints a JSON summary
by default. `--code` takes exactly eight ASCII digits, at least one of
which must be nonzero. The result includes `found`. Exit 0 means a
verified snapshot and, for a lookup, a match. Exit 1 means a verified
snapshot without a match. Exit 2 means invalid input or verification failure.
Check the exit status before consuming output. `--extract` writes only the
verified code list to standard output. It cannot be combined with a lookup.

Check the byte count and digest before opening the ZIP. Read the workbook
metadata, workbook relationships, shared strings and first worksheet only.
Do not open this file in a spreadsheet application, refresh connections,
follow links, evaluate formulas or unpack members to disk. Resolve `rId1`
to `xl/worksheets/sheet1.xml`. Verify 15,562 rows. The first NCM header
is A9. Read complete `NNNN.NN.NN` codes from A, ignoring sections, notes,
repeated headers and hierarchy levels. Require corresponding B and C cells
for structure. Never export descriptions, tariffs or data from other sheets.

Remove the two dots only. Reject duplicates before sorting. Three pairs are
out of order in the source. The canonical output has 10,516 unique codes,
each eight ASCII bytes followed by a single LF, including the last line.
The 94,644 bytes have SHA-256
`e1636314fd02808cdfaee8944183bd6c507ba4965a547bb48b956bc3b1eab45a`.

## Observed controls

On 2026-12-29 in Mato Grosso, the public MDIC URL returned HTTP 200 over
verified HTTPS without redirects. Python 3.12.2 reproduced both digests.
The lookups for `01012100` (A12) and `84212300` (A11896) matched. The
synthetic lookup `01234567` returned `found=false` with exit 1. Punctuated
input `8421.23.00` returned exit 2 and no result. The extracted list began
with `01012100` and ended with `97069000`. No invoice was submitted.

Before updating a pin, obtain the new public release from MDIC, compare
added and removed codes, review effective dates and descriptions against
Classif and the published acts, and verify the worksheet and controls.
Update both digests, counts, examples and this record together. A change
to descriptions alone can leave the code digest unchanged.
