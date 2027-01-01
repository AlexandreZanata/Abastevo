# Expenses, approvals, budgets and operational finance

## 1. Purpose

Give each economic cost one source, one review history and an exact company amount. Managers track obligations and settlement without recognizing the same expense again.

The [Fiscal beta](../fiscal/cash.md) tracks separate operating obligations.
A cash observation records a payment already made. It cannot approve,
reimburse, post or settle a fleet expense. Do not enter the same amount in
both modules. The company lifecycle preview adds remaining outgoing Fiscal
obligations to the existing payable count without copying records.

### EMP-BUDG-002. Scoped budget lines and consumption

B-BR-EMP-198 through B-BR-EMP-201 apply to each immutable line independently. The administrative list and creation require organization-wide `budg.budget.manage`. Creation also requires fresh proof and a unique operation. The standalone `budg.budget.read` key has no role grant in this catalog. A line names a half-open period of reporting days, a required integer limit in centavos, an optional expense category and exactly one dimension. Organization lines have no target. Unit, cost centre, asset and employee targets must belong to the organization. For a purchase the employee is the recorded responsible employee. A direct expense uses the submitting employee. Stored tags survive reassignment.

BUC-EMP-102 and VAL-14. The review ledger is the consumption ledger. An approval counts the latest company share of the signed expense once, including a corrected direct expense or the sole projection of a fueling. A line created later reflects existing approvals and can report negative availability. Submitted and in-review expenses are pending only. Each approval serializes on the organization and all matching lines in ID order. A positive amount exceeding any line fails the entire transaction with `BUDGET_EXCEEDED`, without recording an approval or changing its audit. Zero consumes nothing. Different lines may cover the same fact, each with its own limit. No configured line means no budget posting or added restriction. The existing review checks still apply.

B-BR-EMP-60 and B-BR-EMP-62 protect unit and cost-centre archiving. A line remains open through the day before its exclusive end, including a future line. Unit targets use their local calendar and cost centres use the organization calendar. The archive check counts each open line once. Admission checks the target under the same organization lock, so an archived target cannot receive a new open line. Historical references survive archive. Asset lines are associations. A retained orphan cost protects its vehicle's operation history once per signed operation, without adding an expense or consuming capacity. Unknown reference sources still fail closed.

The current phase does not accept a stored available balance, a hold or a change to a line. The held total is zero until EMP-BUDG-003 supplies that ledger. No payment or transfer occurs. On rollback, close admission of new lines, retain the lines and the review history and keep the approval guard in the database.

### Overruns and exceptions

B-BR-EMP-790 through B-BR-EMP-796, BUC-EMP-404 through BUC-EMP-406, EDR-441 and EDR-442. By default an approval above a line stays refused.

- `/v1/orgs/{org_id}/budgets/overrun/read` and `/save` hold the rule of the company: whether an approval may pass a line, and how far above its limit a line may stay. Both need organization-wide `budg.budget.manage`; the change also needs fresh proof and the revision on screen. Every revision stays in `org_budget_overrun_policies`.
- The three decisions of a review (direct expense, fueling and correction of a fueling) accept `budget_exception`: the revision of the rule, a reason and each line with the amount above its limit. Everything else of the approval stays as it is.
- `BUDGET_EXCEEDED` says who can act. `AVAILABLE` and `ABOVE_MAXIMUM` carry the lines and only reach a person with both rights and no other part in the record. The others receive `OTHER_PERSON`.
- `org_budget_guard_approval` compares the exception with the lines, the amounts and the rule of that moment. The exception and its lines are append-only and change no limit and no consumption.
- `/v1/orgs/{org_id}/budgets/lines/{line_id}/exceptions/list` lists what passed a line. The line list counts them in `exception_count`.
- The panel keeps the rule on the budget screen. After `AVAILABLE` a review shows the lines and asks for the reason; it sends the refused decision again, unchanged, with a new operation. Any other choice in the decision form closes it.
- On rollback turn the rule off. The earlier application image refuses every approval above a line, and the recorded exceptions stay.

## 2. Scope

F3 delivers single-level C1 review plus complete expenses, policies, periods, budgets, holds, payables and recorded settlement. F6 extends recurring costs, statements and accounting views. Actual money movement, tax determination and bank access remain separately gated.

## 3. Entities and ownership

The organization owns expense, allocation, review case, approval step, payable, advance, payment, budget line and hold. A fueling-origin expense has a unique source. A payment settles an obligation. It does not create an expense. Structural targets remain inside the owning organization.

## 4. Business rules

