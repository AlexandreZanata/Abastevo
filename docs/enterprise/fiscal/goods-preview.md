# Restricted NF-e and NFC-e merchandise preview

**B-BR-FIS-031 / BUC-FIS-GOODS-PREVIEW.** A company operator may rehearse
the unsigned XML for an existing open merchandise draft in Sorriso, MT.
Reuse the private company read and establishment authority of the
[DPS preview](nfse-preview.md). Require both company-wide permissions, a
synthetic organization, a declared legal company and its establishment in
Sorriso (5107925). The registered company name must fit the XML
profile of 2–60 printable Latin-1 characters without surrounding
whitespace. The general legal registry allows a wider range. No pilot, machine grant, transmission, credentials, active QR,
document import, storage, number reservation, real tax assessment, actual
cash movement, entitlement or accounting effect. No sensitive logging,
URL data, browser storage, automatic submission or downloadable invoice.

## Scenario

The operator explicitly selects the scenario of the simulated date from the
[period table](#scenario-periods). This is a
rehearsal assumption, never a detected tax profile. Use only invented
inputs. The original scenario covers one local sale of ordinary national merchandise resold in person
to a final non-taxpayer, in Sorriso, no delivery, freight, discounts,
credit, withholding, ST, special sectors or other adjustments. Simulate a
single cash payment of the original gross amount independently of the
cash journal. Simulate CRT 1, CFOP 5102, CSOSN 102 and PIS/COFINS CST
49 with zero amounts. Exclude special goods, fuel and RTC detail. Do not
extrapolate that treatment to another transaction or year. Require NCM
present in the [MDIC snapshot](ncm.md), origin 0 and empty CEST. Refuse
NCM chapter 27. The operator must confirm the assumptions, review the
saved profile and acknowledge all pending legal checks.

Use environment 2, normal issue, local offset −04:00, only dates inside the
period table, no future time. Model 55 uses print type 1, the saved merchandise description
and an identified fictitious company buyer in Sorriso. Model 65 uses print
type 4 and the required first item test label. It omits the buyer only for
a simulated anonymous consumer without a request for identification, below
BRL 1,000, no delivery or credit. See the
[consumer rule](#consumer-on-model-65). Other cases require independent review.
For a [commercial draft](commercial.md#rehearsal), apply the
[Simples layout for several items](goods-document.md#rules) instead of
the single cash payment. Check the same product and jurisdiction rules for
each line, and the consumer limits against the final amount.
A draft with a [chosen party](parties.md#what-a-preview-compares) refuses a
different buyer.
Always check the [jurisdiction](sorriso-mt.md) and
[applicable dates](regulatory-calendar.md) separately.

### Scenario periods

**B-BR-FIS-100 / BUC-FIS-100.** Exactly one scenario covers each local civil
date at −04:00. Both ends are included. The date and the declared scenario
must agree. No scenario is derived, extended or replaced on the server.

| Scenario | From | Until | Basis |
|---|---|---|---|
| `SIMPLES_RESALE_CASH_2026` | 2026-01-01 | 2026-12-31 | The original rehearsal. Its XML bytes, digest and sealed journal record never change. |
| `SIMPLES_RESALE_CASH_2027_PRE_RTC` | 2027-01-01 | 2027-02-28 | [Joint Act 27](https://www.cgibs.gov.br/upload/arquivos/202612/23212123-ato-conjunto-rfb-cgibs-27pdf-261223-212048.pdf), art. 1 §1, starts the RTC document duty on 1 March 2027 for a Simples company outside the regular CBS/IBS regime. The [24 December instructions](https://www.gov.br/receitafederal/pt-br/assuntos/noticias/2026/dezembro/comunicado-conjunto-receita-federal-do-brasil-2013-rfb-e-comite-gestor-do-ibs-2013-cgibs) keep the previous procedure and the PIS and COFINS until 28 February. |

The second scenario assumes a company in Simples that did **not** choose the
regular CBS/IBS regime. The operator confirms this. It keeps CRT 1, CSOSN 102,
PIS and COFINS CST 49 with zero amounts and no RTC group. Neither source
approves these codes for a real company.

A date before 2026-01-01 or from 2027-03-01 on returns 422 with
`{field:"issued_at", code:"OUTSIDE_SCENARIO_PERIOD"}` before any other
check of the date. The treatment from March 2027 needs its own reviewed
scenario, with CST, cClassTrib and calculation evidence. A date in one period
with the scenario of the other returns 422 without a detail. The panel reads
the same limits. One test compares the two tables.

### Consumer on model 65

**B-BR-FIS-101 / BUC-FIS-101.** [Portaria SEFAZ-MT 177/2021](https://app1.sefaz.mt.gov.br/Sistema/Legislacao/legislacaotribut.nsf/b627c5d8a24d8a5003256730004d2e96/14a777e454d23f9f0425874b006641f7?OpenDocument=),
art. 8, II, "a", in force since 1 November 2021, requires the recipient on an
NFC-e whose total is BRL 1,000.00 or more. Its sole paragraph requires CPF or
CNPJ and leaves name and address optional. This state rule is stricter than
the national ceiling of BRL 10,000.

- Below 100,000 centavos the consumer may stay anonymous. A consumer who asks
  for identification gives CPF or CNPJ at any amount.
- From 100,000 centavos an identified consumer is required. An anonymous
  request returns 422 with `{field:"consumer_document", code:"REQUIRED_FROM_BRL_1000"}`.
- From 1,000,000 centavos the national rule also requires an address (MOC
  W16-60). This scenario has none and refuses the request.
- The optional request key `consumer_document` holds 11 digits (CPF) or 14
  characters (CNPJ, numeric or alphanumeric), without punctuation. Check
  digits must match. Refuse eleven equal digits and the issuer's own CNPJ (MOC
  E02-20). A bad document returns 422 with
  `{field:"consumer_document", code:"INVALID_DOCUMENT"}`. Null or an empty
  string is malformed. Omit the key for an anonymous consumer. Model 55
  refuses the key. The five `buyer_*` keys stay empty for model 65.
- The XML carries `dest` with the document, the homologation recipient label
  of MOC E04-20 and `indIEDest` 9. It carries no name, address or IE.
- The document is personal data. Use only invented numbers. Never log it,
  return it outside the XML, store it or place it in a URL.
- Home delivery needs identification and address at any amount. It stays
  outside this scenario.

The key belongs to the HTTP request alone, like the QR option. The sealed
model 55 record keeps its 24 declarations and has no field for it.

## Private API

POST `/v1/orgs/{org_id}/fiscal/drafts/goods-preview`. Require the following
24 keys. The only extra fields are `include_qr_preview`, `consumer_document`
and the commercial references below. Limit the whole JSON object to 8,192 bytes. No null, aliases,
duplicates or additional fields. All required fields are strings except the five
positive integers below. Preserve leading zeros.

- `draft_id`, `sale_id`, `legal_entity_id`, `establishment_id` are canonical
  UUIDs. `entity_revision`, `establishment_revision` and `product_revision`
  are positive safe integers. `sku` and `model` must match the saved
  merchandise draft and stock (model "55" or "65").
- `scenario` is a literal of the period table. `issued_at` is canonical RFC3339
  `YYYY-MM-DDTHH:MM:SS-04:00` inside its period. Integer `series` 1–889, integer `number`
  1–999999999. `numeric_code` is eight digits for the simulated cNF.
  Use `48261537` as an example. No generated or reserved numbers.
  Do not reuse the example as a production sequence.
- `issuer_ie` is a nine-digit simulated state registration, not all zero.
  `issuer_postal_code`, `issuer_street`, `issuer_number`, `issuer_district`
  describe the local establishment. Use eight digits other than all zeros
  for CEP, 2–60 printable Latin-1 characters for street and district,
  1–60 for the number. No surrounding whitespace. All address fields in
  the scenario use Sorriso and MT.
- `buyer_cnpj`, `buyer_postal_code`, `buyer_street`, `buyer_number`,
  `buyer_district` are mandatory for model 55 (valid numeric or alphanumeric
  CNPJ with check digits distinct from the issuer, same address constraints).
  For model 65 all five must be present as empty strings. Use
  `consumer_document` for an identified consumer.
- Never accept issuer identity or name, description, quantity, value or
  unit price from a request. Resolve under the company lock using
  [product and sale records](products.md) and the legal establishment.
  Missing or foreign sources return 404. Changed revisions return 409.
  Invalid input returns 422, malformed JSON 400, missing authority 403,
  missing proof 401. Reject other models, stale drafts and unsupported
  profiles without constructing an XML document.

For a [commercial draft](commercial.md#data-contract), send
`document_items` with exactly the ordered `sale_id`, `sku` and
`product_revision` of each line from `products/read`. Keep the first sale
as the top-level reference. A missing, extra or misplaced sale returns 404.
A changed declaration returns 409. A return against any line retires the
draft. A standalone sale never accepts these references.

Success is HTTP 200 with `Cache-Control: no-store`. A standalone sale returns exactly 19 keys.
Echo validated `draft_id`, `sale_id`, `legal_entity_id`, `establishment_id`,
`entity_revision`, `establishment_revision`, `product_revision`, `sku` and
`model`. Supply positive integer `quantity_milli` and `amount_centavos` from
the original sale plus `unit`. Supply `layout:"4.00"`, `environment:2`,
`issuance:"BLOCKED"`, `signed:false`, `reserved:false`, `xml` (unsigned
NFe root, infNFe and the optional supplement below) and `sha256` (lowercase hex of the exact UTF-8 XML).
A commercial sale adds `document` with the same lines and payments as
`draft.document`. Its top-level `amount_centavos` is the total after
discount and freight. The quantity and unit describe the first item.
No Signature. The full signed-document XSD cannot validate
this unsigned envelope as issued. Validate its mandatory content separately.

## NFC-e online QR rehearsal

**B-BR-FIS-048 / BUC-FIS-QR-PREVIEW.** The private company panel requests
`include_qr_preview:true` for model 65 only. A commercial model 65 requires
this flag. For a standalone sale, omission or false keeps the previous XML
and digest for either model. True with model 55 returns 422.
Reject null, strings, aliases, duplicates and supplied URLs. Keep the same
access checks and response fields. Deploy the API first. Never retry an
incompatible response by dropping the check.

In this mode, immediately after `</infNFe>` and before `</NFe>` require
exactly one `infNFeSupl` with these children in order. Both values are
absolute HTTPS URLs with the literal host `example.invalid`, lowercase
scheme and no port, credentials or fragment.

- `qrCode` has the literal path and query prefix `/qr?p=` followed by
  the same 44 characters used after `NFe` in the access key ID, then
  `|3|2`. Only normal issue, v3, environment 2. No CSC or hash parameters.
- `urlChave` has only the literal path `/consulta`.

These non-resolving test values are never state endpoints. Check the
whole XML digest and independently compare the exact supplement, including
the key. Do not render links or a scannable symbol. The only paper layout
is the [marked rehearsal](print-preview.md), which never shows these
addresses. In the isolated signing tests, XMLDSig references only `infNFe`. Pin the entire
supplement before Signature separately because XSD and that reference
alone cannot establish the intended host, key, presence or environment.
The private HTTP response stays unsigned.

The option belongs to the HTTP rehearsal alone. The
[model 55 journal](nfe-recovery.md) seals the 24 sale declarations as its v1
record and has no field for a presentation choice. Add a later preview option
to the request type, never to the sealed declarations. A test pins the record
bytes, the audit binding and the issuer key, so that an existing reservation
stays recoverable. The panel matches the ending with one anchored expression
and compares the captured key. It holds no address that could become a link.

## User experience

Offer the rehearsal only from the saved eligible product on its open
draft. Show the saved revision, sale and selected legal company. Clear
the XML on edits or context changes. Refuse a late response, invalid
digest, disagreement with the selected source, wrong environment, signing
or reservation flag. Compare the in-person final-consumer and direct-sale
indicators plus both zero PIS and COFINS groups against the declared test
scenario independently of the hash. Render the XML only as text beside the warning
**SEM VALOR FISCAL**. A conflict requires a fresh review. Do not accept
a fiscal classification from the schema or the MDIC lookup.

## Applicable references and release limits

The following notes were reviewed on 2026-12-29 in Mato Grosso. Check the
[SVRS editions and changes](official-sources.md) before any deployment.
These are independent of the [reviewed schema package](nfe-validation.md).
The scenario is designed to exercise a full sale, two different document
models and the private review path. It is not a tax recommendation.

| Source and field | Behavior in this rehearsal | Still required for issuance |
|---|---|---|
| [MOC layout](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/Leiaute.html), I10, I10a, I11, I14, I14a | Commercial and tax quantities use the same unit. Preserve the original monetary amount. Use three decimals for quantities, ten for BRL unit prices and two for totals. | Resolve taxable units, conversion evidence, partial deliveries, discounts and line allocation. |
| [MOC validation rules](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html), B03-10, B09, E04, E05, I04, I11, Q01, S01 and YA | Simulated normal issue with series 1–889. Reject repeated digits, cyclic ascending codes and cNF equal to nNF for both models. This conservatively extends B03-10 to 65. Use the homologation recipient label on 55, the homologation item label on 65. Test the original gross amount as one immediate payment. | Do not transmit historical simulations. Real issue timing, authorization windows, recipient, cash evidence, tax profile and payment rules must pass current jurisdiction checks. |
| [MOC overview](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/VisaoGeral.html), 2.2.6.2 and 2.2.8, [joint alphanumeric CNPJ note](https://www.nfe.fazenda.gov.br/portal/exibirArquivo.aspx?AspxAutoDetectCookieSupport=1&conteudo=5ZkvIZt10mQ%3D) | Use the establishment CNPJ, local issue month, model, series, simulated number, issue type 1 and cNF, then calculate the modulo-11 digit. | No sequence or valid instrument is established. Obtain an approved series policy, exclusive reservation and evidence of coverage for alphanumeric taxpayers. |
| [Ajuste SINIEF 19/16](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2016/AJ_019_16), clause four and [Sorriso admission](sorriso-mt.md) | Stop anonymous 65 rehearsal at exactly 100,000 centavos, the stricter [MT limit](#consumer-on-model-65), and every 65 rehearsal at 1,000,000 centavos. The user declares direct sale, no delivery and no credit. | Recheck the state limit, connected payments, credit, printed representation, QR revision and applicable CSC rules. A sale from BRL 10,000 or a delivery needs the address. |
| [DANFE NFC-e and QR manual](https://www.nfe.fazenda.gov.br/PORTAL/exibirArquivo.aspx?AspxAutoDetectCookieSupport=1&conteudo=Dw3K4SSf2zg%3D), v6.1 §4.4.1, MOC ZX01–03 | The panel rehearses online v3 using two inert addresses. | Confirm both current MT hosts by environment, version and test device. Separate online and offline procedures, sign as required and verify actual consultation. |

The [MT consultation guide](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74924341&s=74925807)
does not establish the two literal homologation addresses for this scenario.
Recheck the [DANFE procedure](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74924341&s=74925849)
and [state enrollment](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74924341&s=74925558)
separately. A CSC step in enrollment does not add CSC parameters to the
online v3 payload. The protocol service is a separate interface.

The direct-sale indicator is 0 by scenario. Do not infer universal
applicability from one edition of a validation rule. An absent CEST does
not prove that ST is inapplicable. The snapshot excludes chapter 27 but
cannot detect every special product. The operator must exclude these
independently. The nine-digit IE constraint only limits synthetic input.
It does not check an IE registry or its check digit.

PIS and COFINS CST 49 and zero simulated amounts are explicit test
assumptions. The choice exercises other-output groups, without claiming
that these are the correct codes for this company. Do not reuse this
branch from 1 March 2027 on. Review the [tax transitions](regulatory-calendar.md),
the Simples option for each period, CST/cClassTrib, credits, reductions,
IBS/CBS/IS, pricing, tax bases and compatible totals with independent
accounting vectors. The authority adapter must use its own approved
contract. Never forward this browser response to a signing or issuance
worker.

## Integer calculation

Let A be the sale's gross centavos and Q its quantity in thousandths.
The BRL unit value is 10A/Q. First divide 10A by Q. With remainder R,
the fractional part in units of 10⁻¹⁰ is the integer quotient of
(R × 10¹⁰ + floor(Q/2)) by Q. R is below Q and Q is at most 10⁹, so
the numerator fits unsigned 64-bit arithmetic. Reject an integral part
above eleven digits. Round half up once, never through a binary float.
Rounding the unit price contributes at most BRL 0.00005 to an extended
line at maximum quantity. The original centavos therefore survive. Do
not multiply a displayed two-decimal price to derive the invoice total.

## Repeatable checks

Set `NFE_XSD_ZIP` to a reviewed local copy of [PL 010i v1.02](nfe-validation.md)
outside the checkout. Run the following from the repository root. Omission
of this variable skips official package checks in Go. It is never evidence
of success. Never supply private taxpayer material.

```sh
export NFE_XSD_ZIP
cd backend
go test -count=1 -race ./internal/modules/fiscalissuance/domain/goods ./internal/modules/fiscalissuance/adapters/nfe ./internal/modules/fiscalissuance/adapters/http
go test -count=1 -run '^TestFiscalGoodsPreview' ./internal/platform/apicontract
go test -count=1 -tags=integration -race -run '^TestFiscal(GoodsPreview|PreviewPilotDatabaseFlag)' ./internal/modules/organization/adapters
```

The last command requires a disposable loopback database with the
[project prerequisites](../../../backend/README.md). Follow the
[company browser procedure](panel.md#buc-fis-web-10--rehearse-the-goods-xml)
with both official archives and a clock after the synthetic examples.
Only in the tests, append a structurally shaped XMLDSig placeholder before
the closing NFe tag. All infNFe bytes remain intact. Require xmllint code
3 for the untouched unsigned envelope, code 0 with the test scaffold,
then code 3 for each deliberate violation. No signature, trust chain or
QR validity can be inferred from these results. Do not print XML, a
document key or a source identifier in a failure report.
