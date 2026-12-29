# Fiscal merchandise profiles

**B-BR-FIS-029 / BUC-FIS-PRODUCT.** A member with company-wide
`fiscal.ledger.manage` may inspect a stock SKU's current declared product
profile or inspect that profile next to an open 55/65 merchandise draft.
A fresh authenticated company write, entitlement and operation ID are
required for each declaration. Use private company transport, no machine
scope. Never import a private XML, infer a tax rate, compute liability,
reserve or issue a document. Never rewrite a sale, balance or draft.
Use synthetic merchandise while the beta is closed to real issuance.
Descriptions must not contain personal data. The four extra B-BR-EMP-51
fields are constrained commercial identifiers and classifications of
synthetic goods (NCM, origin code, CEST and GTIN). None accepts a document
attachment or personal identifier as its purpose. Existing pilot consent,
body checks and limits on personal data still apply.

The unit comes from the current inventory, the sale quantity and original
gross revenue from the linked journal. A reversal, return, foreign ID or
service draft cannot be used for a goods check. A product profile is
company-wide and append-only by SKU. Do not copy a current declaration
into historical invoices. A later change can only affect the proposal
shown for review. The introduction of a product profile cannot implicitly
approve any establishment, operation, date or customer classification.

## Private contract

POST under `/v1/orgs/{org_id}/fiscal/`. Use a canonical JSON object at
most 8192 bytes including outer whitespace. No nulls or extra keys.
All responses use 200 and no-store on success.

- `products/read` takes exactly `{"sku":"FILTRO-01"}` or exactly
  `{"draft_id":"7b0e2a54-0000-4000-8000-000000002301"}`.
  Resolve a current stock SKU or open SALE draft respectively under
  the organization lock. Return 404 for missing or foreign sources.
- Return exactly `sku`, `unit`, `revision`, `status` and `issuance`,
  conditionally `profile`, `ncm_reference` and `draft`. SKU uses the ledger's 1–40 canonical
  uppercase code. Unit is UN, KG, L or M. Revision is a safe integer.
  When missing, the declaration has revision 0, status `MISSING` and
  no profile. Otherwise use a positive revision, status `DECLARED` and
  a profile with its NCM lookup. Always use `issuance:"BLOCKED"`. Only a draft lookup returns
  `draft` with `draft_id`, `sale_id`, `model` ("55" or "65"),
  `quantity_milli` and `amount_centavos`, both positive integers.
- `products/save` takes exactly `schema_version` (1), `operation_id`
  (canonical UUID), `sku`, `expected_revision` (0 for the initial
  declaration, otherwise the observed profile revision), and `profile`.
  Return the standard `operation_id` and `replayed` receipt. An identical
  retry recovers the first result. Changed payload with the same operation
  ID or a stale version conflicts. Reject an unknown SKU. Changes to stock
  alone do not change this revision. Serialize concurrent writes per company.
- A `profile` contains exactly five strings. `description` is 1–120 printable
  Latin-1 characters without surrounding whitespace. `ncm` is eight ASCII
  digits except all zeros. `origin` is one digit 0–8. `gtin` is the literal
  `SEM GTIN` for explicitly declared absence or 8, 12, 13 or 14 nonzero
  digits with valid GS1 check digit (leading zeros allowed). `cest` is
  empty if not supplied or seven digits other than all zeros. Absence
  of CEST does not establish an exemption.
- As in the ledger, refuse malformed representations (400), invalid
  values (422), missing permission (403), unauthenticated access (401)
  and conflicts (409). No tax calculation, confirmed classification or
  authorization is implied by DECLARED.

The UI starts from stock or a goods draft. Preserve leading zeros. Display
the exact review basis, original value and quantity for the draft. Make
the pending classification and blocked issuance explicit. Save only after
reviewing the fields. Preserve the exact request on uncertain delivery,
require a fresh read on conflict, reject stale responses and clear
private fields on close, authority loss or company switch.

## BUC-FIS-NCM-02 — Check the current declaration against a dated publication

For a declared profile only, return an additional required top-level
`ncm_reference` object with exactly `edition` ("2026-12-10", MDIC
publication date) and `listed` (boolean). Never accept these values in
a command. Compare the eight digits exactly against the checked-in
[Annex I identifiers](ncm.md) on each read. Keep only the sorted
numerical codes, no rates, descriptions, software or spreadsheet.
A change of source version requires review. Reject a corrupt reference
as unavailable. An absent code remains a declaration requiring review.
It may be corrected without losing the original version. Do not rewrite
older declarations or block their recovery. No external dependency
inside a transaction.

Show the result and edition alongside the saved NCM only, never next to
an unsaved edit. A positive lookup means membership on this list alone.
Show an absent code as requiring review. Both outcomes keep issuance
blocked. No conclusion about an operation, goods, rate or period follows.
The check does not affect the recorded operation digest or grant access.

## Source boundaries and reproduction

Use the [national origin table, NT 2013.006 p. 4](https://www.nfe.fazenda.gov.br/PORTal/exibirArquivo.aspx?AspxAutoDetectCookieSupport=1&conteudo=slmjSi5sbdk%3D#page=4)
as label guidance. Check later rules before each release. The
[SVRS package](nfe-validation.md) is the structural reference for these
tests. The beta supports an eight-digit merchandise NCM only. It excludes
exceptional two-digit representations, blank GTIN and implicit defaults.
Check GTIN ownership and registry, current CEST/ST and actual units
independently. Commercial and tax units coincide in the synthetic browser
test only. No GTIN check digit establishes registry membership.

To reproduce the immutable lookup, use the [verified workbook](ncm.md)
outside the checkout. From the repository root, run the following with
the local path stored in `MDIC_XLSX`.

```sh
set -o pipefail
python3 -B scripts/fiscal_ncm/verify.py --archive "$MDIC_XLSX" --extract | cmp - backend/internal/modules/fiscalissuance/adapters/ncm/codes.txt
```

The index contains only the numerical identifiers of the official act
in ascending order, one per line. Never package the spreadsheet, rates
or descriptions with this application. Verify the digest before lookup.
Check every position and absent codes in the adapter tests. Lookup uses
binary search without an external call or per-request table copy.

## Checks

- The [HTTP tests](../../../backend/internal/modules/organization/adapters/fiscal_products_integration_test.go)
  cover the first and later revisions, exact replays, a reused operation ID,
  a stale revision, both goods models, a listed and an absent NCM, a missing
  proof or permission, another company and an old session. Two simultaneous
  first declarations must give one acceptance and one conflict. Concurrent
  retries of one operation must add one revision and one audit event.
- The [Chrome exercise](panel.md#buc-fis-web-09--review-goods-in-inventory-or-a-draft)
  puts the declaration saved in the browser into one synthetic fixture per
  goods model. Both must pass the pinned schema. An invalid NCM length,
  origin, GTIN length or description length must fail it. An unlisted
  eight-digit code can pass the XML shape check and still needs a review.
- These fixtures do not implement NF-e or NFC-e transmission, signature, QR
  generation or a valid key.
- The [restore drill](operations.md#restore-drill) records no declaration.
  Before relying on a backup, restore linked declarations to another empty
  database and compare their rows, audit events, forced row security and the
  GTIN function.