- **BR-EXP-001 — One origin, one cost.** Fuelings and maintenance origins produce one expense each under EDR-013. Documents, reimbursements and statements never duplicate it.
- **BR-APPR-001 — Current revision and independent decision.** Shared BR-REV rules govern each approval. All required levels concern the same revision. The author and beneficiary cannot approve.
- **BR-FIN-001 — Settlement is distinct.** Exact obligation and payment amounts feed settlement views independently of cost recognition.
- **BR-BUDG-001 — Atomic remaining capacity.** Available budget is derived from committed consumption and active holds. Concurrent reservations serialize against the line and cannot spend the same remaining capacity twice.
- **BR-EXP-002 — Review basis.** Approved company amounts alone enter approved-cost totals. Pending views identify their pending part.

## 5. Use cases

**UC-EXP-01 — Submit a cost.** An authorized member creates a scoped source, category, actual amount and competence instant. Durable intake creates one record or returns its stored outcome. A duplicate source cannot create another cost.

**UC-APPR-01 — Return and decide.** A current reviewer returns a revision with a reason. The author resubmits a new revision. Required levels decide that revision. A stale decision fails, and partial approval cannot exceed the submitted company amount.

**UC-FIN-01 — Record reimbursement.** An eligible approved employee-paid cost produces one payable. An authorized member records an external payment once. The expense remains unchanged and the payable's remaining amount is derived from valid settlements.

**UC-BUDG-01 — Reserve a limit.** An authorized request selects its scoped line and amount. A transaction checks the remaining capacity and creates one active hold, or follows the allowed exception workflow. Release and expiry restore capacity once.

### Reimbursement of an employee-paid cost

UC-FIN-01 applies to direct expenses and fuelings (B-BR-EMP-666..669,
BUC-EMP-363). The approved, employee-paid company amount already is the
obligation, so nothing creates it: `org_reimbursements` derives it and only
payments and reversals are stored, append-only, in
`org_reimbursement_entries`. Recording one moves no money and never changes
the cost.

- `/v1/orgs/{org_id}/reimbursements/list`, `/{expense_id}/read`,
  `/{expense_id}/pay` and `/{expense_id}/reverse` need organization-wide
  `fin.payment.record`; the two commands need fresh proof and the revision
  the member saw. The beneficiary receives `SELF_APPROVAL`, whatever roles
  they hold.
- `/mine/list` needs `exp.expense.read` and returns only the member's own.
  The app shows it as "Reembolsos" (B-BR-EMP-780, BUC-EMP-401).
- A cost that is voided after its payment becomes `OVERPAID` until the
  payment is reversed.

### Advance to an employee

Money given before the expense (B-BR-EMP-770..779, BUC-EMP-398..400,
EDR-437, EDR-438). It is never a cost. `org_advance_entries` stores the
giving, the settlements, the returns and their reversals, append-only.
`org_advances` derives the balance: given = settled + returned + open.

- A settlement is one payment of the reimbursement of an approved cost of
  the same employee, recorded in the same transaction. What the cost still
  owes comes from `org_reimbursements`. Reversing that payment, from either
  history, reopens the advance.
- `/v1/orgs/{org_id}/advances/list`, `/give`, `/{advance_id}/read`,
  `/{advance_id}/settle`, `/{advance_id}/return` and `/{advance_id}/reverse`
  need organization-wide `fin.payment.record`. The commands need fresh
  proof, and all but `/give` need the revision the member saw. A settlement
  also names the revision of the reimbursement.
- `/mine/list` needs `exp.expense.read` and returns the member's own
  advances with their entries.
- There is no request or approval of an advance, and the app does not show
  advances: the employee reads them in the company panel.
- The day follows the time zone of the company, as in every payment below
  (B-BR-EMP-846). A refused day answers `VALIDATION_FAILED` with the field
  (`given_on`, `returned_on` or `paid_on`) and `AFTER_TODAY` or `TOO_EARLY`.

### Payable to a supplier

What the company still owes a supplier for approved expenses that it pays
itself (B-BR-EMP-820..829, BUC-EMP-411..413, EDR-446, EDR-447). It is never a
cost. `org_payable_entries` stores the record, the payments, their reversals
and the cancellation, and `org_payable_lines` the 1 to 100 expenses, both
append-only.

- `org_company_costs` says what each company-paid expense costs now and which
  payable has it. `org_payables` adds the lines and the entries. No amount owed
  is stored, so a correction or a void shows at the next read.
- `/v1/orgs/{org_id}/payables/list`, `/expenses/list`, `/create`,
  `/{payable_id}/read`, `/{payable_id}/pay`, `/{payable_id}/reverse` and
  `/{payable_id}/cancel` need organization-wide `fin.payment.record`. The
  commands need fresh proof, and all but `/create` need the revision the member
  saw. `/create` names the sum the member saw.
