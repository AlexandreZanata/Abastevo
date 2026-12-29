# National NFS-e cancellation in the Sorriso beta

**B-BR-FIS-NFS-002 / BUC-FIS-NFS-02.** Exercise a synthetic direct
cancellation request (event 101101) and the corresponding synthetic event
against the official restricted layout 1.02. Keep these artifacts private
to a test process. They must contain deliberately unusable identifiers,
an artificial reason and signature placeholders. Accept no caller XML,
taxpayer data, URLs, credentials, external entity resolution or transport.
The real sale return command cannot sign, request, register or confirm a
tax cancellation. A cancelled draft and a cancelled NFS-e have different
evidence and may never substitute for one another.

Use the [restricted catalog](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita),
the [pinned schema](nfse-integration.md#official-inputs-checked-on-2026-12-28)
and Annex II. Verify bytes before opening a package. Run positive and
deliberately invalid controls for each root. Fail on missing dependencies,
a changed digest, a schema compiler error or any unexpected validator exit
status. Reject an environment, key, author, reference or sequence mismatch
independently of XSD validity. Never treat positive structural controls as
cryptographic, fiscal, legal or endpoint acceptance.

## Direct cancellation profile

Use [restricted Annex II, 2026-12-08](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/anexo_ii-sefin_adn-pedregevt_evt-snnfse_prodrest-v1-02-20261208.xlsx/@@download/file)
and the [matching XSD archive](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/esquemas-xsd-producao-restrita-20261208.zip/@@download/file).
References below use Excel row numbers, including headers. The workbook
was read as inert XML. The automated exercise consumes only the ZIP.

`TIPO EVENTOS DE NFSe` rows 2–6 and 18 distinguish direct cancellation
from replacement, a request for fiscal review and its decisions. Event
101101 is unique. Its author is the invoice issuer and the invoice must
already exist in the ADN. Route any future request to the system that
generated the invoice. The fixture covers only Sefin Nacional and the
[ordinary provider profile](nfse-integration.md). Municipal issuance,
representation and other invoice profiles need separate qualification.

### XML order and identity

Use UTF-8, the default namespace declared by the pinned XSD,
unqualified attributes and layout `versao="1.02"` on both roots. The source
is `LEIAUTE EVENTO_PED.REG.EVENTO` rows 2–28 and 89–90 together with
`tiposEventos_v1.02.xsd` lines 11–135 and 219–254.

| Location | Ordered fields and controls |
|---|---|
| `pedRegEvento` | `infPedReg`, then XMLDSig `Signature` targeting the request ID |
| `infPedReg` | `Id` attribute = `PRE` + 50-character key + `101101` (59 characters). Children in order are `tpAmb`, `verAplic`, `dhEvento`, one of `CNPJAutor` or `CPFAutor`, `chNFSe`, `e101101`. Use `tpAmb=2` for restricted testing and bind `CNPJAutor` to the synthetic issuer. |
| `e101101` | Exact `xDesc` value `Cancelamento de NFS-e`, then `cMotivo` (1 for issuance error, 2 for service not provided, 9 for other), then `xMotivo` of 15–255 characters |
| `evento` | `infEvento`, then its own XMLDSig `Signature` targeting the event ID |
| `infEvento` | `Id` attribute = `EVT` + same key + `101101` + `001` (62 characters). Children are `verAplic`, `ambGer`, `nSeqEvento`, `dhProc`, `nDFSe` (1–13 digits), optional `emitRepres`, then the full `pedRegEvento`. Require `ambGer=2` for the Sefin generator, `nSeqEvento=001` for a unique cancellation and no representative in this fixture. |

Resolve differences between descriptions and schema explicitly.

- Use the uppercase `Id`, the nested path `evento/infEvento/pedRegEvento`
  and no extra `nPedRegEvento`. The numeric suffix belongs only to the
  event. Follow the actual patterns in `tiposSimples_v1.02.xsd` lines
  1557–1581. The generic sequence type permits one to three digits.
  The profile requires all three positions, as specified by layout row 8.
- The type patterns at lines 203–211 and 361–380 allow uppercase
  alphanumeric positions despite the workbook's numeric labels. Preserve
  leading zeroes. The key pattern is
  `[0-9]{9}[0-9A-Z]{14}[0-9]{22}[0-9A-Z]{4}[0-9]`, CNPJ is
  `[0-9A-Z]{14}` and CPF is `[0-9]{11}`. Shape alone cannot prove identity.
- Use a full numeric whole-hour offset such as `-04:00` after seconds.
  The schema excludes fractional seconds and `Z`. It limits `verAplic`
  to 1–20 characters. Both this field and `xMotivo` use `TSString`,
  with an outer range of U+0021 through U+00FF and internal spaces
  allowed (lines 13–21, 144–161 and 352–360).
- For a future representation profile the XSD spells the field
  `indRepresentacao` and requires exactly one CNPJ or CPF in
  `emitRepres` (`tiposComplexos_v1.02.xsd` lines 233–249).
- The request signature is optional in the generic schema. The direct
  event table and web service rule E0717 require it. The outer event
  signature is mandatory in the schema. The event has no `cStat`.
  The original invoice's status 100 records generation. It cannot
  establish whether this later event was registered.

### Request builder

**B-BR-FIS-223 / BUC-FIS-223.** [`PrepareCancellation`](../../../backend/internal/modules/fiscalissuance/adapters/nfse/cancellation.go)
renders the unsigned request 101101 of one invoice for a private review. It is
an offline function without a route, record, signature or transport.

- The [request](../../../backend/internal/modules/fiscalissuance/domain/dps/cancellation.go)
  names the access key, the provider CNPJ, a whole second in MT time, one of the
  reasons 1, 2 or 9 and a text of 15 to 255 characters. Nothing is trimmed,
  shortened or replaced.
- The key must start with Sorriso, generator 2, registration type 2 and that same
  CNPJ. A key of another issuer, city or generator is refused.
- It checks form only. It does not know the deadline, the amount ceiling, a
  municipal block, the payment of the tax or an earlier event, so its output is
  no permission to cancel.
- Event 105102 has no builder. The schema says that its reason comes from the
  `subst` group of the replacement DPS. We read this as an event that the
  national system creates, not the provider: **UNCONFIRMED** without the service
  contract. The [service rehearsal](nfse-preview.md) has no `subst` group.
- The signature is not built. The submission, the lookup after a lost reply and
  a journal are **blocked**: the restricted OpenAPI export is not on file, so the
  paths and replies of the event service are not verified.

### Checks that remain outside this exercise

Use the ordinary national column K of `RN EVENTO_PED.REG.EVENTO`.
Keep the exceptional decision and municipal sharing columns separate.

| Sheet and Excel rows | Before enabling a real workflow |
|---|---|
| `RN_RECEP_PED.REG.EVENTO` 3–9, 11–17 | Qualify the transmission certificate, chain, validity, revocation and identity. Validate decoding, decompression, document type, namespace use, UTF-8 and schema. |
| `RN EVENTO_PED.REG.EVENTO` 5–13, 20–31 | Check version windows, uniqueness, IDs, environment, time, issuer identity and invoice existence. Reconcile duplicate or uncertain results against authority evidence before another action. |
| Same sheet 32–37, 40–41 | Obtain effective issuer and competence blocks, deadline, amount ceiling, recipient requirements and relevant tax-payment event restrictions. Confirm the generator. These sources do not supply Sorriso's effective parameters. |
| `RN EVENTOSxEVENTOS` E5:E29 | Check the full prior event history. Prior cancellation, review or confirmation can prevent direct cancellation. E20 and its cell comment require the corresponding unblock for a blocked direct cancellation. |
| `RN EVENTO_PED.REG.EVENTO` 110–120 | Verify signatures over the exact nodes and the certificate and actor evidence appropriate to each route. Keep the issuer distinct from a delegated signer. Validate any representation independently. |

## Reproduce offline

From `backend/`, set `NFSE_XSD_ZIP` to the reviewed local ZIP outside Git.
The binding and builder tests run even without an archive. The archive tests
skip when the variable is unset, so require a nonempty path for evidence.

```sh
pkg=./internal/modules/fiscalissuance/adapters/nfse
go vet "$pkg"
go test -race -count=1 -run '^TestCancellationBindings$|^TestPrepareCancellation$' "$pkg"
NFSE_XSD_ZIP="${NFSE_XSD_ZIP:?set the pinned local archive}" \
  go test -race -count=1 -v -run '^TestOfficialRestricted(Cancellation(Request)?)?XSD$' "$pkg"
```

On 2026-12-28 in MT, Go 1.27.5 and local `xmllint` with libxml2 2.9.14
validated the [synthetic request and event](../../../backend/internal/modules/fiscalissuance/adapters/nfse/cancellation_test.go)
and both reason length boundaries. Eight invalid request controls and
seven invalid event controls returned exactly status 3. The
[shared validator](../../../backend/internal/modules/fiscalissuance/adapters/nfse/official_test.go)
checks the archive digest before opening eight selected schemas, disables
network and catalogs, and limits each invocation to ten seconds. Separate
failure probes confirmed that an altered archive, missing executable and
unexpected negative-control exits 0, 4 or 5 fail the run.

All 14 mismatched pairs passed the schema checks for their changed XML.
The independent binding check rejected every pair. It verifies the
restricted fixture, IDs and signature references and compares the echoed
request version and inner XML with the original. This comparison is
specific to the fixed serialization. The test uses inert signature
placeholders. It supplies no certificate, makes no request to Sefin and
establishes no acceptance of a cancellation or HTTP response format.
