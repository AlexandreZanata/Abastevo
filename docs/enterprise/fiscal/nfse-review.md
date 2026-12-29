# Private review of a service draft

**B-BR-FIS-024 / BUC-FIS-NFSE-REVIEW.** From a saved NFS-e draft,
an authorized member can compare an explicit service competence, declared
profile and places against the scope of the Sorriso beta. Use the same
private company read controls as the ledger. Resolve the open draft and
original SERVICE in the current organization inside a single transaction.
A missing, cross-organization, corrected or goods draft returns the same
404. Never rely on the client's current journal page, a submitted amount
or the age of a cursor. Return the recorded gross revenue once, even if
partially collected. The amount is neither a tax base nor net cash.

This is a synthetic, transient check. Never store submitted fields or
results in a business table, browser storage, analytics or logs. Do not
accept taxpayer numbers, buyer details, free text, tax rates, certificate
material or XML. Do not reserve a number, construct a DPS, choose an
endpoint, create a journal entry, generate a tax liability or call any
outside service. There is no grant for this action in the signed API.

## Contract

`POST /v1/orgs/{org_id}/fiscal/drafts/review` with `fiscal.ledger.manage`,
company proof, matching Origin and CSRF. No operation or revision field.
This read creates no billable machine request. Use exactly these inputs.

| Field | Meaning |
|---|---|
| `draft_id` | Canonical existing NFS-e draft UUID. |
| `competence` | Explicit civil day YYYY-MM-DD in 2000–2099 per the pinned DPS schema. Never infer it from a posting. |
| `regime` | `SIMPLES_ME_EPP`, `MEI`, `OTHER` or `UNKNOWN` at competence. |
| `provider_city` | Seven ASCII digits, declared establishment IBGE code. |
| `service_city` | Seven ASCII digits, declared place of performance in Brazil. |
| `service_code` | Six ASCII digits including leading zeros, proposed national ISS code. |

Reject all-zero codes. The digit checks only validate representation. They
cannot prove the existence or applicability of an IBGE or service code.
The [national service list](https://www.gov.br/nfse/pt-br/mei-e-demais-empresas/codigos-de-tributacao-nacional-nbs)
is a discovery aid. Verify the active annex, municipal mapping and effective
dates independently. For the national code see TSCodTribNac in the [restricted XSD](nfse-integration.md).
In the restricted 1.02 schema, dCompet uses TSData. Its year pattern
specifies 20xx. Check real Gregorian dates as well, including leap years.
Earlier liabilities require separate historical review.
Foreign services and mixed goods and labor require separate analysis.
Never treat the place of performance as the place of incidence.

## Schema evidence

Use the official archive with `NFSE_XSD_ZIP` and
`go test -count=1 -run '^TestOfficialRestrictedReviewXSD$' ./internal/modules/fiscalissuance/adapters/nfse`
from `backend/`. This exercise binds a synthetic competence, location, national
code, Simples profile and centavos to a test-only DPS. Issuer identity, signature
and other placeholder content cannot be used for transmission.

On 2026-12-28 the [offline test](../../../backend/internal/modules/fiscalissuance/adapters/nfse/review_test.go)
checked 19 synthetic structures with the pinned 1.02 package. Twelve failed
schema validation as expected. Seven passed, including three that the
[domain](../../../backend/internal/modules/fiscalissuance/domain/review/review.go)
rejects. Both all-zero codes passed the shape check. The month class
`[1,3-9]` in TSData also admitted `2026-0,-29` with the local XML validator.
Keep the independent calendar and code checks. Never modify the official
XSD or interpret structural success as government acceptance.

## Findings

On 200 return exactly the fields below. Keep **SEM VALOR FISCAL** visible
on every outcome. Discard results on input, session, organization, or draft
change. Recheck after a correction even when the old list remains visible.

- `draft_id` and `sale_id` identify the matched pair, `amount_centavos` is
  the numeric positive integer recorded by the ledger. `review_day` is
  today's date in America/Cuiaba on the database server.
- `issuance` is always `BLOCKED`. `findings` is an ordered array of
  unique codes. In order, add `OUTSIDE_SORRISO` if the provider city is
  different from 5107925, `OTHER_SERVICE_CITY` if the service city differs
  from the provider, `FUTURE_COMPETENCE` if competence follows the review
  day, then at most one profile finding.
- Use `REGIME_UNKNOWN`, `MEI_REVIEW` or `OTHER_REGIME` for the respective
  declared profiles. For SIMPLES_ME_EPP only, add `HISTORICAL_ROUTE` before
  2026-11-01. If none of the preceding findings applies, add
  `NATIONAL_REVIEW` for a potential national test case.
- Always append `VERIFY_CLASSIFICATION`, `VERIFY_TAX_RULES`,
  `VERIFY_CREDENTIALS`. Confirm the national and local codes, service
  description and recipient. Review incidence, deductions, retention and
  applicable taxes separately. Verify legal authority, enrollment,
  credentials and the current official contract before any future test.

## Basis and acceptance

Apply the [Sorriso evidence and exclusions](sorriso-mt.md) and the
[national competence guidance](https://www.gov.br/nfse/pt-br/noticias/nfs-e-informa-diretrizes-sobre-a-obrigatoriedade-da-emissao-da-nfs-e-nacional-para-optantes-do-simples-nacional).
These are prompts for professional review of ordinary services subject to
NFS-e. A jurisdiction or profile outside this exercise is not necessarily
legally prohibited. Revalidate the cutoff and classification before expanding
the beta. No finding certifies an issuer or a filing.

Test both sides of the cutoff, leap days, future dates, unknown and
noncandidate regimes, distinct places, altered IDs, injected fields,
correction, foreign organization and denial after loss of authority.
Confirm HTTPS browser and API behavior on synthetic fixtures only.

## Separate rehearsal

The optional [unsigned preview](nfse-preview.md) requires additional
legal access and its own explicit request. It repeats the source check
under lock and never trusts a review response supplied by a client.