- `/expenses/list` returns the approved company-paid expenses without a
  payable, with the supplier that the fueling is linked to as a proposal.
- `/lifecycle/open-items` counts every payable with something to pay.
- The hand-typed statements of `org_payable_statements` are another record.
  They name payables of the company and never record a payment.

### Single-level review of a direct expense

BR-EXP-001, BR-APPR-001 and UC-APPR-01 apply to the signed
`expense.submit` record. The original expense remains immutable. Its receipt
is sequence 1 of revision 1 in `SUBMITTED`. Decisions and corrections append
to that record. A fueling expense stays with its [fueling review](fuelings.md)
and never enters this queue.

Company endpoints are POST under `/v1/orgs/{org_id}/expenses`, with a
company session, Origin and CSRF proof. The server checks the current
organization, membership and scope on every request, including retries.

- `/review/list` uses `exp.expense.review` and returns the submitted and
  open records within the reviewer's reach (B-BR-EMP-700). `/{expense_id}/review/read` checks the
  stored asset, unit, cost centre and team as applicable. Detail includes
  the decision history, exact submitted amounts and document link metadata.
  Content requires separate authorization and audited access. The list also
  accepts `state`, one latest state with decided records included, and
  `trip_id`, only the costs of that trip (B-BR-EMP-707..708).
- `/{expense_id}/review/decide` requires fresh proof and an independent
  reviewer. Open the submission before approving, returning or rejecting
  it. Return and rejection require a reason. Only approval recognizes the
  current company amount in this review. No payment is initiated. Where the
  company share needs more people, an approval that is not the last one
  answers `IN_REVIEW` with `approval_step` (B-BR-EMP-747). An approval may
  carry `approved_company_centavos`, a lower company amount with a reason,
  which alone becomes the cost (B-BR-EMP-750..753).
- `/approvals/policy/read` and `/approvals/policy/save` require
  `org.settings.manage` and hold the amounts from which a fueling or an
  expense needs a second and a third person (B-BR-EMP-746).
- `/mine/list` and `/{expense_id}/mine/read` require `exp.expense.read`
  and show only the current member's direct expenses. The default list
  shows returned items. Both lists accept `history: true` for all states
  and a cursor bound to the account, membership, organization, filters,
  route and page size.
- Every answer keeps the submitted share in `company_centavos`. The lists,
  the detail and the approval in its history add `approved_company_centavos`
  only when less was approved, and `approvals.given` shows the amount of each
  earlier approval. `/{expense_id}/mine/read` adds it only when the request
  has `include_approved_amount: true` (B-BR-EMP-754).
- `/{expense_id}/mine/resubmit` requires `exp.expense.record` and the
  original author. Only a returned expense can be resubmitted. The author
  supplies the corrected category, payer, total and company share in exact
  centavos. The share cannot exceed the total. A new revision starts at
  `SUBMITTED` with the same source, asset and reporting day. Earlier
  values, attachments, decisions and reasons remain available.
  The app shows the corrected values at once. The next read may only add the
  server's record time to that decision; any other change needs a higher
  sequence.

For both writes the command's `revision` names the current **sequence**.
The result includes that sequence and the submitted revision separately.
The server serializes decisions and period changes on the organization
root. New writes require a writable period for the original reporting
day. An authorized retry replays the stored result, including after period
closure. Reusing an operation ID for changed input or judging a stale
sequence fails without adding a decision or another expense.

Migration 000310 adds an empty, organization-scoped decision log. The old
reader still sees exactly one signed expense per origin. Recovery rolls
back a failed migration transaction and retries the same file. On an
application rollback close review admission and retain all decisions and
audit events for the upgraded reader.

### Divide the cost of an expense

B-BR-EMP-800..808 and BUC-EMP-407..408. The split of an approved direct
expense is a record of its own, `org_expense_splits` with one
`org_expense_split_parts` row per place, append-only (migration 000354). It
names the review entry that it divided, so a later entry ends it.

- `/expenses/{expense_id}/split/read` and `/split/save` need
  `exp.expense.review` over the whole company. The command names the review
  sequence in `revision` and the last split in `split_version`, 0 at first.
- Only `org_budget_facts` and the figures by vehicle read the parts. Totals,
  reimbursements and files keep one line per expense with the recorded place.
- The database checks the exact sum and the budget lines that receive more
  when the transaction ends.
- `split-equal-v1.json` holds the equal parts that the panel and the allocator
  of the server share.

### Categories of the company

