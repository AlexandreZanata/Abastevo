# Abastevo Fiscal pricing and unit economics

**Public sources reopened and figures recomputed on 2026-12-29.** Every plan
price here is illustrative until the owner decides. The Sorriso (MT) beta is
test-only. Consider Starter at BRL 299.90
per month only after [issuance approval](implementation.md), commercial
review, document metering and [Stripe validation](stripe-operations.md). At the
assumed full use, each Starter customer contributes BRL 129.50 toward
overhead. The first 46 customers together still lose money. Actual bills,
merchant terms, tax treatment and willingness to pay remain unverified.

Three findings need a decision before any price is offered.

- The 10% tax reserve is an assumption, and most public tax profiles checked
  below are higher. Starter falls under the 20% target margin once the real
  charge passes 13.17% of gross revenue.
- The gateway is the largest variable cost. A public multi-company list is far
  cheaper than the per-company proxy, with no confirmed right to use it here.
- Every public fiscal API list checked offers the Starter and Business document
  volumes for less than the illustrative prices.

## What the customer would buy

One organization, one issuing establishment (one CNPJ), one recurring BRL
charge per paid month. The beta enforces [external API allowances](clients.md)
per organization and verified test term. Browser operations use the private
gateway budget. Issuer eligibility and fiscal document allowances remain
proposals. All plans require measured load, reconciliation and price review.

| Candidate | Gross BRL/month | Fiscal documents | External API calls |
| --- | ---: | ---: | ---: |
| Starter | 299.90 | 100 | 25,000 |
| Business | 599.90 | 1,000 | 150,000 |
| Scale | 1,599.90 | 5,000 | 1,000,000 |

- Count one distinct authorized production document, including a new
  replacement. If receiving is sold, count each distinct inbound document
  once too. Do not count drafts, test runs, refusals, duplicate webhooks,
  status checks, retries or cancellation events as more documents. A
  cancellation does not erase the original. Reconcile provider units against
  this definition before enabling an adapter.
- Budget external authenticated API calls separately from documents. Count
  successful application requests per page. Exclude internal workers, webhooks,
  rejected calls and idempotent replays. Protect all traffic with independent
  rate limits. Track processing cost even on unmetered operations.
- Tie reservations to the verified paid term and issuer. Deduplicate before
  consumption. Reserve atomically before submission, keep unknown results
  pending and reconcile them after timeouts. Alert before exhaustion. Require
  explicit approval for more volume. No automatic overage, interruption of
  in-flight submissions, required events or historical access. Review lawful
  continuity and contingency for each operation before selling a hard cap.
- Follow [organization billing](../modules/subscriptions.md). A payment
  confers no right to sign, file, access another company or influence trust.
  Issuer certificates, local accreditation, printers, POS rollout, custom
  integration and accounting advice are outside these price estimates.

## Evidence and assumptions

Every input is one of three kinds. **Quoted** was read on the public page on
2026-12-29. **Measured** was observed on a development computer. **Assumed** is
a planning choice with no invoice, contract or measurement behind it. A quoted
list price is not an accepted offer to Abastevo.

### Quoted inputs

