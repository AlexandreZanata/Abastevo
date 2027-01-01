# Printable rehearsal of DANFE, DANFE NFC-e and DANFSe

An authorized member can turn an [unsigned goods XML](goods-preview.md) or an
[unsigned DPS](nfse-preview.md) already shown in the company panel into a
paper layout. It shows how the auxiliary document would be arranged. It is
not an auxiliary document, because no fiscal document exists. The panel asks
the server for nothing new and there is no new route, permission or record.

## Rules

- **B-BR-FIS-180 — Always marked.** Every page carries **SEM VALOR FISCAL**
  as text at the top and at the bottom, on screen and on paper. An A4 page
  also has it across the content. No option, parameter, permission or
  setting can remove or replace the mark. Do not rely on a background color,
  because browsers drop backgrounds when printing.
- **B-BR-FIS-181 — One source.** Read each value from the exact XML whose
  digest and fields the panel has already checked. Take nothing from the
  form, the ledger, the session or the clock. Require environment 2 and an
  unsigned `NFe` or `DPS`. Refuse a signature, a protocol, a generated NFS-e,
  an unknown code or any element this layout cannot represent. Show a dash
  for a field that is absent from the XML, never an estimate. A model 65 page
  names the consumer only when the XML carries the reviewed recipient group.
  The label for that line is a local choice, not a quotation of the manual.
- **B-BR-FIS-182 — Nothing to scan or follow.** Show a labelled empty frame
  in the place of the barcode and of the QR code. Do not draw any symbol,
  image or link. Never read, print or navigate to the addresses inside
  `infNFeSupl`, and do not print a consultation address of any authority.
  Omit the official logos.
- **B-BR-FIS-183 — Pages.** A4 portrait for model 55 and for DANFSe. Paper
  rolls of 80 mm or 58 mm for model 65, chosen by the user, 80 mm first.
  Split long item lists into numbered pages, without cutting an item, and
  repeat the identification on each one. DANFSe has exactly one page and
  shortens long text with an ellipsis as its technical note provides.
- **B-BR-FIS-184 — Isolation.** While the representation is open, a print
  command from the button or from the browser prints only its pages. No
  other panel content, page title, address, date or browser header reaches
  the paper. Write nothing to storage, history, URL, clipboard, console or
  logs and do not offer a file. Closing, editing the form, leaving the
  section, changing the company or losing the session removes it at once.
- **B-BR-FIS-185 — Reading.** Use native controls, a focused heading, a
  status message, a named region for each page, term and description pairs
  and real table headers. On screen the fields reflow from 390 px without a
  horizontal page scroll. Only the item table may scroll inside its region.

- **B-BR-FIS-274 — Several items.** Accept the Simples layout of a
  [goods document](goods-document.md) with freight, discount and one to four
  payments in cash, credit card, debit card or Pix. The items must add up to the
  printed products, freight and discount. These must give the document total, and
  the payments must equal it. Accept only the
  invented acquirer and approval codes of the serializer, and never print them.
  Refuse freight on model 65 and the layout with CBS and IBS, whose place on the
  paper was not reviewed.

## BUC-FIS-180 — Print a rehearsal

1. Prepare a goods XML or a DPS preview. Without a verified result there is
   nothing to open.
2. Choose **Ver representação para impressão**. For model 65 choose the
   paper width. The heading receives focus and the page count is announced.
3. Review the pages. Choose **Imprimir representação** and select the same
   paper in the browser, at 100% scale.
4. Close it or change any field to discard it. If the XML cannot be
   represented, the panel explains it and shows no page.

## Layout sources

Opened on 2026-12-29. A layout note governs the paper of an authorized
document. Following its arrangement here grants no fiscal meaning.