B-BR-EMP-810..814 and BUC-EMP-409..410. `org_expense_categories` keeps each
version of a category and `org_expense_category_choices` each choice for an
expense, both append-only (migration 000355). The fixed `category` of the
expense and of its review does not change.

- `/expense-categories/list` and `/expense-categories/save` need
  `org.settings.manage`. The operation that creates a category also names it.
- `/expenses/{expense_id}/category/read` and `/category/set` need
  `exp.expense.review` over the record. The command names the review sequence,
  the last choice and the version of the category on screen.
- A choice points to the version chosen, which holds the name of that day. It
  is in effect while every later review entry has the same fixed category.

## 6. States and transitions

Expenses use BR-REV states plus void, preserving revisions. Approval steps use pending, approved, returned, rejected or explicitly skipped under their policy. Payables are open, partially settled, settled or cancelled. The payable state is derived from the exact obligation and its settlement entries; only an explicit, reasoned cancellation of an open payable sets cancelled (B-BR-EMP-196). Advances retain their requested, approved, paid and accounted stages. Holds are active, consumed, released or expired. Periods are open, locked or reopened. In F3 a period is the organization-wide calendar month of reporting days; record commands read it through the period gate at receipt (B-BR-EMP-211..214). The [state catalog](../state-model.md) is canonical. Every transition checks actor, scope, current revision and required reason. A locked-period correction uses authorized reopening or an open-period adjustment.

## 7. Roles and permissions

Use the fixed [permission matrix](../permissions.md). Expense read, record, review, allocation, budget management and financial settlement are separate powers. Scope is resolved at the server. A finance role does not remove self-approval or fresh-auth requirements. The auditor reads the audit trail and no expense (B-BR-EMP-865).

## 8. Offline, concurrency, idempotency and corrections

Field entry uses the sealed enterprise queue. Approval, financial authorization and reservations requiring concurrent limits are online-only. Intake uses current server authority and retains eligible conflicts for review. Posting, source uniqueness, allocation and budget consumption are transactional. Amendments preserve approved history and trigger versioned derived data.

## 9. Events, notifications and integrations

Accepted source changes feed the expense projection and review component through existing jobs. Notification digests target currently permitted recipients. Accounting adapters consume private authorized exports. Actual payment providers remain independent from local payment-record commands.

## 10. Data, formulas and examples

Money is integer centavos. An expense of 74 200 approved for 70 000 costs 70 000: the budget, the reimbursement, the indicators and the exports use 70 000, and the other 4 200 are not a company cost. A fueling costing 97 350 creates one expense of 97 350. A matching reimbursement and payment leave cost at 97 350. For limit 500 000 with 450 000 used or held, 50 000 remains. Two concurrent holds of 30 000 cannot both activate. A split uses largest remainder so its centavos sum exactly to the source.

## 11. Screens

| ID | Surface | Objective | Actor | Data and actions | Validation |
|---|---|---|---|---|---|
| SCR-EXP-01 | APP | Record a scoped expense | Permitted member | Amount, category, private attachment and send state | Durable offline save, exact input, five shared states |
| SCR-APPR-02 | PANEL | See what waits for the member's decision | Member with any review permission | Count of each queue, link to its section (B-BR-EMP-709) | Only permitted queues, no invented total, a failed queue never shown as empty |
| SCR-APPR-01 | PANEL | Review the current submission | Scoped reviewer | Revision, reasons, levels, approved amount and decision | No self-approval, stale conflict, accessible keyboard actions |
| SCR-EXP-02 | PANEL | Divide an approved expense | Reviewer of the whole company | Places, exact or equal parts, reason, earlier versions | The parts add up to the approved amount, a refusal keeps what was typed |
| SCR-EXP-03 | PANEL | Maintain and choose the company categories | Who changes the company settings, and the reviewer of the expense | Name under a fixed category, end, choice and history | A name in use is said at the field, a retired one is not offered |
| SCR-FIN-01 | PANEL | Distinguish cost and settlement | Finance member | Payables, payments and exact remaining amount | No provider-success claim, current scope and explicit errors |
| SCR-BUDG-01 | PANEL | Manage budget basis | Budget manager | Limit, held, consumed and remaining, the overrun rule and what passed each line | Calculated balance cannot be edited, scope and period visible, the change of the rule names the revision on screen |

## 12. Acceptance, dependencies, risks, phase and microtasks

[EP10](../backlog/ep10-expenses-finance.md) owns tasks and dependencies. Immediate PostGIS, money and concurrency proofs include VAL-09, VAL-13, VAL-14, VAL-19 and VAL-25 in [the validation plan](../testing.md). No source consumer bypasses its approval, legal or activation gate. Detailed approval thresholds remain reviewed policy data.
