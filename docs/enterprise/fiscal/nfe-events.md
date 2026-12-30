# NF-e and NFC-e events, number disposal and signature trust

**Offline library only. Profile status: `UNSUPPORTED`.** Nothing here has a
route, a stored event, a credential, a trust anchor or a transport. The
[event journal](event-journal.md) uses this library in loopback tests only. No
invoice is cancelled, corrected or voided by these packages. Read
[Sorriso admission](sorriso-mt.md) and the [deadline table](regulatory-calendar.md#corrections-and-deadlines)
first. The [NFS-e cancellation](nfse-cancellation.md) is a separate profile.

## Official evidence and what is missing

Checked on 2026-12-29. The pinned [010i v1.02 package](nfe-validation.md#official-snapshot)
holds only tax-reform event details (codes 110001, 112110 to 412154) and the
shared base types `Evento/tiposBasico_v1.03.xsd`. It holds **no** schema for
110110, 110111, 110112, the generic event envelope or `inutNFe`.

| Need | Source and state |
|---|---|
| Envelope, reply and general rules | [MOC, events, general part](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RecepcaoEventoGeral.html). Read. |
| 110111 and 110112 | [MOC, cancellation](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RecepcaoEventoCancelamento.html). Read. |
| 110110 | [MOC, correction letter](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RecepcaoEventoCartaCorrecao.html). Read. It states 1 to 20 letters and **no deadline**. |
| Number disposal 4.00 | [MOC, disposal](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/NFeInutilizacao.html). Read. |
| Legal terms | [Ajuste 07/05](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2005/AJ007_05) clauses 12, 14 and 14-A. [Ajuste 19/16](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2016/AJ_019_16) clauses 8, 15, 15-A and 16. Read that day through automated text extraction. A fiscal reviewer must confirm the wording before any rule uses it. |
| Event schemas | The [SVRS catalog](https://dfe-portal.svrs.rs.gov.br/Nfe/Documentos) lists "Evento Cancelamento" (2018-12-21), "Evento CCe v1.01" and "Evento Generico v1.01" (2014-05-30). **Not obtained, not verified.** No entry names 110112 or disposal. |
| Mato Grosso reductions | **UNCONFIRMED.** Ajuste 19/16 clauses 15 and 15-A let a state shorten both NFC-e terms. No MT act was reviewed. |
| Term of 720 hours for 110110 | **UNCONFIRMED.** Neither source above states it. It is only a local upper bound here. |
| Unaccented literal of 110112 | **UNCONFIRMED.** The MOC text writes "substituição". The unaccented value comes from a third-party copy of the schema. |

To leave `UNSUPPORTED`, obtain the packages above from the publisher, review
and pin their SHA-256, validate the exact bytes built here, then obtain the
Mato Grosso event contract. Change the status in the same commit as that proof.

## Reviewed rules decide, unknown is refused

**B-BR-FIS-160 / BUC-FIS-160.** An event needs a reviewed rule for the exact
operation and model. The rule carries its reference, review date, effective
interval, term, sequence limit and, for a letter, the permitted fields. The
code holds no default rule. A missing, expired, future or excessive rule
refuses. A reviewed rule may shorten a national term and can never extend it.
Every fact is yes, no or unknown, and unknown refuses. Only restricted
environment 2, UF 51 and models 55 and 65 are accepted.

| Operation | Model | Ceiling in code | Sequence |
|---|---|---|---|
| 110111 cancellation | 55 | 24 h from authorization | 1 |
| 110111 cancellation | 65 | 30 min from authorization | 1 |
| 110112 substitution | 65 | 168 h from authorization | 1 |
| 110110 correction letter | 55 | 720 h, a local bound, UNCONFIRMED | 1 to 20 |
| Disposal of unused numbers | 55, 65 | 10th day of the following month, 10,000 numbers | none |

The limit is inclusive and uses the server clock. A late request is refused
here even though an authority may accept exceptional cases. Codes 110110 for
65 and 110112 for 55 are always refused. The [calendar](regulatory-calendar.md#corrections-and-deadlines)
records a distinct case for 55 from 2027-05-05 that needs its own review.

**B-BR-FIS-161. Cancellation.** Require an authorized original, its protocol,
no circulation, no book-entry receivable (55) and no blocking event such as
recipient confirmation, transport, passage or delivery proof. The event cannot
precede issue or authorization, or be dated after the server clock. The
authority may stamp an authorization up to five minutes before the issue time
([B-BR-FIS-103](nfe-integration.md)). The same tolerance applies to a
substitute document (B-BR-FIS-163).

**B-BR-FIS-162. Correction letter.** A letter lists layout paths with their new
text. These paths and any parent or child of them are always refused: issuer,
recipient, issue and departure dates, document identity, quantities, prices,
values, taxes, totals, instalments, payment and export declaration data. Any
other path must be on the reviewed list. The last letter replaces the earlier
ones, so a new letter must repeat every path corrected before, with the next
sequence. The text itself is free. A reviewer must read it, because no code
can prove that a sentence does not change a forbidden fact.

**B-BR-FIS-163. Substitution.** Only for 65. The original left by normal issue
and had no answer when contingency began. The substitute was issued in
contingency, is authorized and covers the same operation. Both share issuer,
state and model, with different keys. The substitute's month is the same or
one month earlier, following MOC rule P31-50. Issue instants differ by two
hours at most. Total, ICMS, recipient and every ordered item match. An
absent consumer is stated explicitly, never left blank.

**B-BR-FIS-164 / BUC-FIS-161. Disposal.** Only for a range of
unused numbers. A number is unused when the final stage of its
[journal job](journal-outcomes.md) is `ABANDONED` (never sent) or `REJECTED`
(proven refusal, not stored). Refuse a range with any number in another
stage, used in contingency or by another system, or outside the reservations
of the journal. This definition is pending the fiscal reviewer. The caller must
prove it from the number journal. Require an ordered range inside one
series, year, issuer and model. Series 1 to 889 only. The term counts from the
month of the gap in MT local time. Disposal is an act on numbers and never an
event on an invoice.

## XML and replies

**B-BR-FIS-165.** [Builders and readers](../../../backend/internal/modules/fiscalissuance/adapters/nfe/events.go)
accept only decisions admitted by the [domain](../../../backend/internal/modules/fiscalissuance/domain/event).
The output is compact UTF-8 with one default namespace. A reader rebuilds the
document from its fields and requires identical bytes, signed or unsigned.
It never repairs input. A batch holds one event.

**B-BR-FIS-166 / BUC-FIS-162.** A reply counts only when envelope, order, lot,
environment, state, key, type and sequence all match.

| Reply | Result | Meaning |
|---|---|---|
| 128 with 135 | `REGISTERED` | The only result with effect. |
| 128 with 155, model 55, 110111 | `REGISTERED_LATE` | Needs review before any effect. |
| 128 with 136 | `UNLINKED` | Registered without a link. Needs review. |
| 128 with 573 | `DUPLICATE` | Look up the earlier event. Never assume it is ours. |
| 128 with a listed rejection and no protocol | `REFUSED` | The original stays as it was. |
| Disposal 102 | `REGISTERED` | Year, issuer, model, series and range must be echoed. |
| Disposal 206, 256 or 563 | `DUPLICATE` | Look up the earlier request. |
| Anything else, including authority signatures | error | Unresolved. Keep the bytes. Never resend. |

Correlation does not authenticate the authority. The transport identity and
the response schema need their own checks, as in [B-BR-FIS-038](nfe-integration.md#synchronous-model-55-evidence).

**B-BR-FIS-167.** The adapter reports `UNSUPPORTED` for every operation until
the official schemas are verified. A dispatcher must refuse that status. The
local layout test composes the MOC tables with the official **base types**
only. The base type `TMod` lists 55 alone and MOC field DP10 lists 55 and 65,
so the test declares that field itself. A pass shows valid lexical forms. It is not validation by the official
event schema.

## Signature, chain and signing port

These rules apply to the [trust package](../../../backend/internal/modules/fiscalissuance/adapters/trust).
It is an operator library. The serving binary does not import it.

**B-BR-FIS-170 / BUC-FIS-163.** Verify one enveloped signature over the
document target of `evento`, `inutNFe` or `NFe`. The document carries only
default namespaces and no insignificant spaces, comments, CDATA, DOCTYPE or
processing instruction. The whole `SignedInfo` is compared with the fixed
[MOC profile](nfe-validation.md#offline-xml-signature-interoperability), so a
document cannot choose algorithms, transforms, references or keys. SHA-1 is
used only because that profile demands it. SHA-256 is the document fingerprint.
The `infNFeSupl` group of model 65 is outside the signature. It is accepted in
its position and never verified. Check it as in the [QR rehearsal](goods-preview.md#nfc-e-online-qr-rehearsal).

**B-BR-FIS-171.** Trust comes only from anchors set by the operator. With none
configured every operation returns `ErrClosed`. Never read the system store,
fetch an issuer or accept an anchor from a document. The leaf must be an RSA
end entity of 2048 to 4096 bits with digital signature and content commitment.
The chain must be valid at the document instant and now. Long-term validation
with an expired certificate is unsupported and refused.

**B-BR-FIS-172.** Every certificate below the anchor needs a known revocation
state. The included source uses lists that the operator already obtained. A
list counts only when signed by the exact issuer and fresh. Partial, delta or
indirect lists are ignored. A listed certificate is refused even by a stale
list and at any date. Unknown is refused.

**B-BR-FIS-173.** The authenticated company, the `2.16.76.1.3.3` identifier in
the certificate, the issuer in the XML and the issuer in the access key must be
the same 14 positions. Ajuste 07/05 permits another establishment of the same
company. This exact match is a stricter local choice. Check key digit, state,
model, series, number, environment and the target `Id` composition.

**B-BR-FIS-174 / BUC-FIS-164.** The signing port takes a `crypto.Signer`, so a
key can stay in a device. Verify trust before touching the key, require an
approval of the exact bytes and leaf, sign once and verify the result as any
other document. Return a fixed error without the device message. Never log or
format a key, certificate, document or identifier.

## Reproduce offline

Every key and authority is created in memory and discarded. The tests use no
network. An unset variable skips the schema or Java controls, and a skip is
missing evidence.

```sh
cd backend &&
  NFE_JAVA_VERIFY=1 go test -race -count=1 \
  ./internal/modules/fiscalissuance/domain/event \
  ./internal/modules/fiscalissuance/adapters/strictxml \
  ./internal/modules/fiscalissuance/adapters/trust
NFE_XSD_ZIP=/private/PL_010i_v1.02.zip go test -race -count=1 -run '^TestEvent' ./internal/modules/fiscalissuance/adapters/nfe
```

[VerifyEvent.java](../../../scripts/fiscal_schemas/VerifyEvent.java) checks the
same signatures with the JDK canonicalizer, independently of the Go code.

## Not built here

The [event journal](event-journal.md) keeps, submits and recovers the events of
invoices, closed by the profile above. Still missing: official validation, a
journal for the disposal of numbers, a `procEventoNFe` archive, a contingency
document in the invoice journal and a panel. Until those exist, the
[sale return](ledger.md) stays a management record with no fiscal event.
