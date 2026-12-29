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
