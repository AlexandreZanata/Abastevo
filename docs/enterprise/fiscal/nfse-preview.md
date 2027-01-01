# Preparing a private, unsigned DPS preview

**B-BR-FIS-027 / BUC-FIS-DPS-PREVIEW.** A member with both
`fiscal.ledger.manage` and `org.legal_entity.manage` at company scope may
preview a synthetic service after [review](nfse-review.md). Explicitly
confirm the [restricted profile](nfse-signing.md). Use the establishment
CNPJ and the full original revenue from the current company records.
A partial collection never changes the service value. This action does
not sign, submit, reserve, store, bill, determine tax or modify a ledger.
There is no machine grant, pilot or production access. Use invented data
only. A declared company does not prove registration or accreditation.
A draft with a [chosen party](parties.md#what-a-preview-compares) refuses a
different buyer.

## Contract

The table describes the ordinary profile. A buyer with CPF, a buyer in another
city, withheld ISS and a discount use [one more profile](nfse-variants.md).

`POST /v1/orgs/{org_id}/fiscal/drafts/preview` is a private company read
with ordinary session, Origin and CSRF checks. Use exactly these JSON
keys, all required, at most 8192 bytes. Use strings unless indicated.
No nulls, credentials, keys, XML, URLs, amount or provider CNPJ fields.

| Inputs | Rule |
|---|---|
| `draft_id`, `sale_id` | Canonical UUIDs of the open NFSE draft and its original SERVICE. |
| `legal_entity_id`, `establishment_id` | Canonical UUIDs of a DECLARED synthetic COMPANY and its establishment. |
| `entity_revision`, `establishment_revision` | Positive integers matching the selected records. |
| `competence`, `regime`, `provider_city`, `service_city`, `service_code` | Same as review, only NATIONAL_REVIEW, SIMPLES_ME_EPP, competence from 2026-11-01. Exclude codes starting with 99. |
| `issue_city`, `buyer_city` | All four city codes and the establishment municipality must be 5107925. |
| `profile` | DOMESTIC_B2B_SIMPLIFIED, ordinary taxable service, Simples including ISS, no special regime or withholding, corporate buyer is recipient. |
| `issued_at` | Simulated instant YYYY-MM-DDTHH:mm:ss-04:00, on or after competence, at most the database clock. |
| `series`, `number` | Integers 1–49999 and 1–999999999999999, simulation only. |
| `provider_im`, `municipal_code` | Registration up to 15 characters and three digits respectively. Empty string if absent. |
| `description`, `simples_basis_points` | 1–2000 characters and an explicit integer 0–9999, including zero. |
| `buyer_cnpj`, `buyer_name` | Valid normalized uppercase 14-character corporate identifier different from the establishment and a 1–300 character name. |
| `buyer_postal_code`, `buyer_street`, `buyer_number`, `buyer_district` | Eight digits, then 1–255, 1–60 and 1–60 printable Latin-1 characters respectively. |
| `nbs`, `operation`, `cst`, `classification` | Nine, six, three and six digits respectively. Use empty strings if absent. The four travel together, so none is accepted alone. CST matches the classification prefix. Require all four for competence from 2027-03-01 in this rehearsal. See [the window](#rtc-window). |

Use printable single-line text without outer spaces. Numeric codes cannot
be all zeros except CST. The beta models a narrow rehearsal. Digit checks
do not attest that a value exists, applies to the transaction or satisfies
current law. Preserve [the unresolved RTC timing review](nfse-integration.md).

### RTC window

**B-BR-FIS-104 / BUC-FIS-104.** This profile is a Simples company **outside**
the regular CBS/IBS regime. The operator confirms that. Up to competence
2027-02-28 the RTC group is optional, all four codes or none. From
2027-03-01 it is required.

The NBS counts as one of the four: alone, it is an incomplete group and is
refused. The refusal names every code that is missing and never a value. The
server answers 422 with `REQUIRED` for each of `nbs`, `operation`, `cst` and
`classification` that is empty, and the panel says it with the names of the
form before it sends anything.

[Joint Act 27](https://www.cgibs.gov.br/upload/arquivos/202612/23212123-ato-conjunto-rfb-cgibs-27pdf-261223-212048.pdf),
of 22 December 2026, art. 1 §1, sets 1 March 2027 for Simples taxpayers who
did not choose the regular regime. The restricted Annex I of 10 December 2026
is older and disagrees. Rule E0855 points to 1 October 2026 and layout cell
I367 to 2027. The published act decides this rehearsal. The service may still
refuse a real DPS without the group.

For a competence in January or February 2027 the panel shows this conflict
as a warning beside the four codes, before and after they are filled. The
warning never blocks the rehearsal and is no tax opinion. The answer keeps
its 15 keys.

Recheck both permissions, the active synthetic organization, legal entity,
establishment and draft inside one transaction. Refuse missing permission
or pilot (403), absent or unrelated records including closed, revoked or
wrong-kind sources (404), stale revisions (409), malformed or out-of-profile
input (standard company validation errors). Do not reveal private content
on failure. Never cache or log inputs or outputs. Clear the preview when
the user edits the source, closes the panel or loses authority.

Return 200 with exactly `draft_id`, `sale_id`, `legal_entity_id`,
`entity_revision`, `establishment_id`, `establishment_revision`,
`amount_centavos` (integer), `review_day` (YYYY-MM-DD in America/Cuiaba),
`issuance` ("BLOCKED"), `signed` (false), `reserved` (false), `layout`
("1.02"), `environment` (integer 2), `xml` (unsigned UTF-8 DPS) and
`sha256` (lowercase hexadecimal digest of its exact UTF-8 bytes).
Display it as inert text with SEM VALOR FISCAL. A digest checks transport
consistency only. XSD verification in the test suite is separate from
runtime preparation, signature validation and government acceptance.
The panel can arrange the checked XML as a [marked DANFSe rehearsal](print-preview.md).

## Checks

The [browser test](../../../business-web/tests/fiscal_review.py) uses a
disposable PostGIS database, local HTTPS, Chrome and a synthetic owner.
Reproduce it using the [panel instructions](panel.md#private-transport).
Supply the restricted archive pinned in [the validator](../../../backend/internal/modules/fiscalissuance/adapters/nfse/official_test.go).
The exact unsigned response for a BRL 165.00 service after a BRL 55.00
collection must pass the 1.02 schema, and the same document with version
1.01 must fail. In this schema the signature on TCDPS has `minOccurs=0`.
A pass cannot establish signature compliance or an authorization to issue.
No government endpoint receives a request.

[Private HTTP tests](../../../backend/internal/modules/organization/adapters/fiscal_preview_integration_test.go)
check both authorizations, organization isolation, updated and revoked
registrations, pilot refusal, the gross amount and a competing root lock.
The gateway must accept an 8192-byte body and reject 8193 bytes, counting
whitespace without using Content-Length. The [contract test](../../../backend/internal/platform/apicontract/fiscal_test.go)
rebuilds the response example from the supplied snapshot. The [panel tests](../../../business-web/tests/fiscalpreview.test.mjs)
cover dropped replies during returns and reversals. The company clears
the matching preview before attempting the correction, even when the
server response is lost. The client retries the same business operation.
