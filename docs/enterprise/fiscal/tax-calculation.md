# Tax calculation engine for rehearsals

**Beta. Not wired to any route, worker, panel or serializer.** The pure
[Go package](../../../backend/internal/modules/fiscalissuance/domain/tax/doc.go)
calculates from facts and rates that the caller supplies. It contains no
rate for any tax, selects no classification and admits no jurisdiction.
Read the [exact calculation contract](implementation.md#exact-calculations)
and the [calendar](regulatory-calendar.md) first. No accountant or authority
has reviewed the engine, its vectors or this reading of the sources.

## Rules

- **B-BR-FIS-150. Exact numbers.** Money is integer centavos from 0 to
  1,000,000,000,000. A percentage has at most six decimals, a quantity four
  and a unit rate in reais six. Text with more decimals, a sign, an exponent,
  spaces or a missing digit is refused, never rounded. Every calculation
  states its rounding, `HALF_UP`, `HALF_EVEN` or `DOWN`. There is no default.
  Intermediate values stay exact. Round once for each field, per line, and
  add rounded lines to obtain totals. A result outside the bounds is refused.
- **B-BR-FIS-151. Rate table.** Find a rate by tax, jurisdiction, subject and
  date. Each row has an inclusive validity interval, legal act and evidence.
  Reviewed evidence needs an HTTPS source, reviewer and review date.
  Synthetic evidence has neither reviewer nor review date, and only the
  rehearsal constructor accepts it. The ordinary constructor refuses the
  whole table. Results from a rehearsal table remain marked. Refuse two rows
  for one key on the same day. Never fall back to another subject, city, date
  or the last known rate. A gap means no calculation.
- **B-BR-FIS-152. Collection window.** Displayed tax and collectible tax are
  separate results. A dated window with its own evidence lists the CBS/IBS
  components, states whether they enter the document total and whether PIS
  and Cofins still apply. Its status is `CONDITIONAL`, `DISPLAY_ONLY` or
  `COLLECTIBLE`. `CONDITIONAL` needs an explicit statement that the 2026
  ancillary duties were or were not met. The window is data because the 2027
  dates depend on a court order still subject to plenary review.
- **B-BR-FIS-153. CBS and IBS on value.** For the ordinary regime, the base is
  the value charged plus additions, less unconditional discount, base
  adjustment and ICMS, ISS, PIS and Cofins on the operation. Refuse a
  negative base. The nominal rate is the table rate less the points stated in
  that row. The effective rate applies the reviewed reduction for the exact
  subject and must fit six decimals. State IBS, city IBS and CBS are rounded
  separately. Simples and all other regimes are refused here.
- **B-BR-FIS-154. Fuel at the taxable stage.** Only in 2027 and 2028, CBS is
  the approved tax quantity times the unit rate for the same subject and
  unit. State and city IBS apply to the operation value. Do not subtract IBS
  from the CBS line. Settlement deduction is separate. A resale after the
  taxable stage returns `TAXED_UPSTREAM`, not a zero tax. Legacy taxes or a
  base adjustment on this line are refused, because the reviewed text does
  not settle their effect on the operation value.
- **B-BR-FIS-155. Legacy steps.** An ICMS or ISS row states whether its rate is
  `STATUTORY` or already `ADJUSTED`. For a statutory rate apply 9/10 in 2029
  and 8/10 in 2030. Never scale an adjusted rate again. The factor creates no
  IBS rate. Dates before 2026 or after 2030 are refused.
- **B-BR-FIS-156. Simples.** For a positive twelve-month revenue, find the one
  band for the annex and date. The effective rate is the exact fraction
  `(RBT12 × rate − deduction) / RBT12`. Round the total and each share. The
  tax with the largest share receives the centavo difference. If ISS exceeds
  5%, use 5% and the annex shares for the excess. Refuse the start of
  activity, a missing band and revenue above BRL 3,600,000.00.
- **B-BR-FIS-157. ISS and service totals.** The base is the price less
  unconditional discount, permitted deduction and permitted municipal
  benefit. A percentage deduction uses the price after discount, a percentage
  benefit uses the remainder. The city row must permit each deduction,
  benefit and withholding. The party that owes ISS is explicit. Unless the
  row is exempt, an ISS row must be at least 2% and at most 5%, and a deduction
  or benefit cannot take ISS below 2% of the full price. An `ADJUSTED` row
  already contains the factor of B-BR-FIS-155, so its floor contains it too:
  1.8% for a row that starts in 2029 and 1.6% for a row that starts in 2030.
  Before 2029 no factor exists, and after 2030 no date is calculated, so an
  adjusted row that starts in another year has the floor of 2% like any
  other. Net value subtracts
  both discounts and withheld amounts. ISS withholding changes the net value,
  not the tax. CBS/IBS exclude ISS from their base.
- **B-BR-FIS-158. Allocation and reconciliation.** Allocate a discount in
  proportion to line values, first by integer division and then one centavo
  by largest remainder. The lower line index wins a tie. No line exceeds its
  value. Reconciliation compares declared lines, their sum, tax totals and
  document total independently. It reports every difference, including one
  inside the caller's 0 or 1 centavo tolerance, and changes no value.
- **B-BR-FIS-159. Trace and containment.** Every derived number has a step with
  its factors, divisors, rounding, result and legal basis. Replaying the step
  returns the same integer. A refusal has a stable code and field, without
  amounts. A calculation is no classification, approval, assessment, filing
  or authority to issue.

## Use cases

| Case | Main path | Alternative |
|---|---|---|
| **BUC-FIS-150. Admit rates** | A reviewer supplies rows, windows, reductions and bands. The constructor validates all of them and returns an immutable table. | One overlap, missing review or invalid act refuses the table. |
| **BUC-FIS-151. Calculate an operation** | Supply date, state, city, regime, rounding, window facts and lines. Receive components, displayed and collectible totals, and trace. | Unsupported facts return a refusal and no partial result. |
| **BUC-FIS-152. Calculate a service** | Supply price, municipal service, adjustments and withholding. Receive ISS, net value and CBS/IBS. | An adjustment not permitted by the city row is refused. |
| **BUC-FIS-153. Calculate Simples** | Supply annex, revenue in the month and RBT12. Receive the total and tax shares. | A regime, revenue or date outside the bands is refused. |
| **BUC-FIS-154. Reconcile a document** | Compare declared values with the calculation. Receive the paths that differ. | Missing components and a tolerance above 1 centavo are refused. |

## Evidence

Read on 2026-12-29. These are readings of the published text, without
professional approval. The digests identify the HTML received that day.

| Rule | Source and provision |
|---|---|
| 2026 rates, conditional collection, no Simples application | [LC 214/2025, updated text](https://www2.camara.leg.br/legin/fed/leicom/2025/leicomplementar-214-16-janeiro-2025-796905-normaatualizada-pl.html), arts. 343, 346 and 348. SHA-256 `1b46178bcbe3fb623e2460a8a1cd9faf9aa18eba52b508d75946caeb23af435b`. |
| Base and exclusions | LC 214/2025, art. 12 §§1–2. |
| 2027–2028 IBS, CBS reduction and fuel | LC 214/2025, arts. 344 and 347. The CBS reduction excludes the specific fuel regime. |
| 2027 CBS reference of 10.5% | [Senate Resolution 61/2026](https://legis.senado.leg.br/norma/44612226/publicacao/44616287), art. 1. SHA-256 `2ab6f9ef12a8dad7188373a6207c0315e14c5ebbf935d1735e3a03266b5a3962`. |
| Display without collection until 2027-02-28 | [RFB/CGIBS notice of December 2026](https://www.gov.br/receitafederal/pt-br/assuntos/noticias/2026/dezembro/comunicado-conjunto-receita-federal-do-brasil-2013-rfb-e-comite-gestor-do-ibs-2013-cgibs), items 1–3 and the answer on displayed rates. It applies an order still subject to plenary review. |
| Legacy factors | [EC 132/2023](https://www2.camara.leg.br/legin/fed/emecon/2023/emendaconstitucional-132-20-dezembro-2023-795084-publicacaooriginal-170513-pl.html), ADCT art. 128, and LC 214/2025, arts. 501 and 508. |
| Simples formula, shares and centavo difference | [LC 123/2006, updated text](https://www2.camara.leg.br/legin/fed/leicom/2006/leicomplementar-123-14-dezembro-2006-548099-normaatualizada-pl.html), art. 18 §§1-A and 1-B, annexes I, III and IV. SHA-256 `7d55536525fee478097973f81723bbb08632ddebfe0a5e3ac854f40f6bdd8b5a`. |
| ISS bounds and price | [LC 116/2003, updated text](https://www2.camara.leg.br/legin/fed/leicom/2003/leicomplementar-116-31-julho-2003-492028-normaatualizada-pl.html), arts. 6, 7, 8 and 8-A. SHA-256 `9f3ea2baf131b8f9712267d503a5a2153ec5c9616d8e8bdd002e4797c70b9a90`. |
| Service formulas | Pinned [Restricted Annex I](nfse-integration.md), sheet 6 rows 46–50, 57, 63–90, rules E0425, E0428, E1289, E1295, E1297, E1508 and E1555. |

## Open points

Each item stays refused or explicit until a professional or authority decides.

1. **UNCONFIRMED rounding.** No source read here fixes half-centavo rounding
   for these fields. Annex I accepts a difference of BRL 0.01 from the
   official calculator. The vectors use `HALF_UP` as an example, not as law.
2. **January and February 2027 document total.** Annex I adds CBS and IBS to
   `vTotNF` from 2027. It predates the notice that suspends collection. The
   engine returns the layout total and the total with collectible tax
   separately. Neither is a price instruction.
3. **PIS/Cofins in service bases from 2027.** LC 214 art. 12 excludes them
   through 2032, while the Annex I formula stops subtracting them in 2027.
   A nonzero amount on a service from 2027 returns `CONFLICTING_RULE`.
4. **ISS floor.** Comparison with the full price is the stricter reading. A
   deduction or benefit from 2029 is refused, because its proportional
   reduction needs municipal rules. The floor of an adjusted row is a reading
   of two texts together: LC 116 art. 8-A limits the rate of the city, and
   ADCT art. 128 then takes 9/10 or 8/10 of that rate. The limit of 5% is not
   scaled. From 2029 an adjusted row above 4.5%, or 4% in 2030, is accepted,
   although no statutory rate within 5% gives it.
5. **Simples.** A state sublimit below BRL 3,600,000.00, the start
   of activity, regular CBS/IBS option,
   March 2027 `gTribSN` group, ISS withholding and PGDAS-D parity are absent.
   The rehearsal bands end on 2026-12-31. The updated law flags later changes
   to the annexes that were not reviewed.
6. **Official calculator.** Its licence and version were not confirmed. No
   output from it was used or claimed.
7. **Not covered.** ICMS base inclusion, ICMS-ST, FCP, DIFAL, IPI, IS,
   public procurement reduction, deferral, credits, imports, fuel IBS from
   2029 and settlement are not calculated.

## Vectors and independent check

[tax-v1.json](../../../contracts/testdata/enterprise/fiscal/tax-v1.json) holds a synthetic table
and named cases with expected values worked from the rules.
[tax-differential-v1.json](../../../contracts/testdata/enterprise/fiscal/tax-differential-v1.json)
adds cases generated from a fixed seed. Its expected values come only from
the [Python Decimal implementation](../../../scripts/fiscal_tax/engine.py),
which was written from the rules above and shares no code with Go. Both
implementations must return every value or refusal code and field.

```sh
python3 -B -m unittest discover -s scripts/fiscal_tax
(cd backend && go test -race -count=1 ./internal/modules/fiscalissuance/domain/tax)
```

After a reviewed rule change, edit the named cases first. Then regenerate
the second file and inspect its diff. Never regenerate it to hide a mismatch.

```sh
python3 -B scripts/fiscal_tax/vectors.py > contracts/testdata/enterprise/fiscal/tax-differential-v1.json
```