| Representation | Source and version | Applied here |
|---|---|---|
| DANFE, model 55 | [MOC 7.0 Annex II](https://www.confaz.fazenda.gov.br/legislacao/arquivo-manuais/moc7-anexo-ii-manual-especificacoes-tecnicas-danfe-codigo-barras.pdf), version 7.00, October 2020, §§3, 3.1.7, 3.3, 3.5–3.8.1 and Annex III.02 | A4 portrait on loose sheets, block order, mandatory item columns, 2–8 mm margins, minimum type sizes in Times New Roman or Courier New, and the content repeated on additional sheets. |
| DANFE NFC-e, model 65 | [Technical manual](https://www.confaz.fazenda.gov.br/legislacao/arquivo-manuais/manual_de_especificacoes_tecnicas_do_danfe_nfc-e_qr_code-versao-5-0.pdf), version 5.0, February 2018, §§3.1–3.4 | Divisions I to VIII, paper of at least 56 mm, side margins of at least 2 mm, a 25 mm area for the QR code, the unidentified consumer text and the homologation text. |
| DANFSe | [Technical note 008](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/rtc/nt-008-se-cgnfse-danfse-20260714-v1-02.pdf/@@display-file/file) of SE/CGNFS-e, version 1.02, 14 July 2026, §§2–2.4.5 and Annex I. [The notice](https://www.gov.br/nfse/pt-br/noticias/danfse-novos-ajustes-de-leiaute-e-prorrogacao-do-prazo-para-adequacao) sets 3 August 2026 for adoption. | Title DANFSe v2.0, one A4 page, 1.5–2 mm margins, block order, fixed texts for the recipient and intermediary, character limits, a dash for absent data and the red line NFS-e SEM VALIDADE JURÍDICA. |

For several items the two manuals set these points, read again on 2026-12-29.
The [DANFE manual](https://www.confaz.fazenda.gov.br/legislacao/arquivo-manuais/moc7-anexo-ii-manual-especificacoes-tecnicas-danfe-codigo-barras.pdf)
(SHA-256 `729c04fd1374188c29eb21ca60342741b24a014003d4c2ff1bbb455bb1a6a60e`, §3.1.10)
prints the freight as code and payer. The
[NFC-e manual](https://www.confaz.fazenda.gov.br/legislacao/arquivo-manuais/manual_de_especificacoes_tecnicas_do_danfe_nfc-e_qr_code-versao-5-0.pdf)
(SHA-256 `1121a36f1dc60b64cfb907655959e63084334df54822ceebfdda10a05bd0d604`, §3.1.3)
prints the discount and the amount to pay only when a discount or addition exists,
and one amount for each payment method. It is older than Pix, so that label is a
local choice.

The text of note 008 was read from the [copy published by Fenacon](https://fenacon.org.br/wp-content/uploads/2026/07/nt-008-se-cgnfse-danfse-20260714-v1-02.pdf),
SHA-256 `ed1f733cb1f0936ef18a40668a8e3cfce07d5ab97c2cbcc8d286bb393b876c28`.
The official page names the same version and file, but its bytes were not
compared.

**UNCONFIRMED.** Versions 6.0 and 6.1 of the DANFE NFC-e manual could not be
opened, because the certificate chain of the national portal failed
verification. A [secondary report](https://documentacao.senior.com.br/exigenciaslegais/noticias/federal/2026/2026-12-08-nfc-e-manual-de-padroes-tecnicos-versoes-2-00-e-3-00-versao-6-1-reforma-tributaria-danfe-nfc-e-recebe-proposta-de-ajuste)
describes 6.1 as a proposal of December 2026 that adds informative IBS, CBS
and IS totals. The model 65 layout must be compared with the edition in
force, and with the rules of Mato Grosso, before any real use. Whether a
technical note after October 2020 changed the DANFE layout for this scenario
is also UNCONFIRMED.

## Differences from an official paper

- The barcode, QR code, consultation address and logos are absent by rule.
  The sentence about checking authenticity by QR code is absent as well,
  because it would be false here.
- The protocol field says that the document was not authorized.
- The optional receipt stub, invoice and ISSQN blocks of the DANFE and the
  optional receipt stub of the DANFSe are omitted. Both sources allow it.
- The item table of the DANFE keeps gross amounts. The share of each item in the
  freight and discount, and the payments of model 55, stay in the XML only.
- A DPS has no NFS-e key, number, status, calculated tax, provider name or
  net value. These fields show a dash.
- For a buyer in another city the XML has only the IBGE code. The page shows it
  with a dash for the city name. A [withheld rate](nfse-variants.md) appears in
  the additional information as declared in the DPS, never as the applied rate.
- The approximate tax total comes from `pTotTribSN`. Note 008 only words the
  federal, state and municipal values, so the wording for this single
  percentage is UNCONFIRMED.
- Each roll page is 297 mm long. A browser cannot ask for a variable length.
  The printer driver may cut earlier.

## Checks

Run `node --test tests/fiscalprint.test.mjs` in `business-web`. The
[company browser procedure](panel.md#buc-fis-web-10--rehearse-the-goods-xml)
opens every representation in Chrome at 390 px and 1440 px, exports the
print output with one and many pages and reads each page back with
`pdftotext`. It needs Poppler. The beta sale has a single item, so both tests
also read four [samples](../../../contracts/testdata/enterprise/fiscal/goods-document-55-3.xml)
with 3 and 20 items. The Go test `TestPrintSamplesAreSerializerOutput` compares
each file with the bytes of the serializer. No route produces such a document.
