# National NFS-e restricted integration

**B-BR-FIS-NFS-001 · proposed restricted route.** Only a private worker with
a current mandate for one establishment may submit a prevalidated, signed
DPS to Sefin Nacional in restricted production. This profile covers regular
provider issuance with a CNPJ, layout 1.02, `tpAmb=2`, `tpEmit=1`,
`finNFSe=0`, no substitution. It accepts a generated national NFS-e with
`ambGer=2`, `tpEmis=1` and `cStat=100`. Use [route admission](implementation.md#route-admission)
for other issuers, MEI, special situations, municipalities and environments.
Keep production, customer uploads, event submission and public API access to
this adapter disabled. A subscription grants no signing authority.

**BUC-FIS-NFS-01 · submit and recover.** The caller binds the certificate,
validator, signed bytes, original operation, environment, establishment and
reserved number in one private job. Persist that job before dispatch.

1. Validate the exact signed bytes and send once. A timeout, unknown status,
   duplicate identity (E0014), opaque rejection or inconsistent response
   leaves the original operation pending reconciliation.
2. Recover the key through the DPS identifier. Fetch the generated document
   by that key. Missing records, a denied request or exhausted retry budget
   never authorize a new submission. Escalate unresolved jobs for review.
3. Check the authority signature, schema, embedded DPS, key and issuer before
   recording a restricted result. Archive immutable bytes and processing
   evidence privately. Keep access keys, identifiers, XML, URLs and authority
   text out of logs. Never mark a production invoice paid or issued from this
   route.

## Official inputs checked on 2026-12-28

The [API directory](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/apis-prod-restrita-e-producao)
lists [restricted Sefin](https://sefin.producaorestrita.nfse.gov.br/API/SefinNacional/docs/index).
The [NT 009 release notice](https://www.gov.br/nfse/pt-br/noticias/releases-1-2-e-3-em-producao)
and [production catalog](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual)
list parallel production endpoints for [1.01](https://sefin.nfse.gov.br/SefinNacional/docs/index)
and [1.02](https://sefin.nfse.gov.br/v2/docs/index). Neither is a fallback.
Check the [restricted catalog](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita)
before updating any pin. A new publication requires a reviewed diff and
separate acceptance for the intended route.

| Resource | Scope | Observed SHA-256 |
|---|---|---|
| [Taxpayer API manual](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual/manual-contribuintes-emissor-publico-api-snnfse-v1.0-20250317.pdf/@@download/file) | Sections 1.3 and 1.4, submit, query and certificate actor restrictions | `ac2f36e34ff565cc36d67c5d67415c33cc09f27b2dea006e8da9bcd2ddce5581` |
| [Restricted XSD](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/esquemas-xsd-producao-restrita-20261208.zip/@@download/file) | DPS, NFSe, types and signature schema, 1.02 | `1674752917cda3f7d7ba318c4550e2dd9a1c5af93009680f24f42616db4529e3` |
| [Restricted Annex I](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/anexo_i-sefin_adn-dps_nfse-snnfse_prodrest-v1-02-20261210.xlsx/@@download/file) | RN_RECEP_DPS, layout and RN DPS_NFS-e 1.02, including item numbers 158–159 and 685–694 (worksheet rows 161–162 and 688–697) | `8cfdca673129cba16ec570a6cc87a13251b367f14947f7e6c11e6f82ca068f6a` |
| [Restricted Annex II](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/anexo_ii-sefin_adn-pedregevt_evt-snnfse_prodrest-v1-02-20261208.xlsx/@@download/file) | Event and registration request layouts and validation tables, 1.02 | `134e0cc3a449c7b74b7148148d8a25345d81d7b419146faaf5269332a88ca37c` |


## Adapter contract

[Go implementation](../../../backend/internal/modules/fiscalissuance/adapters/nfse)
uses Go standard libraries. Construct a separate client per credential and
operation policy. Close and discard it on rotation or revocation. The caller
owns authorization before any key lookup, including revalidation of access
during recovery. It must enforce cross-worker uniqueness, cancellation,
deadlines, backoff, rate limits and durable evidence.

| Method | Restricted wire operation | Required correlation |
|---|---|---|
| `Submit` | One `POST /nfse` with `dpsXmlGZipB64`, expecting HTTP 201 | Matching DPS ID, generated access key and embedded declaration |
| `Reconcile` | `GET /dps/{id}` with 42 positions after the DPS prefix, then `GET /nfse/{chaveAcesso}` | Matching declaration and retrieved key. A HEAD result cannot identify an invoice. |
| `Lookup` | `GET /nfse/{chaveAcesso}` with a 50-character 1.02 key, expecting HTTP 200 | Exact key, issuer, embedded DPS and validator approval |

The 45-character XML identifier includes the DPS prefix. The profile accepts
alphanumeric CNPJ positions and own-software series 00001–49999 (Annex I,
row 158). Application XML and envelopes have local limits of 1 MiB and
2 MiB. The XML projection checks identifiers, routing fields and reference
targets. It compares the entire original and returned signed `DPS` elements by SHA-256
during submission and recovery. A serialization change requires review.
The adapter rejects redirects, implicit proxies, layered content compression,
duplicate JSON fields, unrecognized schemas and multi-member gzip.

`ErrInvalid` means local admission failed. `ErrRejected` requires a
correlated validation rejection from a narrow Annex I allowlist.
`ErrUncertain` and `ErrNotFound` never release the reservation. The restricted
result returns XML, IDs, processing time and bounded alert codes. Correlated
validation failures expose a typed `Rejection` with reviewed codes and time.
Add private storage for these facts before a customer pilot. Free-form
authority messages never cross the adapter boundary.

**Open gates.** The mandatory `Validator` port has no live trust implementation
here. Supply audited XSD, XMLDSig and ICP-Brasil chain, identity, delegation,
revocation, key digit, time and effective rule validation. Validate exact signed
nodes and defend against wrapping, external entity and external signature
reference resolution. The mTLS constructor checks local key consistency and
validity only. No certificate was used with Sefin. Unauthenticated access to
the restricted Swagger page yielded no usable response. Treat HTTP envelopes,
path rendering and status assumptions as pending an authorized contract check,
then exercise the complete restricted workflow with a designated taxpayer.

## Repeatable checks

From `backend/`, use a locally reviewed restricted archive from the link
above and a **separate authorized** Swagger 2 JSON export from the restricted
docs. Keep both outside Git. Omit the export command until it is available.

```sh
pkg=./internal/modules/fiscalissuance/adapters/nfse
go vet "$pkg"
go test -race -count=1 "$pkg"
NFSE_XSD_ZIP=/private/restricted-20261208.zip go test -count=1 -v -run '^TestOfficialRestricted(Cancellation|Review)?XSD$' "$pkg"
NFSE_SWAGGER_JSON=/private/restricted-swagger.json go test -count=1 -v -run '^TestOfficialRestrictedOpenAPI$' "$pkg"
```

The archive check verifies the pinned hash before opening the eight required
files. It runs local `xmllint` with network and catalogs disabled. On
2026-12-28 both synthetic 1.02 fixtures passed and both 1.01 controls failed
as expected. See the [service field probes](nfse-review.md#schema-evidence) and [cancellation checks](nfse-cancellation.md). The original placeholder signatures have no cryptographic value.
[Signed local rehearsals](nfse-signing.md) independently verify a provider
signature with synthetic keys. The isolated
mTLS tests use ephemeral keys and a loopback server. The Swagger check
compares the restricted host, base path, operations and key payload fields.
It was unavailable during this check. Ordinary test runs skip each optional
artifact test when its variable is absent.

## Offline technical rule index

**B-BR-FIS-NFS-003 / BUC-FIS-NFS-03.** Generate an agent-readable local
index of physical error-code cells in the two pinned restricted 1.02
annexes. Accept both exact reviewed files together. Check their byte
counts and SHA-256 before opening either workbook. Inspect only the
relevant ZIP parts as XML. Do not run formulas, follow workbook references,
extract paths, fetch URLs or import these markers into a live decision.
Include the source sheet and cell, code, physical classification markers
and relevant merge ranges. Never replace an individual stored code with
the value an application displays for a merged region. Keep repeated codes,
ambiguous effects and blank execution markers visible for human review.

This index is a navigation aid. An error string by itself never proves a
rejection, safe retry, cancellation, authorization or applicability. The
[wire adapter](../../../backend/internal/modules/fiscalissuance/adapters/nfse/wire.go)
keeps its own reviewed checks. The [cancellation exercise](nfse-cancellation.md)
has no live path.

Run the [extractor](../../../scripts/fiscal_contract/restricted.py) against
a private directory containing the two unmodified official XLSX files
named in the links for Restricted Annex I and II above. Name each download
with its original `.xlsx` basename, excluding the download suffix. Keep
the reviewed inputs together. From the repository root run

```sh
NFSE_ANNEX_DIR="$NFSE_ANNEX_DIR" python3 -B -m unittest discover -s scripts/fiscal_contract -p test_restricted.py
python3 -B scripts/fiscal_contract/restricted.py --directory "$NFSE_ANNEX_DIR" > "$out/restricted-rules.json"
```

The program reads no other workbook, resolves the four reviewed worksheet
parts by internal relationship, rejects external targets and never evaluates
the formula serials in column A. Identify an occurrence by SHA-256, sheet
name and physical cell address. Always open the matching annex for the rule
wording, explanatory notes, execution conditions and applicable period.
Preserve the surrounding cells when reading a merged area.

| Worksheet | Physical code column | Indexed cells | Distinct codes | Marker columns |
| --- | --- | ---: | ---: | --- |
| RN_RECEP_DPS | F | 13 | 13 | None |
| RN DPS_NFS-e 1.02 | H | 495 | 494 | N through S |
| RN_RECEP_PED.REG.EVENTO | F | 13 | 13 | None |
| RN EVENTO_PED.REG.EVENTO | H | 63 | 61 | K through N |

The 2026-12-28 (MT) extraction observed 584 cells and 554 distinct codes.
The literal values `V`, `X`, `-` and a missing marker are separate
observations. Inspect the relevant worksheet header. Do not assign a
default to silence. In the DPS rules K through M are hidden. N concerns
provider-issued DPS. Its 471 V, 15 X, one dash and eight blanks cannot be
applied as a single list of enforced rules. The index deliberately does
not generate XPath, tax decisions or enforcement dates from field labels.

- In Annex I, `E0653` occurs in H290 and H562 for different fields. G582
  reports an atypical effect for `E0677`. Escalate that row for review.
- H644:H645 displays one merged region but stores both `E0949` and
  `E0954`. They have separate records with `conflicting_codes=true`.
  H162:H163 carries one duplicate-identity code `E0014` across two fields.
  The adapter must keep the original submission pending reconciliation.
- In Annex II, `E0812` has occurrences at H27 and H114, and `E0815` at
  H29 and H115. Never choose the first match as a remedy. Check the
  event, signer and original mandate.

The extraction covers four technical tables only. Other tabs, laws,
jurisdictional conditions, release schedules and authenticated authority
behavior require separate review. A changed publication must fail the
check and be reviewed before changing the source catalog or pins.
