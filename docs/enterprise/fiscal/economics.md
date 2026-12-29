# Abastevo Fiscal pricing and unit economics

**Planning assumptions reviewed on 2026-12-28.** The Sorriso (MT) beta is
test-only. Consider Starter at BRL 299.90
per month only after [issuance approval](implementation.md), commercial
review, document metering and [Stripe validation](stripe-operations.md). At the
assumed full use, each Starter customer contributes BRL 129.50 toward
overhead. The first 46 customers together still lose money. Actual bills,
merchant terms, tax treatment and willingness to pay remain unverified.

## What the customer would buy

One organization, one issuing establishment (one CNPJ), one recurring BRL
charge per paid month. The beta enforces [external API allowances](clients.md)
per organization and verified test term. Browser operations use the private
gateway budget. The same test term limits the documents of the synthetic journal
([B-BR-FIS-244 and 245](../modules/fiscal-issuance.md#13-subscription-recovery-renewal-and-quota-rules)).
Issuer eligibility and the price of a real document remain proposals. All plans require measured load, reconciliation and price review.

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

| Input | Basis used for one paid term |
| --- | --- |
| [Stripe Brazil cards](https://stripe.com/br/payments/pricing) and [Subscriptions](https://stripe.com/br/billing/subscriptions/pricing) | One successful domestic card charge at 3.99% plus BRL 0.39 and 0.7% of subscription volume. Reconcile against the merchant's actual statement, negotiated rates, taxes and rounding. No standalone invoicing fee assumed. |
| Loss reserve | Assumed 2% of revenue. Stripe lists an additional 2% for international cards, BRL 55 per dispute received and a further BRL 55 for manual evidence, returned on a win. Original processing fees can remain after a [refund](https://stripe.com/br/pricing). Reprice on observed exposure. |
| [Focus NFe Solo](https://focusnfe.com.br/precos/) | Cost proxy per CNPJ of BRL 94.90 for up to 100 issued or received documents plus BRL 0.11 for each extra unit. The default model multiplies by 1.0638 using the supplier's [illustrative 2027 invoice](https://focusnfe.com.br/precos/precos-2027-reforma-tributaria/), before any credits. No contract, resale right, integration or final tax rate assumed. Obtain a written multi-issuer quote. A direct authority route needs its own cost study. |
| Tax reserve on Abastevo revenue | Assumed 10% of gross, with no input credits. Replace with an accountant's assessment of the seller, regime, place, billing date and [transition rules](regulatory-calendar.md) for each year. Never use this reserve or a supplier simulation to calculate a customer's tax. |
| Processing | Reserve BRL 0.0001 per request, BRL 0.01 per document for workers, signing and delivery, and BRL 0.005 per document for long-term storage. Benchmark successful and failed traffic separately. |
| Support | BRL 60/hour loaded, with 15, 30 or 60 minutes per term respectively. Validate onboarding and exceptional support separately. |
| Monthly overhead | BRL 6,000 comprising 500 for the [shared server pair](../../operations/two-servers.md), 500 for backups and monitoring, 36 maintenance hours at 125 and 500 for compliance review. These are allocations, with no VPS invoice or isolated capacity measurement. |
| Initial investment | BRL 60,000 scenario equivalent to 480 hours at 125. Replace with actual engineering, review, acquisition and launch costs. |

Storage cross-check at the announced 2027 [R2 Standard rates](https://developers.cloudflare.com/r2/pricing/)
uses USD 0.0185 per GB-month, USD 4.50 per million writes and USD 0.36 per
million reads. Assume 250 kB per document bundle, two copies, 72 months,
six writes, 12 reads and BRL 5.50 per USD. The blended reserve check is
`5.50 × (0.00025 × 2 × 72 × 0.0185 + (6 × 4.50 + 12 × 0.36) / 1,000,000)`
or BRL 0.00384 per document before any allowances or invoice rounding.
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

| Sensitivity at 100 paid accounts | Monthly result BRL | Margin | Break-even accounts |
| --- | ---: | ---: | ---: |
| Starter, published gateway price without 2027 simulation | 7,555 | 25.19% | 45 |
| Starter, half usage of both budgets | 7,150 | 23.84% | 46 |
| Starter, high costs | −2,191 | −7.31% | 133 |
| Scale, high costs and supplier usage at 150% of both budgets | −44,958 | −28.10% | None |

High costs assume BRL 9,000 overhead, 16% tax reserve, 4% losses, 130% of
the gateway list price and double support. The last row models unmetered
traffic and provider charges at unchanged revenue. Stop expansion if the
cost of serving each new customer exceeds revenue.

[Bling](https://www.bling.com.br/planos-e-precos) lists Cobalto at BRL 60
monthly with unlimited invoices and separate order import limits. Its
package differs materially. Our proposed Starter price is about five times
that reference. Test actual conversion, support time and renewal with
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
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --documents-pct 50 --requests-pct 50
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --requests-pct 5284
python3 -B scripts/fiscal_pricing/model.py --mix 100 0 0 --fixed-brl 9000 --tax-bps 1600 --loss-bps 400 --gateway-bps 13000 --support-pct 200
python3 -B scripts/fiscal_pricing/model.py --mix 0 0 100 --fixed-brl 9000 --tax-bps 1600 --loss-bps 400 --gateway-bps 13000 --support-pct 200 --documents-pct 150 --requests-pct 150
```
