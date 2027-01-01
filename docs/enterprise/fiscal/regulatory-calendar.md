# Brazilian invoice rules and transition, 2027–2030

**Documentary review as of 2026-12-28.** Scope is the national framework
material to [Empresas issuance](../modules/fiscal-issuance.md) for goods,
fuel retail and services. This is a technical reading of official publications,
with no taxpayer, state, municipal or professional sign-off. No rate, legal
opinion or endpoint is authorized for production by this review.

## How to use the evidence

- **Law** identifies a published rule with the article to review. **Guidance**
  identifies an authority's operational interpretation or schedule. **Pending**
  requires a subsequent instrument, local rule, court update or taxpayer evidence.
  Engineering controls in the [implementation guide](implementation.md) are proposed.
- Start with [EC 132/2023, ADCT arts. 125–130](https://www2.camara.leg.br/legin/fed/emecon/2023/emendaconstitucional-132-20-dezembro-2023-795084-publicacaooriginal-170513-pl.html), the
  [updated LC 214/2025](https://www2.camara.leg.br/legin/fed/leicom/2025/leicomplementar-214-16-janeiro-2025-796905-normaatualizada-pl.html) and [LC 227/2026](https://www2.camara.leg.br/legin/fed/leicom/2026/leicomplementar-227-13-janeiro-2026-798657-normaatualizada-pl.html), including amendments,
  effective dates, exceptions and annexes. Read [Decree 12,955/2026](https://www2.camara.leg.br/legin/fed/decret/2026/decreto-12955-29-abril-2026-799019-normaatualizada-pe.html)
  as amended by [Decree 13,194/2026](https://www2.camara.leg.br/legin/fed/decret/2026/decreto-13194-2-dezembro-2026-800366-publicacaooriginal-182309-pe.html) together with [CGIBS Resolution
  6/2026 and amendments 13 and 23](https://cgibs.gov.br/regulamentos). The common document rules are
  in arts. 112–151. [Joint Act RFB/CGIBS 12/2026](https://cgibs.gov.br/upload/arquivos/202612/14071000-ato-conjunto-rfb-cgibs-12-09-12-dou-958751507-0-1.pdf) details the models
  and events. A technical note governs its schema and validations within that law.
- Also resolve the current ICMS agreement, UF law and RICMS, municipal ISS
  law and provider rules. Decree art. 151 preserves compatible earlier
  specifications on a transitional basis through 2032. A national schema
  does not displace an applicable local obligation.
- For each release, check [RFB legislation](https://www.gov.br/receitafederal/pt-br/acesso-a-informacao/acoes-e-programas/reforma-tributaria-do-consumo/legislacao/), [joint acts](https://cgibs.gov.br/atos-conjuntos),
  court developments, the [official schedule](https://www.gov.br/receitafederal/pt-br/acesso-a-informacao/acoes-e-programas/reforma-tributaria-do-consumo/orientacoes-da-reforma-tributaria/cronograma), the model's publication
  channel and the relevant gazettes for superseding acts. Record publication,
  legal effect, application to the particular supply, deployment and actual
  enforcement separately. Escalate unresolved conflicts to the fiscal reviewer.

## Change calendar

**Critical exception for 2027.** The constitutional starting point is January.
The [PGFN statement of 23 December](https://www.gov.br/fazenda/pt-br/canais_atendimento/imprensa/notas-a-imprensa/2026/dezembro/pgfn-reafirma-seguranca-juridica-e-pleno-cumprimento-da-decisao-do-stf-sobre-o-cronograma-da-reforma-tributaria-do-consumo) reports the 21 December order in
[ADI 8053](https://portal.stf.jus.br/processos/detalhe.asp?incidente=7761308)
and [ADI 8071](https://portal.stf.jus.br/processos/detalhe.asp?incidente=7773512),
immediately effective with plenary review interrupted.
Read the [operative order, p. 16](https://portal.stf.jus.br/processos/downloadPeca.asp?ext=.pdf&id=15393317066#page=16)
before mapping any agreement clause to code. It excludes clause 7.2 and
is subject to plenary review. Do not encode a final disposition from this order.
The [24 December RFB/CGIBS instructions](https://www.gov.br/receitafederal/pt-br/assuntos/noticias/2026/dezembro/comunicado-conjunto-receita-federal-do-brasil-2013-rfb-e-comite-gestor-do-ibs-2013-cgibs) apply it to reporting and
collection and anticipate further adjustments. See also the
[Ministry joint notice](https://www.gov.br/fazenda/pt-br/canais_atendimento/imprensa/notas-conjuntas/comite-gestor-do-IBS-e-receita-federal-emitem-comunicado-conjunto-sobre-adiamento-da-reforma-tributaria).
Distinguish the earlier injunction decisions from review of the later
agreement. Recheck both dockets and
implementing acts before every activation. Retain both statutory and exceptional
timelines with their authority and supersession. A future reversal needs a
review of affected periods, never a silent rewrite of issued XML.

| Effective window | What changes for the issuer | Required check |
|---|---|---|
| Already applicable by end of 2026 | Under [Act 4](https://www.cgibs.gov.br/upload/arquivos/202607/31091735-20260730-16h30-ato-conjunto-rfb-cgibs-na-c2-ba-4-260731-090909.pdf), as amended by [7](https://cgibs.gov.br/upload/arquivos/202611/13061456-ato-conjunto-7-rfb-cgibs-alteracao-ato-4.pdf) and [27](https://www.cgibs.gov.br/upload/arquivos/202612/23212123-ato-conjunto-rfb-cgibs-27pdf-261223-212048.pdf), the RTC schedule includes ordinary NF-e, NFC-e and transport documents from 3 Aug, ordinary ISS services from 1 Oct and specified non-ICMS taxpayers using 55 from 1 Dec. Exceptions follow the transaction and regime. | Check pre-existing duties separately. [CGSN 191 guidance](https://www.gov.br/nfse/pt-br/noticias/nfs-e-informa-diretrizes-sobre-a-obrigatoriedade-da-emissao-da-nfs-e-nacional-para-optantes-do-simples-nacional) places covered Simples ME/EPP service competences from 1 Nov on the national issuer. Preserve the earlier issuing route for earlier periods as required. Test existing and alphanumeric CNPJs. |
| 1 Jan–28 Feb 2027 | **Guidance.** Retain PIS/Pasep, Cofins, IPI and IOF on insurance under prior rules and filings. ICMS and ISS continue. Display CBS/IBS on the scheduled documents in test mode at applicable 2027 values, with no collection of these new taxes. No IS display until March. | This applies to real documents, independently of technical homologation. Keep payable amounts separate from display. Test tax fields, total rules and journal export independently. Verify PNCT conditions before relying on any relief. |
| 1 Jan 2027 | **Schedule.** NF-e for monophase fuel supplies and imports, residual NFS-e services under art. 1 III h, NFGas, NFAg, Duimp and specified transactional DeRE events enter scope. | Reject unsupported special models. Preserve the existing 65 obligations. Do not transplant the date for 55 to every sale. |
| 15 Feb 2027 | **Schedule.** First monthly delivery for the specified January DeRE events D-1121 and D-2102. | Only for covered declarants. Keep separate from ordinary invoice issuance. |
| 28 Feb 2027 | **Guidance.** Check Technical CNPJ registration for affected persons before the March transition. The December RFB/CGIBS notice also addresses import declarations and export trading companies seeking suspension. | Determine which registration and qualification conditions actually apply. Do not impose a universal registration deadline on all companies. |
| 1 Mar 2027 | **Guidance.** Begin CBS, IBS and applicable IS incidence and collection. Apply the PIS/Cofins transition and general IPI zeroing with the Manaus Free Trade Zone exception under ADCT art. 126. Keep residual credits, returns, prior-period filings and outstanding obligations. | Classify IS under LC 214 arts. 409 onward and Annex XVII at the liable stage. Do not apply IS to all retail fuel. Verify the enacted rate and IPI exception by product. **Unresolved conflict.** [Law 15,588/2026](https://portaldalegislacao.presidencia.gov.br/ccivil_03/_ato2023-2026/2026/lei/l15588.htm), art. 40 III, starts its IS chapter on 2 Feb 2027. The December guidance starts IS display and collection on 1 Mar. Keep IS supplies blocked until a fiscal reviewer decides. |
| 1 Mar 2027 | **Guidance.** RFB/CGIBS section D describes potential use of PIS/Cofins credits determined for January and February against CBS from March, subject to further instructions. | Preserve separate balances and evidence by period. Check the effective implementing instruction, eligibility and prior use. No automatic offset or duplicate credit. |
| 1 Mar 2027 | **Schedule.** Remaining covered Simples taxpayers outside regular IBS/CBS, specified rentals, intangible assets, condominium receipts, services under LC 116 items 1.03, 1.05, 1.09 and 16.01, covered platforms, NF-e ABI and specified passenger documents. | Use the precise item and exclusions in the amended act. The RFB schedule marks the platform layout unpublished at review. Block that path until confirmed. |
| 16 Apr 2027 | **Guidance.** RFB/CGIBS section C anticipates access to the simplified adjustment module for the first assisted assessment, covering March 2027. | Recheck actual availability and the applicable contract. Do not treat the training environment as a filing channel or the access date as a payment deadline. |
| During 2027 | **Pending deployment.** The [SVRS technical notices](https://dfe-portal.svrs.rs.gov.br/Nfe/Documentos) describe staged RTC changes including 22 Mar and 26 Apr. The [Paraná implementation history](https://moc.sped.fazenda.pr.gov.br/NFe_NFCe/HistoricoDeImpla.html) pairs test and production dates for the listed revisions. NT 2023.002 v1.02 ends asynchronous NF-e batches in production on 5 Apr 2027, with the test environment on 1 Feb. | Reconfirm by rule ID, version, environment, UF and model after the judicial change. A [deferred rejection](https://cgibs.gov.br/receita-federal-e-comite-gestor-do-ibs-esclarecem-adiamento-das-regras-de-validacao-dos-documentos-fiscais-eletronicos) does not waive reporting. Retest NT 2023.002, 2026.002, .005, .006, .007, .008, .010, .011, .012 and superseding releases. See the [version status of 29 December](official-sources.md#version-status-of-2026-12-29). |
| 1 Jan 2028 | **Law.** The nine cancellation deadlines listed in Joint Act 12 art. 208 take effect, including the three below. The two-part IBS and general CBS adjustment continue. | Cut over the event window separately. Obtain the 2028 rate instrument. Do not copy the 2027 percentage. Reassess support and payment schedules. |
| 1 Jan 2029 | **Law.** ICMS and ISS enter the 9/10 step. New IBS rates replace the initial 0.05% + 0.05% rule. The temporary CBS reduction ends. Fuel IBS moves to the specific unit regime where applicable. | Load destination rates, benefits, special regimes and annual fuel instruments. Reassess consumer refund identification under LC 214 art. 123. |
| By 2–3 Mar 2029 | **Credential transition.** [ITI committee guidance](https://www.gov.br/iti/pt-br/assuntos/comite-gestor/perguntas-frequentes-cg-icp-brasil) and [ITI corporate certificate guidance](https://www.gov.br/iti/pt-br/acesso-a-informacao/perguntas-frequentes/certificacao-digital) flag the 3 March retirement of A1, A2 and S1–S4 and the corporate signing transition. | Inventory validity and replacement during 2027, test new chains and entity/individual profiles during 2028. Obtain separate acceptance for transport, XML signing and electronic seal by each authority. No automatic substitution of a corporate seal, natural-person certificate or shared platform certificate. |
| 1 Jan 2030 | **Law.** ICMS and ISS enter the 8/10 step. Re-evaluate the CBS ceiling rule and specific fuel limits. | Version the Senate decision and each applicable rate. Carry both legacy and new tax components. Complete extinction of ICMS/ISS is outside this window. |

### Rate and settlement controls

1. **Normal regime.** [Senate Resolution 61/2026](https://legis.senado.leg.br/norma/44612226/publicacao/44616287) sets the 2027
   CBS reference at 10.5%. Under LC 214 arts. 344 and 347, the ordinary 2027
   example uses 10.4% after the 0.1 percentage point reduction, plus 0.05%
   state and 0.05% municipal IBS. Respect proportional reductions and specific
   bases. The 2028 calculation starts with its own reference. Arts. 349–369
   assign annual references. Art. 368 makes a 2030 CBS reduction conditional
   on the 2027–28 federal revenue test.
2. **Coexistence.** ADCT art. 128 and LC 214 arts. 501 and 508 modify the
   respective legacy rates and incentives. Check exceptions and transition
   provisions in the amending law and UF/municipal instruments. The 9/10
   and 8/10 factors apply to the statutory legacy rates. They do not give
   an IBS rate or a percentage to multiply by revenue. Preserve ICMS-ST,
   FCP, DIFAL, benefits and ISS withholding where legally applicable.
3. **Regime matters.** Consult [LC 123/2006](https://www2.camara.leg.br/legin/fed/leicom/2006/leicomplementar-123-14-dezembro-2006-548099-normaatualizada-pl.html), [consolidated CGSN acts](https://normas.receita.fazenda.gov.br/sijut2consulta/consulta.action?lblTiposAtosSelecionados=Res.&orgaosSelecionados=CGSN&tipoData=2&tiposAtosSelecionados=67)
   including 140, 186, 190, 191 and amendments, and the taxpayer's actual
   election for each semester. Distinguish MEI, Simples with regular IBS/CBS,
   Simples within DAS, ordinary and special regimes. Test a July change,
   excess threshold, exclusion and credit transfer limits. The January–February
   display exception for Simples within DAS does not excuse existing invoicing.
4. **Reconciliation.** Keep payment identifiers and events for partial,
   split, reversed and advance payments. Apply LC 214 arts. 27–37 and 47–56,
   specific credit rules and the applicable payment instrument rollout.
   Verify payment linkage under NT 2026.006 before sending it. Keep supplier
   settlement, buyer remittance, split payment, tax extinction, credit and
   assisted assessment distinct. The [temporary collection schedule under
   Act 15](https://cgibs.gov.br/receita-federal-e-comite-gestor-ampliam-prazo-para-pagar-cbs-e-ibs-de-janeiro-a-outubro-de-2027) predates the judicial adjustment. Escalate advances, offsets
   and due dates to accounting against the updated text. Never schedule a
   January or February liability merely from that earlier calendar.
5. **Compliance and consumers.** Track Act 5/2026 and [PNCT 2027 under Act 9](https://cgibs.gov.br/upload/arquivos/202612/01174348-ato-conjunto-rfb-cgibs-9-01-12-docx.pdf)
   with proof of eligibility and timely correction. Relief is conditional.
   Apply the December communication to eligible CBS cashback from March 2027,
   and review IBS from January 2029 under arts. 112–124. Support required
   identification, cancellations and returns without inferring social status
   or paying a refund. Follow the fiscal authority's program.

**Outgoing NF-e that refers to an NFC-e.** [Ajuste SINIEF 32/25](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2025/ajuste-sinief-32-25) forbids it
from 14 December 2026, except for a complementary NF-e. Ajustes 41/25, 11/26
and 29/26 moved that date. Do not offer a 55 as a copy of an issued 65.

## Document choice

All article numbers in this table refer to [Joint Act 12/2026](https://cgibs.gov.br/upload/arquivos/202612/14071000-ato-conjunto-rfb-cgibs-12-09-12-dou-958751507-0-1.pdf).
Assess transfers, non-taxed supplies, donations, suspension and exemptions
even when tax is zero (art. 203). Determine the supplier, liable party,
taxable event, place and value under LC 214 arts. 4–13 and 21–26 first.

| Model | Legal decision and evidence required |
|---|---|
| NF-e 55, arts. 2–16 | Goods, including eligible final consumption. As a rule issue before actual or symbolic departure. Evaluate transfers, transit, advances, own transport, returns, imports, buyer issuance and rural exceptions under their own provisions. Identify a legal exception before consolidation. A monthly fleet bill is insufficient. |
| NFC-e 65, arts. 17–22 | Final consumption, normally before delivery or availability. Exclude interstate destination, export, import, vehicles, the specified arms and paper, and operations of BRL 200,000 or more. Public-sector restriction has an in-person exception. Check stricter local rules. Identify buyer at BRL 10,000 or more, on request below the threshold, or for non-presential supply. Include address for delivery, payment method and transaction municipality. Mato Grosso is stricter. [Portaria SEFAZ-MT 177/2021](https://app1.sefaz.mt.gov.br/Sistema/Legislacao/legislacaotribut.nsf/b627c5d8a24d8a5003256730004d2e96/14a777e454d23f9f0425874b006641f7?OpenDocument=), art. 8, requires the buyer from BRL 1,000. |
| NFC-e with CNPJ | [Ajuste SINIEF 12/26](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2026/AJ012_26) and [SEFAZ-RS guidance on the repeal of 11/25](https://atendimento.receita.rs.gov.br/ainda-e-permitido-emitir-nfc-e-para-destinatario-cnpj) resolve the earlier restriction. Art. 19 permits CPF or CNPJ as applicable. Under art. 17 §1 CNPJ identification is necessary for eligible CBS/IBS credit on 65. It does not by itself establish entitlement. Evaluate final use, credit needs, UF restrictions and actual destination, including a visiting fleet driver. |
| NFS-e, arts. 23–40 | Match [LC 116/2003](https://www2.camara.leg.br/legin/fed/leicom/2003/leicomplementar-116-31-julho-2003-492028-normaatualizada-pl.html), local list, actual service, right or rental and any other required model. For maintenance review item 14.01 and its ICMS parts exception. Resolve ISS place and withholding under arts. 3 and 6 separately from IBS destination. Map municipal code, national code, NBS where required and applicable deductions. |
| DPS timing, art. 27 | Capture the legal competence. Examples include the end of ordinary supply, earlier of due date or payment for continuous or fractional supply, availability for movable rental subject to the continuous rule, payment for covered property services, start of local transport and transfer or licensing of an intangible. Check consolidated and non-onerous cases. |
| DPS destination, art. 28 | Check municipality activation and issuer selection. National transmission applies regardless of the local choice for non-ISS operations, MEI, Simples ME/EPP and covered CBS/IBS debit or credit adjustments. Where the local issuer applies it shares with ADN. Do not send the same DPS to both systems. |
| Other documents, art. 1 | Classify intercity/interstate freight, own cargo, passenger services, utilities, telecom, toll, real estate, foreign trade and specific regimes separately. Never substitute one of the three supported designs for a required sector document or declaration. |

**Additional roles.** Review LC 214 art. 22 before any agency, marketplace,
collection or intermediation feature. Document who controls commercial terms,
ordering, delivery or payment and who must supply data or issue. For an
outsourced signing/authorization provider (PAA), verify habilitation and the
specific model's delegation rules under Decree art. 129. A software contract
or certificate upload alone is insufficient. Art. 206 of Joint Act 12 requires
distinct, cross-referenced supply and payment documents for covered public
procurement, subject to its exclusions. Default these profiles to blocked.

## Fuel at a station

Maintain **two independent tax decisions** for each fuel line. Seller role,
mixture, origin, destination, prior taxation, unit and supply date are inputs.
An ANP price survey, retail category or expense reimbursement cannot provide them.

### ICMS and coexistence

[LC 192/2022](https://www2.camara.leg.br/legin/fed/leicom/2022/leicomplementar-192-11-marco-2022-792369-normaatualizada-pl.html), [Convênio ICMS 15/23](https://www.confaz.fazenda.gov.br/legislacao/convenios/2023/CV015_23) and
[Convênio ICMS 199/22](https://www.confaz.fazenda.gov.br/legislacao/convenios/2022/CV199_22), especially clauses 1–10 and the reporting
chapters, are the starting points. The consolidated texts carry future and
historical wording together. Select the effective clause, adoption and UF
instructions. These are review anchors for the covered stage only.

| Boundary | Change to test under clause 7 | Failure to prevent |
|---|---|---|
| 31 Jan → 1 Feb 2027 | Convênios 127/26 and 128/26 change gasoline and EAC from BRL 1.57 to 1.64/L, diesel and biodiesel from 1.17 to 1.30/L and GLP/GLGN from 1.47 to 1.54/kg. | Never charge the pump customer again for a tax collected upstream. Preserve previous-stage evidence and check stock-transition instructions. |
| 1 Mar 2027 | Convênios 129/26 and 130/26 cover gasoline and diesel streams and alter responsibility and reporting. Gas-derived gasoline streams use 1.64/L, naphtha and other covered gasoline streams 2.38/kg, gas oil 1.60/kg and other diesel streams 2.38/kg. | Do not infer kilograms from litres or classify an industrial feedstock as a retail sale. Recheck legally suspended uses and [Joint Act 26/2026](https://cgibs.gov.br/atos-conjuntos) separately for CBS/IBS. |
| 2028–30 | Reload applicable ad rem values, effective periods, mixtures, agreements, incentives, transition and state stock adjustments. | Block a stale table. Do not independently scale an already adjusted published value a second time. |

Require the applicable ICMS group and CST (including 02, 15, 53 and 61
where prescribed), own, retained, deferred and previously collected
quantities, rates and amounts, totals and origin splits. Reconcile the
supplier XML, POS and tank before enabling a stock transition. Check
[SCANC responsibilities](https://portal.fazenda.sp.gov.br/servicos/scanc), EFD ICMS/IPI, [ANP LMC](https://www.gov.br/anp/pt-br/acesso-a-informacao/perguntas-frequentes/agente-economico/livro-de-movimentacao-de-combustiveis) and
[SIMP](https://www.gov.br/anp/pt-br/acesso-a-informacao/perguntas-frequentes/agente-economico/simp) by agent category. Issuance does not discharge those filings.

### CBS and IBS

- **Scope.** LC 214 arts. 172–180 as amended and Decree arts. 259–267
  cover gasoline and streams, EAC, diesel and streams, B100, GLP/GLGN,
  hydrated ethanol, aviation kerosene and fuel oil. Decree art. 259 §4
  postpones the specific treatment for processed natural gas, biomethane
  and GNV to 2033. Resolve the intervening regime explicitly. A different
  fuel needs the applicable joint designation. Do not copy the ICMS list.
- **Liability.** Classify producer, refinery, formulator, importer,
  distributor, trader and reseller against arts. 176–179. Check joint
  liability on direct acquisition, EAC retention, mixture differences,
  deferment, import and suspension evidence. Preserve the actual prior-stage
  values. A retail resale and a refinery output have different fields.
- **Measurement.** Use [Joint Portaria MF/CGIBS 14/2026](https://normas.receita.fazenda.gov.br/sijut2consulta/link.action?idAto=153937),
  the [methodology explanation](https://cgibs.gov.br/combustiveis-portaria-conjunta-define-como-serao-calculadas-as-aliquotas-do-ibs-e-da-cbs) and [Portaria MF 3,074/2026 as
  amended by 3,543/2026](https://normas.receita.fazenda.gov.br/sijut2consulta/link.action?idAto=154060). The latter replaces the original annex.
  Ingest its effective version with the application date independently
  confirmed. Decree art. 260 uses litres for gasoline, EAC, diesel, B100,
  EHC and aviation kerosene, kilograms for GLP/GLGN and fuel oil. For
  applicable liquids marketed by volume require the prescribed 20 °C
  quantity and method. Retain commercial and tax measurements separately.
  Block missing conversion evidence. Do not estimate it from pump price.
- **2027–28.** At the taxable stage, specific CBS is quantity times the
  applicable per-unit rate. The general 0.1 point reduction excludes these
  fuels. Under art. 344 sole paragraph III, IBS applies to the **operation
  value at CBS incidence**. Art. 347 §2 permits deduction of the qualifying
  IBS paid from CBS payable. Keep that settlement evidence separate from
  XML line values.
- **2029–30.** Re-evaluate unit rates annually. Art. 174 §4 I–II caps the
  2029 and 2030 IBS calibration at 10% and 20% of the specified historical
  burden, with the statutory adjustment. Those are calibration limits,
  never line-item percentages. Check biofuel differentials under art. 175.
- **Credit.** Art. 180 bars the ordinary acquisition credit for distribution,
  commercialization or resale of monophase fuels. Evaluate regular-regime
  own use under art. 47 §4, exclusions and export exceptions independently.
  Keep eligible evidence for accounting. Never promise a credit from an
  access key, a CNPJ or an authorized protocol alone.

## Numbering and evidence

Under Ajuste 07/05 clause 3 and 19/16 clause 4, maintain sequential numbers
from 1 through 999,999,999 per establishment and series for the respective
model. Verify reserved series, the prescribed restart at exhaustion and
the current key rules with the authorizer. Treat rollover as a controlled
transition, preserving prior identities and protocols. Never reset at a
year boundary or reclaim a used number. For 55 in eligible retail operations
below BRL 200,000, assess the specific DANFE print option under clause 9
§5-D as amended by Ajuste 41/26. Printing format cannot change the model.

Under Decree arts. 118–124 and 130–133 verify issuer registration, permitted
signature and positive authorization. Reject an ineligible CNPJ status
under art. 121. For 55/65 bind the protocol to the individual XML. For
NFS-e require the generated note corresponding to the DPS. Authorization
itself does not validate tax accuracy. The issuer retains responsibility
under art. 147. Check signature profiles and chains against
[ICP-Brasil Resolution 211 and amendments](https://repositorio.iti.gov.br/resolucoes/Resolucao211_pauta_modernizante.htm) and each protocol.

## Corrections and deadlines

Use [Ajuste SINIEF 07/05](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2005/AJ007_05), [19/16](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2016/AJ_019_16), the UF or municipal
rules, Decree arts. 134–145 and [Joint Act 12](https://cgibs.gov.br/upload/arquivos/202612/14071000-ato-conjunto-rfb-cgibs-12-09-12-dou-958751507-0-1.pdf) together. Record the
legal anchor instant, timezone, inclusive limit, calendar, reason and outcome.
For a document spanning a change of law, require an explicit transition
decision. The server clock governs deadline warnings.

| Operation | 2027 and special cases | National deadline from 1 Jan 2028 under art. 208 |
|---|---|---|
| Ordinary NF-e cancellation | Clause 12, up to 24 hours from authorization subject to applicable rules, no circulation, performance or book-entry receivable linkage. | Art. 12 I a, 24 hours from authorization if the operation has not occurred and there is no such linkage. |
| Ordinary NFC-e cancellation | Clause 15, up to 30 minutes from authorization before goods leave, potentially shorter by UF. | Art. 21 I, 30 minutes from authorization if the operation has not occurred. |
| Ordinary NFS-e cancellation | Obtain the issuer municipality's current window, approval route and possible administrative process. | Art. 39 I, through the fifth day of the month following issuance if supply did not occur. |
| Contingency substitution | For 65, art. 22 and clause 15-A address an unanswered prior request covered by a second contingency document. For 55, Ajuste 41/26 adds clause 12-A from **5 May 2027** for the specified simplified DANFE case. | Distinct exceptional route. Match both documents, authorization clock, preconditions and any shorter UF rule before using the 168-hour ceiling. Never extend ordinary cancellation this way. |

- On **5 April 2027**, Ajuste 43/26 changes clauses 11, 13 and 14 of
  Ajuste 19/16. Retire NFC-e EPEC there. For the covered offline mode,
  transmit immediately on recovery, no later than the next business day
  counted from issuance. Check UF implementation and local calendar.
  NF-e contingency uses its own authorized mode, conditions and deadlines.
- For eligible unused sequence gaps verify the request by the tenth day
  of the following month under the model's rules (55 clause 14 and 65
  clause 16). Obtain the accepted protocol. Never
  invalidate a pending, issued, cancelled or contingency number.
- NF-e CC-e under clause 14-A cannot change tax determinants, party identity
  or issuance/departure date. Check all exclusions and cumulate corrections
  as prescribed. No generic CC-e for 65 or NFS-e. For actual returns, price
  adjustments, advances and differences use the proper referenced document,
  including complementary, debit or credit notes under arts. 5–10. Respect
  recipient acceptance under art. 10 §§2–3. NFS-e correction under arts. 29
  and 39 XI uses a new DPS and registered substitution chain.
- Under art. 204, check tax-debt registration before cancellation, substitution
  or supplementation. Under art. 205 provide the auxiliary document and print
  for contingency or buyer request. Decree art. 134 requires digital delivery
  or availability to buyer and recipient immediately after authorization and
  to the contracted carrier before the corresponding operation where applicable.
  Include the protocol for 55/65. For related non-fiscal consumer documents
  apply art. 20's prominent notice “NÃO É DOCUMENTO FISCAL”.
- Review [Joint Act 8/2026](https://www.cgibs.gov.br/upload/arquivos/202611/18223257-ato-conjunto-n-8-2026-dispensa-cnpj-pf-2028-e-tac-assinado-1.pdf) before admitting natural-person or independent
  carrier cases. Its limited 2027–28 registration relief is not a corporate
  general exemption. Track expiry of Joint Act 12 arts. 13–16 rural provisions
  by circumstance at end-2027 and end-2028 and art. 40's temporary relief
  for the specified condominium case through 2028.

## Privacy and record duties

Map controller and processor for each purpose, including any independent
Abastevo legal obligations. Record instructions, legal basis, minimization,
recipients, subcontractors, transfers, rights, retention and security under
[LGPD arts. 6–7, 15–18, 33–39 and 46–49](https://www2.camara.leg.br/legin/fed/lei/2018/lei-13709-14-agosto-2018-787077-normaatualizada-pl.html). Prepare an impact assessment
and signed processing terms before real data. Escalate incidents immediately
to the controller. For relevant risk or harm, evaluate notifications to ANPD
and affected people under [Resolution 15/2024 and ANPD instructions](https://www.gov.br/anpd/pt-br/canais_atendimento/agente-de-tratamento/comunicado-de-incidente-de-seguranca-cis),
including the ordinary three-business-day clock from controller knowledge,
exceptions and incident records.

Apply [CTN art. 195 sole paragraph](https://www2.camara.leg.br/legin/fed/lei/1960-1969/lei-5172-25-outubro-1966-358971-normaatualizada-pl.html), Decree art. 149, Ajuste 07/05
clause 10, Ajuste 19/16 and local obligations. A schedule must name the
obligor, object, starting event, applicable tax limitation, interruptions,
holds and end-of-contract access. [Ajuste SINIEF 02/25](https://www.confaz.fazenda.gov.br/legislacao/ajustes/2025/AJ002_25) sets a
132-month minimum for the named tax administrations' XML custody.
It does not supply a universal taxpayer retention period. Do not borrow
the photo deletion timer, assume a universal five years or rely on public
distribution to restore the archive.
