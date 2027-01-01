# Sorriso NF-e and NFC-e restricted SOAP reads

**B-BR-FIS-MT-001.** Restrict each client to one authorized establishment in
Sorriso (5107925), UF MT (51), model 55 or 65, environment 2, normal issue
and one credential. Require independently reviewed, locally supplied WSDL
and private authorization before each SOAP call. Public callers, production,
contingency, transmission of invoices and event registration are excluded.
The offline rules for [events, disposal and signature trust](nfe-events.md)
are separate and unsupported for use.

**BUC-FIS-MT-01.** A private worker checks service availability or recovers
an existing authorization by the original access key and signed document
digest. Require a consistent protocol for the authorized state. A timeout,
unknown response, duplicate field, mismatched binding, cancellation, missing
protocol or 217 never releases the original number or triggers another
submission. Keep unresolved facts for manual reconciliation.

## Official contracts checked on 2026-12-28 in MT

The [NF-e directory](https://dfe-portal.svrs.rs.gov.br/Nfe/Servicos) and
[NFC-e directory](https://dfe-portal.svrs.rs.gov.br/Nfce/Servicos) list these
4.00 restricted endpoints. The [national 4.00 standardization note](https://www.nfe.fazenda.gov.br/portal/exibirArquivo.aspx?AspxAutoDetectCookieSupport=1&conteudo=FqiYXBVYKrc%3D)
defines the operation names and message parameters.

| Model | Service status | Authorization lookup |
|---|---|---|
| 55 | [NfeStatusServico4](https://homologacao.sefaz.mt.gov.br/nfews/v2/services/NfeStatusServico4?wsdl) | [NfeConsulta4](https://homologacao.sefaz.mt.gov.br/nfews/v2/services/NfeConsulta4?wsdl) |
| 65 | [NfeStatusServico4](https://homologacao.sefaz.mt.gov.br/nfcews/services/NfeStatusServico4?wsdl) | [NfeConsulta4](https://homologacao.sefaz.mt.gov.br/nfcews/services/NfeConsulta4?wsdl) |

The [official ITI root directory](https://www.gov.br/iti/pt-br/assuntos/repositorio/repositorio-ac-raiz)
lists the [v10 SSL root](https://acraiz.icpbrasil.gov.br/credenciadas/RAIZ/ICP-Brasilv10.crt).
Its DER SHA-256 was `6e0bff069a26994c15de2c4888cc54af84882e5495b7fbf66be9ccffec7489f6`.
A public WSDL request with isolated ITI root trust and no client credential
ended in TLS handshake failure at all six status, lookup and authorization
URLs. No SOAP request was sent to MT. No state-specific binding or
authorization behavior is certified. The adapter has no deployed approval
provider. Keep writes disabled until a separate authenticated contract check,
taxpayer approval and restricted acceptance exercise.

## Read contract

[Private Go adapter](../../../backend/internal/modules/fiscalissuance/adapters/nfe)
uses the Go standard library. Inject a separate restricted client per
credential and approved establishment. Close and discard it on revocation,
rotation or mandate changes. No public route or billing event may construct
a client. The two read methods use SOAP 1.2 over authenticated HTTPS POST
without redirects, environment proxies or automatic resubmission.

| Method | Message under `nfeDadosMsg` | Required result under `nfeResultMsg` |
|---|---|---|
| `Status` | [NFeStatusServico4](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeStatusServico.html), `nfeStatusServicoNF`, `consStatServ`, `STATUS` | `retConsStatServ` with matching restricted MT identity and 107. Codes 108 and 109 mean unavailable. |
| `Reconcile` | [NFeConsultaProtocolo4](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeConsultaProtocolo.html), `nfeConsultaNF`, `consSitNFe`, `CONSULTAR` | `retConsSitNFe` with one matching `protNFe/infProt` carrying an [authorized code](#authorized-codes-and-alerts). Retain evidence privately after independent validation. |

The access key must have 44 positions, state 51, valid month, expected
issuer and model, normal issue type and a consistent check digit. This key
does not encode the issuing municipality. Verify Sorriso, the mandate,
the operation and the original signed document before any inquiry. Supply
the base64 digest of the exact stored XMLDSig reference. This profile checks
the 20-byte digest representation for the reviewed layout. It performs no
signing. Require the same key inside and outside the protocol, environment
2, a 15- or 17-digit protocol number, receipt timestamp and matching digest.

The [009q inquiry schemas](https://dfe-portal.svrs.rs.gov.br/NFE/DownloadArquivoEstatico/?sistema=NFE&tipoArquivo=2&nomeArquivo=PL_009q_NT2025_001_v1.00.zip)
include `leiauteConsSitNFe_v4.00.xsd` and
`leiauteConsStatServ_v4.00.xsd`. Both specify `dhRecbto` where the
online MOC tables display `dhRecebto`. The observed ZIP SHA-256 was
`82a26d04a778fc214bf8c6c6e5c65ea577721e32ed5efa9a11a80098b8f9802f`.
This is historical field evidence. The [010i document package](nfe-validation.md)
contains the current protocol definition but lacks these inquiry schemas.
Review the effective package composition before approving any contracts.

The strict parser limits responses to 1 MiB and rejects SOAP faults,
duplicate fields, namespace mismatches, wrong versions and alternate
wrappers. A 217 without a protocol gives `ErrNotFound`. Timeouts, events,
cancellation, every status outside the [authorized set](#authorized-codes-and-alerts),
contradictory replies or a failed validation leave the result uncertain. Never automatically reissue
from either outcome. Never log raw XML, key, digest, certificate details or
authority messages.

## Correlate an inquiry before retaining proof

**B-BR-FIS-046 / BUC-FIS-MT-PROTOCOL.** On a synthetic restricted
inquiry, require the same ordered `infProt` success profile in the
model 55 and 65 readers and the model 55 archive. Check `tpAmb`,
`verAplic`, `chNFe`, `dhRecbto`, `nProt`, `digVal`, `cStat` and
`xMotivo` in sequence, then only the bounded
[alert group](#authorized-codes-and-alerts). Enforce the outer success order already required
by the archive, including the queried key immediately before `protNFe`
for inquiries. Reject misplaced, missing or additional protocol
fields before returning evidence. A mismatch gives `ErrUncertain`
with no retained bytes, timestamp or number. Never dispatch a replacement
from that result. Preserve status handling and a 217 without a protocol.

This local profile is intentionally narrow. In the
[reviewed 010i package](nfe-validation.md#official-snapshot),
`TProtNFe` uses a sequence and allows omission of some fields for other
outcomes. Its message group is part of our success profile since B-BR-FIS-102.
Passing these checks still requires the independent response validator.
The [MOC inquiry table](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeConsultaProtocolo.html)
describes the enclosing reply. The tests below make no claim that a
document schema validates the SOAP envelope or the full inquiry response.

For both synthetic models, sign the sample in memory and use the exact
`protNFe` bytes extracted from the local SOAP response in a temporary
`TNfeProc` validation fixture. The original must validate. Interchanging
only `nProt` and `digVal` must fail the layout check. A different
well-formed digest must pass the layout and fail correlation. Exercise
both refusals through the local mutual TLS client. See the
[offline schema tests](nfe-validation.md#official-snapshot). No key,
private XML, real WSDL, transmission or authorization is produced by
these fixtures for use outside the test process.

## Authorized codes and alerts

**B-BR-FIS-102 / BUC-FIS-102.** Three `infProt/cStat` codes authorize the
document. Every other code, known or new, stays uncertain.

| Code | Meaning | Source |
|---|---|---|
| 100 | Authorized | [MOC rules](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html), B09-20 |
| 150 | Authorized, received outside the term (B09-20) or late contingency (B09-40) | Same MOC table |
| 120 | Authorized with alerts. A late document with alerts also returns 120 | NT 2026.002 §2. The [Paraná history](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/HistoricoDeImpla.html) confirms test on 2026-09-01 and production on 2026-10-05. The text of §2 was read in a **third-party copy of v1.00**. The official file (v1.11) could not be opened, so its wording is UNCONFIRMED |

After the eight fixed fields accept zero to five ordered pairs `cMsg` (1–4
digits) and `xMsg` (1–255 characters). `TProtNFe` of the pinned
[PL_010i v1.02](nfe-validation.md#official-snapshot) sets these bounds. A
lone, reversed, sixth or malformed item leaves the reply uncertain. The same
profile applies to the send and to the lookup.

On the send the outer code is 104. On the lookup the outer code is 100 or
equals the inner code. The public tables do not state which one MT sends for
120 and 150, so both are read and every other pair stays uncertain.

Keep the exact code and messages. The version 1 receipt already holds the
whole SOAP reply and `nfeProc`, so its layout does not change and evidence
stored earlier opens as before. `Protocol` exposes the code and the alerts to
private code only. An alert is a fact for review. It never changes a sale, a
stock movement or a price. A denied or cancelled document never enters this set.

**B-BR-FIS-103 / BUC-FIS-103.** The issue time may be at most **five minutes**
later than the receipt time. MOC rule B09-10 (models 55 and 65, rejection 703)
gives this figure for the difference between the two clocks. Accept exactly
five minutes and refuse one second more, on send and lookup. No tolerance
applies between the receipt and the processing of the same authority.

## Restricted acceptance gates

1. Follow [Sorriso admission](sorriso-mt.md). Obtain explicit authorization
   for the intended taxpayer and four local restricted WSDL exports from
   the directory links above. Keep them outside Git. Name them
   `55-status.wsdl`, `55-query.wsdl`, `65-status.wsdl` and `65-query.wsdl`.
2. Independently review origin, SOAP version, action, binding to the port,
   namespace, input and output messages, imports, effective schemas and
   endpoint. The local checker compares selected binding fields and prints
   the SHA-256 of each matching export. It cannot establish provenance or
   complete WSDL conformance. Store the approved hashes privately.
3. Provide a trusted `Policy`. Its `Approve` must verify the reviewed WSDL
   hash and endpoint for the exact scope, actor grant, original evidence,
   certificate chain, permitted use and revocation on each call. Its
   `Validate` must verify effective response schemas, applicable signatures,
   identity and tax rules. Do not copy the test policy to runtime.
4. Exercise the restricted reads with reviewed evidence, rate controls,
   recovery, revocation and private retention. Separately review
   [authorization](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeAutorizacao.html)
   before implementing any signed writes.

From `backend/`, run isolated synthetic loopback tests and static checks.

```sh
export GOMAXPROCS=2 GOFLAGS=-p=2
go vet ./internal/modules/fiscalissuance/adapters/nfe
go test -race -count=1 ./internal/modules/fiscalissuance/adapters/nfe
```

Run the separate contract check only when the reviewed exports exist.

```sh
MT_NFE_WSDL_DIR=/private/mt-wsdl go test -count=1 -v -run '^TestRestrictedMTContracts$' ./internal/modules/fiscalissuance/adapters/nfe
```

The local tests use ephemeral TLS keys and synthetic WSDL and SOAP data.
They need no active MT issuer, live credential, private key file or
production order, and submit nothing. Without the export, the bindings of
the state service stay unproven.

## Synchronous model 55 evidence

**B-BR-FIS-038 / BUC-FIS-MT-02.** Rehearse a single signed [model 55
sale](goods-preview.md) in one 4.00 batch for Sorriso, environment 2.
Require a trusted independent check of the frozen signed original against
the approved sale, reference digest, signing identity, batch number and
current grant. A private adapter may prepare the message and process
approved evidence. Only an isolated loopback test may post the batch.
Keep real authorization, reservation, taxpayer signing, distribution and
all public or machine access disabled. No invoicing, ledger change, payment,
stock movement, new numbering or reissue can follow a rehearsal.

After an ambiguous exchange, use only an independently approved read for
the same key and digest. Require both the operation and document outcomes,
original bytes, receipt chronology and trusted response validation before
assembling a private nfeProc. A lookup can be later than the receipt.
An unsupported event, conflicting, malformed, missing or untrusted result
remains unresolved. Never treat a processed batch as a successful invoice.
Retain SOAP evidence separately. Exercise independent [XSD and signature
controls](nfe-validation.md) on the synthetic wrappers. No key, personal
data, original, protocol or authority message belongs in logs or reports.

### Protocol decision

Reviewed on 2026-12-29 in Mato Grosso against the [MOC batch
service](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeAutorizacao.html),
[status table](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html),
[protocol lookup](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeConsultaProtocolo.html)
and [distribution layout](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/VisaoGeral.html).
Use the [MT 55 homologation entry](sorriso-mt.md) in the SVRS directory
above. Confirm the effective WSDL and rollout separately.

| Evidence | Decision in this beta |
|---|---|
| Frozen sale, 55, signed NFe and independent approval | Prepare one `enviNFe`, positive lot ID of up to 15 digits, `indSinc=1`. No allocation or deduplication occurs here. |
| `retEnviNFe` after `nfeAutorizacaoLote` | Require outer 104 and exactly one `protNFe` with 100, 120 or 150. The lot outcome alone establishes no individual authorization. |
| `retConsSitNFe` after a separate `nfeConsultaNF` | Require an inner 100, 120 or 150, an outer 100 or the same code, and identical outer and inner keys. A 217 without a protocol means unresolved. |
| Either successful shape | Verify environment 2, UF 51, receipt at most five minutes before issue, processing no earlier than receipt, exact key, digest, number, optional matching Id, order and policy. Archive only after verification. |
| 103, 101, 110, 204, 217, any other code, async receipt, messages outside the bounded group, events, authority signature, contradictory or unsupported facts | Stop for reconciliation. Do not infer rejection, cancellation or eligibility to resubmit. Preserve original evidence under the approved retention policy. |

Restrict the adapter to the compact signed serializer used by the synthetic
test, up to 16 KiB per signed original and 1 MiB per SOAP response. These
are local bounds. For both reads and offline results, parse 2000–2099
timestamps to seconds with explicit integer-hour offsets from −11 to +12.
Reject fractional seconds or Z notation in this narrow profile. Match the
expanded XML names, cardinality and order before copying the exact unprefixed
protocol fragment. Preserve the original signed bytes unchanged under the
same default namespace. No prefix from the SOAP ancestors may be required
to interpret the detached fragment. Keep the original envelope separately.

### Private adapter and release boundary

1. Construct [Batch55](../../../backend/internal/modules/fiscalissuance/adapters/nfe/batch.go)
   with the frozen SHA-256, the independently approved signing leaf
   fingerprint and a trusted `BatchPolicy`.
   `VerifyOriginal` must match the authenticated organization, establishment,
   approved range and lot, source revision, exact bytes, credential, mandate,
   signature and current tax and layout rules on each action. It returns the
   verified reference digest for that NFe. The [compact verifier](../../../backend/internal/modules/fiscalissuance/adapters/nfe/compact.go)
   independently rebuilds the signed target and checks XMLDSig with the
   pinned public key. Reject any disagreement. No live trust policy is
   provisioned.
2. `Prepare` returns the sensitive batch bytes for private examination.
   `Match` consumes a complete synchronous SOAP response offline. It has no
   transport identity, so its certificate digest is empty. Require an
   independently authenticated capture for the exact attempt. Do not expose
   this method as an upload or accept caller-supplied trust decisions.
3. `Recover55` uses only the separately admitted read client. It rechecks
   the frozen original after the query and binds the mTLS leaf fingerprint
   to the evidence review. `VerifyEvidence` must authenticate the specific
   original attempt and SOAP response, compare existing history, validate
   effective schemas, signatures and times, and check the assembled XML.
   The wire response carries no echoed lot ID. Never infer a match by lot
   alone. On policy failure no processed document is returned.
4. Protect both artifacts as private taxpayer data. The separate
   [restricted goods journal](nfe-recovery.md) reserves series, numbers,
   lots and drafts, encrypts history and permits a single durable send
   intent in a synthetic exercise. Its scope is separate from the
   [DPS journal](dps-recovery.md). Hosted custody, legal archiving, tax
   calculation and live authorization remain release prerequisites.

The [loopback test](../../../backend/internal/modules/fiscalissuance/adapters/nfe/batch_loopback_test.go)
joins the prepared message to a TLS transport. It uses independent
ephemeral client and server keys, and resolves every connection to a test
listener. Check a synchronous result, socket loss, redirect, gateway error,
partial reply, missing protocol, digest mismatch, revoked grant and reordered
fields. Each ambiguous case has one simulated submission and one explicit
read. No automatic resubmission. The separate concurrent test mutates
returned buffers while other readers use the same batch. The [journal
restore drill](nfe-recovery.md#end-to-end-verification-of-the-stored-original)
also carries the signed batch across local mutual TLS.

When all five reviewed exports are privately available, add
`55-authorization.wsdl` alongside the four read files. Run from `backend/`.

```sh
MT_NFE_WSDL_DIR=/private/mt-wsdl go test -count=1 -v -run '^TestRestrictedMT(BatchContract|Contracts)$' ./internal/modules/fiscalissuance/adapters/nfe
```

Both WSDL checks skip when the directory is unset. A skip leaves the
release gate open. The authorization binding check and simulated POST
are excluded from deployable code. Never infer service acceptance from
the [offline controls](nfe-validation.md#synchronous-batch-and-processed-document).
