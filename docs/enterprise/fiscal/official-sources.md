# Official sources and interfaces for Brazilian issuance

Use with the [article and effective-date matrix](regulatory-calendar.md).
Review date **2026-12-28**. The links below are discovery and integration
references. They convey no credential, license to redistribute data, or
authorization to call a production service. Protect even test credentials.
An agent may read public manuals. Signing, submission, event registration,
manifestation and retrieval of private documents require separate authority.

## Which connector does what

| Purpose | Source of truth | Boundary |
|---|---|---|
| Rules, effective dates and tables | Published law, official acts, approved technical packages and jurisdiction rules | Ingest reviewed versions before use. No network dependency in the calculation. |
| Issue 55 or 65 | State-authorized service directory and matching XML protocol | Resolve by model, UF, authorizer, environment, mode, operation and version. |
| Issue NFS-e | Competent national or municipal issuer | A DPS is the submitted declaration. The issuer generates the NFS-e. |
| Read inbound documents | Authorized distribution or consultation for the interested party | Never use issuance, a public QR page or an ANP record as a private retrieval grant. |
| Report and compare | Accounting, assisted assessment and official calculators | Independent reconciliation. A positive simulation cannot authorize a document. |

## Reference ingestion

| Input and owner | Official entry point | Access and acceptance |
|---|---|---|
| Acts and dates | [RFB legislation](https://www.gov.br/receitafederal/pt-br/acesso-a-informacao/acoes-e-programas/reforma-tributaria-do-consumo/legislacao/), [CGIBS joint acts](https://cgibs.gov.br/atos-conjuntos), [regulations](https://cgibs.gov.br/regulamentos), [RTC calendar](https://www.gov.br/receitafederal/pt-br/acesso-a-informacao/acoes-e-programas/reforma-tributaria-do-consumo/orientacoes-da-reforma-tributaria/cronograma) | Review text and annexes, relevant court decisions, revocations and local transposition. Never execute scraped instructions. |
| Goods and retail XML | [SVRS NF-e documents](https://dfe-portal.svrs.rs.gov.br/Nfe/Documentos), [SVRS NFC-e documents](https://dfe-portal.svrs.rs.gov.br/Nfce/Documentos), [MOC overview](https://www.confaz.fazenda.gov.br/legislacao/arquivo-manuais/moc7-visao-geral.pdf), [layout and validation annex](https://www.confaz.fazenda.gov.br/legislacao/arquivo-manuais/moc7-anexo-i-leiaute-e-rv.pdf), [ATC 14](https://cgibs.gov.br/upload/arquivos/202612/05073640-ato-tecnico-conjunto-atc-14.pdf) | Download the matching ZIP/XSD including imports, technical note, implementation calendar, response codes, events, QR/DANFE and contingency instructions. Base MOC alone is insufficient. |
| Service XML and dictionaries | [Restricted packages](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita), [production packages](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual), [municipal participation](https://www.gov.br/nfse/pt-br/municipios/municipios-conveniados) | Match environment, version and release. Take DPS/NFS-e and event XSDs plus annexes I, II and A–C for cities, countries, service/NBS and operation indicators. Verify the active issuer, municipal parameters and service code effective for the competence. |
| IBS/CBS tax situation and classification | [Conformidade Fácil table](https://dfe-portal.svrs.rs.gov.br/Dfe/ClassificacaoTributaria), [SVRS API announcement](https://dfe-portal.svrs.rs.gov.br/Cff/Noticias/3007), [validation tool](https://dfe-portal.svrs.rs.gov.br/Cff/ValidadorRtcNfe) | [GET classTrib](https://cff.svrs.rs.gov.br/api/v1/consultas/classTrib) returns JSON via ICP-Brasil mutual TLS. Use the published filters only. SVRS recommends one daily GET per company. Cache, never poll per invoice. Check CST, cClassTrib, validity, indicators, allowed models, reduction and compatible credit tables. |
| Goods classification | [RFB download instructions](https://www.gov.br/receitafederal/pt-br/assuntos/aduana-e-comercio-exterior/classificacao-fiscal-de-mercadorias/download-ncm-nomenclatura-comum-do-mercosul), [Siscomex NCM JSON](https://portalunico.siscomex.gov.br/classif/api/publico/nomenclatura/download/json) | See the [versioned MDIC check](ncm.md). Keep leading zeros, full leaf, validity and legal act. A current download cannot reconstruct historical versions. Separately obtain effective CFOP, CEST/ST, GTIN rules, UF cBenef, FCP and interstate tables from CONFAZ, model notes and the competent UF. |
| People, establishments and places | [RFB CNPJ transition and test material](https://www.gov.br/receitafederal/pt-br/acesso-a-informacao/acoes-e-programas/programas-e-atividades/cnpj-alfanumerico), [municipal and country annexes](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual) | Validate numeric and alphanumeric identities by version, IBGE codes and jurisdiction history. Verify registration status, IE, IM, CCC/LCC and representation through permitted channels. A valid check digit proves format only. |
| Product and agent | [ANP retailer file and metadata entry](https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/arquivos-dados-cadastrais-dos-revendedores-varejistas-de-combustiveis-automotivos/dados-cadastrais-revendedores-varejistas-combustiveis-automoveis.csv/view), [ANP station consultation](https://www.gov.br/anp/pt-br/assuntos/distribuicao-e-revenda/revendedor/consulta-posto-web-1), [SIMP](https://www.gov.br/anp/pt-br/acesso-a-informacao/perguntas-frequentes/agente-economico/simp), [LMC](https://www.gov.br/anp/pt-br/acesso-a-informacao/perguntas-frequentes/agente-economico/livro-de-movimentacao-de-combustiveis) | Match the effective ANP product to the invoice fuel table, NCM, category, establishment, mixture and authorized activity. Do not ingest registry data into a public document index. ANP surveys never set a commercial amount, tax rate or mandate. |
| Fuel taxation | [ICMS 15/23](https://www.confaz.fazenda.gov.br/legislacao/convenios/2023/CV015_23), [199/22](https://www.confaz.fazenda.gov.br/legislacao/convenios/2022/CV199_22), [SCANC](https://portal.fazenda.sp.gov.br/servicos/scanc), [CBS instrument and amendment history](https://normas.receita.fazenda.gov.br/sijut2consulta/link.action?idAto=154060), [unit methodology](https://normas.receita.fazenda.gov.br/sijut2consulta/link.action?idAto=153937) | Load product, stage, legal unit, rate, conversion, origin and effective interval per tax. Use the current annex and UF implementation. Block conflicting or missing rates. |
| Simulation and assessment | [RFB RTC manuals](https://www.gov.br/receitafederal/pt-br/centrais-de-conteudo/publicacoes/manuais/reforma-tributaria-do-consumo), [CBS pilot named by RFB](https://piloto-cbs.tributos.gov.br/) | Use only authorized test fixtures and matching release. Compare line components, totals and settlement evidence. Verify availability before a test. The pilot is independent of SEFAZ or NFS-e homologation. |

For a change review, compare the actual service directory and trusted
origin for each of AC, AL, AP, AM, BA, CE, DF, ES, GO, MA, MT, MS, MG, PA,
PB, PR, PE, PI, RJ, RN, RS, RO, RR, SC, SP, SE and TO. A shared virtual
authorizer does not imply shared local rules. Record the state and municipal
source links on the [admission record](implementation.md#route-admission)
before enabling the selected jurisdictions.

**Version cross-check.** SVRS listed NT 2025.002 v1.62 and NT 2026.011
v1.01 on 23 December, and NT 2026.007 v1.12 and NT 2026.012 v1.00 on
24 December. Its schema archive also lists package 010i v1.02 with earlier
note references. Reconcile effective XML, events and validation rules
individually. Include NT 2023.001 for ICMS monophase, 2025.001 for QR and
synchronous changes, 2026.004 for CNPJ, and the payment, net-value and
Simples notes. Check [local implementation notices](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/HistoricoDeImpla.html) against the national
edition. These observed versions are starting points for a diff.

### Version status of 2026-12-29

This check covers only the items below. It does not change the general review
date. **Confirmed** means that the publisher's own page or file was read on
that day. **UNCONFIRMED** means that no official text was read for the fact.
Never code an UNCONFIRMED item as a rule.

| Item | Status | What was read and what is missing |
|---|---|---|
| NT 2026.013 | **UNCONFIRMED** | The SVRS list does not contain it. Only secondary pages mention a v1.00 with IS fields and dates in 2027. No official text or date. |
| NT 2026.012 v1.00 | Publication confirmed, dates **UNCONFIRMED** | SVRS lists it on 24 December, with the final product value. The dates come only from secondary pages. |
| NT 2026.010 | Publication confirmed, version **UNCONFIRMED** | SVRS lists v1.00 of 1 October. The Paraná history lists v1.10 for the DANFE layout, in production by January 2027. |
| NT 2026.007 | Publication confirmed, v1.12 dates **UNCONFIRMED** | SVRS lists v1.12 of 24 December. The Paraná history stops at v1.11, in production on 16 November 2026. |
| NT 2026.005 v1.01 | Confirmed | SVRS lists it on 2 December. The Paraná history gives production on 14 December 2026 for the Simples fields. |
| NT 2026.002 | Dates confirmed, text **UNCONFIRMED** | SVRS lists v1.10a and v1.11. The Paraná history gives 1 September for tests and 5 October 2026 for production of the alerts. The wording and the MT value of the W16-40 table came from no official file. |
| NT 2023.002 v1.02 | Confirmed | SVRS lists it on 26 October. The Paraná history ends asynchronous batches on 1 February 2027 in tests and 5 April 2027 in production. |
| Schema package 010i | v1.02 confirmed, v1.03 **UNCONFIRMED** | SVRS lists v1.02 of 7 December as the only 010i. Keep the local pin on v1.02. |
| Law 15,588/2026 | Confirmed, with a conflict | Art. 40 III starts the IS chapter on 2 February 2027. The joint guidance says 1 March. See the [calendar](regulatory-calendar.md). |
| Joint Act RFB/CGIBS 27/2026 | Confirmed | Its § 1 sets 1 March 2027 for Simples taxpayers outside the regular CBS/IBS regime. |
| Ajuste SINIEF 32/25 | Confirmed | From 14 December 2026 an outgoing NF-e cannot refer to an NFC-e, except a complementary one. |
| Portaria SEFAZ-MT 177/2021 | Confirmed | Art. 8 requires CPF or CNPJ of the NFC-e consumer from BRL 1,000. |
| MT QR and consultation addresses | **UNCONFIRMED** | The MT service page does not publish them. Secondary pages disagree on the scheme. The rehearsal keeps its inert `example.invalid` address. |

The lists read were the [SVRS NF-e documents](https://dfe-portal.svrs.rs.gov.br/Nfe/Documentos) and the
[local implementation notices](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/HistoricoDeImpla.html). The national NF-e portal and the ENCAT page
failed the certificate check and were not read.

On the same day the 26 cases of the [transition export](#transition-checklist-for-agents)
were compared again with the calendar. These official texts were read for it:

- Joint Acts 4, 7, 8, 12 and 27, and the December joint guidance.
- PGFN statement of 23 December, CGSN 191 guidance and ITI committee guidance.
- ADCT arts. 125 to 128, and LC 214 arts. 172 to 180 and 344.
- Clause 7 of Convênios ICMS 15/23 and 199/22, and Ajustes SINIEF 07/05 and 19/16.

No date or category changed. The collection case gained the IS conflict and the
technical case gained the asynchronous batch dates. The Senate resolution, the
STF dockets, LC 227, Joint Act 26, the two joint fuel instruments, ICP-Brasil
Resolution 211 and the other LC 214 articles were not opened again. They keep
the review of 28 December.

## NF-e and NFC-e service discovery

- [NF-e production and homologation by authorizer](https://dfe-portal.svrs.rs.gov.br/Nfe/Servicos) and
  [NFC-e production and homologation by authorizer](https://dfe-portal.svrs.rs.gov.br/Nfce/Servicos) list the service
  URLs and versions. Verify the responsible SEFAZ or virtual authorizer and
  assigned contingency provider for each operation. Never construct a test
  URL by editing a production hostname. [Paraná's NFC-e service page](https://sped.fazenda.pr.gov.br/NFCe/Pagina/Web-Services-NFC-e)
  illustrates the extra state check. It grants no coverage elsewhere.
- Bind approved HTTPS origins, WSDL operations, SOAP versions, namespaces,
  timeouts, TLS identity, XML signature profile and signed element IDs to a
  reviewed adapter. Do not send credentials across redirects. Validate
  responses against pinned local schemas without external resolution.
- For 65 pin state QR and consultation hosts per environment, QR revision,
  print and contingency rules, and CSC identifier and secret **only where
  required by that version**. Test the actual printed code with the approved
  reader. Never log the URL or expose a CSC to a web client.

| Intent | Service family to verify in that directory | Evidence to keep privately |
|---|---|---|
| Readiness | `NFeStatusServico`, applicable `NFeConsultaCadastro` | Availability and registration observation with age. Neither approves an invoice. |
| Authorization | `NFeAutorizacao`, `NFeRetAutorizacao` when an asynchronous receipt is supported | Signed XML, batch and receipt where used, per-document result, key, environment, digest and protocol. Enforce synchronous-only cases. |
| Recovery | `NFeConsultaProtocolo` and the applicable receipt query | Matched document and subsequent events. A missing first lookup is inconclusive. |
| Events | `RecepcaoEvento` and model-specific RTC events | Signed event, referenced key, type, sequence, registration result, protocol and effect. Verify the actor. |
| Gaps | `NFeInutilizacao` | Unused range, year, reason and accepted protocol. A transmitted document cannot be voided as a gap. |
| Inbound only | `NFeDistribuicaoDFe` in the national environment under NT 2014.002 and revisions in the [model documents](https://dfe-portal.svrs.rs.gov.br/Nfe/Documentos) | Lawful interested party, bounded decompression, per-party cursor, summaries, full XML if allowed, events and any required manifestation. Do not assume this distributes NFC-e. |

For authorized `distNSU` reads, coordinate all clients of the same fiscal
identity. Persist the last committed `ultNSU` with data, deduplicate by
document and event identity and record `maxNSU`. Observe the current usage
limits including the one-hour idle interval after `cStat=137` and the block
on `656`. Do not reset the cursor to bypass a limit. A summary, access key
or manifestation of awareness cannot establish acceptance of the supply.
Obtain explicit legal authority for each consequential manifestation.

[CT-e services](https://dfe-portal.svrs.rs.gov.br/Cte/Servicos) and [MDF-e services](https://dfe-portal.svrs.rs.gov.br/Mdfe/Servicos) are separate integrations.
If required, stop routing to 55/65/NFS-e as a substitute. Record the
responsible carrier, own-transport, vehicle, cargo and closing obligations
and require their own review before transport.

## NFS-e interfaces

The [official API directory](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/apis-prod-restrita-e-producao), [NT 009 deployment notice](https://www.gov.br/nfse/pt-br/noticias/releases-1-2-e-3-em-producao) and
[production documentation](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual) distinguish layout 1.01 (NT 004 + 007)
and 1.02 (NT 009 releases 1–3). At review both production tracks were
published. Do not assume the retirement date, a separate restricted v2
hostname or interchangeability of payloads. The links below open service
**documentation**, not submission URLs.

| Service | Restricted production | Production |
|---|---|---|
| National issuer, Sefin | [Sefin test](https://sefin.producaorestrita.nfse.gov.br/API/SefinNacional/docs/index) | [1.01](https://sefin.nfse.gov.br/SefinNacional/docs/index) and [1.02](https://sefin.nfse.gov.br/v2/docs/index) |
| Municipal parameters | [Test parameters](https://adn.producaorestrita.nfse.gov.br/parametrizacao/docs/index.html) | [Live parameters](https://adn.nfse.gov.br/parametrizacao/docs/index.html) |
| ADN taxpayer services | [Test distribution](https://adn.producaorestrita.nfse.gov.br/contribuintes/docs/index.html) | [Live distribution](https://adn.nfse.gov.br/contribuintes/docs/index.html) |
| ADN sharing, authorized participants only | [Test ADN](https://adn.producaorestrita.nfse.gov.br/docs/index.html) | [ADN 1.01](https://adn.nfse.gov.br/docs/index.html) and [ADN 1.02](https://adn.nfse.gov.br/v2/docs/index.html) |

1. Resolve art. 28 routing first. Load effective municipal agreement, service,
   applicable rates, benefits, withholding, exceptions and registration.
   If a local issuer is required, obtain its actual contract, authentication,
   RPS/DPS mapping, batch polling, cancellation, replacement and homologation
   evidence. Missing evidence blocks the municipality.
2. From the matching manual and OpenAPI, verify actual base path, client
   certificate and delegation requirements, DPS ID, XML signature, UTF-8,
   compression and Base64 envelope, limits, JSON error contract and schema.
   Validate XML before encoding and bound the response after decompression.
3. Where the selected version exposes them, use `POST /nfse` to submit the
   DPS, `HEAD` or `GET /dps/{id}` to reconcile and `GET /nfse/{chaveAcesso}`
   to retrieve the generated document. Verify issuer, competence, environment,
   identity and authority response. Keep the DPS identifier distinct from
   the resulting key. Register permitted events via the documented
   `POST /nfse/{chaveAcesso}/eventos` and query their results.
4. Use the taxpayer ADN distribution contract only for separately entitled
   reads. Keep its NSU, retention and limits separate from NF-e. Never use
   a municipal sharing credential as an issuer credential.

## Admission and refresh

Use the [source-admission principles](../source-admission.md) and the
[enterprise security policy](../privacy-security.md). A legal source, a
technical package and an organization's private credentials have different
owners. Preserve this proposed record per artifact and per route outside Git.

| Required field group | Contents |
|---|---|
| Identity | Publisher, legal identifier and provision, canonical URL, final authorized origin, environment, model, jurisdiction, revision and predecessor. |
| Integrity | Retrieval time in UTC, media type, byte count, SHA-256 of original and normalized content, publisher signature result if present, parser version and record count. Hashes detect change, they do not establish legal authority. |
| Applicability | Publication, effective and end instants, competence, test and production deployments, enforcement date, tax stage, unit, local clock, rule IDs, exceptions and supersession reason. |
| Admission | Source rights, owner, fiscal and security reviewers, approval expiry, test vector set, known differences, fallback version, rejection reason and disabled combinations. |

Fetch public sources through allowlisted HTTPS only. Treat redirects, HTML
maintenance pages, malformed encodings, invalid certificates, untrusted
imports, zip bombs, macros and spreadsheet formulas as untrusted input.
Quarantine unexpected files. Parse in isolation with byte, entry, depth,
row and time limits, without network, formula evaluation or executable
content. Validate uniqueness, classification coverage, units, intervals,
referential integrity and changes against the previous approved set.

Proposed cadence is daily discovery within publisher limits, again before
a release or legal boundary, plus an immediate review on official notice.
A changed file under the same URL creates a new candidate. Publish only a
reviewed, immutable set atomically after diff and regression tests. Retain
prior versions for replay. During a source outage continue only within the
last version's proven scope and validity. Block the affected route at expiry.
Rollback may restore a legally valid version only. Otherwise pause and alert.

## What the link review covers

Public catalogs and legal texts were inspected for relevance and date.
The service documentation addresses were compared with the publisher's
directory. Table and pilot URLs identify the publisher's advertised
interfaces. No taxpayer data, API credential, certificate, production request,
provider approval or successful homologation was used as evidence. Some
portals require JavaScript, mutual TLS or a permitted participant. A successful
page load alone proves neither the binary version nor service availability.

## Offline index for agents

Use the reviewed links as discovery evidence. Run the following at the
repository root to export source URLs, publisher hosts, documentation
references and the six public document checksums used during validation.

```sh
python3 -B scripts/fiscal_contract/sources.py > /tmp/abastevo-fiscal-sources.json
```

The [2026-12-29 merchandise addendum](products.md) includes a separate
[Annex I verification](ncm.md). Its publication date does not update
the general legal review date.

The [generator](../../../scripts/fiscal_contract/sources.py) reads the
technical and legal Markdown files locally. It does not contact any URL.
A change of publisher requires review. Resolve each reference against
the exact Git revision that produced the index and check the source's
legal and technical scope separately. Treat the host category as a
navigation aid only. No entry grants network, signing, transmission or
production authority. A missing digest means that the index offers no
pinned file for comparison. The catalog is not an allowlist for an agent
or an automatic synchronizer.

## Transition checklist for agents

**B-BR-FIS-025 / BUC-FIS-TRANSITION.** An agent preparing a transition
review needs the original language, dates, conditions and references in
the [2027–2030 calendar](regulatory-calendar.md). Generate a second local
JSON artifact alongside the source index.

```sh
python3 -B scripts/fiscal_contract/transition.py > /tmp/abastevo-fiscal-transition.json
```

Use the same revision for both exports. Preserve the calendar SHA-256,
review date and line numbers. Index the change table, fuel boundaries,
cancellation and substitution table, and selected exceptions. Keep
the court warning with every export. Keep collection guidance, filing
schedules, pending technical deployments and enacted rules separate,
even on the same day. Retain original windows, never invent a start date
for an annual review or infer deployment from a normative date.

Use dates to locate boundary tests only. Read the complete calendar,
including its controls for rates, regimes, liability, scope and privacy.
Review every applicable source against the jurisdiction, taxpayer and
competence, including later instruments and court proceedings. Resolve any
conflict with a fiscal reviewer. The export is deliberately incomplete as
a rule engine. No output may authorize network activity, an effective rate,
a filing, a calculation, document transmission or automatic cancellation.
The [2026-12-29 merchandise addendum](products.md) includes a separate
[Annex I verification](ncm.md). Its publication date does not update
the general legal review date.

The [generator](../../../scripts/fiscal_contract/transition.py) binds
26 cases to the exact reviewed calendar. Review changes to its text,
publications and boundaries before updating the SHA-256 pin and tests.
Do not regenerate the pin automatically.
