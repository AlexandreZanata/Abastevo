# NF-e and NFC-e rehearsal with several items

**Closed beta with invented data.** The [merchandise preview](goods-preview.md)
rehearses a [commercial draft](commercial.md#rehearsal) under the Simples
layout. The numbering journal and workers refuse the entire draft, including
its first sale. The assessed layout stays limited to tests. Neither layout
reserves a number, signs a document or approves tax treatment.

## Rules

- **B-BR-FIS-260 / BUC-FIS-260 — Versioned layouts.** A layout name fixes one
  composition of the XML 4.00. Any change to its bytes needs a new name. The
  layouts are `SIMPLES_RESALE_ITEMS_V1` and `ORDINARY_ASSESSED_ITEMS_V1`. An
  unknown name is refused. A standalone sale outside a commercial document has no layout
  name and keeps its exact bytes, because sealed journal records depend on
  them. A test pins the digests of both models. A commercial document with
  one line still uses its named layout and its own payment breakdown.
- **B-BR-FIS-261 / BUC-FIS-261 — Exact totals.** A document has 1 to 20 items.
  Each keeps the original centavos, quantity and declared product profile of
  its sale. Split the document discount and the freight separately in
  proportion to the item values, by [largest remainder](tax-calculation.md#rules)
  (B-BR-FIS-158). Each sum equals its input to the centavo. The discount is
  below the total of the products and the freight at most equal to it, so
  neither share exceeds its item. Omit a zero share. Totals are sums of the
  items, never a separate input. Model 65 refuses freight, because rule X02-10
  accepts it only for home delivery. Both consumer limits of
  [B-BR-FIS-101](goods-preview.md#consumer-on-model-65) use the final value.
- **B-BR-FIS-262 / BUC-FIS-262 — Payments.** One to four immediate payments,
  in cash (01), credit card (03), debit card (04) or Pix (17), add up to the
  document total. More, less, change, credit sale and any other method are
  refused. Cards and Pix always carry the `card` group (rule YA04-10) as an
  integrated payment (`tpIntegra` 1) with the acquirer and approval code
  (YA05-10). Both values are fixed inventions, `ZZADQUIRENTE04` and
  `SIMULADO-` plus the position. The card brand is 99, other. The input has no
  field for an acquirer, card or customer, so real payment data cannot enter.
  Whether the [payment linkage of Mato Grosso](sorriso-mt.md#state-integration-evidence)
  binds a company stays a reviewed condition outside this library. A payment
  without linkage has no layout.
- **B-BR-FIS-263 / BUC-FIS-263 — Tax groups.** The Simples layout repeats the
  reviewed groups of the one-item rehearsal, CRT 1, CSOSN 102 and PIS and
  Cofins CST 49 with zero amounts. The assessed layout takes CBS and IBS only
  from the [calculation engine](tax-calculation.md). The engine receives the
  same items, shares and date, and the result stays bound to them. A changed
  item, share or date invalidates the document until it is assessed again, also
  when another product, NCM, unit or quantity leaves the amount as it was,
  because the treatment can differ. Accept only CST 000 with
  cClassTrib 000001 and a 2026 window in which both taxes stay outside the
  total. Refuse a rate with more than four decimals. The municipal group shows
  zero, because LC 214/2025, art. 343 has only a state rate in 2026. ICMS CST
  41 and PIS and Cofins CST 07 state an invented untaxed operation. They are
  not a treatment for a real sale. No reviewed rate table exists, so only
  tests can build this layout. The [service rehearsal](nfse-preview.md) writes
  codes and no calculated CBS or IBS, so it has no old result to keep.

The [printable rehearsal](print-preview.md) shows the Simples layout with several
items (B-BR-FIS-274) and refuses the assessed one.

## Sources

Read on 2026-12-29 at the [MOC validation rules](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html).
The page carries no edition of its own, so recheck it before relying on a row.

| Rule | Text applied |
|---|---|
| X02-10 | Refuses an NFC-e with freight unless it is a home delivery (code 753). |
| YA03-10, YA03-20 | Refuse payments below the total, or above it without change (865, 866). |
| YA04-10 | Refuses card or Pix without the card group (391). |
| YA05-10, YA05-20 | An integrated payment needs the CNPJ of the institution and `cAut` (392). The CNPJ must have valid digits (437). |
| YA06-10 | The card brand must exist in the national table (443). |
| W60-10 | `vNFTot`, once informed, must equal the sum of the items. It starts on 2027-03-29 in homologation. These layouts omit it and stop in 2026 for the assessed form. |

The rate, class and legacy codes in the tests are invented. A passed schema or
signature check proves structure and arithmetic only.

## Checks

The Go tests read the totals back from the bytes. The pinned
[PL 010i v1.02](nfe-validation.md) accepts both layouts for both models with
one, three and twenty items and refuses each altered sample. The
[Java verifier](../../../scripts/fiscal_schemas/VerifyGoods.java) with
`--document` recalculates each sum, rate and payment without the serializer.
It also refuses correctly signed bytes whose sums do not match.

```sh
cd backend
go test -count=1 ./internal/modules/fiscalissuance/domain/goods
NFE_JAVA_VERIFY=1 NFE_XSD_ZIP="$NFE_XSD_ZIP" go test -count=1 -run 'Document|Frozen' ./internal/modules/fiscalissuance/adapters/nfe
```
