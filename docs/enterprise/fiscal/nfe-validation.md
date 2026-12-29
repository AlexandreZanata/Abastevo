# NF-e and NFC-e schema verification for Sorriso, MT

**B-BR-FIS-XSD-001.** Validate only deterministic synthetic NF-e (55) and
NFC-e (65) layout 4.00 documents. Both use restricted environment 2, UF 51
and [Sorriso, IBGE 5107925](https://www.ibge.gov.br/cidades-e-estados/mt/sorriso.html).
The verification accepts no taxpayer XML, company credentials or private
key. Never submit a fixture to a fiscal service.

**BUC-FIS-XSD-01.** Check the exact package digest before opening the ZIP.
Extract only the five reviewed schema files in a private temporary directory.
Compile the official root with network and catalogs disabled. Run a positive
and deliberately invalid controls for each model. Apply a separate local
guard for the selected environment and jurisdiction. A failed download,
changed package, missing tool, schema compilation failure or unexpected
control result fails the check.

## Official snapshot

The [Portal NF-e publication](https://www.nfe.fazenda.gov.br/portal/informe.aspx?AspxAutoDetectCookieSupport=1&Informe=Jr7pBKzaS4c%3D&ehCTG=false)
and [SVRS NF-e catalog](https://dfe-portal.svrs.rs.gov.br/Nfe/Documentos)
identify package **010i v1.02** dated 2026-12-07. The
[official ZIP](https://dfe-portal.svrs.rs.gov.br/NFE/DownloadArquivoEstatico/?sistema=NFE&tipoArquivo=2&nomeArquivo=PL_010i_v1.02.zip)
was checked on 2026-12-28 in Brazil. It contains 74,509 bytes with SHA-256
`47816c411efac8b585e98d2f7526e9ccf30c96aa4824599f3684270adaf5f25b`.
The archive references NT 2025.002 v1.60 and NT 2026.011 v1.00. Later
technical notes, validation rules and rollout schedules require independent
review against the [official sources](official-sources.md). Never infer
which version a running authorizer accepts solely from a ZIP filename.

Use `PL_010i_v1.02/NFe/nfe_v4.00.xsd`, its direct include
`leiauteNFe_v4.00.xsd`, and the latter's `tiposBasico_v4.00.xsd`,
`DFeTiposBasicos_v1.00.xsd` and `xmldsig-core-schema_v1.01.xsd`.
This check covers the document tree. Event schemas and SOAP authorization
messages need separate evidence.

## Reproduce the evidence

Use Python 3 and a maintained local `xmllint` from libxml2, the same command
used by the [restricted NFS-e tests](nfse-integration.md#repeatable-checks).
The Python scripts use the standard library. From the repository root run
the offline unit checks, then choose **one** archive source.

```sh
python3 -B -m unittest discover -s scripts/fiscal_schemas
python3 -B scripts/fiscal_schemas/verify.py --download
```

For a network-free run, point the verifier at a previously reviewed local
copy of the same official archive outside the checkout.

```sh
python3 -B scripts/fiscal_schemas/verify.py --archive /private/PL_010i_v1.02.zip
```

The [verifier](../../../scripts/fiscal_schemas/verify.py) makes one HTTPS
GET to the fixed SVRS host in download mode. It rejects redirects and
unexpected content encoding. It reads at most the pinned size plus one byte,
checks SHA-256 before ZIP parsing and writes only the five allowlisted files
with a 512 KiB limit each. It executes `xmllint` with a ten-second timeout per
case. A negative case must exit with schema validity code 3. A parser error
or missing import fails the check. The temporary directory is removed when
the run ends. Keep external schemas and private documents out of Git.

## Observed results on 2026-12-28 in Sorriso time

Python 3.12.2 and `xmllint` reporting libxml 2.9.14 produced identical
results with download and archive modes. Seven isolated unit tests also
passed. The [synthetic inputs](../../../scripts/fiscal_schemas/synthetic.py)
are generated in memory.

| Model | Accepted by official XSD | Rejected by official XSD |
|---|---|---|
| 55 | One synthetic document with alphanumeric issuer field and an IBS/CBS group | Four controls with model 57, environment 3, malformed `cClassTrib` or missing XMLDSig element |
| 65 | One synthetic document with numeric issuer field, IBS/CBS and an online version 3 QR payload shape | The same four controls and an unsupported QR version |

The local guards separately reject production (`tpAmb=1`), another city,
wrong UF, inconsistent model or key, duplicate environment and a changed
QR host. The national XSD allows both environments. It cannot select the
beta jurisdiction.

**No authorization evidence.** Issuer and recipient fields, classifications,
amounts, address, access key digit and XMLDSig bytes are deliberately
synthetic. The QR host ends in `.invalid`. The signature algorithm strings
are schema literals. No signing or certificate verification occurred. These
examples provide no tax calculation, eligibility, recipient, QR usability,
protocol or signed-document guarantees. No request reached SEFAZ-MT.
Before testing an approved company follow [Sorriso admission](sorriso-mt.md)
and the [route checklist](implementation.md#route-admission). Treat the
[national NFS-e validation](nfse-integration.md#repeatable-checks) as an
independent artifact, issuer and acceptance process.

## Offline XML signature interoperability

**B-BR-FIS-032 / BUC-FIS-GOODS-SIGNATURE.** After the unsigned controls,
exercise a real test signature on the [two synthetic sales](goods-preview.md).
Use only fresh, in-memory test keys and self-signed certificates. Keep the
signer out of deployable binaries. No interactive input, external signing,
credential import, live QR, transmission, reservation, API response, production
trust decision or automatic lookup. Verify only against a separately
provided synthetic snapshot and pinned public leaf. Rebuild the exact
typed envelope, enforce the issuer, model, municipality, environment and
instant, and check the same-document reference and signature before
comparing the key and reference digest with a simulated reply. Fail closed
on stale, ambiguous, altered or unbound evidence. A matching simulated
protocol proves only the local correlation logic.

The [MOC signature profile](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/VisaoGeral.html)
and [certificate and signature controls](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html)
describe an enveloped XML signature over infNFe, inclusive C14N 1.0,
RSA-SHA1, SHA-1, a single unprefixed Signature and the end-entity X.509
certificate. Use the legacy algorithms only for isolated compatibility
testing. Keep SHA-256 for the independent document fingerprint. Do not
change platform security policy. Require exact corporate identity in the
local exercise, a stricter limit than the root identifier check. Confirm
the effective authorizer profile, certificate trust, revocation, mandate,
tax, supplementary QR and retention rules separately before any issuance.

Run from the repository root with the reviewed ZIP from the preceding
procedure, `xmllint` and Java 21 available locally. Both optional variables
must be set. A skipped control is missing evidence.

```sh
export NFE_XSD_ZIP
test -s "$NFE_XSD_ZIP" && cd backend &&
  NFE_JAVA_VERIFY=1 go test -v -race -count=1 -run '^TestGoodsSignature' ./internal/modules/fiscalissuance/adapters/nfe
```

The [Go harness](../../../backend/internal/modules/fiscalissuance/adapters/nfe/goods_fixture_test.go)
accepts no keys or XML as inputs to signing. Each positive case uses a
new in-memory RSA 2048 key. The [Java check](../../../scripts/fiscal_schemas/VerifyGoods.java)
receives only a synthetic public leaf and document on stdin. It independently
canonicalizes the two subtrees using the JDK, without dereferencing URIs
or running transforms selected by the input. The test compares the exact
status and exit code and rejects unexpected output. Both models require
rejection of a second leaf and eleven edits, including a changed total,
external reference, duplicate target, supplemental group and modified proof.
A one-cent edit still passes the XSD and fails the signature check.
A consumer of model 65 is absent or the one pinned document of the fixture.
The [model 65 supplement](goods-preview.md#nfc-e-online-qr-rehearsal)
adds ten independent edits outside the signed target. Both verifiers
reject them even without a change to the original signature. The pinned
schema accepts omission, a changed QR host or lookup path, a different well-shaped key,
environment 1 and an equivalent entity spelling. It rejects duplicate or
reordered content, the unsupported version and an extra parameter.
Never treat the presence of an XML signature as authentication of a QR URL.

The [loopback exercise](../../../backend/internal/modules/fiscalissuance/adapters/nfe/goods_loopback_test.go)
uses a separate synthetic mTLS identity and SOAP fixture. It compares the
reconstructed original with the frozen SHA-256, checks the reference and
requires the same value in the simulated protocol. A mismatched reply
is unresolved. A different inquiry digest or changed archive must stop
before any HTTP call. The DTOs, browser previews and issuer gates remain
unchanged. No key, taxpayer file or signed XML belongs in a test report.

### Inquiry protocol controls for 55 and 65

For [B-BR-FIS-046](nfe-integration.md#correlate-an-inquiry-before-retaining-proof)
the command above runs `TestGoodsSignatureInquirySchema` and
`TestGoodsSignatureReconciliation`. Require both models in both tests.
The [layout check](../../../backend/internal/modules/fiscalissuance/adapters/nfe/inquiry_official_test.go)
uses the local `nfeProc` declaration below, preserving the original signed
document bytes and the protocol bytes from the corresponding synthetic
reply. The mutual TLS exercise separately checks the read client with
the same three reply variants. Compare the exit status and the returned
evidence independently.

| Variant | xmllint exit for `TNfeProc` | Synthetic inquiry result |
|---|---:|---|
| Ordered, correlated protocol | 0 | Original number, receipt instant and evidence |
| Exchange only `nProt` and `digVal` | 3 | Uncertain, empty evidence |
| Replace only `digVal` with another digest of the right size | 0 | Uncertain, empty evidence |

Two additional client controls exchange the first two outer fields or
add a message code without its text. Both must remain
uncertain. The local container cannot attest to the outer SOAP fields.
Neither model gains a submission route from these checks. Until reviewed
MT exports exist, report `TestRestrictedMTContracts` and
`TestRestrictedMTBatchContract` separately as unverified.

## Synchronous batch and processed document

**B-BR-FIS-038 / BUC-FIS-MT-02.** Apply the [model 55 protocol
decision](nfe-integration.md#protocol-decision) to the exact signed sample.
Package 010i v1.02 has no standalone root declarations for these three
messages. The [offline schema test](../../../backend/internal/modules/fiscalissuance/adapters/nfe/batch_official_test.go)
declares only the roots in a temporary XSD, including the pinned
`leiauteNFe_v4.00.xsd`. This tests the published types under local
declarations. It does not certify an effective MT schema set.

| Local root | Official type | Required negative control |
|---|---|---|
| `enviNFe` | `TEnviNFe` | Reject `indSinc=2`. |
| `retEnviNFe` | `TRetEnviNFe` | Reject one-digit `nProt`. |
| `nfeProc` | `TNfeProc` | Reject one-digit `nProt`. |

Require all three unmodified examples to pass. Demonstrate a further seven
schema-valid edits. In both response and processed document substitute a
different digest, omit the protocol number or change 100 to 204. Also
replace batch status 104 with 103 in the response. The Go adapter refuses
the altered incoming results. It never accepts an uploaded nfeProc.

The [independent Java test](../../../backend/internal/modules/fiscalissuance/adapters/nfe/batch_java_test.go)
selects `--nfe-proc` explicitly. Verify the signed subtrees in place with
their actual ancestors. Pin the simulated protocol separately because
it is outside the signed target. Refuse swapped roots, unexpected namespace
bindings, a key of another model, credential, reference, amount, signature and
protocol edits. The same mode checks the processed form of the [65
journal](nfce-journal.md), where it also refuses an edited QR text or address.
The standalone verifier continues to require an NFe root.

From the repository root with the pinned ZIP available outside Git, run
the local controls. Confirm that the Java and schema cases both executed.

```sh
export NFE_XSD_ZIP
test -s "$NFE_XSD_ZIP" && cd backend &&
  NFE_JAVA_VERIFY=1 go test -race -count=1 -v -run '^TestGoodsSignatureBatch|^TestBatch55' ./internal/modules/fiscalissuance/adapters/nfe
```

These controls exercise the private adapter without credentials or network
access outside loopback. Neither a test receipt nor a matching signature
establishes legal authorization, sale eligibility or model 65 readiness.

The [model 55 restore drill](nfe-recovery.md#end-to-end-verification-of-the-stored-original)
uses the same [test validators](../../../backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods)
on a separate company sale after a lost reply and a database restore. It
requires both controls explicitly. The external processes receive synthetic
data only, with an isolated environment. No credential, database URL,
private key or application state is passed to the validators.

For B-BR-FIS-041, also run `TestGoodsSignatureSOAPJava` under the same
environment. The Java verifier accepts the explicit `--soap-batch` mode
only for the synthetic service, synchronous lot 42 and the original model 55
or 65 profile. It keeps the invoice in its SOAP document during C14N. Check the
default-namespace envelope and reject a new inherited prefix, a changed
lot, another service, an extra body or an extracted batch. The restore
test passes the actual bytes read by the test server to this same mode.
An enveloped XML signature does not authenticate the SOAP service or its
metadata. Review any actual MT transport and processing rules separately.
