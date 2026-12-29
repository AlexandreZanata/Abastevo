# Sorriso, MT · Fiscal beta admission

**Decision on 2026-12-28.** Sorriso is the candidate municipality,
[IBGE 5107925](https://www.ibge.gov.br/cidades-e-estados/mt/sorriso.html),
UF 51. No establishment, tax representative, certificate or test transaction
has been authorized. Permit private drafts and synthetic tests only. Keep
issuance, tax calculations for filing, automatic routing and production
credentials disabled. A postal address alone cannot select the jurisdiction
of consumption, ISS incidence, delivery or the authorized issuer.

## Choose the route before collecting credentials

| Proposed transaction | Official evidence | Beta decision |
|---|---|---|
| Ordinary service supplied by a Simples Nacional ME/EPP with competence on or after 2026-11-01 | [Sorriso notice, 2026-11-03](https://site.sorriso.mt.gov.br/noticia/empresas-do-simples-devem-emitir-notas-de-servico-por-canal-exclusivo-6ae9d31266564) confirms national web or API issuance. [National guidance under CGSN 191](https://www.gov.br/nfse/pt-br/noticias/nfs-e-informa-diretrizes-sobre-a-obrigatoriedade-da-emissao-da-nfs-e-nacional-para-optantes-do-simples-nacional) uses competence, independent of local issuer availability or municipal registration. | First candidate for [Sefin restricted testing](nfse-integration.md). Require evidence of regime at competence, provider authority and applicability. Check ISS and IBS/CBS obligations independently of the issuer change. |
| Earlier competence, historical correction, substitution or cancellation | The same national guidance preserves the previous channel for earlier competences in municipalities using their own issuer. | Resolve the historical route and linked original document. Never move the competence date to fit the beta. |
| Other regimes and municipal services | [City issuance portal](https://site.sorriso.mt.gov.br/servico/8/body) links to the local service. [Authenticity check](https://site.sorriso.mt.gov.br/servico/69/confirmacao-de-autenticidade-nfs-e) and [occasional invoice](https://site.sorriso.mt.gov.br/servico/142/body) are separate procedures. | No current municipal integration specification, approved test URL or regime-wide switch was established by those pages. Obtain written confirmation of the applicable issuer, rules and test contract from the municipality. Do not automate the portal or infer a web service from its vendor. |
| MEI service provider | [Municipal guidance on MEI](https://site.sorriso.mt.gov.br/noticia/entra-em-vigor-obrigatoriedade-da-emissao-de-notas-eletronicas-para-meis-64f0b45cb236a) describes the earlier national transition. | Separate classification and acceptance. The current adapter requires ordinary status 100 and excludes MEI status 107. |
| Sale of goods, interstate sale or transfer subject to ICMS | [MT model 55 guidance and legislation](https://www5.sefaz.mt.gov.br/-/nf-e-1) refers to RICMS/MT and Portaria 160/2021. [Obligation and exceptions](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74922905&s=74923222) and [voluntary registration](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74922905&s=74923444) depend on the taxpayer. | Require current IE, establishment status, applicable accreditation or documented exception, correct operation, certificate and model-specific authorization tests. A goods sale cannot use the service adapter. |
| Eligible in-state retail sale to final consumer | [MT model 65 guidance](https://www5.sefaz.mt.gov.br/-/nfc-e-1) refers to Portaria 177/2021. [Applicability](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74924341&s=74925306) permits 55 instead and requires 55 above BRL 200,000. [Voluntary registration and CSC](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74924341&s=74925558) explain the restricted taxpayer menu. | Verify current limits, recipient, final use, ICMS status, delivery, exceptions, credit and payment integration. Check accreditation and the QR/CSC rules for the active version and environment. Never store a CSC in the web app. |

For mixed workshop labor and parts, classify each line and allocate each
amount once. A buyer recording stock receipts, fuel or expenses needs the
supplier document and matching evidence. Never generate an outgoing invoice
from the incoming expense. See [model choice](regulatory-calendar.md#document-choice)
and the [cross-model rules](../modules/fiscal-issuance.md).

## Municipal ISS checks

The [city ISSQN registration service](https://site.sorriso.mt.gov.br/servico/71/imposto-sobre-servicos-de-qualquer-natureza-issqn)
identifies the service list in Lei Municipal 2.285/2013 and describes the
JUCEMAT registration workflow. Match each service to the current law and
amendments using the [city council legislation index](https://sorriso.mt.leg.br/legislacao/leis-municipais).
Confirm the municipality of incidence, liable party, retention, applicable
regime, exemptions, deductions and remittance procedure for the competence.
A registration result does not settle these questions. Only record the
outcome needed for the scoped private review. Keep partners' identity papers
and original incorporation documents in their authorized registration flow.

## State integration evidence

SEFAZ-MT lists the [payment linkage duty](https://www5.sefaz.mt.gov.br/web/sefaz/servicos?c=16773297&e=74924341&s=74926054)
under Decreto 599/2023 and Portaria 262/2023. Check current amended annexes,
CNAE, effective dates and exceptions against the actual establishment.
For applicable transactions test electronic payment linkage, including Pix,
cards, multiple tenders, reversals and refunds, with the merchant's acquirer
and POS. A Stripe subscription to Abastevo cannot supply this evidence.

Consult the live MT rows of the [NF-e directory](https://dfe-portal.svrs.rs.gov.br/Nfe/Servicos)
and [NFC-e directory](https://dfe-portal.svrs.rs.gov.br/Nfce/Servicos) before
pinning any WSDL. The following version 4.00 entries are references for
review. No SOAP request was sent.

| Model | Homologation | Production reference |
|---|---|---|
| 55 | [Status](https://homologacao.sefaz.mt.gov.br/nfews/v2/services/NfeStatusServico4) and [authorization](https://homologacao.sefaz.mt.gov.br/nfews/v2/services/NfeAutorizacao4) | [Authorization](https://nfe.sefaz.mt.gov.br/nfews/v2/services/NfeAutorizacao4) |
| 65 | [Status](https://homologacao.sefaz.mt.gov.br/nfcews/services/NfeStatusServico4) and [authorization](https://homologacao.sefaz.mt.gov.br/nfcews/services/NfeAutorizacao4) | [Authorization](https://nfce.sefaz.mt.gov.br/nfcews/services/NfeAutorizacao4) |

For each model separately verify status, authorization, receipt handling,
protocol lookup, events, numbering gaps, printed output and applicable
contingency. Resolve technical responsible party and CSRT applicability
from current MT notices before approval. An available endpoint alone gives
no evidence of enrollment, credentials or acceptance.

## Admission and verification sequence

1. Obtain an explicit establishment mandate for restricted testing, legal
   basis for data use, accountant approval, model, date range and a named
   revocation owner. Record evidence privately and keep references opaque.
2. For the candidate service provider confirm CNPJ, IM where applicable,
   activity, regime history, national registration, representative, service
   classification, municipality of supply and incidence, rate, withholding,
   deductions, recipient and competence with the accountant. Review effective
   municipal parameters through the [official API directory](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/apis-prod-restrita-e-producao).
   Do not seed a default ISS percentage.
3. Verify certificate custody, trust chain, revocation, XMLDSig policy, XSD
   revision, Swagger export and route-specific business rules. Use the
   restricted environment exclusively. Keep supplier, customer and credential
   data out of fixtures, telemetry and browser URLs.
4. Run approved positive and negative cases with evidence for duplicate
   numbers, delayed replies, identity mismatch, wrong competence, wrong
   regime, revoked authority and restoration of the private archive. Prove
   recovery without a duplicate sale. Review cancellation and substitution
   separately before offering a lifecycle.
5. Require fresh technical, tax, operational and owner sign-off for each
   production route. Until then show a draft-only beta with no fiscal value.
   Never infer eligibility from the city, a test payment or another company's
   result.
