# Synthetic NFC-e 65 journal

**B-BR-FIS-210 to 214.** The private [NF-e journal](nfe-recovery.md) also
records synthetic model 65 documents. The boundary is the same: private
operator worker, environment 2, normal issue, Sorriso, synthetic companies, no
HTTP operation, no installed credential and no real transmission. The serving
login has no access. Read first the [recovery rules](nfe-recovery.md), the
[exits](journal-outcomes.md) and the [restore fence](restore-fence.md). All of
them apply unchanged unless a rule below says otherwise.

No CSC, consultation address or MT contract for 65 was verified. Offline
contingency (`tpEmis` 9) is not supported. An authorized-looking simulation has
no fiscal value.

## Rules

- **B-BR-FIS-210 — Numbering by model.** Environment, UF, issuer CNPJ and model
  form the issuer key. One establishment therefore has one key for 55 and
  another for 65. Series, invoice numbers and lots of one model never consume
  or block those of the other. The database allows one key per establishment
  and model.
- **B-BR-FIS-211 — Sealed record version 2.** A model 65 reservation seals the
  declarations, the optional consumer CPF or CNPJ and the unsigned document
  with its supplement in a record with `Version` 2. The audit hash uses the
  prefix `nfe65.v2`. Model 55 keeps the unversioned v1 record, its hash and its
  issuer key byte for byte. Each model has its own authenticated vault context,
  so a sealed artifact of one never opens as the other. A record whose version,
  model and database row disagree is refused.
- **B-BR-FIS-212 — Supplement.** `infNFeSupl` is outside the XML signature, so
  a valid signature proves nothing about it. The [verifier](../../../backend/internal/modules/fiscalissuance/adapters/nfe/compact.go)
  rebuilds the signed target and the supplement from the frozen sale and
  requires the exact bytes of the whole document. The independent policy must
  also implement `SupplementPolicy` and approve the QR text and address. A
  policy without it admits no model 65 document. The addresses stay the inert
  `example.invalid` ones of the [QR rehearsal](goods-preview.md#nfc-e-online-qr-rehearsal).
- **B-BR-FIS-213 — Refusals of 65.** The closed list of
  [B-BR-FIS-121](journal-outcomes.md#closed-nf-e-list) applies except 228. The
  MOC restricts rule B09-20 to model 55, so a 65 answered with 228 stays
  `UNCERTAIN`.
- **B-BR-FIS-214 — Reports.** The open list and the number report name the
  model, because the same series number can exist twice in one establishment.
  Both cover the whole company. The number report names the
  [establishment](establishments.md) of each series.
  The [health check](operations.md#health) counts both models together under
  the `nfe` signals.

**BUC-FIS-210 — Reserve a consumer invoice.** The reviewer approves the hash of
the preview with the QR group. The operator calls `ReserveConsumer` with the
original declarations and the consumer document, if any. The document is part of
the approved hash. `Advance`, `Abandon`, `Reopen`, `Open`, `Numbers` and
`Replies` are the same functions as for 55. `Reserve` keeps refusing 65.

An [Authorize](nfe-recovery.md#numbering-and-authority) implementation
sees the model in the declarations and must decide on it. It does not receive
the consumer document. It must approve through the preview hash.

## Storage

[Migration 660](../../../backend/db/migrations/000660_fiscal_nfce_journal.sql)
adds `model` to the issuer table. Existing rows are 55, and an older release
that omits the column still writes 55. No other table, policy, grant or permit
family changes, so the recovery admission script works for both models. An
older release cannot open version 2 records and fails closed on them. Stop the
workers before rolling back the application.

## Refusal evidence

Read on **2026-12-29** in the online [MOC validation
rules](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html):
A03-10 (502), B09-10 (703), C02-10 (207), C02-30 (503), C17-20 (209), I05-20
(778) and W07-10 (564) state models 55/65 and are mandatory. F01 to F03 (298,
297, 213) are mandatory signature rules without a model column. B09-20 (228)
states 55 only. MT may have its own notes: **UNCONFIRMED** for Mato Grosso. A
tax reviewer must approve the list before any real use.

## Checks

From `backend` with a disposable PostGIS database:

```sh
go test -race -count=1 ./internal/modules/fiscalissuance/adapters/...
go test -race -count=1 -tags=integration -run '^TestFiscalNFCe' ./internal/modules/organization/adapters
```

The [backup and restore scenario](nfe-recovery.md#storage-and-restore-drill) also runs for 65. It
needs two empty disposable servers, one for each run:

```sh
NFE_JAVA_VERIFY=1 go test -race -v -count=1 -tags=integration,fiscalrestore -run '^TestFiscalNFCeJournalRestore$' ./internal/modules/organization/adapters
```
