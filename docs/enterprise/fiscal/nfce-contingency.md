# Offline contingency of model 65

**Rule text only. Nothing here is built.** No code writes `tpEmis` 9, holds a
queue of offline sales, prints a contingency notice or signs a QR Code. Goods
documents stay with normal issuance. The rules exist so that a later rehearsal
starts from read sources and stops at the open points.

## Rules

- **B-BR-FIS-270 / BUC-FIS-270 — Entry.** Offline contingency exists only for
  model 65 and only while a technical fault prevents transmission or the reply.
  It needs no prior approval. Each state decides whether to accept it, and Mato
  Grosso does. The file uses `tpEmis` 9 and carries the start with date and time
  (`dhCont`) and the reason (`xJust`). A normal document carries neither.
- **B-BR-FIS-271 / BUC-FIS-271 — Deadline.** Transmit immediately after the
  fault ends, and at the latest on the first business day after the issue. This
  is not a period of 24 hours. An alert needs a reviewed calendar of business
  days for the state and the city. None exists here, so no alert may be built or
  promised.
- **B-BR-FIS-272 / BUC-FIS-272 — Number and key.** Entering contingency takes the
  next number. Never reuse the number of a normal document that was sent, with or
  without a reply. Send the offline document later with the same key and the same
  random code. After a refusal, regenerate it with the same number and series and
  without changing tax values, parties or time of issue. Never dispose of the
  number of an offline document. When the fault ends, resolve each earlier number
  without a reply. Cancel it if it was authorized, or dispose of it if it was not.
  A sale covered twice has the 168-hour substitution of
  [B-BR-FIS-160 to 167](nfe-events.md).
- **B-BR-FIS-273 / BUC-FIS-273 — Page and QR Code.** The page shows "EMITIDA EM
  CONTINGÊNCIA". One copy stays available to the tax authority until the
  authorization. The page does not print the reason or the start. An offline QR
  Code of version 3 adds the day of the issue, the total, the type and number of
  the recipient and a signature. Its signed content, algorithm and encoding are
  **UNCONFIRMED**, so nothing may produce or check it.

## Sources

Read on 2026-12-29 on the live pages, without a pinned copy.

| Point | Source |
|---|---|
| Operation, required fields, same key and code, next number, notice and copy | [MOC, offline NFC-e](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/ContingenciaNFCe.html), updated to NT 2025.002-RTC v1.61 of December 2026. |
| Deadline, refusal, prohibited reuse and disposal, copy, sequence gaps | [Ajuste SINIEF 19/16](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2016/AJ_019_16), clause 11. Ajuste 43/26 changes it on 2027-04-05. |
| Acceptance and deadline in Mato Grosso | [Portaria SEFAZ-MT 177/2021](https://app1.sefaz.mt.gov.br/Sistema/Legislacao/legislacaotribut.nsf/b627c5d8a24d8a5003256730004d2e96/14a777e454d23f9f0425874b006641f7?OpenDocument=), arts. 18 to 20, 24, 33 §4 and 34 §6. |
| Checks of the authority | [MOC validation rules](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/RegrasDeValida%C3%A7%C3%A3o.html). State acceptance B22-20 (712). Start and reason B28-10 to B28-40 (556, 557, 558, 569). Offline QR Code ZX02-324 to ZX02-338 (396, 397, 445, 474, 583). |

From the 11th day of the next month, a gap in the sequence without disposal
counts as an offline document that was not sent.

## Open points

| Point | Why it is open |
|---|---|
| Signature of the offline QR Code | The validation rules refer to NT 2025.001. A copy of it outside the government gives the order of the parameters and leaves the calculation to the DANFE and QR Code manual. The national portal did not open because of its certificate, so neither official text was read. |
| Business days | No official source was reviewed that combines national, state and city holidays for this deadline. |
| Second printed copy | The national manual allows electronic storage under state rules. The act of Mato Grosso requires a copy and its alternative was not found. |

Before a rehearsal, read both official texts, record their edition and digest,
and replace these entries in the same change that adds the code.
