# Sorriso NF-e and NFC-e restricted SOAP reads

**B-BR-FIS-MT-001.** Restrict each client to one authorized establishment in
Sorriso (5107925), UF MT (51), model 55 or 65, environment 2, normal issue
and one credential. Require independently reviewed, locally supplied WSDL
and private authorization before each SOAP call. Public callers, production,
contingency, transmission of invoices and event registration are excluded.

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
| `Reconcile` | [NFeConsultaProtocolo4](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeConsultaProtocolo.html), `nfeConsultaNF`, `consSitNFe`, `CONSULTAR` | `retConsSitNFe` with 100 and one matching `protNFe/infProt` carrying 100. Retain evidence privately after independent validation. |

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
cancellation, other statuses including 150, contradictory replies or a
failed validation leave the result uncertain. Never automatically reissue
from either outcome. Never log raw XML, key, digest, certificate details or
authority messages.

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
The optional state export check was unavailable. No submission, active MT
issuer, live credential, private key file or production order was used.