| Input | Public price | Source and version |
| --- | --- | --- |
| Card charge | 3.99% plus BRL 0.39 per domestic charge, a further 2% for international cards | [Stripe Brazil payments](https://stripe.com/br/payments/pricing), no version date shown |
| Subscriptions | 0.7% of subscription volume. The 0.4% Invoicing fee is listed for one-off invoices and is not in the model | [Stripe Brazil pricing](https://stripe.com/br/pricing) and [Subscriptions](https://stripe.com/br/billing/subscriptions/pricing), no version date shown |
| Disputes and refunds | BRL 55 per dispute received and BRL 55 for manual evidence, returned on a win. Original processing costs are not returned on a refund | Same Stripe pages |
| Fiscal gateway proxy | Solo, one CNPJ, BRL 94.90 with 100 issued or received documents, then BRL 0.11 each. No setup fee or minimum term | [Focus NFe prices](https://focusnfe.com.br/precos/), no version date shown |
| Gateway price in 2027 | BRL 100.00 today becomes BRL 106.38 before any credits, with CBS at 10.40%, IBS at 0.10% and ISS at 2% | [Supplier simulation](https://focusnfe.com.br/precos/precos-2027-reforma-tributaria/), updated 2026-11-23. The supplier calls it an estimate |
| Object storage | USD 0.0185 per GB-month, USD 4.50 per million writes, USD 0.36 per million reads | [Cloudflare R2](https://developers.cloudflare.com/r2/pricing/), updated 2026-12-15. The storage rate applies to new subscriptions from 1 Jan 2027 and older ones from 15 Mar 2027. Until then the older ones pay USD 0.015 |
| Exchange rate | BRL 5.6691 per USD, PTAX sale rate of 2026-12-28, the latest published | [Central Bank series 1](https://api.bcb.gov.br/dados/serie/bcdata.sgs.1/dados/ultimos/10?formato=json) |

The model multiplies the gateway list by 1.0638. The supplier's unrounded
factor changes a plan by at most BRL 0.03. Its page gives both 1 January and
March 2027 for the new price, and the [transition calendar](regulatory-calendar.md)
places collection of the new taxes in March. Before the change, use
`--gateway-bps 10000`. No contract, resale right or integration is assumed.
Obtain a written multi-issuer quote. A direct authority route needs its own
cost study.

### Assumed inputs

| Input | Planning value for one paid term |
| --- | --- |
| Payment | One successful domestic card charge. Reconcile against the merchant's statement, negotiated rates, taxes and rounding |
| Loss reserve | 2% of revenue. At 100 Starter customers this is BRL 600, enough for one lost dispute with manual evidence (BRL 409.90) but not two. Reprice on observed exposure |
| Tax on Abastevo revenue | 10% of gross, with no input credits. See the [comparison](#tax-reserve-against-public-rates). Never use this reserve or a supplier simulation to calculate a customer's tax |
| Processing | BRL 0.0001 per request, BRL 0.01 per document for workers, signing and delivery, and BRL 0.005 per document for long-term storage. Benchmark successful and failed traffic separately |
| Support | BRL 60/hour loaded, with 15, 30 or 60 minutes per term respectively. Validate onboarding and exceptional support separately |
| Monthly overhead | BRL 6,000 comprising 500 for the [shared server pair](../../operations/two-servers.md), 500 for backups and monitoring, 36 maintenance hours at 125 and 500 for compliance review. These are allocations, with no server invoice read |
| Initial investment | BRL 60,000 scenario equivalent to 480 hours at 125. Replace with actual engineering, review, acquisition and launch costs |

The only **measured** inputs are the signature timings [below](#signed-api-cost-and-retry-exposure).
They set no price.

### Tax reserve against public rates

An accountant must choose the seller's regime, annex, municipality and billing
date. These public rates only show whether 10% is prudent. They are not a
classification of Abastevo's activity.

| Profile | Share of gross revenue | Basis |
| --- | ---: | --- |
| Simples Annex III, twelve-month revenue of BRL 359,880 | 8.60% | 11.20% less BRL 9,360, second bracket |
| Simples Annex III, twelve-month revenue of BRL 623,880 | 10.67% | 13.50% less BRL 17,640, third bracket |
| Presumed profit on general services, until the CBS transition | 13.33% to 16.33% | 32% presumed base at 15% IRPJ and 9% CSLL, 3.65% PIS and Cofins, 2% to 5% ISS |
| Simples Annex V, twelve-month revenue of BRL 359,880 | 16.75% | 18.00% less BRL 4,500, second bracket |
| Simples Annex V, twelve-month revenue of BRL 623,880 | 17.91% | 19.50% less BRL 9,900, third bracket |

The two revenues are twelve months of 100 Starter customers and of the 60/30/10
mix. Simples counts all revenue of the company, so other products raise the
bracket. The brackets used are the same in the tables for [2026](https://www2.camara.leg.br/legin/fed/leicom/2006/leicomplementar-123-14-dezembro-2006-548099-normaatualizada-pl.html)
and for [2027 and 2028](https://www2.camara.leg.br/legin/fed/leicom/2025/leicomplementar-214-16-janeiro-2025-796905-normaatualizada-pl.html)
(LC 214/2025 Annexes XX and XXII). The presumed profit row uses
[Law 9,249](https://www.planalto.gov.br/ccivil_03/leis/l9249.htm) arts. 3, 15 and 20,
[Law 7,689](https://www.planalto.gov.br/ccivil_03/leis/l7689.htm) art. 3,
[LC 116](https://www.planalto.gov.br/ccivil_03/leis/lcp/lcp116.htm) arts. 8 and 8-A
and the PIS and Cofins rates on the supplier page above. It omits the 10%
IRPJ surcharge above BRL 20,000 of presumed profit a month and the
[LC 224/2025](https://www.planalto.gov.br/ccivil_03/leis/lcp/lcp224.htm) increase
above BRL 5 million a year. Neither is reached here on Fiscal revenue alone.
After the transition, the supplier's simulation carries BRL 12.03 of CBS, IBS
and ISS in a BRL 106.38 invoice, or 11.31% before any income tax.

### Storage check

Take the R2 rates and exchange rate above. Assume 250 kB per document bundle,
two copies, 72 months, six writes and 12 reads. The blended reserve check is
`5.6691 × (0.00025 × 2 × 72 × 0.0185 + (6 × 4.50 + 12 × 0.36) / 1,000,000)`
or BRL 0.00395 per document before any allowances or invoice rounding.
The BRL 0.005 reserve covers it up to BRL 7.17 per USD. Card tax on foreign
purchases is outside the check. The [IOF regulation](https://www.planalto.gov.br/ccivil_03/_ato2007-2010/2007/decreto/d6306.htm)
prints 3.5% for card purchases abroad with notes on a legislative suspension
and a court case, so its current effect here is **UNCONFIRMED**.
This is a cost comparison only. The retention schedule requires legal review.
Do not put fiscal evidence in the [photo store](../../operations/photo-storage.md).
Recheck storage location, access, retention after churn, legal holds, versioning
and recovery costs before selecting a provider.

## Return and price test

The [offline calculator](../../../scripts/fiscal_pricing/model.py) rounds each
fee or reserve to centavos, ties up. Variable cost is the sum across each row.
Contribution is gross price less variable cost. The break-even column
uses only that tier and rounds fixed costs divided by contribution
up to a whole subscriber. The target price covers an assumed 20% operating
margin at equal overhead allocation across 100 paid subscriptions. Add the
gateway, processing, support, overhead share, BRL 0.39 and BRL 0.02 for
four rounding increases. Divide by `1 − 0.0399 − 0.007 − 0.10 − 0.02 − 0.20`
and round up to whole BRL.

| Plan | Paid | BRL | Stripe | Gateway | Processing | Support | Tax | Loss | Variable | Contribution | Break-even | Target BRL |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Starter | 60 | 299.90 | 14.46 | 100.95 | 4.00 | 15.00 | 29.99 | 6.00 | 170.40 | 129.50 | 47 | 285 |
| Business | 30 | 599.90 | 28.53 | 206.27 | 30.00 | 30.00 | 59.99 | 12.00 | 366.79 | 233.11 | 26 | 517 |
| Scale | 10 | 1599.90 | 75.43 | 674.34 | 175.00 | 60.00 | 159.99 | 32.00 | 1176.76 | 423.14 | 15 | 1532 |

Monthly revenue 51990.00. Variable 32995.30. Fixed 6000.00. Monthly result 12994.70. Margin 24.99%.
Break-even 32 at the average contribution. Payback 5 months.

The illustrative 60/30/10 mix breaks even at about 32 subscriptions using
the weighted average. If buying in exact batches of 6/3/1, four batches
are needed. **100 Starter customers alone** generate BRL 29,990 monthly,
BRL 17,040 variable cost and BRL 6,950 after overhead (23.17%). At a stable
base that gives nine months to recover BRL 60,000 and a simple first-year
return of `(12 × 6,950 − 60,000) / 60,000 = 39%`. This excludes ramp time,
churn, financing, new sales expense and other unmodeled costs. A 10-customer
Starter pilot loses BRL 4,705 monthly.

### Margin sensitivity

Each row changes only what it names, at 100 paid accounts. Tests compare the
table with the calculator.

| Sensitivity at 100 paid accounts | Monthly result BRL | Margin | Break-even accounts |
| --- | ---: | ---: | ---: |
| Starter, baseline | 6,950 | 23.17% | 47 |
| Starter, price 10% lower | 4,452 | 16.49% | 58 |
| Starter, price 10% higher | 9,449 | 28.64% | 39 |
| Starter, tax reserve 8.60% | 7,370 | 24.57% | 45 |
| Starter, tax reserve 13.33% | 5,951 | 19.84% | 51 |
| Starter, tax reserve 16.75% | 4,926 | 16.43% | 55 |
| Starter, overhead of BRL 9,000 | 3,950 | 13.17% | 70 |
| Starter, double support | 5,450 | 18.17% | 53 |
| Starter, losses of 4% | 6,350 | 21.17% | 49 |
| Starter, published gateway price without 2027 simulation | 7,555 | 25.19% | 45 |
| Starter, half usage of both budgets | 7,150 | 23.84% | 46 |
| Starter, high costs | −2,191 | −7.31% | 133 |
| Scale, high costs and supplier usage at 150% of both budgets | −44,958 | −28.10% | None |

High costs assume BRL 9,000 overhead, 16% tax reserve, 4% losses, 130% of
the gateway list price and double support. The last row models unmetered
traffic and provider charges at unchanged revenue. Stop expansion if the
cost of serving each new customer exceeds revenue.

Customer count matters most. With the baseline costs, 10 Starter customers lose
BRL 4,705 a month, 47 break even and 200 earn BRL 19,900 (33.18%). This keeps
overhead at BRL 6,000, which 200 customers may exceed.

The gateway contract comes next. The supplier's Growth plan lists BRL 572.00
for unlimited CNPJs and 4,000 documents, then BRL 0.125 each. At 100 Starter
customers and 10,000 documents that is BRL 1,322.00, or BRL 14.06 per customer
after the 2027 multiplier instead of BRL 100.95. The monthly result would be
BRL 15,639 (52.15%), with break-even at 29 customers because the plan fee is
shared. The calculator spreads it evenly and prints 28. The page does not say
that a platform may serve its own customers on this plan. Keep the Solo proxy
until the supplier confirms it in writing.

## Public market references

All prices were read on 2026-12-29. Packages differ, so compare scope before
price.

| Reference | Public monthly price | Included |
| --- | ---: | --- |
| [Focus NFe Solo](https://focusnfe.com.br/precos/) | BRL 94.90 | 100 documents, one CNPJ, API |
| [NFE.io Base](https://nfe.io/precos/emissao-nfse/) | BRL 190.00 | 250 service invoices. Page metadata dated 2025-04-15 |
| [Webmania Emissor 500](https://webmania.com.br/planos/) | BRL 249.90 on an annual plan | 500 issued documents, one CNPJ, API, then BRL 0.99 each |
| [Webmania Emissor 2,000+](https://webmania.com.br/planos/) | From BRL 599.90 | From 2,000 issued documents, several CNPJs, then BRL 0.45 each |
| [Bling Cobalto](https://www.bling.com.br/planos-e-precos) | BRL 60.00 | Business system, unlimited invoices, up to 200 imported orders |

The prices of Nuvem Fiscal and PlugNotas are **UNCONFIRMED**. The first site did
not resolve, and the second page opened without a price list.

Starter costs more than the Webmania plan that includes five times its
documents. Business costs the same as the Webmania entry price for twice its
documents. At 5,000 documents, Scale at BRL 1,599.90 sits between Focus NFe Solo
(BRL 633.90 with extra documents) and Webmania (at least BRL 1,949.90). The case for
Starter and Business would have to rest on the ledger, controls and support,
not on document volume.

| Other reference | Public price | Use here |
| --- | --- | --- |
| [Correios e-CNPJ A1](https://www.correios.com.br/atendimento/balcao-do-cidadao/adquira-certificado-digital) | From BRL 197.00 for 12 months | Paid by the customer, about BRL 16.42 a month outside our price |
| [Bling A1 certificate](https://www.bling.com.br/planos-e-precos) | BRL 99.00, term not stated on the page | Same |
| [Hostinger VPS](https://www.hostinger.com/br/servidor-vps), 4 vCPUs and 16 GB | BRL 196.99 list, BRL 59.99 on a 24-month offer, BRL 149.99 on renewal | Two servers list at BRL 393.98, within the BRL 500 allocation. Not a statement about the contracted supplier or bill |
| [Stripe Pix](https://stripe.com/br/payments/pricing) | 1.19% per payment | With the 0.7% subscription fee, BRL 5.67 per Starter charge instead of BRL 14.46 |
| [Asaas](https://www.asaas.com/precos-e-taxas) | Card 2.99% plus BRL 0.49, Pix BRL 1.99, without the three-month offer | BRL 9.46 by card per Starter charge |

The Serpro certificate price is **UNCONFIRMED** because no official price page
opened. The payment alternatives are comparisons only. Recurring Pix and Asaas
are not part of the reviewed Fiscal billing path.

Our proposed Starter price is about five times Bling Cobalto. Test actual
conversion, support time and renewal with
companies that value an integrated API and controls. If demand is weak,
negotiate lower supplier commitments before discounting. Review realized
margin by cohort before making an annual promise.

## Signed API cost and retry exposure

The integration signs locally with its own Ed25519 key. Abastevo verifies
the signature. This authentication step is separate from signing a fiscal
document. The model includes BRL 0.0001 per processed call, equivalent to
BRL 2.50, 15.00 and 100.00 for the respective full plan allowances. This
is a provisional all-in processing reserve. Do not add a second signing fee.
It has yet to be validated against serving and retaining real traffic.

As a narrow reference, the Go 1.27.5 standard library benchmarks on a
shared Linux amd64 development host used a 13-byte synthetic message.
Median elapsed times over three single-core runs were 86.56 µs to sign
on the client and 114.34 µs to verify, with verification ranging from
65.63 to 257.76 µs. At the median, one verification per included call
would take about 2.86, 17.15 and 114.34 seconds per customer per term.
A repeat on 2026-12-29 under heavy load gave medians of 66.46 µs to sign and
118.68 µs to verify, the latter from 102.11 to 152.63 µs.
These figures exclude real message sizes, HTTPS, database work and
contention. They cannot establish VPS throughput or a cost per call.
To repeat the small benchmark from `backend/` run
`go test -run '^$' -bench '^Benchmark(Signing|Verification)$' -benchtime=300ms -count=3 -cpu=1 crypto/ed25519`.

The [admission path](../../../backend/internal/modules/fiscalissuance/adapters/machine.go)
checks credentials, current authority and payment evidence before a business
retry can recover a receipt. Successful replays also persist a request row.
Business refusals can reserve a request ID. Neither consumes a paid unit.
The [transport control](client-cli.md#operational-limits) allows 10 attempts
per second per network and process with a 100-call burst when enabled.
The [database](clients.md#machine-api) permits two successful free replays
per organization and operation ID and 120 per client in a rolling minute.
This protects recovery of a second lost response. At full quota, an
authenticated read stops after proof reservation and a counter lookup,
before ledger queries. The atomic charge still arbitrates concurrent
requests. A new well-formed write in an exhausted term stops after the
audit identity check, before the journal work. Refusals still cost CPU,
database time and short-lived storage. In the [local write-volume comparison](signed-load.md#logging-volume-under-repeated-calls),
tracking each outcome increased statement WAL for recoveries and exhausted
reads, even as the mixed workload used fewer database calls. Measure each
outcome separately when replacing the provisional reserve.

**Stress case.** One Starter account uses 25,000 included calls and one
misconfigured integration repeats a valid command with fresh proofs
30 times per minute for 30 days, ignoring backoff. This adds 1,296,000
attempts, or 0.5 per second. At most `2 × 60 × 24 × 30 = 86,400` can
produce new replay receipts for that one command. At the assumed reserve
those receipts cost up to BRL 8.64. At this maximum, another 1,209,600
attempts are still refused. Just BRL 0.88 of the Starter margin buffer
below remains to cover all those refusals.

If each refusal costs as much as a successful call, the extra cost is
still BRL 129.60 for all attempts. Total volume is 1,321,000 calls,
5,284% of the allowance. Contribution falls from BRL 129.50 to
**−BRL 0.10** before overhead. The same traffic spread evenly across
15 distinct commands could still produce 1,296,000 uncharged receipts
within both database limits. At that cost across 100 Starter customers
the modeled result would be **−BRL 6,010** per month. These are stress
scenarios at unchanged prices. Measure actual refusal costs before
projecting savings.

## Proposed cost controls before commercial rollout

Keep paid usage and operating expense separate. At 100 subscriptions,
allocate BRL 60 of fixed cost per organization. Subtract that share and
20% of gross price from baseline contribution. The remainder is the
extra cost the plan could absorb before losing the target margin.

| Plan | Baseline result per account BRL | Target result BRL | Extra cost to target BRL | Equivalent extra calls at BRL 0.0001 |
| --- | ---: | ---: | ---: | ---: |
| Starter | 69.50 | 59.98 | 9.52 | 95,200 |
| Business | 173.11 | 119.98 | 53.13 | 531,300 |
| Scale | 363.14 | 319.98 | 43.16 | 431,600 |

### Offline check for one organization and term

**B-BR-FIS-037 / BUC-FIS-ACTIVITY.** The [activity calculator](../../../scripts/fiscal_pricing/activity.py)
estimates how much of one plan's 20% margin buffer the observed uncharged
calls would consume. It changes no prices, allowances or access decisions.
Run it from the repository root using only manual aggregate counts or
synthetic scenarios. It reads no files of customer data and calls no API.

For a recorded observation, use the enabled plan and counts from the same
[owner activity view](clients.md#private-owner-interface). Confirm the term
and check `since` first. A zero or missing start gives no evidence of prior
activity. Even a nonzero start may cover only part of a term. Do not infer
zero earlier failures, extrapolate from the first counted request or add
two cumulative snapshots. Duplicate proofs, pre-admission failures,
network throttling and aborted transactions are outside these aggregates.
Never supply the JSON response, credentials, timestamps or identifiers.

- Enter `--plan`, `--replays` and total `--refusals` for one organization.
  Keep all clients together. Successful paid calls are already budgeted at
  the full allowance. Do not add `used` or multiply counts by portfolio size.
- Optionally supply both `--quota-exceeded` and `--rate-limited`. They are
  disjoint subsets already included in refusals. The rate limit here is
  the verified replay limit. Without both counts, use one blended refusal
  cost. Use `--accounts` for the total number of paid subscriptions across
  plans, default 100. The share of the BRL 6,000 overhead rounds up to a
  centavo per account, following the price target calculation.
- Use integer **BRL centavos per million outcomes** for `--replay-cost`
  and `--refusal-cost`. Both default to 10,000, equivalent to the provisional
  BRL 0.0001 per call. With both subset counts, `--quota-cost` and
  `--rate-cost` override the refusal cost only for those outcomes. The
  default refusal cost applies to all other refusals. These are hypothetical
  marginal processing costs. They exclude overhead already allocated.
- Compare the cost of replays plus refusals with the buffer before rounding.
  `BELOW_HALF` applies below 50%, `INVESTIGATE` from 50% up to 100%, and
  `REVIEW` at or above 100% or when the starting buffer is nonpositive.
  A low signal on partial data cannot establish a viable margin.

The first command reproduces the one-command stress case. The next two
vary only the cost of a verified rate refusal. The last one reproduces
the same total volume spread across 15 commands.

```sh
python3 -B scripts/fiscal_pricing/activity.py --plan STARTER --replays 86400 --refusals 1209600
python3 -B scripts/fiscal_pricing/activity.py --plan STARTER --replays 86400 --refusals 1209600 --quota-exceeded 0 --rate-limited 1209600 --rate-cost 72
python3 -B scripts/fiscal_pricing/activity.py --plan STARTER --replays 86400 --refusals 1209600 --quota-exceeded 0 --rate-limited 1209600 --rate-cost 73
python3 -B scripts/fiscal_pricing/activity.py --plan STARTER --replays 1296000 --refusals 0
```

| Starter scenario | Extra cost BRL | Result after overhead BRL | Remaining buffer BRL | Signal |
| --- | ---: | ---: | ---: | --- |
| Default costs, one command | 129.60 | -60.10 | -120.08 | REVIEW |
| Rate refusals at 72 centavos per million | 9.510912 | 59.989088 | 0.009088 | INVESTIGATE |
| Rate refusals at 73 centavos per million | 9.523008 | 59.976992 | -0.003008 | REVIEW |
| Default costs, 15 commands | 129.60 | -60.10 | -120.08 | REVIEW |

The narrow difference illustrates sensitivity to an unmeasured cost.
The extra precision is for scenario comparison only. The result uses
the original full-use assumptions and omits any unobserved expense.

### Remaining rollout checks

1. **Measure first.** Compare synthetic normal, repeated and refused calls
   for every operation, including an 8,192-byte signed body and concurrent
   large agendas. Record CPU time, database lock waits, bytes returned,
   receipt and index growth, WAL and backup size. Estimate marginal BRL
   per outcome from actual invoices without counting fixed capacity twice.
2. **Observe by term.** Reconcile charged successes, free replays and verified
   refusals across all clients in the same organization and paid term.
   Verify the observation window before comparing reporting periods.
   Keep unidentified traffic in separate service totals. Never charge a
   claimed organization for an unverified identity. Keep raw addresses,
   identifiers, bodies, signatures and key material out of metrics.
3. **Alert on projected extra cost.** Recalculate the table for the actual
   active account count and measured costs. Start in observation mode.
   Investigate when observed or projected excess reaches half the available
   margin and reassess rollout at the full amount. For Starter this means
   BRL 4.76 and 9.52 per term. A nonpositive remainder warrants review even
   without retries.
4. **Contain retry loops without billing for them.** After measuring normal
   retry patterns, consider a shared, transactional rate limit on repeated
   attempts across verified clients. Reserve capacity for safe recovery of
   an existing receipt. Return `429 RATE_LIMITED` and `Retry-After` on excess.
   Preserve operation identity, paid quota and historical receipts. Test
   concurrent requests across replicas, key rotation, term boundaries and
   recovery after lost responses before enforcing a new limit.

## Reproduction

Run from the repository root. Inputs are integers. A value of 10,000 basis
points means 100%. No credentials, provider calls or writes are involved.

```sh
python3 -B -m unittest discover -s scripts/fiscal_pricing
python3 -B scripts/fiscal_pricing/model.py
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --gateway-bps 10000
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --gateway-bps 1482
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --tax-bps 1675
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --documents-pct 50 --requests-pct 50
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --requests-pct 5284
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --fixed-brl 9000 --tax-bps 1600 --loss-bps 400 --gateway-bps 13000 --support-pct 200
python3 -B scripts/fiscal_pricing/model.py --mix 0 0 100 --fixed-brl 9000 --tax-bps 1600 --loss-bps 400 --gateway-bps 13000 --support-pct 200 --documents-pct 150 --requests-pct 150
```
