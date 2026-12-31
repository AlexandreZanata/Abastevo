# Figures for the accountant

What a company can read and take to its accountant from the
[internal journal](workspace.md): a management result of up to twelve months, the
open balance by age, and four lists. They are figures that people recorded, before
any tax. They are not a tax calculation, a bookkeeping statement or a fiscal
document, and no accountant has reviewed the model.

## Rules

- **B-BR-FIS-256 — Company-wide access.** The statement, open balances and
  all four files cover every [establishment](establishments.md) of the
  company. The selection in the ledger does not narrow them. Neither a
  partial set of figures nor a file is available to a member whose role
  covers only one unit. The server checks this again in the transaction that
  reads the figures. A figure of the journal needs
  `fiscal.ledger.read` (OWNER, ADMIN and FINANCE). A figure that shows what was
  paid or is still open needs `fin.payment.record` too, granted directly and never
  by delegation (OWNER and FINANCE), as in [Fiscal cash](cash.md). The files ask
  for the same rights at the request, at the build and at each delivery, together
  with `rpt.export.run`. `AUDITOR` has none of them, and the complete company
  export is another file with [its own rights](../permissions.md).
- **B-BR-FIS-257 — Result of a period.** One to twelve whole months, both ends
  included, each with a row even without an entry, and a total. Months follow the
  [declared day](corrections.md) of the fact, or the day of the record when none was
  declared, as in the monthly report (B-BR-FIS-146). For each month:
  - gross revenue is what sales and services recorded, also those undone later;
  - returned is the revenue of the returns of that month, and reversed is the
    revenue of the reversals of that month, so an old month never changes;
  - revenue = gross revenue - returned - reversed;
  - gross profit = revenue - cost, where cost is the average cost of the goods
    that left, less the cost of the goods that came back;
  - result = gross profit - expense + adjustment, where expense includes goods
    withdrawn for own use, and adjustment is the difference of counts, of
    corrected purchases and of goods sent back to a supplier.

  Interest, discounts and fees of payments and debts written off are in no line of
  the result. They are [financial income and expense](settlements.md) of the cash
  position, and the statement says so on the screen and in its manifest.

  The server proves these identities on every month and on the total. Figures that
  fail are refused, never shown. Opening balances are in no result.
- **B-BR-FIS-258 — Open balance by age.** Every open part of sales, services,
  purchases, expenses and opening balances, whatever its month, split into money
  to receive and money to pay. The due dates and the order in which a payment
  covers them are those of the [agenda](schedules.md). The buckets are not due
  (today included), 1 to 30, 31 to 60, 61 to 90 and more than 90 whole days, in
  the calendar of the company. An account without a valid due date, a corrected
  account whose plan no longer adds up and money to give back after a return are
  undated and claim no age. The buckets must add up to the balance of the
  accounts, which is computed without any due date. Otherwise the answer is
  refused.
- **B-BR-FIS-259 — One cutoff.** Each answer names its `as_of`. On the screen it is
  the last recorded fact. In a file it is the instant of the request, and the age
  is counted to the day of the company at that instant. A later fact changes
  neither, because the journal only grows. The journal, the screen and the file
  give the same centavos for one cutoff.

## Files

They are kinds of the existing [export job](../modules/intelligence.md): a ZIP
with one CSV and a manifest that names the columns, the cutoff and what is left
out. Amounts are integer centavos. Each CSV name begins with
`fiscal_company_` and each manifest states that the file covers all
establishments of the company.

| Kind | One row for | Parameters | Rights besides `rpt.export.run` |
| --- | --- | --- | --- |
| `fiscal.entries.csv` | Entry of the journal | `from`, `to` | `fiscal.ledger.read` |
| `fiscal.income_statement.csv` | Month | `from`, `to` | `fiscal.ledger.read` |
| `fiscal.open_balance.csv` | Open part of an account | none | `fiscal.ledger.read`, `fin.payment.record` |
| `fiscal.cash.csv` | Payment, refund, write-off or reversal | `from`, `to` | `fiscal.ledger.read`, `fin.payment.record` |

Together they explain every open balance: what the entries of an account created,
less the principal that the cash file clears. The cash file therefore gives the
money of the bank (`amount`) apart from the principal, the interest, the discount
and the fee, and shows a debt written off with an amount of zero and its reason.
An entry that belongs to a [commercial sale](commercial.md) names it in
`document_id`, because the payments and the open balance belong to the whole sale.

The entries leave out the opening cash balance, which needs the finance right and
changes no result. No file names the person who recorded a fact, a bank reference,
a customer or a supplier: the journal has no counterparty. The limits are those of
the job, 500,000 rows and 16 MiB. A period over them fails and can be asked in
shorter parts. The open balance has no period to shorten, so a company over the
limit has the screen and no file.

## Use cases

| Case | Path | Refusals |
| --- | --- | --- |
| **BUC-FIS-256** | Finance compares the total for the company with the sum of two establishments | A role for one unit cannot read either report or export any of the four lists |
| **BUC-FIS-257** | A reader chooses the first and the last month and compares the months | More than twelve months, inverted or unknown months |
| **BUC-FIS-258** | Finance reads what is open by age, and opens the agenda for one account | An administrator without the finance right |
| **BUC-FIS-259** | Finance asks for a file, downloads it and gives it to the accountant | A right that ended before the build or the delivery: no file |

## Routes

`POST /v1/orgs/{org_id}/fiscal/accountant/income` and `accountant/ageing`, in the
[contract](../../../contracts/openapi/v1.yaml). Neither route accepts an
`establishment_id` filter. The signed client API has neither route.
As every cash route, the ageing asks for `fin.payment.record` and
`fiscal.ledger.manage`, which the same roles hold as `fiscal.ledger.read`.
The reads share the limits of the other journal reads (B-BR-FIS-192). With Fiscal
closed, neither the routes nor the kinds exist.

## Company panel

`Resultado e saldos` is a section of its own. It appears only when the server
announces Fiscal and the reader holds `fiscal.ledger.read` for the whole company.
The panel and export descriptions identify the whole company as the scope.
The panel asks the server for nothing until a person asks for a period or for the
balances. The browser proves every identity again and shows nothing that fails.
Without `fin.payment.record` there is no balance to ask for. The context of the
company also names a delegated right, so the server may still refuse one, and the
message says who can read cash. The files are among the formats of
`Relatórios e exportações`, each offered with the rights of its row above.

## Evidence

The [integration test](../../../backend/internal/modules/organization/adapters/fiscal_accountant_integration_test.go)
posts four months with a correction, a return, a reversal, partial payments and
plans. It compares the screen with the monthly report, the agenda, the accounts
and each file, repeats the reads during postings, and checks roles, another
company and the closed switch. The
[company scope test](../../../backend/internal/modules/organization/adapters/fiscal_accountant_company_integration_test.go)
reconciles postings and settlements from two branches with all four files
and checks that a finance role for only one unit can still read its own
accounts but cannot take the company totals. The
[reconciliation test](../../../backend/internal/modules/organization/adapters/fiscal_accountant_reconcile_integration_test.go)
uses only the files. It explains the open balance of each account after payments
with components, write-offs, returns and a sale with several lines. The arithmetic is in the
[domain package](../../../backend/internal/modules/fiscalissuance/domain/accountant/accountant.go).

## Open decisions

| Question | Who decides | What changes |
| --- | --- | --- |
| Whether the lines suit the accountant of a real company | An accountant | Names, order and grouping of the lines |
| Figures by establishment | The owner | The queries: today they add up the whole company |
